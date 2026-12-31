package render

import (
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"

	"pugarte7pdf/pdf"
)

// Patterns inside patterns, point by point.
//
// A cell drawn once and repeated is already a mean per texel, and each level of nesting takes another: cells of a few pixels
// come out blurred, with their edges out of place. When all that the cells paint is opaque shapes, the colour of a point of the
// page is that of the topmost shape that covers it, one cell after another, down to cells too small for the points to tell
// anything (there, their mean colour). So each pixel is the mean of a regular grid of its points (11.2), and no cell is drawn.

const (
	pixelPoints    = 16      // points per side of a pixel
	maxPagePoints  = 1 << 31 // a larger page has fewer per pixel
	minCellPoints  = 4       // a cell with fewer of them per side is its mean colour
	maxCellPixels  = 4096    // a larger one is drawn in place, and what is inside, point by point
	maxPointCells  = 64      // different cells that points can go through
	cellUnits      = 4096    // side of a cell where its shapes are flattened
	cellTiles      = 256     // tiles per side of a cell, each with the shape that shows in it if there is only one
	maxCellShapes  = 128
	maxCellSegs    = 1 << 14
	maxCellContent = 1 << 16
	meanRest       = 1.0 / 4096 // part of a cell that can be left out of its mean colour
	meanLevels     = 64
)

var noPatternPoints = os.Getenv("GOPDF_NOPATTERNPOINTS") != "" // to compare

// cellShapes is what the cell of a tiling pattern paints, from bottom to top, in a square of side 1 that is the whole cell.
type cellShapes struct {
	usada
	ok     bool // it only paints opaque shapes, and its /BBox is one step wide and high
	xs, ys float64
	unit   Matriz // from the pattern to the square
	units  Matriz // from where the shapes were flattened to the pattern
	shapes []cellShape
	nested bool // some of them are filled with another tiling pattern

	onceTiles sync.Once
	tiles     *[cellTiles * cellTiles]uint16 // 0, nothing; n, the shape n-1; from mixedTile on, see mixed
	mixed     []mixedShape
	near      *[cellTiles * cellTiles]uint8 // tiles to the closest one that is not the same

	onceArea sync.Once
	area     []float64 // part of the cell in which each shape shows

	onceMean sync.Once
	mean     [4]float64 // premultiplied
	meanOk   bool

	mu   sync.Mutex
	top  map[Matriz]*cellNode // by where the pattern is on the device
	full atomic.Int32         // 1 if it leaves nothing unpainted, -1 if it does, 0 if nobody has asked (see opaque)
}

// cellShape is a filled outline with a colour or another pattern.
type cellShape struct {
	evenOdd bool
	col     Color
	segs    []cellSeg // by where they start
	rows    []int32   // where each row of tiles starts in inRow
	inRow   []cellSeg // the ones that touch it
}

// cellSeg goes from y0 up to y1; at y it is at x0+(y-y0)*k. dir is the winding it adds to what it has on its right.
type cellSeg struct {
	y0, y1, x0, k float64
	dir           int
}

// mixedTile and above are the tiles where a point has to be looked up shape by shape: the one it is in, or whatever is under it.
const mixedTile = 1 << 15

type mixedShape struct{ shape, under uint16 }

func (c *cellShapes) uso() usada { return c.usada }

func (c *cellShapes) octetos() int {
	n := 256
	for i := range c.shapes {
		n += 256 + 40*(len(c.shapes[i].segs)+len(c.shapes[i].inRow))
	}
	if c.ok && c.nested {
		n += 3 * cellTiles * cellTiles
	}
	return n
}

type cellKey struct {
	s     *pdf.Stream
	start uint64
	color [3]float32 // of an uncoloured pattern
}

// ------------------------------------------------------------------------------------------------- what a cell paints

// cellRecorder takes what a cell paints instead of painting it.
type cellRecorder struct {
	shapes []cellShape
	segs   int
	failed bool // there is something else than opaque shapes
}

