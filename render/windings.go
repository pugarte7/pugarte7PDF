package render

import (
	"cmp"
	"math"
	"math/bits"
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
	row              int32 // where it begins
}

// at is where the edge is at the height y, or at its end.
func (e *windEdge) at(y float64) float64 { return e.x + (min(y, e.end)-e.y)*e.slope }

// sweepEdge is an edge that is being swept, with where it is at the top and at the bottom of a band. From the height from, where it is at start, the
// paint begins at it, if side is 1, or ends, if -1.
type sweepEdge struct {
	windEdge
	top, bottom float64
	start, from float64
	side        int32
}

// paintedEdge is a stretch of an edge of a row, from x0 to x1, where the paint begins, or ends if the height is less than 0.
type paintedEdge struct{ x0, x1, height float64 }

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
	sameX = 1.0 / 1024
	sameY = 1.0 / 4096
	// minStep is how far the sweep goes at least when it stops where edges cross, unless they part so fast (nearly horizontal ones do) that
	// more than wrongArea of a pixel would be painted wrong.
	minStep   = 1.0 / 64
	wrongArea = 1.0 / 512
	// rowWork: heights of a row where edges begin or end, times the edges there are at each. With more it is not swept: it is only looked at in
	// lookBands, and added up along paintLines.
	rowWork    = 1 << 15
	lookBands  = 4
	paintLines = 16
)

// windings looks at the rows of a path: start, add with each of its edges and finish.
type windings struct {
	ox, oy             float64
	top, bottom, right float64
	edges              []windEdge
	recent             [512]int32 // some of the last edges
	left               []step
	whole              int32   // the turns of those that go all along
	first, list        []int32 // the edges that begin in row k are list[first[k]:first[k+1]]
	// The edges that go through the height of the sweep, from left to right unless loose.
	active  []sweepEdge
	spare   []sweepEdge
	begun   int     // how many of those that begin in the row are there
	nextEnd float64 // of the active ones
	loose   bool
	turning int32 // which way the outline goes around in the row, 0 if not known yet
	over    bool  // it goes around some point of the row more than once, or some one way and some the other
	known   bool  // with the same edges in the same order as in the band above, the outline goes around as there: way
	way     int32 // which way it goes around a band: 0 if none, manyTurns if it is not once and one way
	// A row: the heights where its edges begin or end, where the paint does, its edges if it is not swept, and what they add up to.
	cuts             []float64
	painted          []paintedEdge
	row, sorted      []rowEdge
	keys, sortedKeys []uint64
	acc              []float32
	load             int // edges to go through in the row before it is swept without looking at wrongArea
}

const manyTurns = 2

var poolWindings = sync.Pool{New: func() any { return new(windings) }}

// start begins with the rows [ya, yb) of a w pixels wide coverage that has its corner at (ox, oy).
func (t *windings) start(ox, oy float64, w, ya, yb int) {
	t.ox, t.oy, t.top, t.bottom, t.right = ox, oy, float64(ya), float64(yb), float64(w)
	t.edges, t.left, t.whole = t.edges[:0], t.left[:0], 0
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
			t.addStep(y0, y1, turn)
			continue
		}
		slope := (x1 - x0) / (y1 - y0)
		if min(x0, x1) < 0 || max(x0, x1) > t.right {
			if x0, y0, y1 = t.trim(x0, y0, x1, y1, turn); !(y1 > t.top && y0 < t.bottom && y0 < y1) {
				continue
			}
		}
		e := windEdge{x0, y0, slope, y1, turn, int32(max(y0, t.top))}
		if len(t.edges) > len(t.recent) {
			// An outline that is gone along many times is one with more turns.
			h := (math.Float64bits(x0) ^ bits.RotateLeft64(math.Float64bits(y0), 21) ^ bits.RotateLeft64(math.Float64bits(y1), 42)) * 0x9E3779B97F4A7C15 >> (64 - 9)
			if k := int(t.recent[h]); k < len(t.edges) {
				if q := &t.edges[k]; q.x == e.x && q.y == e.y && q.end == e.end && q.slope == e.slope {
					q.turn += turn
					continue
				}
			}
			t.recent[h] = int32(len(t.edges))
		}
		t.edges = append(t.edges, e)
	}
}

