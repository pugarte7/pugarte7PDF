package render

import (
	"cmp"
	"math"
	"slices"
	"sync"
)

// The rasterizer adds up, in each pixel, the signed areas to the right of the edges: how many times the outline goes around the pixel, on
// average. That is its coverage while no point is gone around twice, nor some points one way and some the other. Where an outline overlaps
// itself it says nothing: half a pixel painted twice adds up like a whole one. So every row of pixels of a path that may overlap itself is
// looked at, going from edge to edge along bands where no edge begins or ends, and the rows where it does are added up again with only the
// edges where the paint begins or ends. Without crossings that is exact, whatever the number of layers.

// windEdge is an edge of an outline, going down from (x, y) to the height end.
type windEdge struct {
	x, y, slope, end float64
	turn             int32 // how many times the outline goes down along it; less than 0 if it goes up
}

// rowEdge is the part of an edge in a row of pixels, that goes from 0 to 1.
type rowEdge struct {
	x, y, slope, end float32
	top, mid, bottom float32 // where it is in a band
	turn             int32   // 0 if it does not go through the middle of the band
	all              int32   // its turn, always
}

// step is a height where the edges on the left of the pixels start, or stop, going around them.
type step struct {
	y    float64
	turn int32
}

const (
	maxCuts    = 15 // heights of a row where edges begin or end: with more, it is only looked at in lookBands of the same height
	lookBands  = 4
	rowWork    = 1 << 14 // edges times heights from which it is not added up by bands but along paintLines
	paintLines = 16
	minBand    = 1.0 / 32 // a band with a crossing is halved down to here
	sameX      = 1.0 / 1024
	sameY      = 1.0 / 4096
)

// windings looks at the rows of a path: start, add with each of its edges and finish.
type windings struct {
	ox, oy             float64
	top, bottom, right float64
	edges              []windEdge
	left               []step
	first, list        []int32 // the edges of row k are list[first[k]:first[k+1]]
	row, sorted        []rowEdge
	keys, sortedKeys   []uint64
	cuts               []float32
	acc                []float32
	turning            int32 // which way the outline goes around in the row, 0 if not known yet
}

var poolWindings = sync.Pool{New: func() any { return new(windings) }}

// start begins with the rows [ya, yb) of a w pixels wide coverage that has its corner at (ox, oy).
func (t *windings) start(ox, oy float64, w, ya, yb int) {
	t.ox, t.oy, t.top, t.bottom, t.right = ox, oy, float64(ya), float64(yb), float64(w)
	t.edges, t.left = t.edges[:0], t.left[:0]
}

func (t *windings) add(segs []float64) {
	for ; len(segs) >= 4; segs = segs[4:] {
		x0, y0, x1, y1, turn := segs[0]-t.ox, segs[1]-t.oy, segs[2]-t.ox, segs[3]-t.oy, int32(1)
		if y1 < y0 {
			x0, y0, x1, y1, turn = x1, y1, x0, y0, -1
		}
		if !(y1 > t.top && y0 < t.bottom && y0 < y1) || x0 >= t.right && x1 >= t.right {
			continue
		}
		if x0 <= 0 && x1 <= 0 {
			t.left = append(t.left, step{y0, turn}, step{y1, -turn})
			continue
		}
		t.edges = append(t.edges, windEdge{x0, y0, (x1 - x0) / (y1 - y0), y1, turn})
	}
}

// addLeft adds what the edges on the left of the pixels do together: at each height only how many turns they give counts, and those of a
// whole figure give none.
func (t *windings) addLeft() {
	if len(t.left) == 0 {
		return
	}
	slices.SortFunc(t.left, func(a, b step) int { return cmp.Compare(a.y, b.y) })
	turns, from := int32(0), 0.0
	for k := 0; k < len(t.left); {
		y, d := t.left[k].y, int32(0)
		for ; k < len(t.left) && t.left[k].y == y; k++ {
			d += t.left[k].turn
		}
		if d == 0 {
			continue
		}
		if turns != 0 && y > t.top && from < t.bottom {
			t.edges = append(t.edges, windEdge{y: from, end: y, turn: turns})
		}
		turns, from = turns+d, y
	}
}