// admits says whether op can be in a cell that only paints shapes.
func (r *cellRecorder) admits(op []byte) bool {
	switch string(op) {
	case "m", "l", "c", "v", "y", "h", "re", "f", "F", "f*", "S", "s", "B", "B*", "b", "b*", "n",
		"q", "Q", "cm", "w", "J", "j", "M", "d", "i", "ri", "gs",
		"g", "G", "rg", "RG", "k", "K", "cs", "CS", "sc", "scn", "SC", "SCN",
		"BMC", "BDC", "EMC", "MP", "DP":
		return !r.failed
	}
	r.failed = true
	return false
}

func (r *cellRecorder) fill(it *Interprete, evenOdd bool) {
	it.materializar()
	if !r.failed && !it.tr.Vacio() {
		r.add(it, it.lineasRelleno(), evenOdd, &it.gs.Relleno, it.gs.AlfaR)
	}
}

func (r *cellRecorder) stroke(it *Interprete) {
	it.materializar()
	if r.failed || it.tr.Vacio() {
		return
	}
	// A line as thin as the device allows depends on the device.
	e := it.gs.Estilo
	if len(e.Guiones) > 0 || !(e.Ancho*math.Sqrt(math.Abs(it.gs.CTM.Det())) >= 1) {
		r.failed = true
		return
	}
	l := NuevasLineas()
	ink := Trazar(&it.tr, it.gs.CTM, e, l)
	r.add(it, l, false, &it.gs.Trazo, it.gs.AlfaT*float32(ink))
}

func (r *cellRecorder) add(it *Interprete, l *Lineas, evenOdd bool, col *Color, alpha float32) {
	gs := &it.gs
	if alpha < 1 || gs.Modo != FNormal || gs.Mascara != nil || gs.transfer != nil || gs.Rec != nil ||
		col.Patron != nil && col.Patron.Tipo != 1 || len(r.shapes) == maxCellShapes || r.segs+l.NSegs() > maxCellSegs {
		r.failed = true
		return
	}
	if col.Patron == nil && sinColor(col.Esp) {
		return
	}
	s := cellShape{evenOdd: evenOdd, col: *col}
	for _, p := range append([][]float64{l.S}, l.Trozos...) {
		for i := 0; i+3 < len(p); i += 4 {
			x0, y0, x1, y1, dir := p[i]/cellUnits, p[i+1]/cellUnits, p[i+2]/cellUnits, p[i+3]/cellUnits, 1
			if !(math.Abs(x0) < 1<<20 && math.Abs(y0) < 1<<20 && math.Abs(x1) < 1<<20 && math.Abs(y1) < 1<<20) {
				r.failed = true
				return
			}
			if y0 > y1 {
				x0, y0, x1, y1, dir = x1, y1, x0, y0, -1
			}
			if y0 < y1 && y1 > 0 && y0 < 1 {
				s.segs = append(s.segs, cellSeg{y0, y1, x0, (x1 - x0) / (y1 - y0), dir})
			}
		}
	}
	if len(s.segs) == 0 {
		return
	}
	slices.SortStableFunc(s.segs, func(a, b cellSeg) int {
		if a.y0 < b.y0 {
			return -1
		} else if a.y0 > b.y0 {
			return 1
		}
		return 0
	})
	r.segs += len(s.segs)
	r.shapes = append(r.shapes, s)
}

// shapesOf gives what a cell of p paints, or nil if it is more than opaque shapes.
func (it *Interprete) shapesOf(p *Patron, col *Color) *cellShapes {
	pt, _ := pdf.Int(it.doc.Resolver(p.Dict["PaintType"]))
	k := cellKey{s: p.St, start: p.inicio.resumen(it)}
	if pt == 2 {
		k.color = [3]float32{col.r, col.g, col.b}
	}
	c := unaVez(it.c, it.c.cells, k, func() *cellShapes { return it.readCell(p, col, pt) }, func(c *cellShapes) { it.c.marcar(&c.usada) })
	if !c.ok {
		return nil
	}
	return c
}