// trim takes off an edge what is out of the pixels, if it goes through whole rows: of the thousands of lines from very far away that there may be,
// each row sees a few. What is on the left stays as a step.
func (t *windings) trim(x0, y0, x1, y1 float64, turn int32) (x, top, bottom float64) {
	at := func(x float64) float64 { return y0 + min(max((x-x0)/(x1-x0), 0), 1)*(y1-y0) }
	x, top, bottom = x0, y0, y1
	if edge := min(max(x0, 0), t.right); edge != x0 {
		if y := at(edge); min(y, t.bottom)-max(y0, t.top) >= 1 {
			if x, top = edge, y; edge == 0 {
				t.addStep(y0, y, turn)
			}
		}
	}
	if edge := min(max(x1, 0), t.right); edge != x1 {
		if y := at(edge); min(y1, t.bottom)-max(y, t.top) >= 1 {
			if bottom = y; edge == 0 {
				t.addStep(y, y1, turn)
			}
		}
	}
	return x, top, bottom
}

// addStep adds an edge that is on the left of the pixels.
func (t *windings) addStep(y0, y1 float64, turn int32) {
	if y0 <= t.top && y1 >= t.bottom {
		t.whole += turn
		return
	}
	t.left = append(t.left, step{y0, turn}, step{y1, -turn})
}

// addLeft adds what the edges on the left of the pixels do together: at each height only how many turns they give counts, and those of a
// whole figure give none.
func (t *windings) addLeft() {
	if t.whole != 0 {
		t.left = append(t.left, step{t.top, t.whole}, step{t.bottom, -t.whole})
	}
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
			t.edges = append(t.edges, windEdge{y: from, end: y, turn: turns, row: int32(max(from, t.top))})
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
	first := slices.Grow(t.first[:0], yb-ya+2)[:yb-ya+2]
	clear(first)
	for i := range t.edges {
		first[int(t.edges[i].row)-ya+2]++
	}
	for k := 2; k < len(first); k++ {
		first[k] += first[k-1]
	}
	// While list is filled in, first[k+1] is where the next edge of row k goes. At the end, where row k+1 begins.
	list := slices.Grow(t.list[:0], len(t.edges))[:len(t.edges)]
	for i := range t.edges {
		k := int(t.edges[i].row) - ya + 1
		list[first[k]] = int32(i)
		first[k]++
	}
	t.first, t.list = first, list
	if len(t.acc) < w+2 {
		t.acc = make([]float32, w+2)
	}
	t.active, t.nextEnd, t.loose, t.known = t.active[:0], math.Inf(1), false, false
	for y := ya; y < yb; y++ {
		begin := list[first[y-ya]:first[y-ya+1]]
		if len(begin) == 0 && len(t.active) == 0 {
			continue
		}
		a, b := int(rng[2*y]), min(w, int(rng[2*y+1])+1)
		t.turning, t.begun = 0, 0
		if a >= b {
			t.jump(begin, float64(y+1))
			continue
		}
		if !t.cut(begin, y) {
			t.gather(begin, y)
			t.jump(begin, float64(y+1))
			if t.sample() {
				continue
			}
			t.lines(evenOdd)
		} else if t.sweep(begin, y, evenOdd); !t.over {
			continue
		} else {
			t.paint()
		}
		s, row := float32(0), cov[y*w:][:w]
		for x := a; x < b; x++ {
			s += t.acc[x]
			c := min(max(s, 0), 1)
			if c > 1-1e-5 { // what is lost adding up
				c = 1
			} else if c < 1e-6 {
				c = 0
			}
			row[x] = c
		}
		clear(t.acc[:w+2])
	}
}