// finish corrects cov, what the edges cover by adding up areas. rng are the columns that each row touches.
func (t *windings) finish(rng []int32, cov []float32, evenOdd bool) {
	t.addLeft()
	if len(t.edges) == 0 || len(t.edges) == 1 && (t.edges[0].turn == 1 || t.edges[0].turn == -1) {
		return
	}
	ya, yb, w := int(t.top), int(t.bottom), int(t.right)
	if cap(t.first) < yb-ya+2 {
		t.first = make([]int32, yb-ya+2)
	}
	first := t.first[:yb-ya+2]
	clear(first)
	for i := range t.edges {
		for y, end := max(ya, int(t.edges[i].y)), t.edges[i].end; y < yb && float64(y) < end; y++ {
			first[y-ya+2]++
		}
	}
	for k := 2; k < len(first); k++ {
		first[k] += first[k-1]
	}
	if n := int(first[len(first)-1]); cap(t.list) < n {
		t.list = make([]int32, n+n/4)
	}
	list := t.list[:first[len(first)-1]]
	// While they are filled in, first[k+1] is where the next edge of row k goes. At the end, where row k+1 begins.
	for i := range t.edges {
		for y, end := max(ya, int(t.edges[i].y)), t.edges[i].end; y < yb && float64(y) < end; y++ {
			list[first[y-ya+1]] = int32(i)
			first[y-ya+1]++
		}
	}
	if len(t.acc) < w+2 {
		t.acc = make([]float32, w+2)
	}
	for y := ya; y < yb; y++ {
		l := list[first[y-ya]:first[y-ya+1]]
		if a, b := int(rng[2*y]), min(w, int(rng[2*y+1])+1); len(l) > 0 && a < b && !t.simple(l, float64(y)) {
			t.paint(cov[y*w:][:w], a, b, evenOdd)
		}
	}
}

// simple says whether the outline goes around at most once, and always the same way, in the row of pixels that starts at y. l are its
// edges, which stay in t.row in order.
func (t *windings) simple(l []int32, y float64) bool {
	if len(l) == 2 {
		// Two sides, by far the most common.
		a, b := &t.edges[l[0]], &t.edges[l[1]]
		ya, yb := max(y, a.y), min(y+1, a.end)
		if a.turn+b.turn == 0 && (a.turn == 1 || b.turn == 1) && ya == max(y, b.y) && yb == min(y+1, b.end) {
			u, v := a.x-b.x+(ya-a.y)*a.slope-(ya-b.y)*b.slope, a.x-b.x+(yb-a.y)*a.slope-(yb-b.y)*b.slope
			if u >= -sameX && v >= -sameX || u <= sameX && v <= sameX {
				return true
			}
		}
	}
	t.row, t.cuts = t.row[:0], append(t.cuts[:0], 0)
	for _, i := range l {
		e := &t.edges[i]
		r := rowEdge{slope: float32(e.slope), end: 1, turn: e.turn, all: e.turn}
		if e.y > y {
			r.y = float32(e.y - y)
			r.x = float32(e.x)
			t.cut(r.y)
		} else {
			r.x = float32(e.x + (y-e.y)*e.slope)
		}
		if e.end < y+1 {
			r.end = float32(e.end - y)
			t.cut(r.end)
		}
		r.mid = r.at(0.5)
		t.row = append(t.row, r)
	}
	if len(l) > 32 {
		t.sort()
	}
	t.turning = 0
	if len(t.cuts) > maxCuts {
		// From the middle, where they are in order.
		for k := range lookBands {
			k = (k + lookBands/2) % lookBands
			if !t.look(float32(k)/lookBands, float32(k+1)/lookBands, false) {
				return false
			}
		}
		return true
	}
	t.cut(1)
	for k := 1; k < len(t.cuts); k++ {
		if !t.look(t.cuts[k-1], t.cuts[k], true) {
			return false
		}
	}
	return true
}

// at is where the edge is at the height y, or at the nearest it has.
func (e *rowEdge) at(y float32) float32 {
	return e.x + (min(max(y, e.y), e.end)-e.y)*e.slope
}

// cut adds a height to the cuts of the row, in order. More than maxCuts are not all there.
func (t *windings) cut(y float32) {
	k := len(t.cuts)
	if k > maxCuts {
		return
	}
	for k > 0 && t.cuts[k-1] > y+sameY {
		k--
	}
	if k == 0 || t.cuts[k-1] < y-sameY {
		t.cuts = slices.Insert(t.cuts, k, y)
	}
}

// allCuts puts in t.cuts all the heights of the row where edges begin or end, however many.
func (t *windings) allCuts() {
	c := append(t.cuts[:0], 0, 1)
	for i := range t.row {
		if e := &t.row[i]; e.y > 0 {
			c = append(c, e.y)
		}
		if e := &t.row[i]; e.end < 1 {
			c = append(c, e.end)
		}
	}
	slices.Sort(c)
	n := 1
	for _, y := range c {
		if y > c[n-1]+sameY {
			c[n] = y
			n++
		}
	}
	t.cuts = c[:n]
}