func (it *Interprete) readCell(p *Patron, col *Color, pt int) *cellShapes {
	c := &cellShapes{}
	box := cajaDe(it.doc, p.Dict)
	xs, _ := it.doc.Num(p.Dict["XStep"])
	ys, _ := it.doc.Num(p.Dict["YStep"])
	xs, ys = math.Abs(xs), math.Abs(ys)
	if len(box) < 4 || !(xs > 0 && ys > 0) {
		return c
	}
	x0, y0, w, h := min(box[0], box[2]), min(box[1], box[3]), math.Abs(box[2]-box[0]), math.Abs(box[3]-box[1])
	if !(math.Abs(w-xs) < 1e-6*xs && math.Abs(h-ys) < 1e-6*ys) {
		return c
	}
	content := it.c.contenido(it.doc, p.St)
	if len(content) > maxCellContent {
		return c
	}
	c.xs, c.ys = xs, ys
	c.unit = Matriz{1 / xs, 0, 0, 1 / ys, -x0 / xs, -y0 / ys}
	flat := c.unit.Mul(Matriz{cellUnits, 0, 0, cellUnits, 0, 0})
	units, ok := flat.Inversa()
	if !ok || !flat.Finita() || !units.Finita() {
		return c
	}
	c.units = units
	r := &cellRecorder{}
	i := it.celda(p, col, pt, &Lienzo{R: IRect{0, 0, cellUnits, cellUnits}}, flat, nil)
	i.enCopia, i.recorder, i.cont = true, r, content
	i.ejecutarSeguido(content) // never in pieces, whatever their size: there is no canvas to put them together
	if r.failed {
		return c
	}
	c.shapes, c.ok = r.shapes, true
	for i := range c.shapes {
		c.nested = c.nested || c.shapes[i].col.Patron != nil
	}
	return c
}

// ------------------------------------------------------------------------------------------------- where each shape shows

type crossing struct {
	x   float64
	dir int
}

// inside gives the stretches of the line y, from left to right, that a shape with these segments covers.
func (s *cellShape) inside(segs []cellSeg, y float64, xs []crossing, out [][2]float64) ([]crossing, [][2]float64) {
	xs, out = xs[:0], out[:0]
	for i := range segs {
		if q := &segs[i]; q.y0 <= y && y < q.y1 {
			x := q.x0 + (y-q.y0)*q.k
			j := len(xs)
			xs = append(xs, crossing{x, q.dir})
			for ; j > 0 && xs[j-1].x > x; j-- {
				xs[j] = xs[j-1]
			}
			xs[j] = crossing{x, q.dir}
		}
	}
	w := 0
	for i := range xs {
		was := s.covers(w)
		w += xs[i].dir
		if is := s.covers(w); is == was {
			continue
		} else if is {
			out = append(out, [2]float64{xs[i].x, math.Inf(1)})
		} else {
			out[len(out)-1][1] = xs[i].x
		}
	}
	return xs, out
}

func (s *cellShape) covers(winding int) bool {
	if s.evenOdd {
		return winding&1 != 0
	}
	return winding != 0
}

// holds says whether the point is in the shape.
func (s *cellShape) holds(x, y float64) bool {
	j, w := int(y*cellTiles), 0
	in := s.inRow[s.rows[j]:s.rows[j+1]]
	for i := range in {
		if q := &in[i]; q.y0 <= y && y < q.y1 && q.x0+(y-q.y0)*q.k <= x {
			w += q.dir
		}
	}
	return s.covers(w)
}