// cut finds the heights of the row y where edges begin or end, and puts in order those that begin. It says whether they are few enough to sweep.
func (t *windings) cut(begin []int32, y int) bool {
	top, last := float64(y), float64(y+1)-sameY
	// Keep the same precision as change. A start rounded down to the
	// previous cut + sameY would be merged but not processed there.
	c := append(t.cuts[:0], 0)
	if t.nextEnd < last {
		for i := range t.active {
			if e := &t.active[i]; e.end < last {
				c = append(c, e.end-top)
			}
		}
	}
	load := float64(len(t.active))
	for _, i := range begin {
		e := &t.edges[i]
		if e.y > top+sameY && e.y < last {
			c = append(c, e.y-top)
		}
		if e.end < last {
			c = append(c, e.end-top)
		}
		load += min(e.end-top, 1) - max(e.y-top, 0)
	}
	t.cuts = c
	if len(c) <= 24 {
		n := 1
		for k := 1; k < len(c); k++ {
			h, j := c[k], n
			for ; c[j-1] > h; j-- {
			}
			if h <= c[j-1]+sameY {
				continue
			}
			copy(c[j+1:n+1], c[j:n])
			c[j] = h
			n++
		}
		t.cuts = c[:n]
	} else {
		var marks [1 / sameY / 64]uint64
		for _, h := range c {
			k := uint(max(h, 0) * (1 / sameY))
			marks[k/64] |= 1 << (k % 64)
		}
		n := 0
		for _, m := range marks {
			n += bits.OnesCount64(m)
		}
		if float64(n)*load > rowWork {
			return false
		}
		t.cuts = c[:0]
		for k, m := range marks {
			for ; m != 0; m &= m - 1 {
				t.cuts = append(t.cuts, float64(64*k+bits.TrailingZeros64(m))*sameY)
			}
		}
	}
	if len(t.cuts) > 1 && float64(len(t.cuts))*load > rowWork {
		return false
	}
	if len(begin) > 24 {
		slices.SortFunc(begin, func(i, j int32) int { return cmp.Compare(t.edges[i].y, t.edges[j].y) })
		return true
	}
	for k := 1; k < len(begin); k++ {
		i, j := begin[k], k
		for ; j > 0 && t.edges[begin[j-1]].y > t.edges[i].y; j-- {
			begin[j] = begin[j-1]
		}
		begin[j] = i
	}
	return true
}

// sweep goes down the row y, where the edges begin do, from cut to cut. It leaves in t.painted where the paint begins and ends, and in t.over
// whether that is not the same as adding up all the edges.
func (t *windings) sweep(begin []int32, y int, evenOdd bool) {
	top := float64(y)
	t.painted, t.over, t.load = t.painted[:0], false, rowWork
	for i := range t.active {
		e := &t.active[i]
		e.start, e.from = e.bottom, top
	}
	for k, c := range t.cuts {
		at, next := top+c, top+1
		if k+1 < len(t.cuts) {
			next = top + t.cuts[k+1]
		}
		t.change(begin, at+sameY, at)
		t.band(at, next, evenOdd, len(t.cuts) == 1)
	}
	t.change(begin, top+1, top+1)
	if !t.over {
		return
	}
	for i := range t.active {
		t.leave(&t.active[i], t.active[i].bottom, top+1)
	}
}

// leave adds to t.painted what there is of an edge until the height y, where it is at x.
func (t *windings) leave(e *sweepEdge, x, y float64) {
	if e.side != 0 && y > e.from {
		t.painted = append(t.painted, paintedEdge{e.start, x, float64(e.side) * (y - e.from)})
	}
}

// paint adds up in t.acc the edges of t.painted.
func (t *windings) paint() {
	for _, p := range t.painted {
		a, b := min(p.x0, p.x1), max(p.x0, p.x1)
		if a >= 0 && b < t.right {
			if k := int(a); b <= float64(k+1) {
				right := p.height * (0.5*(a+b) - float64(k))
				t.acc[k] += float32(p.height - right)
				t.acc[k+1] += float32(right)
				continue
			}
		}
		s := [4]float64{p.x0, 0, p.x1, p.height}
		if p.height < 0 {
			s[1], s[3] = -p.height, 0
		}
		acumular(s[:], t.acc, nil, 0, 0, int(t.right), 1, 0, 1)
	}
}

// maxFollow is how many edges may begin at a height to look among them for the ones that follow those that end there.
const maxFollow = 16

