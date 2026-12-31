package render

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Dashes are outlined as they are cut from the line, one by one. A stroke with very many of them is cut again for each strip of rows where it
// is rasterized, only what that strip sees: there may be millions, and all their outlines at once would not fit in memory.

const (
	maxDashes = 1 << 12 // that are outlined at once
	// maxDashesSeen: from here on there are dozens in every pixel of the page, and only their mean can be told.
	maxDashesSeen = 1 << 26
	stripSegs     = 1 << 17 // segments that a strip is meant to have
)

// dashPhase is a place in a dash pattern: what is left of its piece k.
type dashPhase struct {
	left float64
	k    int
}

// dasher cuts lines into dashes.
type dasher struct {
	pattern []float64 // dash, gap, dash, gap...
	total   float64
	start   dashPhase // of every subpath
	square  bool      // the caps: a dash without length is seen, and has the direction of the line
	see     *Rect     // what is seen, in the space of the line and with what the pen may reach; nil, everything
	dash    []float64
}

func newDasher(e Estilo, total float64, see *Rect) dasher {
	c := dasher{pattern: e.Guiones, total: total, square: e.Cap == 2, see: see}
	if len(c.pattern)%2 == 1 {
		c.pattern = append(append([]float64{}, c.pattern...), c.pattern...)
	}
	f, k := math.Mod(e.Fase, total), 0
	if f < 0 {
		f += total
	}
	for f > 0 && f >= c.pattern[k]-c.near(f) { // a dash without length at the beginning stays
		f -= c.pattern[k]
		k = (k + 1) % len(c.pattern)
	}
	c.start = dashPhase{c.pattern[k] - f, k}
	return c
}

// near is how far from the end of a segment the dashes that end or begin there may seem to do it: lengths do not add up exactly, and past a
// corner a dash would have a join and its cap would look the other way.
func (c *dasher) near(length float64) float64 {
	return 1e-6 * min(length, c.total)
}

// after is the place in the pattern a distance d further.
func (c *dasher) after(p dashPhase, d float64) dashPhase {
	near := c.near(d)
	if d > p.left+near {
		d = math.Mod(d-p.left, c.total)
		for p.k = (p.k + 1) % len(c.pattern); d > c.pattern[p.k]+near; p.k = (p.k + 1) % len(c.pattern) {
			d -= c.pattern[p.k]
		}
		p.left = c.pattern[p.k]
	}
	if p.left -= d; p.left < near {
		p.left = 0
	}
	return p
}

// phases are the places in the pattern where each segment of a line begins, and where the last one ends.
func (c *dasher) phases(pts []float64) []dashPhase {
	out := make([]dashPhase, len(pts)/2)
	out[0] = c.start
	for i := 1; i < len(out); i++ {
		out[i] = c.after(out[i-1], math.Hypot(pts[2*i]-pts[2*i-2], pts[2*i+1]-pts[2*i-1]))
	}
	return out
}

func (c *dasher) sees(x0, y0, x1, y1 float64) bool {
	s := c.see
	return s == nil || max(x0, x1) >= s.X0 && min(x0, x1) <= s.X1 && max(y0, y1) >= s.Y0 && min(y0, y1) <= s.Y1
}

// count is about how many dashes of a line are seen.
func (c *dasher) count(pts []float64) float64 {
	seen := 0.0
	for i := 0; i+3 < len(pts); i += 2 {
		if x0, y0, x1, y1 := pts[i], pts[i+1], pts[i+2], pts[i+3]; c.sees(x0, y0, x1, y1) {
			d := math.Hypot(x1-x0, y1-y0)
			if c.see != nil && d > c.total {
				a, b := tramoVisible(x0, y0, x1, y1, c.see)
				d *= b - a
			}
			seen += d
		}
	}
	return seen / c.total * float64(len(c.pattern)/2)
}

