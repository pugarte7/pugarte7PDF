package render

import (
	"math"
	"slices"
)

// Shapes that end where the clip does.
//
// What a clip leaves of a shape is found by multiplying their coverages, as if in each pixel one had nothing to do with the other. It is
// not so when they share an edge, as what a form paints up to its /BBox does, or a box drawn in a clip of its size: where the edge leaves
// k of a pixel, only k² would be painted, and of a form smaller than a pixel next to nothing. So, if the clip is a convex polygon, what
// lies inside is left as it is; and what sticks out of an upright rectangle is cut first, edge by edge, and then it does lie inside.

const (
	tolInside  = 1e-3 // pixels that something may stick out and still be inside
	maxCorners = 8    // of a polygon worth keeping
	maxCut     = 4096 // edges that are cut to a clip at most
	thinClip   = 2    // pixels: a narrower clip has its coverage found by area, and not from intervals (see clipThin)
)

// clipOutline is the polygon a clip is, but for the whole pixels that may bound it too.
type clipOutline struct {
	p       []float64 // its corners, in pixels
	box     Rect
	upright bool // it is box
}

// outlineOf gives that of the polygon p, or nil if it is not convex or has too many corners.
func outlineOf(p []float64) *clipOutline {
	if len(p) < 6 || len(p) > 2*maxCorners {
		return nil
	}
	o := &clipOutline{p: append([]float64(nil), p...), box: Rect{p[0], p[1], p[0], p[1]}}
	for k := 2; k+1 < len(p); k += 2 {
		o.box = Rect{min(o.box.X0, p[k]), min(o.box.Y0, p[k+1]), max(o.box.X1, p[k]), max(o.box.Y1, p[k+1])}
	}
	a := areaPoligono(o.p)
	if !(math.Abs(a) > 0) {
		return nil
	}
	if a < 0 { // always the same way round
		for i, j := 0, len(p)-2; i < j; i, j = i+2, j-2 {
			o.p[i], o.p[i+1], o.p[j], o.p[j+1] = o.p[j], o.p[j+1], o.p[i], o.p[i+1]
		}
	}
	if _, ok := rectanguloDe(p); ok {
		o.upright = true
	} else if !o.has(o.p) || !onceAround(o.p) {
		return nil
	} else if b := o.box; math.Abs(a) > (b.X1-b.X0)*(b.Y1-b.Y0)-tolInside*tolInside { // it has points along its sides
		return uprightOutline(b)
	}
	return o
}

// onceAround says whether the polygon p, which turns always the same way, goes around only once.
func onceAround(p []float64) bool {
	n := len(p)
	for axis := range 2 {
		changes, last, first := 0, 0., 0.
		for k := axis; k < n; k += 2 {
			d := p[(k+2)%n] - p[k]
			if d == 0 {
				continue
			}
			if first == 0 {
				first = d
			}
			if d*last < 0 {
				changes++
			}
			last = d
		}
		if first*last < 0 {
			changes++
		}
		if changes > 2 {
			return false
		}
	}
	return true
}

// uprightOutline is outlineOf for a rectangle.
func uprightOutline(r Rect) *clipOutline {
	return &clipOutline{p: []float64{r.X0, r.Y0, r.X1, r.Y0, r.X1, r.Y1, r.X0, r.Y1}, box: r, upright: true}
}

// has says whether all these points are inside.
func (o *clipOutline) has(q []float64) bool {
	n := len(o.p)
	for i := 0; i < n; i += 2 {
		j := (i + 2) % n
		x, y := o.p[i], o.p[i+1]
		dx, dy := o.p[j]-x, o.p[j+1]-y
		tol := tolInside * math.Sqrt(dx*dx+dy*dy)
		for k := 0; k+1 < len(q); k += 2 {
			if !((q[k]-x)*dy-(q[k+1]-y)*dx <= tol) {
				return false
			}
		}
	}
	return true
}

// hasBox says whether r is inside.
func (o *clipOutline) hasBox(r Rect) bool {
	return r.X0 >= o.box.X0-tolInside && r.Y0 >= o.box.Y0-tolInside && r.X1 <= o.box.X1+tolInside && r.Y1 <= o.box.Y1+tolInside &&
		(o.upright || o.has([]float64{r.X0, r.Y0, r.X1, r.Y0, r.X1, r.Y1, r.X0, r.Y1}))
}

// cut leaves of p, if it is an upright rectangle and so is o, what falls inside. False if one is not.
func (o *clipOutline) cut(p []float64) bool {
	if !o.upright {
		return false
	}
	if _, ok := rectanguloDe(p); !ok {
		return false
	}
	for k := 0; k+1 < len(p); k += 2 {
		p[k], p[k+1] = min(max(p[k], o.box.X0), o.box.X1), min(max(p[k+1], o.box.Y0), o.box.Y1)
	}
	return true
}

