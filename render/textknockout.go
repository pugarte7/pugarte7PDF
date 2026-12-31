package render

import (
	"bytes"
	"math"

	"pugarte7pdf/pdf"
)

// Text knockout (ISO 32000-1, 9.3.8). Unless /TK is false, the glyphs of a text object are one object, and where two overlap only the
// later one shows. Opaque ones give that by being painted in turn. Any others wait until the text object ends, and those whose boxes
// overlap are then painted together. So do the opaque ones if there are others later in the text object, which go over what was there
// before it began.

// heldGlyph is a glyph, or a run of tiny ones, waiting for the end of its text object.
type heldGlyph struct {
	gs   *Estado
	quad [8]float64 // its box, in pixels
	tr   *Trazado   // of a glyph that is only filled: its outline, which m takes to pixels
	m    Matriz
	draw func(h *Interprete) // of any other

	objects bool // a Type 3 glyph made of objects of its own
}

// maxHeld bounds the memory: a longer text object is painted in parts, which do not knock each other out.
const maxHeld = 1 << 16

// waits says whether glyphs of the current text object would show through each other, painted from now on with opacity alfa.
func (it *Interprete) waits(alfa float32) bool {
	return it.txt.dentro && !it.gs.Texto.SinTK && !it.dest.ko && (it.txt.espera || alfa < 1 || it.gs.showsThrough())
}

// showsThrough says whether what is painted lets see what is behind, apart from its opacity.
func (gs *Estado) showsThrough() bool { return gs.Modo != FNormal || gs.Mascara != nil }

// turnsTranslucent says whether the text object that begins in b, just after its BT, shows some text and later sets a state that is not
// opaque.
func (it *Interprete) turnsTranslucent(b []byte) bool {
	if it.recorder != nil || it.c == nil || it.c.usos(it.doc, it.recursos)&(usoFusion|usoOpacidad) == 0 {
		return false
	}
	var name []byte
	states, shown := pdf.Dict(nil), false
	for i := 0; i < len(b); {
		switch c := b[i]; {
		case pdf.EsBlanco(c):
			i++
		case c == '(':
			i = skipLiteral(b, i)
		case c == '<' && i+1 < len(b) && b[i+1] != '<':
			if j := bytes.IndexByte(b[i:], '>'); j > 0 {
				i += j
			}
			i++
		case c == '%':
			for i < len(b) && b[i] != '\n' && b[i] != '\r' {
				i++
			}
		case c == '/':
			a, z, clean, j := nombreCrudo(b, i)
			if name = clean; clean == nil {
				name = b[a:z]
			}
			i = j
		case !pdf.EsRegular(c):
			i++
		default:
			j := i + 1
			for j < len(b) && pdf.EsRegular(b[j]) {
				j++
			}
			switch string(b[i:j]) {
			case "ET", "BT", "BI":
				return false
			case "Tj", "TJ", "'", "\"":
				shown = true
			case "gs":
				if !shown || name == nil {
					break
				}
				if states == nil {
					states = it.doc.Dic(it.recursos["ExtGState"])
				}
				if it.c.usoEstado(it.doc, it.doc.Dic(states[pdf.Name(name)]))&(usoFusion|usoOpacidad) != 0 {
					return true
				}
			}
			i = j
		}
	}
	return false
}

// skipLiteral gives where the string that begins in b[i], a parenthesis, ends.
func skipLiteral(b []byte, i int) int {
	for depth := 0; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return len(b)
}

// holds says whether something the current text object paints with opacity alfa has to wait. Once one does, so do the ones after it.
func (it *Interprete) holds(alfa float32) bool {
	if len(it.held) > 0 && it.gs.Texto.SinTK {
		it.releaseGlyphs()
	}
	return len(it.held) > 0 || it.waits(alfa)
}