// cut calls whole with each dash of a line that may be seen, a line that is good until it returns. If piece is not nil, the dashes that
// begin and end in the segment from pts[i] go to it instead, as the distances along it where they do. phases may be nil.
func (c *dasher) cut(pts []float64, phases []dashPhase, whole func(dash []float64), piece func(i int, from, to float64)) {
	dash, p, cutting := c.dash[:0], c.start, false
	for i := 0; i+3 < len(pts); i += 2 {
		x0, y0, x1, y1 := pts[i], pts[i+1], pts[i+2], pts[i+3]
		if !c.sees(x0, y0, x1, y1) {
			if len(dash) >= 4 {
				whole(dash)
			}
			dash, cutting = dash[:0], false
			if phases == nil {
				p = c.after(p, math.Hypot(x1-x0, y1-y0))
			}
			continue
		}
		if !cutting {
			cutting = true
			if phases != nil {
				p = phases[i/2]
			}
			if p.k&1 == 0 {
				dash = append(dash, x0, y0)
			}
		}
		length := math.Hypot(x1-x0, y1-y0)
		seenA, seenB := 0.0, length
		if c.see != nil && length > 8*c.total {
			seenA, seenB = tramoVisible(x0, y0, x1, y1, c.see)
			seenA, seenB = seenA*length, seenB*length
		}
		pos, from, near := 0.0, 0.0, c.near(length)
		if len(dash) > 2 {
			from = -1 // it comes from another segment
		}
		for length-pos > p.left+near {
			if p.k&1 == 1 && (pos < seenA || pos > seenB) {
				// In a gap out of sight: as many whole patterns as there are until what is seen, or the end.
				to := length
				if pos < seenA {
					to = seenA
				}
				if n := math.Floor((to-pos)/c.total) - 2; n > 0 {
					pos += n * c.total
				}
			}
			if next := pos + p.left; next > pos || p.left == 0 {
				pos = next
			} else {
				pos = math.Nextafter(pos, length) // so far away that a dash is less than what can be told apart
			}
			t := pos / length
			x, y := x0+(x1-x0)*t, y0+(y1-y0)*t
			switch {
			case p.k&1 == 1:
				dash, from = append(dash[:0], x, y), pos
			case from >= 0 && (pos < seenA || from > seenB):
			case from >= 0 && piece != nil:
				piece(i, from, pos)
			default:
				if c.square && len(dash) == 2 && dash[0] == x && dash[1] == y {
					// A square like the line (8.4.3.6): with a length that does not count, it keeps its direction.
					x, y = x+(x1-x0)/length*1e-6*c.total, y+(y1-y0)/length*1e-6*c.total
				}
				dash = append(dash, x, y)
				whole(dash)
				dash = dash[:0] // done: if the line goes out of sight in the gap, it is not finished again
			}
			if p.k++; p.k == len(c.pattern) {
				p.k = 0
			}
			if p.left = c.pattern[p.k]; p.left <= 0 && c.pattern[(p.k+1)%len(c.pattern)] <= 0 {
				p.left = 1e-9 * c.total
			}
		}
		if p.left -= length - pos; p.left < near {
			p.left = 0
		}
		if p.k&1 == 0 {
			dash = append(dash, x1, y1)
		}
	}
	if p.k&1 == 0 && len(dash) >= 4 {
		whole(dash)
	}
	c.dash = dash
}

// span is the line pts from the beginning of its first dash to the end of the last one, nil if it has none.
func (c *dasher) span(pts []float64) []float64 {
	length := 0.0
	for i := 0; i+3 < len(pts); i += 2 {
		length += math.Hypot(pts[i+2]-pts[i], pts[i+3]-pts[i+1])
	}
	from, to := 0.0, length
	if c.start.k&1 == 1 {
		from = c.start.left
	}
	if p := c.after(c.start, length); p.k&1 == 1 {
		to -= c.pattern[p.k] - p.left
	}
	if from > length || len(pts) < 4 {
		return nil
	}
	to = max(from, to)
	out, at := make([]float64, 0, len(pts)), 0.0
	for i := 0; i+3 < len(pts) && at <= to; i += 2 {
		x, y, dx, dy := pts[i], pts[i+1], pts[i+2]-pts[i], pts[i+3]-pts[i+1]
		next := at + math.Hypot(dx, dy)
		if len(out) == 0 && next >= from {
			t := (from - at) / max(next-at, 1e-300)
			out = append(out, x+dx*t, y+dy*t)
		}
		if len(out) > 0 {
			if next <= to {
				out = append(out, pts[i+2], pts[i+3])
			} else {
				t := (to - at) / (next - at)
				out = append(out, x+dx*t, y+dy*t)
			}
		}
		at = next
	}
	return out
}

// dashPen is what outlines the dashes.
type dashPen struct {
	style   Estilo
	hw      float64 // half its width
	scale   float64
	to, dev Matriz // from the space of the line to the one of the pen, and from there to the pixels
	fine    bool
}