// place finds where each edge of the row goes through the band [ya, yb), and puts them in order.
func (t *windings) place(ya, yb float32) {
	r, ym, moved := t.row, (ya+yb)/2, 0
	for i := range r {
		e := &r[i]
		if e.y <= ym && e.end > ym {
			e.top, e.mid, e.bottom, e.turn = e.at(ya), e.x+(ym-e.y)*e.slope, e.at(yb), e.all
		} else {
			e.mid, e.turn = e.at(ym), 0
		}
		if i == 0 || r[i-1].mid <= e.mid || moved > 16*len(r) {
			continue
		}
		q, j := *e, i
		for ; j > 0 && r[j-1].mid > q.mid; j-- {
			r[j] = r[j-1]
		}
		r[j] = q
		moved += i - j
	}
	if moved > 16*len(r) {
		t.sort()
	}
}

// sort puts the edges of the row in order, when they are many or far from it.
func (t *windings) sort() {
	n := len(t.row)
	t.keys = slices.Grow(t.keys[:0], n)[:n]
	const digit = 11
	scale, right := float32(int(1)<<(2*digit)-2)/float32(t.right+2), float32(t.right)
	for i := range t.row {
		t.keys[i] = uint64((min(max(t.row[i].mid, -1), right+1)+1)*scale)<<32 | uint64(i)
	}
	if n < 256 {
		slices.Sort(t.keys)
	} else {
		var count [2][1 << digit]int32
		for _, k := range t.keys {
			count[0][k>>32&(1<<digit-1)]++
			count[1][k>>(32+digit)&(1<<digit-1)]++
		}
		t.sortedKeys = slices.Grow(t.sortedKeys[:0], n)[:n]
		for d := range count {
			at := int32(0)
			for i, c := range count[d] {
				count[d][i], at = at, at+c
			}
			for _, k := range t.keys {
				p := &count[d][k>>(32+digit*d)&(1<<digit-1)]
				t.sortedKeys[*p] = k
				*p++
			}
			t.keys, t.sortedKeys = t.sortedKeys, t.keys
		}
	}
	t.sorted = slices.Grow(t.sorted[:0], n)[:n]
	for i, k := range t.keys {
		t.sorted[i] = t.row[uint32(k)]
	}
	t.row, t.sorted = t.sorted, t.row
}

// look says whether the outline goes around at most once and as in the rest of the row in a band. With exact, no edge begins or ends in it,
// and they do not cross either.
func (t *windings) look(ya, yb float32, exact bool) bool {
	t.place(ya, yb)
	turns, x, u := int32(0), float32(math.Inf(-1)), float32(math.Inf(-1))
	for i := range t.row {
		e := &t.row[i]
		if e.turn == 0 {
			continue
		}
		if exact && (e.top < x-sameX || e.bottom < u-sameX) {
			return false
		}
		if turns != 0 && max(e.top-x, e.bottom-u)*float32(max(turns, -turns)) > sameX && !t.once(turns) {
			return false
		}
		turns, x, u = turns+e.turn, e.top, e.bottom
	}
	return turns == 0 || t.once(turns)
}

func (t *windings) once(turns int32) bool {
	if t.turning == 0 && (turns == 1 || turns == -1) {
		t.turning = turns
	}
	return turns == t.turning
}

// paint adds up again the pixels [a, b) of the row.
func (t *windings) paint(cov []float32, a, b int, evenOdd bool) {
	w := len(cov)
	if len(t.cuts) > maxCuts {
		t.allCuts()
	}
	if len(t.cuts) <= maxCuts || len(t.cuts)*len(t.row) <= rowWork {
		t.cut(1)
		for k := 1; k < len(t.cuts); k++ {
			t.band(t.cuts[k-1], t.cuts[k], w, minBand, evenOdd)
		}
	} else {
		n := paintLines
		for n > 4 && n*len(t.row) > 1<<17 {
			n /= 2
		}
		for k := range n {
			// Not evenly spaced: dashes that repeat as often would all be seen, or none.
			_, f := math.Modf(float64(k) * math.Phi)
			t.line((float32(k)+float32(f))/float32(n), 1/float32(n), w, evenOdd)
		}
	}
	s := float32(0)
	for x := a; x < b; x++ {
		s += t.acc[x]
		c := min(max(s, 0), 1)
		if c > 1-1e-5 { // what is lost adding up
			c = 1
		} else if c < 1e-6 {
			c = 0
		}
		cov[x] = c
	}
	clear(t.acc[:w+2])
}

// line adds up what is painted along the height y of the row, as if it were that high.
func (t *windings) line(y, high float32, w int, evenOdd bool) {
	t.place(y, y)
	turns := int32(0)
	for i := range t.row {
		e := &t.row[i]
		if e.turn == 0 {
			continue
		}
		before, after := turns != 0, turns+e.turn != 0
		if evenOdd {
			before, after = turns&1 != 0, (turns+e.turn)&1 != 0
		}
		turns += e.turn
		if before != after {
			x, h := min(max(e.mid, 0), float32(w)), high
			if before {
				h = -h
			}
			f := x - float32(int(x))
			t.acc[int(x)] += h * (1 - f)
			t.acc[int(x)+1] += h * f
		}
	}
}