func (it *Interprete) hold(g heldGlyph) {
	if len(it.held) >= maxHeld {
		it.releaseGlyphs()
	}
	if it.heldState == nil {
		gs := it.gs
		it.heldState = &gs
	}
	g.gs = it.heldState
	it.held = append(it.held, g)
}

// quadOf gives the corners of r taken to pixels by m, in order.
func quadOf(r Rect, m *Matriz) (q [8]float64) {
	q[0], q[1] = m.Aplicar(r.X0, r.Y0)
	q[2], q[3] = m.Aplicar(r.X1, r.Y0)
	q[4], q[5] = m.Aplicar(r.X1, r.Y1)
	q[6], q[7] = m.Aplicar(r.X0, r.Y1)
	return q
}

func quadBox(q *[8]float64) Rect {
	return Rect{min(q[0], q[2], q[4], q[6]), min(q[1], q[3], q[5], q[7]), max(q[0], q[2], q[4], q[6]), max(q[1], q[3], q[5], q[7])}
}

// t3Box is the box a Type 3 glyph of contents b says it has, the one of its d1 or else that of the font, in glyph space.
func (f *Tipo) t3Box(b []byte) Rect {
	var v [6]float64
	for i, n := pdf.SaltarBlancos(b, 0), 0; i < len(b); i = pdf.SaltarBlancos(b, i) {
		if c := b[i]; n < len(v) && (c == '-' || c == '+' || c == '.' || c >= '0' && c <= '9') {
			v[n], i = leerNumeroRapido(b, i)
			n++
			continue
		}
		if r := (Rect{min(v[2], v[4]), min(v[3], v[5]), max(v[2], v[4]), max(v[3], v[5])}); n == len(v) && bytes.HasPrefix(b[i:], []byte("d1")) && !r.Vacio() {
			return r
		}
		break
	}
	return f.cajaT3
}