// change takes out the edges that end up to the height y, and puts in those of the row that begin up to there. The sweep is at the height at.
func (t *windings) change(begin []int32, y, at float64) {
	last := t.begun
	for last < len(begin) && t.edges[begin[last]].y <= y {
		last++
	}
	begin, t.begun = begin[t.begun:last], last
	placed := uint32(0) // those of begin that have taken the place of the one they follow
	if t.nextEnd <= y {
		n := 0
		t.nextEnd = math.Inf(1)
		for i := range t.active {
			e := &t.active[i]
			if e.end <= y {
				t.leave(e, e.bottom, at)
				k := t.follower(e, begin, placed, y)
				if k < 0 {
					t.known = false
					continue
				}
				placed |= 1 << k
				f := &t.edges[begin[k]]
				x := f.at(max(at, f.y))
				t.active[n] = sweepEdge{windEdge: *f, bottom: x, start: x, from: at, side: e.side}
			} else if n < i {
				t.active[n] = *e
			}
			t.nextEnd = min(t.nextEnd, t.active[n].end)
			n++
		}
		t.active = t.active[:n]
	}
	if len(begin)*(len(t.active)+len(begin)) > 1<<12 {
		t.loose = true // quicker to sort them all
	}
	for k, i := range begin {
		e := &t.edges[i]
		if e.end <= y || k < maxFollow && placed>>k&1 != 0 {
			continue
		}
		t.known, t.nextEnd = false, min(t.nextEnd, e.end)
		q := sweepEdge{windEdge: *e, bottom: e.at(max(at, e.y))}
		if t.loose {
			t.active = append(t.active, q)
			continue
		}
		j, n := 0, len(t.active)
		for n > j {
			if m := (j + n) / 2; q.before(&t.active[m]) {
				n = m
			} else {
				j = m + 1
			}
		}
		t.active = slices.Insert(t.active, j, q)
	}
}

// follower says which of some edges goes on where e ends, the same way and past the height y, or -1 if none does.
func (t *windings) follower(e *sweepEdge, begin []int32, placed uint32, y float64) int {
	if len(begin) > maxFollow {
		return -1
	}
	for k, i := range begin {
		f := &t.edges[i]
		// At a coalesced cut the sweep may not have reached the endpoint.
		// Reuse the position only if the two edges meet at the sweep too.
		if f.y == e.end && f.turn == e.turn && f.end > y && placed>>k&1 == 0 && math.Abs(f.x-e.bottom) < sameX {
			return k
		}
	}
	return -1
}

func (q *sweepEdge) before(p *sweepEdge) bool {
	return q.bottom < p.bottom || q.bottom == p.bottom && q.slope < p.slope
}

// jump takes the sweep to the height y, whatever there is on the way.
func (t *windings) jump(begin []int32, y float64) {
	t.painted = t.painted[:0]
	t.change(begin, y, y)
	for i := range t.active {
		t.active[i].bottom = t.active[i].at(y)
	}
	t.loose, t.known = true, false
}

// order puts the active edges from left to right.
func (t *windings) order() {
	t.loose, t.known = false, false
	r := t.active
	if len(r) <= 64 {
		for i := range r {
			q, j := r[i], i
			for ; j > 0 && q.before(&r[j-1]); j-- {
				r[j] = r[j-1]
			}
			if j < i {
				r[j] = q
			}
		}
		return
	}
	t.keys = slices.Grow(t.keys[:0], len(r))[:len(r)]
	for i := range r {
		t.keys[i] = t.key(float32(r[i].bottom), i)
	}
	t.sortKeys()
	t.spare = append(t.spare[:0], r...)
	for i, k := range t.keys {
		r[i] = t.spare[uint32(k)]
	}
}