// cut puts in l the outlines of the dashes of a line, or only what they have between the heights of rows, if it is not nil.
func (q *dashPen) cut(c *dasher, pts []float64, phases []dashPhase, l *Lineas, rows *[2]float64) {
	outside := func(ya, yb float64) bool {
		return rows != nil && (max(ya, yb) <= rows[0] || min(ya, yb) >= rows[1])
	}
	whole := func(dash []float64) {
		if q.to != Identidad {
			for k := 0; k < len(dash); k += 2 {
				dash[k], dash[k+1] = q.to.Aplicar(dash[k], dash[k+1])
			}
		}
		n := len(l.S)
		trazarPoli(Polilinea{P: dash}, q.hw, q.style, q.dev, l, q.fine, q.scale)
		if rows != nil {
			for k := n; k < len(l.S); k += 4 {
				if !outside(l.S[k+1], l.S[k+3]) {
					copy(l.S[n:n+4], l.S[k:k+4])
					n += 4
				}
			}
			l.S = l.S[:n]
		}
	}
	if q.style.Cap != 0 {
		c.cut(pts, phases, whole, nil)
		return
	}
	// By far the most common, a box: a corner, one of its sides for each unit of length and half of the other.
	at, side := -1, -1.0
	if q.dev.Det() < 0 {
		side = 1
	}
	var ox, oy, vx, vy, nx, ny float64
	c.cut(pts, phases, whole, func(i int, a, b float64) {
		if i != at {
			at = i
			dx, dy, _ := tramoTrazo(pts[i:i+4], 0)
			ox, oy = q.to.Aplicar(pts[i], pts[i+1])
			vx, vy = dx*q.to[0]+dy*q.to[2], dx*q.to[1]+dy*q.to[3]
			d := q.hw * side / math.Hypot(vx, vy)
			nx, ny = -vy*d*q.dev[0]+vx*d*q.dev[2], -vy*d*q.dev[1]+vx*d*q.dev[3]
			ox, oy = q.dev.Aplicar(ox, oy)
			vx, vy = vx*q.dev[0]+vy*q.dev[2], vx*q.dev[1]+vy*q.dev[3]
		}
		xa, ya, xb, yb := ox+a*vx, oy+a*vy, ox+b*vx, oy+b*vy
		if h := math.Abs(ny); outside(min(ya, yb)-h, max(ya, yb)+h) {
			return
		}
		l.Add(xa+nx, ya+ny, xb+nx, yb+ny)
		l.Add(xb+nx, yb+ny, xb-nx, yb-ny)
		l.Add(xb-nx, yb-ny, xa-nx, ya-ny)
		l.Add(xa-nx, ya-ny, xa+nx, ya+ny)
	})
}

// dashedStroke is a stroke with more than maxDashes, before cutting it.
type dashedStroke struct {
	pen    dashPen
	dasher dasher
	lines  [][]float64
	phases [][]dashPhase
	count  float64
	// see gives what is seen of the line from some pixels.
	see func(r IRect) *Rect
}

// rasterize gives the coverage in r.
func (s *dashedStroke) rasterize(r IRect) *Cobertura {
	w, h, nw := r.W(), r.H(), runtime.NumCPU()
	cov := &Cobertura{R: r, A: pedirCov(w * h), Fil: make([]int32, 2*h)}
	each := 4.0
	if s.pen.style.Cap == 1 && !s.pen.fine {
		each = float64(ladosCirculo(s.pen.hw * s.pen.scale))
	}
	strips := min(h, max(4*nw, int(s.count*each/stripSegs)))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(nw, strips) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, l, t := s.dasher, NuevasLineas(), poolWindings.Get().(*windings)
			defer poolWindings.Put(t)
			c.dash = nil
			for {
				k := int(next.Add(1)) - 1
				if k >= strips {
					return
				}
				ya, yb := k*h/strips, (k+1)*h/strips
				rows := [2]float64{float64(r.Y0 + ya), float64(r.Y0 + yb)}
				acc, rng := pedirAcc((w+2)*(yb-ya)), rangosVacios(yb-ya)
				l.Reiniciar()
				c.see = s.see(IRect{r.X0, r.Y0 + ya, r.X1, r.Y0 + yb})
				look := true
				add := func() {
					acumular(l.S, acc, rng, float64(r.X0), rows[0], w, yb-ya, 0, yb-ya)
				}
				for i, pts := range s.lines {
					s.pen.cut(&c, pts, s.phases[i], l, &rows)
					if len(l.S) > 32*stripSegs {
						// So many in so few rows: without looking at where they overlap.
						add()
						l.S, look = l.S[:0], false
					}
				}
				add()
				integrar(acc, rng, cov.A[ya*w:yb*w], w, yb-ya, 0, yb-ya, modoNoNulo)
				if look {
					t.start(float64(r.X0), rows[0], w, 0, yb-ya)
					t.add(l.S)
					t.finish(rng, cov.A[ya*w:yb*w], false)
				}
				devolverAcc(acc, rng, w)
				copy(cov.Fil[2*ya:2*yb], rng)
			}
		}()
	}
	wg.Wait()
	return cov
}