// makeTiles finds out which shape shows in each tile.
func (c *cellShapes) makeTiles() {
	c.tiles, c.near = new([cellTiles * cellTiles]uint16), new([cellTiles * cellTiles]uint8)
	known := map[mixedShape]uint16{}
	var xs []crossing
	var in [][2]float64
	var ys []float64
	for n := range c.shapes {
		s := &c.shapes[n]
		s.rows = make([]int32, cellTiles+1)
		for j := range cellTiles {
			y0, y1 := float64(j)/cellTiles, float64(j+1)/cellTiles
			from := len(s.inRow)
			ys = append(ys[:0], y0, y1)
			var edge, first [cellTiles]bool
			for _, q := range s.segs {
				if q.y0 >= y1 {
					break
				} else if q.y1 <= y0 {
					continue
				}
				s.inRow = append(s.inRow, q)
				a, b := max(q.y0, y0), min(q.y1, y1)
				ys = append(ys, a, b)
				xa, xb := q.x0+(a-q.y0)*q.k, q.x0+(b-q.y0)*q.k
				if xa > xb {
					xa, xb = xb, xa
				}
				for i := max(int(math.Floor(xa*cellTiles-1e-6)), 0); i <= min(int(math.Floor(min(xb, 1)*cellTiles+1e-6)), cellTiles-1); i++ {
					edge[i] = true
				}
			}
			s.rows[j+1] = int32(len(s.inRow))
			// Between two consecutive ends of segments, a tile that none of them crosses is all in or all out.
			slices.Sort(ys)
			ys = slices.Compact(ys)
			for b := range len(ys) - 1 {
				xs, in = s.inside(s.inRow[from:], (ys[b]+ys[b+1])/2, xs, in)
				var row [cellTiles]bool
				for _, r := range in {
					for i := max(int(math.Ceil(max(r[0], 0)*cellTiles-0.5)), 0); i < cellTiles && float64(i)+0.5 < r[1]*cellTiles; i++ {
						row[i] = true
					}
				}
				if b == 0 {
					first = row
					continue
				}
				for i := range row {
					edge[i] = edge[i] || row[i] != first[i]
				}
			}
			t := c.tiles[j*cellTiles:][:cellTiles]
			for i := range t {
				if !edge[i] {
					if first[i] {
						t[i] = uint16(n + 1)
					}
					continue
				}
				m := mixedShape{uint16(n), t[i]}
				k, ok := known[m]
				if !ok {
					if len(c.mixed) == mixedTile {
						c.ok = false
						return
					}
					k = uint16(mixedTile + len(c.mixed))
					c.mixed = append(c.mixed, m)
					known[m] = k
				}
				t[i] = k
			}
		}
	}
	c.makeNear()
}

// makeNear measures how many tiles away is the closest one that is not the same, or the border.
func (c *cellShapes) makeNear() {
	const n = cellTiles
	pass := func(j, i, dj, di int) {
		t := j*n + i
		if c.tiles[t] >= mixedTile {
			return
		}
		d := 255
		if dj < 0 && di < 0 {
			d = min(j, i, n-1-j, n-1-i) + 1
		} else {
			d = int(c.near[t])
		}
		for _, q := range [4][2]int{{dj, -1}, {dj, 0}, {dj, 1}, {0, di}} {
			y, x := j+q[0], i+q[1]
			if y < 0 || y >= n || x < 0 || x >= n {
				continue
			}
			if u := y*n + x; c.tiles[u] != c.tiles[t] {
				d = 1
			} else {
				d = min(d, int(c.near[u])+1)
			}
		}
		c.near[t] = uint8(min(d, 255))
	}
	for j := range n {
		for i := range n {
			pass(j, i, -1, -1)
		}
	}
	for j := n - 1; j >= 0; j-- {
		for i := n - 1; i >= 0; i-- {
			pass(j, i, 1, 1)
		}
	}
}

// at looks up a point of a mixed tile.
func (c *cellShapes) at(t uint16, x, y float64) uint16 {
	for t >= mixedTile {
		m := c.mixed[t-mixedTile]
		if c.shapes[m.shape].holds(x, y) {
			return m.shape + 1
		}
		t = m.under
	}
	return t
}