// band goes down from the height at to y with the same edges, and stops where two of them cross. alone: it is the whole row.
func (t *windings) band(at, y float64, evenOdd, alone bool) {
	for at < y {
		if t.loose {
			t.order()
		}
		r, to, parting, x := t.active, y, 0.0, math.Inf(-1)
		for i := range r {
			e := &r[i]
			e.top, e.bottom = e.bottom, e.at(y)
			if e.bottom >= x {
				x = e.bottom
				continue
			}
			q, j := *e, i
			for ; j > 0 && r[j-1].bottom > q.bottom && q.top <= r[j-1].top+sameX; j-- {
				r[j] = r[j-1]
			}
			if j < i {
				r[j], t.known = q, false
			}
			if j > 0 && r[j-1].bottom > q.bottom+sameX {
				u, v := q.top-r[j-1].top, r[j-1].bottom-q.bottom
				to, parting = min(to, at+(y-at)*u/(u+v)), max(parting, (u+v)/(y-at))
			}
			x = r[i].bottom
		}
		if t.load -= len(r); to < y {
			// A crossing splits the row just like a vertex. Opposite turns
			// separated in one band may overlap in the same pixel in another.
			t.over = true
			step := minStep
			if t.load > 0 {
				step = min(step, math.Sqrt(2*wrongArea/parting))
			}
			if to < at+step {
				to, t.loose = min(at+step, y), true
			}
			for i := range r {
				r[i].bottom = r[i].at(to)
			}
		}
		if !t.known {
			t.look(at, evenOdd, alone)
		}
		if t.way == manyTurns || t.way*t.turning < 0 {
			t.over = true
		} else {
			t.turning |= t.way
		}
		at = to
	}
}

// look goes from left to right through a band that begins at the height at, to see which way the outline goes around it, and at which edges the
// paint begins and ends. Alone in the row, it may go around one way and then the other, but not in the same pixel.
func (t *windings) look(at float64, evenOdd, alone bool) {
	turns, way, known, end := int32(0), int32(0), true, math.Inf(-1)
	turn := func(from *sweepEdge) {
		switch {
		case way == 0 && (turns == 1 || turns == -1):
			way = turns
		case alone && turns == -way && int(max(end, 0)) < int(max(min(from.top, from.bottom), 0)):
			way, known = turns, false
		default:
			way = manyTurns
		}
	}
	for i := range t.active {
		e := &t.active[i]
		if turns != 0 && turns != way && way != manyTurns {
			if last := &t.active[i-1]; max(e.top-last.top, e.bottom-last.bottom)*float64(max(turns, -turns)) <= sameX {
				known = false
			} else {
				turn(last)
			}
		}
		before, after := turns, turns+e.turn
		if turns = after; turns == 0 {
			end = max(e.top, e.bottom)
		}
		if evenOdd {
			before, after = before&1, after&1
		}
		side := int32(0)
		if before == 0 && after != 0 {
			side = 1
		} else if before != 0 && after == 0 {
			side = -1
		}
		if side != e.side {
			t.leave(e, e.top, at)
			e.start, e.from, e.side = e.top, at, side
		}
	}
	if turns != 0 && turns != way && way != manyTurns {
		turn(&t.active[len(t.active)-1])
	}
	t.known, t.way = known, way
}

// gather puts in t.row the edges of the row y, where the edges begin do.
func (t *windings) gather(begin []int32, y int) {
	t.row = t.row[:0]
	add := func(e *windEdge) {
		r := rowEdge{x: float32(e.x), slope: float32(e.slope), end: float32(min(e.end-float64(y), 1)), turn: e.turn, all: e.turn}
		if d := e.y - float64(y); d > 0 {
			r.y = float32(d)
		} else {
			r.x = float32(e.x - d*e.slope)
		}
		r.mid = r.at(0.5)
		t.row = append(t.row, r)
	}
	for i := range t.active {
		add(&t.active[i].windEdge)
	}
	for _, i := range begin {
		add(&t.edges[i])
	}
	t.sort()
}

// at is where the edge is at the height y, or at the nearest it has.
func (e *rowEdge) at(y float32) float32 {
	return e.x + (min(max(y, e.y), e.end)-e.y)*e.slope
}

// place finds where each edge of t.row goes through the band [ya, yb), and puts them in order.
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

// sort puts t.row in order, when its edges are many or far from it.
func (t *windings) sort() {
	n := len(t.row)
	t.keys = slices.Grow(t.keys[:0], n)[:n]
	for i := range t.row {
		t.keys[i] = t.key(t.row[i].mid, i)
	}
	t.sortKeys()
	t.sorted = slices.Grow(t.sorted[:0], n)[:n]
	for i, k := range t.keys {
		t.sorted[i] = t.row[uint32(k)]
	}
	t.row, t.sorted = t.sorted, t.row
}

const keyDigit = 11 // bits; the keys have two digits