// paintedBox is the box of what a Type 3 glyph of contents b paints, in glyph space, or an empty one if there is no telling. The one it
// says it has is often short, and what is painted out of it would be lost: the glyph is drawn small, amid a wider and wider area until
// nothing reaches its edges.
func (it *Interprete) paintedBox(f *Tipo, code int, b []byte) Rect {
	box := f.t3Box(b)
	f.mu.Lock()
	seen, ok := f.boxesT3[code]
	f.mu.Unlock()
	if ok || box.Vacio() {
		return seen
	}
	const side = 96
	r, res := box, f.recT3
	if res == nil {
		res = it.inheritedResources()
	}
	for range 8 {
		w, h := r.X1-r.X0, r.Y1-r.Y0
		r = Rect{r.X0 - w, r.Y0 - h, r.X1 + w, r.Y1 + h}
		m := Matriz{side / (3 * w), 0, 0, side / (3 * h), -r.X0 * side / (3 * w), -r.Y0 * side / (3 * h)}
		if !m.Finita() {
			break
		}
		if !it.spare(int64(len(b))) {
			return box
		}
		gs := it.gs
		gs.CTM, gs.Rec, gs.recPropio, gs.recCortado = m, nil, false, false
		gs.AlfaR, gs.AlfaT, gs.Modo, gs.Mascara, gs.transfer = 1, 1, FNormal, nil, nil
		l := it.cellCanvas(IRect{0, 0, side, side})
		g := it.subinterprete(l, gs, res)
		g.enGlifo, g.esGlifo, g.enCopia, g.soloForma, g.soloAlfa, g.velado, g.baseFija = true, true, true, true, false, false, &m
		g.Ejecutar(b)
		l.finish()
		p := IRect{side, side, 0, 0}
		for i := 3; i < len(l.P); i += 4 {
			if x, y := i/4%side, i/4/side; l.P[i] > 0 {
				p = IRect{min(p.X0, x), min(p.Y0, y), max(p.X1, x+1), max(p.Y1, y+1)}
			}
		}
		l.Liberar()
		if p.X0 > 0 && p.Y0 > 0 && p.X1 < side && p.Y1 < side && !p.Vacio() {
			x, y := 3*w/side, 3*h/side
			seen = Rect{r.X0 + float64(p.X0-1)*x, r.Y0 + float64(p.Y0-1)*y, r.X0 + float64(p.X1+1)*x, r.Y0 + float64(p.Y1+1)*y}
			break
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.boxesT3 == nil {
		f.boxesT3 = map[int]Rect{}
	}
	f.boxesT3[code] = seen
	return seen
}

// keepsHolding tells the operators that neither paint nor touch the clip: what is held can go on waiting.
func keepsHolding(op []byte) bool {
	switch string(op) {
	case "Tj", "TJ", "'", "\"", "Tc", "Tw", "Tz", "TL", "Tf", "Tr", "Ts", "Td", "TD", "Tm", "T*",
		"g", "G", "rg", "RG", "k", "K", "cs", "CS", "sc", "SC", "scn", "SCN",
		"gs", "w", "J", "j", "M", "d", "i", "ri", "BMC", "BDC", "EMC", "MP", "DP", "BX", "EX":
		return true
	}
	return false
}

// releaseGlyphs paints what was held: a glyph that overlaps no other as always, the others with those they overlap.
func (it *Interprete) releaseGlyphs() {
	if len(it.held) == 0 {
		return
	}
	l := it.held
	gs, txt, notes := it.gs, it.txt, it.apunte
	it.held, it.txt.dentro, it.apunte = nil, false, nil // so nothing is held again; the rows are already noted
	view := it.dest.R
	for i := range l {
		if l[i].objects { // its box may be wrong: the groups have to be the same in all the bands
			view = view.Une(it.pagina)
			break
		}
	}
	next, first := overlapping(l, view)
	for i := range l {
		switch {
		case !first[i]:
		case next[i] == 0:
			it.gs = *l[i].gs
			l[i].paint(it)
		default:
			var group []heldGlyph
			opaque := true
			for j := i; ; j = int(next[j]) {
				group = append(group, l[j])
				opaque = opaque && !l[j].gs.showsThrough() && l[j].gs.AlfaR >= 1 && l[j].gs.AlfaT >= 1
				if next[j] == 0 {
					break
				}
			}
			if !opaque {
				it.paintGroup(group)
				break
			}
			for j := range group {
				it.gs = *group[j].gs
				group[j].paint(it)
			}
		}
	}
	it.gs, it.txt, it.apunte = gs, txt, notes
	clear(l)
	it.held, it.heldState = l[:0], nil
}

func (g *heldGlyph) paint(h *Interprete) {
	if g.draw != nil {
		g.draw(h)
		return
	}
	h.pintarGlifo(g.tr, g.m, 0)
}

// samePaint says whether two states fill alike.
func samePaint(a, b *Estado) bool {
	p, q := &a.Relleno, &b.Relleno
	return a == b || p.Patron == nil && q.Patron == nil && [3]float32{p.r, p.g, p.b} == [3]float32{q.r, q.g, q.b} && sinColor(p.Esp) == sinColor(q.Esp) &&
		a.AlfaR == b.AlfaR && a.Modo == b.Modo && a.Mascara == b.Mascara && a.Rec == b.Rec
}

// reach gives the pixels a glyph may touch. What a Type 3 one says of its box may be wrong: it gets a margin.
func (g *heldGlyph) reach() IRect {
	b, x, y := quadBox(&g.quad), 1., 1.
	if g.objects {
		x, y = x+b.X1-b.X0, y+b.Y1-b.Y0
	}
	return Rect{b.X0 - x, b.Y0 - y, b.X1 + x, b.Y1 + y}.Pixeles()
}

// paintGroup paints glyphs that overlap. If all are fills of the same paint, as a single path; if not, as what they are, a non-isolated
// knockout group.
func (it *Interprete) paintGroup(l []heldGlyph) {
	it.gs = *l[0].gs
	alike := true
	for i := range l {
		alike = alike && l[i].draw == nil && samePaint(l[0].gs, l[i].gs)
	}
	if alike {
		lines := it.lineas.Reiniciar()
		for i := range l {
			g := &l[i]
			var ps []Polilinea
			ps, it.tr.bufP = g.tr.aplanarOps(g.tr.Ops, g.tr.P, g.m, tolGlifo(g.m), it.tr.bufOut[:0], it.tr.bufP[:0])
			it.tr.bufOut = ps
			// All in the same direction: the outlines of one font may turn the other way than those of another.
			area, areas := 0.0, make([]float64, len(ps))
			for _, p := range ps {
				area += areaDoble(p.P)
			}
			for k := range areas {
				areas[k] = area
			}
			orientarPiezas(ps, areas)
			LineasRelleno(ps, lines)
		}
		lines.mirar = true
		it.rellenarLineas(lines, it.limite(), it.gs.AlfaR)
		return
	}
	var r IRect
	for i := range l {
		r = r.Une(l[i].reach())
		l[i].gs.Mascara.entera().retener()
	}
	if r = r.Interseca(it.limite()); r.Vacio() {
		return
	}
	it.knockedOut(r, func(h *Interprete) {
		for i := range l {
			if h.gs = *l[i].gs; l[i].objects {
				h.paintObjects(&l[i])
			} else {
				l[i].paint(h)
			}
		}
	})
}

// knockedOut paints in r what draw draws, as a non-isolated knockout group: over a copy of what is behind, which goes back as it is left.
func (it *Interprete) knockedOut(r IRect, draw func(h *Interprete)) {
	h := it.subinterprete(nil, it.gs, it.recursos)
	h.borde, h.soloAlfa = it.borde, it.soloAlfa
	it.directo(r, func(d *Lienzo) {
		w := 4 * r.W()
		row := func(y int) []float32 { return d.P[4*((y-d.R.Y0)*d.R.W()+r.X0-d.R.X0):][:w] }
		g := &Lienzo{R: r, P: tomarPix(w*r.H(), false), ko: true, baseKO: tomarPix(w*r.H(), false)}
		for y := r.Y0; y < r.Y1; y++ {
			copy(g.P[(y-r.Y0)*w:], row(y))
		}
		copy(g.baseKO, g.P)
		h.dest = g
		draw(h)
		h.vaciarPend()
		g.vaciarCola()
		for y := r.Y0; y < r.Y1; y++ {
			copy(row(y), g.P[(y-r.Y0)*w:])
		}
		poolPix.guardar(g.baseKO)
		g.baseKO = nil
		g.Liberar()
	})
}

// paintObjects paints in a knockout group a glyph made of objects. They do not knock each other out: they go over the group's initial
// backdrop, and together replace what was there as far as their shape goes, which is what they cover when painted opaque.
func (it *Interprete) paintObjects(g *heldGlyph) {
	d, r := it.dest, g.reach().Interseca(it.dest.R)
	if r.Vacio() {
		return
	}
	w := 4 * r.W()
	row := func(p []float32, y int) []float32 { return p[4*((y-d.R.Y0)*d.R.W()+r.X0-d.R.X0):][:w] }
	over, shape := &Lienzo{R: r, P: tomarPix(w*r.H(), false)}, NuevoLienzo(r)
	for y := r.Y0; y < r.Y1; y++ {
		copy(over.P[(y-r.Y0)*w:], row(d.baseKO, y))
	}
	for _, l := range []*Lienzo{over, shape} {
		if it.dest = l; l == shape {
			it.soloForma = true
			it.gs.AlfaR, it.gs.AlfaT, it.gs.Modo, it.gs.Mascara = 1, 1, FNormal, nil
		}
		g.draw(it)
		it.vaciarPend()
		l.vaciarCola()
	}
	it.dest, it.soloForma = d, false
	for y := r.Y0; y < r.Y1; y++ {
		dst, base, i := row(d.P, y), row(d.baseKO, y), (y-r.Y0)*w
		for x := range dst {
			if f := min(shape.P[i+x|3], 1); f > 0 {
				dst[x] = dst[x]*(1-f) + over.P[i+x] - base[x]*(1-f)
			}
		}
	}
	over.Liberar()
	shape.Liberar()
}

// overlapping puts together the glyphs whose boxes overlap within view, directly or through others: for each one, the next of its
// group (0 if none) and whether it is the first. If telling them apart takes too long, they are all one group.
func overlapping(l []heldGlyph, view IRect) (next []int32, first []bool) {
	n := len(l)
	next, first = make([]int32, n), make([]bool, n)
	boxes, parent := make([]Rect, n), make([]int32, n)
	var all Rect
	for i := range l {
		if b := quadBox(&l[i].quad).Interseca(Rect{float64(view.X0), float64(view.Y0), float64(view.X1), float64(view.Y1)}); !b.Vacio() {
			boxes[i] = b
			all = all.Une(b)
		}
		parent[i] = int32(i)
	}
	root := func(i int32) int32 {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	// A grid with about as many cells as glyphs; each glyph is compared with those that touch its cells.
	side := max(math.Sqrt((all.X1-all.X0)*(all.Y1-all.Y0)/float64(n)), (all.X1-all.X0)/float64(n), (all.Y1-all.Y0)/float64(n), 1)
	nx, ny := int((all.X1-all.X0)/side)+1, int((all.Y1-all.Y0)/side)+1
	type entry struct{ glyph, next int32 }
	cells, entries := make([]int32, nx*ny), make([]entry, 1, 2*n+1)
	work := 0
	for i := range l {
		b := boxes[i]
		if b.Vacio() {
			continue
		}
		for y := int((b.Y0 - all.Y0) / side); y <= int((b.Y1-all.Y0)/side); y++ {
			for x := int((b.X0 - all.X0) / side); x <= int((b.X1-all.X0)/side); x++ {
				c := &cells[y*nx+x]
				for e := *c; e != 0; e = entries[e].next {
					j := entries[e].glyph
					o := boxes[j]
					if b.X0 < o.X1 && o.X0 < b.X1 && b.Y0 < o.Y1 && o.Y0 < b.Y1 {
						if p, q := root(int32(i)), root(j); p != q && quadsOverlap(&l[i].quad, &l[j].quad) {
							parent[max(p, q)] = min(p, q)
						}
					}
					work++
				}
				entries = append(entries, entry{int32(i), *c})
				*c = int32(len(entries) - 1)
				if work++; work > 64*n+4096 {
					clear(parent)
					return chain(parent, next, first)
				}
			}
		}
	}
	for i := range parent {
		parent[i] = root(int32(i))
	}
	return chain(parent, next, first)
}

// chain links the glyphs of each group; root[i] is the first one of that of i.
func chain(root, next []int32, first []bool) ([]int32, []bool) {
	last := make([]int32, len(root))
	for i, r := range root {
		if first[i] = int(r) == i; !first[i] {
			next[last[r]] = int32(i)
		}
		last[r] = int32(i)
	}
	return next, first
}

// quadsOverlap says whether two parallelograms share more than their edge: whether none of their sides separates them.
func quadsOverlap(a, b *[8]float64) bool {
	for _, q := range [2]*[8]float64{a, b} {
		for k := 0; k < 4; k += 2 {
			nx, ny := q[k+3]-q[k+1], q[k]-q[k+2]
			a0, a1, b0, b1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
			for p := 0; p < 8; p += 2 {
				u, v := a[p]*nx+a[p+1]*ny, b[p]*nx+b[p+1]*ny
				a0, a1, b0, b1 = min(a0, u), max(a1, u), min(b0, v), max(b1, v)
			}
			if a1 <= b0 || b1 <= a0 {
				return false
			}
		}
	}
	return true
}