// makeArea measures how much of each shape shows.
func (c *cellShapes) makeArea() {
	// Between two consecutive heights where a segment starts or ends, the widths grow in a straight line: the one in the middle
	// is their mean. Some more cuts, in case two shapes cross.
	const cuts = 256
	ys := make([]float64, 0, cuts+1)
	for i := range cuts + 1 {
		ys = append(ys, float64(i)/cuts)
	}
	for n := range c.shapes {
		for _, q := range c.shapes[n].segs {
			ys = append(ys, max(q.y0, 0), min(q.y1, 1))
		}
	}
	slices.Sort(ys)
	ys = slices.Compact(ys)
	c.area = make([]float64, len(c.shapes))
	next, live := make([]int, len(c.shapes)), make([][]cellSeg, len(c.shapes))
	var xs []crossing
	var in, free, rest [][2]float64
	for b := range len(ys) - 1 {
		y, h := (ys[b]+ys[b+1])/2, ys[b+1]-ys[b]
		free = append(free[:0], [2]float64{0, 1})
		for n := len(c.shapes) - 1; n >= 0; n-- {
			s := &c.shapes[n]
			live[n] = slices.DeleteFunc(live[n], func(q cellSeg) bool { return q.y1 <= y })
			for ; next[n] < len(s.segs) && s.segs[next[n]].y0 <= y; next[n]++ {
				if q := s.segs[next[n]]; q.y1 > y {
					live[n] = append(live[n], q)
				}
			}
			if len(free) == 0 || len(live[n]) == 0 {
				continue
			}
			xs, in = s.inside(live[n], y, xs, in)
			rest = rest[:0]
			for _, f := range free {
				for _, r := range in {
					if r[1] <= f[0] {
						continue
					} else if r[0] >= f[1] {
						break
					}
					a, z := max(r[0], f[0]), min(r[1], f[1])
					c.area[n] += (z - a) * h
					if a > f[0] {
						rest = append(rest, [2]float64{f[0], a})
					}
					f[0] = z
				}
				if f[0] < f[1] {
					rest = append(rest, f)
				}
			}
			free, rest = rest, free
		}
	}
}

// opaque says whether c leaves nothing unpainted, with all the patterns inside it.
func (it *Interprete) opaque(c *cellShapes) bool {
	if known := c.full.Load(); known != 0 {
		return known > 0
	}
	seen := map[*cellShapes]bool{c: true}
	for left := []*cellShapes{c}; len(left) > 0; {
		d := left[len(left)-1]
		left = left[:len(left)-1]
		d.onceArea.Do(d.makeArea)
		sum := 0.0
		for n := range d.shapes {
			sum += d.area[n]
			if col := &d.shapes[n].col; col.Patron != nil && d.area[n] > 0 {
				in := it.shapesOf(col.Patron, col)
				if in == nil {
					c.full.Store(-1)
					return false
				} else if !seen[in] {
					seen[in], left = true, append(left, in)
				}
			}
		}
		if sum < 1-1e-6 {
			c.full.Store(-1)
			return false
		}
	}
	c.full.Store(1)
	return true
}

// hides says whether the shape n of c, filled with the cell in, hides what is under it: tiles and areas take it for granted.
func (it *Interprete) hides(n int, in *cellShapes) bool { return n == 0 || it.opaque(in) }

// meanColor gives the mean colour of a cell, premultiplied, with all the patterns inside it.
func (it *Interprete) meanColor(c *cellShapes) ([4]float64, bool) {
	c.onceMean.Do(func() {
		type part struct {
			c      *cellShapes
			weight float64
		}
		var sum [4]float64
		now, next, left := []part{{c, 1}}, []part(nil), 1.0
		for range meanLevels {
			left, next = 0, nil
			for _, p := range now {
				p.c.onceArea.Do(p.c.makeArea)
				for n := range p.c.shapes {
					s, w := &p.c.shapes[n], p.weight*p.c.area[n]
					if w <= 0 {
						continue
					}
					if s.col.Patron == nil {
						sum[0], sum[1], sum[2], sum[3] = sum[0]+w*float64(s.col.r), sum[1]+w*float64(s.col.g), sum[2]+w*float64(s.col.b), sum[3]+w
						continue
					}
					in := it.shapesOf(s.col.Patron, &s.col)
					if in == nil || !it.hides(n, in) {
						return
					}
					left += w
					if i := slices.IndexFunc(next, func(q part) bool { return q.c == in }); i >= 0 {
						next[i].weight += w
					} else {
						next = append(next, part{in, w})
					}
				}
			}
			if now = next; left < meanRest {
				break
			}
		}
		if left < 1 { // what is left, like the rest
			for i := range sum {
				sum[i] /= 1 - left
			}
		}
		c.mean, c.meanOk = sum, true
	})
	return c.mean, c.meanOk
}