// key is what sorts the edge i, that is at x.
func (t *windings) key(x float32, i int) uint64 {
	right := float32(t.right) + 1
	return uint64((min(max(x, -1), right)+1)*(float32(int(1)<<(2*keyDigit)-2)/(right+1)))<<32 | uint64(i)
}

func (t *windings) sortKeys() {
	n := len(t.keys)
	if n < 256 {
		slices.Sort(t.keys)
		return
	}
	var count [2][1 << keyDigit]int32
	for _, k := range t.keys {
		count[0][k>>32&(1<<keyDigit-1)]++
		count[1][k>>(32+keyDigit)&(1<<keyDigit-1)]++
	}
	t.sortedKeys = slices.Grow(t.sortedKeys[:0], n)[:n]
	for d := range count {
		at := int32(0)
		for i, c := range count[d] {
			count[d][i], at = at, at+c
		}
		for _, k := range t.keys {
			p := &count[d][k>>(32+keyDigit*d)&(1<<keyDigit-1)]
			t.sortedKeys[*p] = k
			*p++
		}
		t.keys, t.sortedKeys = t.sortedKeys, t.keys
	}
}

// sample is what sweep says of a row, from a few bands of it. It begins in the middle, where its edges are in order.
func (t *windings) sample() bool {
	for k := range lookBands {
		k = (k + lookBands/2) % lookBands
		t.place(float32(k)/lookBands, float32(k+1)/lookBands)
		turns, last := int32(0), (*rowEdge)(nil)
		for i := range t.row {
			e := &t.row[i]
			if e.turn == 0 {
				continue
			}
			if turns != 0 && turns != t.turning && max(e.top-last.top, e.bottom-last.bottom)*float32(max(turns, -turns)) > sameX {
				if t.turning != 0 || turns != 1 && turns != -1 {
					return false
				}
				t.turning = turns
			}
			turns, last = turns+e.turn, e
		}
		if turns != 0 && turns != t.turning {
			if t.turning != 0 || turns != 1 && turns != -1 {
				return false
			}
			t.turning = turns
		}
	}
	return true
}

// lines adds up what is painted in a row along some heights of it.
func (t *windings) lines(evenOdd bool) {
	n := paintLines
	for n > 4 && n*len(t.row) > 1<<17 {
		n /= 2
	}
	w, high := float32(t.right), 1/float32(n)
	for k := range n {
		// Not evenly spaced: dashes that repeat as often would all be seen, or none.
		_, f := math.Modf(float64(k) * math.Phi)
		y := (float32(k) + float32(f)) * high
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
				x, h := min(max(e.mid, 0), w), high
				if before {
					h = -h
				}
				f := x - float32(int(x))
				t.acc[int(x)] += h * (1 - f)
				t.acc[int(x)+1] += h * f
			}
		}
	}
}

const (
	// maxApart is how many edges an outline may have to see whether they cross, in how many stretches of how many edges.
	maxApart     = 1 << 10
	maxStretches = 96
	stretchEdges = 16
)

// stretch is a part of an outline that only goes down, or only up: its edges do not cross one another. A horizontal edge is one by itself.
type stretch struct {
	s              []float64
	x0, y0, x1, y1 float64 // its box
	up             bool
	run            int32 // those of the same run follow one another the same way: neither do theirs
}

// edge is the edge k from the top, and its heights.
func (c *stretch) edge(k int) (e []float64, top, bottom float64) {
	if c.up {
		e = c.s[len(c.s)-4*k-4:][:4]
		return e, e[3], e[1]
	}
	e = c.s[4*k:][:4]
	return e, e[1], e[3]
}