// band adds up the edges of a band where the paint begins or ends. If they cross, it is halved until it is as thin as thin.
func (t *windings) band(ya, yb float32, w int, thin float32, evenOdd bool) {
	t.place(ya, yb)
	if yb-ya > thin {
		x, u := float32(math.Inf(-1)), float32(math.Inf(-1))
		for i := range t.row {
			if e := &t.row[i]; e.turn != 0 {
				if e.top < x-sameX || e.bottom < u-sameX {
					ym := (ya + yb) / 2
					t.band(ya, ym, w, thin, evenOdd)
					t.band(ym, yb, w, thin, evenOdd)
					return
				}
				x, u = e.top, e.bottom
			}
		}
	}
	turns := int32(0)
	for i := range t.row {
		e := &t.row[i]
		if e.turn == 0 {
			continue
		}
		before, after := turns != 0, turns+e.turn != 0
		if evenOdd {
			before, after = turns&1 != 0, (turns+e.turn)&1 != 0
		}
		turns += e.turn
		if before == after {
			continue
		}
		s := [4]float64{float64(e.top), float64(ya), float64(e.bottom), float64(yb)}
		if before {
			s = [4]float64{s[2], s[3], s[0], s[1]}
		}
		if min(e.top, e.bottom) >= 0 && max(e.top, e.bottom) <= float32(w) {
			linea(t.acc, nil, w, 0, 1, s[0], s[1], s[2], s[3])
		} else {
			acumular(s[:], t.acc, nil, 0, 0, w, 1, 0, 1)
		}
	}
}

// crosses says whether a small polygon crosses or touches itself, so that the area it goes around is not the one it covers.
func crosses(p []float64) bool {
	if convex(p) {
		return false
	}
	var q [maxTiny + 1][2]float64
	n := 0
	for k := 0; k+1 < len(p) && n < len(q); k += 2 {
		if v := [2]float64{p[k], p[k+1]}; n == 0 || v != q[n-1] {
			q[n] = v
			n++
		}
	}
	for n > 1 && q[n-1] == q[0] {
		n--
	}
	side := func(a, b, c [2]float64) float64 { return (b[0]-a[0])*(c[1]-a[1]) - (c[0]-a[0])*(b[1]-a[1]) }
	for i := range n {
		a, b := q[i], q[(i+1)%n]
		for j := i + 2; j < n && j-i < n-1; j++ {
			c, d := q[j], q[(j+1)%n]
			if max(a[0], b[0]) >= min(c[0], d[0]) && min(a[0], b[0]) <= max(c[0], d[0]) && max(a[1], b[1]) >= min(c[1], d[1]) && min(a[1], b[1]) <= max(c[1], d[1]) &&
				side(a, b, c)*side(a, b, d) <= 0 && side(c, d, a)*side(c, d, b) <= 0 {
				return true
			}
		}
	}
	return false
}

// maxTiny is how many points a polygon may have to be looked at by crosses.
const maxTiny = 16

// goesAroundOnce says whether a fill of ps, one convex polygon, needs no looking at.
func goesAroundOnce(ps []Polilinea) bool {
	var p []float64
	for _, q := range ps {
		if len(q.P) >= 6 {
			if p != nil {
				return false
			}
			p = q.P
		}
	}
	return p == nil || convex(p)
}

// convex says whether the closed polygon p always turns the same way and goes around once.
func convex(p []float64) bool {
	n := len(p)
	var turn, dx, dy, fx, fy, sx, sy float64 // the side before, the first one, and which way it went last in x and in y
	changes := 0
	side := func(ex, ey float64) bool {
		c := dx*ey - dy*ex
		if c*turn < 0 || c == 0 && dx*ex+dy*ey < 0 {
			return false
		}
		if c != 0 {
			turn = c
		}
		if ex*sx < 0 {
			changes++
		}
		if ey*sy < 0 {
			changes++
		}
		if ex != 0 {
			sx = ex
		}
		if ey != 0 {
			sy = ey
		}
		dx, dy = ex, ey
		return changes <= 4
	}
	x0, y0 := p[n-2], p[n-1]
	for k := 0; k+1 < n; k += 2 {
		ex, ey := p[k]-x0, p[k+1]-y0
		if ex == 0 && ey == 0 {
			continue
		}
		x0, y0 = p[k], p[k+1]
		if fx == 0 && fy == 0 {
			fx, fy = ex, ey
		}
		if !side(ex, ey) {
			return false
		}
	}
	return side(fx, fy)
}