// ------------------------------------------------------------------------------------------------- the points

// cellNode is a cell that points go through, and where each of its shapes leads.
type cellNode struct {
	c     *cellShapes
	links []cellLink // the first, where there is no shape
}

// cellLink is what there is in a shape: a colour (premultiplied) or the cells of another pattern.
type cellLink struct {
	to  *cellNode
	m   Matriz // from the square of this cell to that of the other
	col [4]float32
}

type nodeKey struct {
	c      *cellShapes
	sx, sy int // the size of the cell, in 64ths of a power of two
}

type nodeBuilder struct {
	it    *Interprete
	k     int
	nodes map[nodeKey]*cellNode
	path  []*cellShapes
}

// node prepares c, whose pattern d takes to the device. nil if it cannot be done point by point.
func (b *nodeBuilder) node(c *cellShapes, d Matriz) *cellNode {
	size := func(v float64) int { return int(math.Round(64 * math.Log2(v))) }
	sx, sy := math.Hypot(d[0], d[1])*c.xs, math.Hypot(d[2], d[3])*c.ys
	key := nodeKey{c, size(sx), size(sy)}
	if n := b.nodes[key]; n != nil {
		return n
	}
	if len(b.nodes) == maxPointCells || slices.Contains(b.path, c) {
		return nil
	}
	if c.onceTiles.Do(c.makeTiles); !c.ok {
		return nil
	}
	b.path = append(b.path, c)
	defer func() { b.path = b.path[:len(b.path)-1] }()
	n := &cellNode{c: c, links: make([]cellLink, len(c.shapes)+1)}
	for i := range c.shapes {
		col, l := &c.shapes[i].col, &n.links[i+1]
		if col.Patron == nil {
			l.col = [4]float32{col.r, col.g, col.b, 1}
			continue
		}
		in := b.it.shapesOf(col.Patron, col)
		if in == nil || !b.it.hides(i, in) {
			return nil
		}
		m := col.Patron.M.Mul(col.Patron.Base)
		inv, ok := m.Inversa()
		di := m.Mul(c.units).Mul(d)
		if !ok || !di.Finita() {
			return nil
		}
		w, h := math.Hypot(di[0], di[1])*in.xs*float64(b.k), math.Hypot(di[2], di[3])*in.ys*float64(b.k)
		if !(min(w, h) >= minCellPoints) {
			mean, ok := b.it.meanColor(in)
			if !ok || !(max(w, h) < 4*minCellPoints) {
				return nil
			}
			l.col = [4]float32{float32(mean[0]), float32(mean[1]), float32(mean[2]), float32(mean[3])}
			continue
		}
		l.m = Matriz{cellUnits, 0, 0, cellUnits, 0, 0}.Mul(inv).Mul(in.unit)
		if l.to = b.node(in, di); l.to == nil {
			return nil
		}
	}
	b.nodes[key] = n
	return n
}

// pointSource gives each pixel the mean of its points.
type pointSource struct {
	top *cellNode
	m   Matriz // from the device to the square of a cell
	k   int    // points per side
}

