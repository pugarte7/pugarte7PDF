package render

import "math"

// Rectangular clips that begin or end inside a row of pixels.
//
// A clip is kept as intervals, SUB rows of them for each row of pixels, and each one counts for 1/SUB of its height. So a rectangle that
// covers .3 of a row of pixels would count for .25 of it. The rows of intervals next to its edges have instead a height of their own, and
// add up to what it does cover.

// edgeRows says how much the rows of intervals count in the rows of pixels a rectangle only covers in part.
type edgeRows struct {
	top, bottom     int // rows of pixels, both the same if it is not taller than one
	inTop, inBottom float64
}

// weight is how much of the height of a pixel the row sy counts for.
func (t *tramos) weight(sy int) float64 {
	if e := t.edges; e != nil {
		switch divAbajo(sy, SUB) {
		case e.top:
			return e.inTop
		case e.bottom:
			return e.inBottom
		}
	}
	return 1.0 / SUB
}

// rectRows gives the intervals of q inside lim, in all the rows of lim.
func rectRows(q Rect, lim IRect) *tramos {
	x0, x1 := max(q.X0, float64(lim.X0)), min(q.X1, float64(lim.X1))
	y0, y1 := max(q.Y0, float64(lim.Y0)), min(q.Y1, float64(lim.Y1))
	n := lim.H() * SUB
	t := &tramos{sy0: lim.Y0 * SUB, sy1: lim.Y1 * SUB, ini: make([]int32, n+1)}
	if !(x0 < x1 && y0 < y1) {
		return t
	}
	// How many rows of intervals to use for a part h of a row of pixels, and how much each one counts for.
	part := func(h float64) (int, float64) {
		k := min(max(int(math.Round(h*SUB)), 1), SUB)
		return k, h / float64(k)
	}
	top, bottom := int(math.Floor(y0)), int(math.Ceil(y1))-1
	e := edgeRows{top: top, bottom: bottom, inTop: 1.0 / SUB, inBottom: 1.0 / SUB}
	a, b := top*SUB, (bottom+1)*SUB
	if h := min(y1, float64(top+1)) - y0; h < 1 {
		k, w := part(h)
		a, e.inTop = (top+1)*SUB-k, w
	}
	if h := y1 - float64(bottom); bottom > top && h < 1 {
		k, w := part(h)
		b, e.inBottom = bottom*SUB+k, w
	}
	if e.inTop != 1.0/SUB || e.inBottom != 1.0/SUB {
		t.edges = &e
	}
	t.iv = make([]float64, 0, 2*(b-a))
	for k := range n {
		if sy := t.sy0 + k; sy >= a && sy < b {
			t.iv = append(t.iv, x0, x1)
		}
		t.ini[k+1] = int32(len(t.iv))
	}
	return t
}