// fit cuts the outline ps of a shape of box r to o, if that can be done, and says whether it lies inside.
func (o *clipOutline) fit(ps []Polilinea, r Rect) bool {
	if o.hasBox(r) {
		return true
	}
	p := poligonoLiso(ps)
	return p != nil && (o.cut(p) || o.has(p))
}

// cutTo leaves of what l holds the part inside r. Along each row what an edge has at one side of r is moved to that side, where it still
// says which points are inside. False, and then it has done nothing, if the edges are too many or are not at hand.
func (l *Lineas) cutTo(r Rect) bool {
	if len(l.Trozos) > 0 || l.guiones != nil || l.directa != nil || len(l.S) > 4*maxCut || !(r.X0 < r.X1 && r.Y0 < r.Y1) {
		return false
	}
	s, flat := slices.Clone(l.S), slices.Clone(l.planas)
	l.S, l.planas = l.S[:0], l.planas[:0]
	l.MinX, l.MinY, l.MaxX, l.MaxY = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	in := func(x float64) float64 { return min(max(x, r.X0), r.X1) }
	for ; len(s) >= 4; s = s[4:] {
		x0, y0, x1, y1 := s[0], s[1], s[2], s[3]
		ya, yb := min(max(y0, r.Y0), r.Y1), min(max(y1, r.Y0), r.Y1)
		if ya == yb {
			continue
		}
		dx, dy := x1-x0, y1-y0
		if ya != y0 {
			x0 += dx * ((ya - y0) / dy)
		}
		if yb != y1 {
			x1 -= dx * ((y1 - yb) / dy)
		}
		// Where it goes through the sides, in order.
		var at [2]float64
		n := 0
		for _, x := range [2]float64{r.X0, r.X1} {
			if (x0 < x) != (x1 < x) && x0 != x && x1 != x {
				at[n] = ya + (x-x0)/dx*dy
				n++
			}
		}
		if n == 2 && dx < 0 {
			at[0], at[1] = at[1], at[0]
		}
		x, y := x0, ya
		for _, v := range at[:n] {
			if v = min(max(v, min(y, yb)), max(y, yb)); v != y {
				next := x0 + (v-ya)/dy*dx
				l.Add(in(x), y, in(next), v)
				x, y = next, v
			}
		}
		if y != yb {
			l.Add(in(x), y, in(x1), yb)
		}
	}
	for ; len(flat) >= 4; flat = flat[4:] {
		if flat[1] >= r.Y0 && flat[1] <= r.Y1 {
			l.planas = append(l.planas, in(flat[0]), flat[1], in(flat[2]), flat[3])
		}
	}
	return true
}

// cutLines cuts l to o, if that can be done, and says whether it lies inside.
func (o *clipOutline) cutLines(l *Lineas) bool {
	return o.hasBox(l.Caja()) || o.upright && l.cutTo(o.box)
}

// outline gives that of the clip if it has one and cuts some of the pixels r, which are within its box.
func (rc *Recorte) outline(r IRect) *clipOutline {
	if rc == nil || rc.forma == nil || rc.libre(r) {
		return nil
	}
	return rc.forma
}

// outlineWith gives that of what the path ps leaves of the clip.
func (rc *Recorte) outlineWith(ps []Polilinea) *clipOutline {
	rect := rc.esRect()
	if !rect && rc.forma == nil {
		return nil
	}
	o := outlineOf(poligonoLiso(ps))
	switch {
	case o == nil || rect || rc.forma.has(o.p):
		return o
	case o.has(rc.forma.p):
		return rc.forma
	}
	return nil
}

// clipThin clips with the current path if it is a convex polygon less than thinClip pixels wide or high: the rows of intervals might miss
// it. False if it is not, or if the clip there is cannot be told to hold it, and then it has done nothing.
func (it *Interprete) clipThin(lim IRect) bool {
	if b := it.tr.Caja(it.gs.CTM); !(b.X1-b.X0 < thinClip || b.Y1-b.Y0 < thinClip) {
		return false
	}
	o := outlineOf(poligonoLiso(it.tr.Aplanar(it.gs.CTM, tolAplanado)))
	if o == nil {
		return false
	}
	rc := it.gs.Rec
	if !rc.esRect() {
		f := rc.forma
		switch {
		case f == nil:
			return false
		case o.has(f.p):
			return true
		case f.has(o.p):
		case f.upright && o.upright:
			r := o.box.Interseca(f.box)
			if !(r.X0 < r.X1 && r.Y0 < r.Y1) {
				it.gs.Rec = &Recorte{R: IRect{}}
				return true
			}
			o = uprightOutline(r)
		default:
			return false
		}
	}
	l := NuevasLineas()
	LineasRelleno([]Polilinea{{P: o.p, Cerrada: true}}, l)
	cov := Rasterizar(l, lim, false)
	if cov == nil {
		it.gs.Rec = &Recorte{R: IRect{}}
		return true
	}
	it.gs.Rec = &Recorte{R: cov.R, Cov: cov, forma: o, padre: padreDe(rc)}
	return true
}