// patternPoints gives how to paint point by point with p, or nil if it has no patterns inside or has something else than shapes.
func (it *Interprete) patternPoints(p *Patron, col *Color) Fuente {
	if p.Tipo != 1 || p.St == nil || it.enCopia || it.puntos > 0 || noPatternPoints || len(it.doc.Dic(p.Recursos["Pattern"])) == 0 {
		return nil
	}
	d := p.M.Mul(p.Base)
	inv, ok := d.Inversa()
	if !ok || !d.Finita() || !inv.Finita() {
		return nil
	}
	sx, sy := it.medidaCelda(p, d)
	k := pixelPoints
	for n := it.pagina.W() * it.pagina.H(); k > minCellPoints && n*k*k > maxPagePoints; {
		k /= 2
	}
	if !(max(sx, sy) <= maxCellPixels && min(sx, sy)*float64(k) >= minCellPoints) {
		return nil
	}
	c := it.shapesOf(p, col)
	if c == nil || !c.nested {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	top, ok := c.top[d]
	if !ok {
		top = (&nodeBuilder{it: it, k: k, nodes: map[nodeKey]*cellNode{}}).node(c, d)
		if c.top == nil || len(c.top) >= maxPointCells {
			c.top = map[Matriz]*cellNode{}
		}
		c.top[d] = top
	}
	if top == nil {
		return nil
	}
	return &pointSource{top: top, m: inv.Mul(c.unit), k: k}
}

func (f *pointSource) Fila(y, x0, x1 int, out []float32) {
	for x := x0; x < x1; x++ {
		c := f.pixel(f.m.Aplicar(float64(x)+0.5, float64(y)+0.5))
		o := out[4*(x-x0):][:4:4]
		if c[3] <= 0 {
			clear(o)
			continue
		}
		o[0], o[1], o[2], o[3] = c[0]/c[3], c[1]/c[3], c[2]/c[3], min(c[3], 1)
	}
}

// pixel gives the mean colour, premultiplied, of the pixel with centre u, v.
func (f *pointSource) pixel(u, v float64) [4]float32 {
	n := f.top
	xu, xv, yu, yv := f.m[0], f.m[1], f.m[2], f.m[3] // one pixel to the right, and one down
	for {
		// Down the cells while all the pixel is in the same shape.
		u, v = u-math.Floor(u), v-math.Floor(v)
		t := uint16(int(v*cellTiles)<<8 | int(u*cellTiles)&(cellTiles-1))
		r := max(math.Abs(xu)+math.Abs(yu), math.Abs(xv)+math.Abs(yv))*(cellTiles/2) + 1
		if r >= float64(n.c.near[t]) {
			break
		}
		l := &n.links[n.c.tiles[t]]
		if l.to == nil {
			return l.col
		}
		u, v = l.m.Aplicar(u, v)
		xu, xv = l.m.Vector(xu, xv)
		yu, yv = l.m.Vector(yu, yv)
		n = l.to
	}
	k := f.k
	step := 1 / float64(k)
	xu, xv, yu, yv = xu*step, xv*step, yu*step, yv*step
	half := float64(k-1) / 2
	u, v = u-half*(xu+yu), v-half*(xv+yv)
	var r, g, b, a float32
	for j := range k {
		pu, pv := u+float64(j)*yu, v+float64(j)*yv
		for range k {
			q, x, y := n, pu, pv
			for {
				x, y = x-math.Floor(x), y-math.Floor(y)
				t := q.c.tiles[uint16(int(y*cellTiles)<<8|int(x*cellTiles)&(cellTiles-1))]
				if t >= mixedTile {
					t = q.c.at(t, min(x, belowOne), min(y, belowOne))
				}
				l := &q.links[t]
				if l.to == nil {
					r, g, b, a = r+l.col[0], g+l.col[1], b+l.col[2], a+l.col[3]
					break
				}
				x, y = l.m.Aplicar(x, y)
				q = l.to
			}
			pu, pv = pu+xu, pv+xv
		}
	}
	w := float32(step * step)
	return [4]float32{r * w, g * w, b * w, a * w}
}

// belowOne: x-floor(x) can round to 1.
const belowOne = 1 - 1.0/(1<<53)