// apart says whether some edges, the ones of an outline, do not cross nor touch except where one follows another. It says no if they are too
// many to know. Going down two of its stretches at once, each edge is only compared with those that are at its height.
func apart(lists ...[]float64) bool {
	var all [maxStretches]stretch
	n, run, edges := 0, int32(0), 0
	for _, s := range lists {
		if edges += len(s) / 4; edges > maxApart {
			return false
		}
		for k := 0; k+3 < len(s); {
			if n == maxStretches {
				return false
			}
			c, from := &all[n], k
			c.up = s[k+3] < s[k+1]
			if p := n - 1; k == 0 || s[k+3] == s[k+1] || all[p].y0 == all[p].y1 || all[p].up != c.up || s[k] != s[k-2] || s[k+1] != s[k-1] {
				run++
			}
			c.run = run
			c.x0, c.x1 = min(s[k], s[k+2]), max(s[k], s[k+2])
			flat := s[k+3] == s[k+1]
			for k += 4; !flat && k+3 < len(s) && k < from+4*stretchEdges && s[k] == s[k-2] && s[k+1] == s[k-1] && s[k+3] != s[k+1] && s[k+3] < s[k+1] == c.up; k += 4 {
				c.x0, c.x1 = min(c.x0, s[k+2]), max(c.x1, s[k+2])
			}
			c.s = s[from:k:k]
			c.y0, c.y1 = s[from+1], s[k-1]
			if c.up {
				c.y0, c.y1 = c.y1, c.y0
			}
			for i := range n {
				if o := &all[i]; o.x1 >= c.x0 && o.x0 <= c.x1 && o.y1 >= c.y0 && o.y0 <= c.y1 && o.run != run && o.meets(c) {
					return false
				}
			}
			n++
		}
	}
	return true
}

// meets says whether an edge of c touches one of d that does not follow it.
func (c *stretch) meets(d *stretch) bool {
	n, m := len(c.s)/4, len(d.s)/4
	for i, j := 0, 0; i < n && j < m; {
		p, pTop, pBottom := c.edge(i)
		q, qTop, qBottom := d.edge(j)
		if pBottom < qTop {
			i++
			continue
		}
		if qBottom < pTop {
			j++
			continue
		}
		if touch(p, q) {
			return true
		}
		switch {
		case pBottom < qBottom:
			i++
		case qBottom < pBottom:
			j++
		default: // the next ones begin where these end
			if i++; i < n {
				if p, _, _ := c.edge(i); touch(p, q) {
					return true
				}
			}
			if j++; j < m {
				if q, _, _ := d.edge(j); touch(p, q) {
					return true
				}
			}
		}
	}
	return false
}

// touch says whether two edges cross or touch, unless one of them follows the other.
func touch(p, q []float64) bool {
	ax, ay, bx, by, cx, cy, dx, dy := p[0], p[1], p[2], p[3], q[0], q[1], q[2], q[3]
	if min(cx, dx) > max(ax, bx) || max(cx, dx) < min(ax, bx) || cx == bx && cy == by || dx == ax && dy == ay {
		return false
	}
	side := func(ax, ay, bx, by, cx, cy float64) float64 { return (bx-ax)*(cy-ay) - (cx-ax)*(by-ay) }
	return side(ax, ay, bx, by, cx, cy)*side(ax, ay, bx, by, dx, dy) <= 0 && side(cx, cy, dx, dy, ax, ay)*side(cx, cy, dx, dy, bx, by) <= 0
}

// crosses says whether a small polygon crosses or touches itself, so that the area it goes around is not the one it covers.
func crosses(p []float64) bool {
	if convex(p) {
		return false
	}
	var s [4 * maxTiny]float64
	n, x, y := 0, p[len(p)-2], p[len(p)-1]
	for k := 0; k+1 < len(p); k += 2 {
		if p[k] == x && p[k+1] == y {
			continue
		}
		s[n], s[n+1], s[n+2], s[n+3] = x, y, p[k], p[k+1]
		x, y = p[k], p[k+1]
		n += 4
	}
	return !apart(s[:n])
}

// apart is the same for all the edges of l.
func (l *Lineas) apart() bool { return len(l.Trozos) == 0 && apart(l.S, l.planas) }

// maxTiny is how many points the tiniest polygons have at most (see pintarDiminuto).
const maxTiny = 16

// lookAt says in l whether its rows have to be looked at, being a fill of ps: not if it is one convex polygon.
func (l *Lineas) lookAt(ps []Polilinea) {
	var p []float64
	n := 0
	for _, q := range ps {
		if len(q.P) >= 6 {
			p = q.P
			n++
		}
	}
	l.una = n == 1 && !ps[0].Sueltas
	l.mirar = n > 1 || n == 1 && !(l.una && convex(p))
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
