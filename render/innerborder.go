package render

import (
	"math"
	"slices"
)

// A wide stroke following a tight bend can cover its own inner corners.
// Instead of walking back to each vertex, intersect the offset segments
// that still contribute to the inner border. Only join consecutive turns
// in the same direction, through less than half a turn, with room at both
// ends. Otherwise keep the original loops and let the rasterizer handle them.

// strokeSide is a segment of a line that is being stroked: its direction and its length.
type strokeSide struct{ dx, dy, ln float64 }

// innerRun is some corners in a row, [lo, hi], with where their inner border goes: the points [from, to) of Lineas.inner. used is how much it
// takes off the segment that follows them.
type innerRun struct {
	lo, hi, from, to int
	way, used        float64
}

const (
	maxInnerRun = 32
	maxSides    = 4096 // cap scratch space even for a path with millions of vertices
)

// turn says which way a corner turns, how much the inner border takes off its two segments, and whether they have it: half of the shortest.
func (c *bordesTrazo) turn(a, b *strokeSide) (way, cut float64, fits bool) {
	cross, k := a.dx*b.dy-a.dy*b.dx, 1+a.dx*b.dx+a.dy*b.dy
	if math.Abs(cross) < 1e-12 || !(k > 1e-9) {
		return 0, 0, k > 1
	}
	cut = c.hw * math.Abs(cross)
	return math.Copysign(1, cross), cut / k, cut <= k*min(a.ln, b.ln)/2
}

// sides rotates a closed contour in its scratch buffer to start at a corner with room on both sides.
// The corner at the start is the one the inner border cannot span.
func (c *bordesTrazo) sides(pts []float64, segs int) []strokeSide {
	s := slices.Grow(c.l.sides[:0], segs)[:segs]
	c.l.sides = s
	for k := range s {
		s[k].dx, s[k].dy, s[k].ln = tramoTrazo(pts, k)
	}
	best, room, short := 0, 0.0, false
	for k := range s {
		b := &s[(k+1)%segs]
		way, cut, fits := c.turn(&s[k], b)
		short = short || !fits
		if way == 0 || !fits {
			continue
		}
		if r := min(s[k].ln, b.ln) - 2*cut; r > room {
			best, room = (k+1)%segs, r
		}
	}
	if short && best > 0 {
		rotate(pts, 2*best)
		rotate(s, best)
	}
	return s
}

// rotate moves s[n:] to the beginning without allocating.
func rotate[T any](s []T, n int) {
	slices.Reverse(s[:n])
	slices.Reverse(s[n:])
	slices.Reverse(s)
}

// innerRuns finds the inner border of the corners that are too near to one another. Corner k is the one from the segment k to the next; the last one
// of a closed line, where it begins, is left as it is.
func (c *bordesTrazo) innerRuns(pts []float64, s []strokeSide) []innerRun {
	l, corners := c.l, len(s)-1
	runs := l.runs[:0]
	l.inner = l.inner[:0]
	turn := func(k int) (way, cut float64, fits bool) {
		if k >= 0 && k < corners {
			return c.turn(&s[k], &s[k+1])
		}
		return c.turn(&s[corners], &s[0])
	}
	for k := 0; k < corners; k++ {
		way, _, fits := turn(k)
		if fits || way == 0 {
			continue
		}
		lo, hi := k, k
		grow := func() { // up to where the segments are long enough
			for hi+1 < corners {
				if w, _, fits := turn(hi + 1); fits || w != way {
					break
				}
				hi++
			}
		}
		grow()
		first, last, kept := lo, hi, len(runs)
		for hi-lo < maxInnerRun {
			before, after := 0.0, 0.0
			joined := kept > 0 && runs[kept-1].hi == lo-1 && runs[kept-1].way == way
			if joined {
				before = runs[kept-1].used
			} else if w, cut, fits := turn(lo - 1); w == way && fits {
				before = cut
			}
			next, cut, fits := turn(hi + 1)
			if next == way && fits {
				after = cut
			}
			from := len(l.inner)
			used, short := c.innerBorder(pts, s[lo:hi+2], lo, way, before, after)
			if short == 0 {
				runs = append(runs[:kept], innerRun{lo, hi, from, len(l.inner), way, used})
				last = hi
				break
			}
			l.inner = l.inner[:from]
			if short == -2 {
				break
			}
			if short > 0 && next == way && hi+1 < corners {
				hi++
				grow()
				continue
			}
			if short < 0 && joined {
				kept--
				lo = runs[kept].lo
				continue
			}
			if w, _, fits := turn(lo - 1); short < 0 && w == way && fits && lo > 0 {
				lo--
				continue
			}
			break
		}
		k = max(first, last)
	}
	l.runs = runs
	return runs
}

// innerBorder adds to Lineas.inner where the borders of some segments cross on the side they turn to, and says how much of the last one is taken off.
// Of the first one before is taken already, and after will be of the last. If one of them is too short for it, short is -1 or 1. The first
// segment is the one that begins at the point lo.
func (c *bordesTrazo) innerBorder(pts []float64, s []strokeSide, lo int, way, before, after float64) (used float64, short int) {
	type left struct {
		k    int
		from float64
		x, y float64 // a point of its border: the one next to its beginning
	}
	border := func(k int, from float64) left {
		j := 2 * (lo + k)
		return left{k, from, pts[j] - way*s[k].dy*c.hw, pts[j+1] + way*s[k].dx*c.hw}
	}
	var at [maxInnerRun + 2]left
	n := 1
	at[0] = border(0, before)
	for k := 1; k < len(s); k++ {
		if !((s[0].dx*s[k].dy-s[0].dy*s[k].dx)*way > 1e-9) {
			return 0, -2 // the run as a whole turns at least halfway around
		}
		b := border(k, 0)
		for {
			a := &at[n-1]
			p, q := &s[a.k], &s[k]
			cross := p.dx*q.dy - p.dy*q.dx
			if cross*way < 1e-9 { // half a turn or more
				return 0, -2
			}
			ex, ey := b.x-a.x, b.y-a.y
			if (ex*q.dy-ey*q.dx)/cross <= a.from { // nothing is left of a
				if n--; n == 0 {
					return 0, -1
				}
				continue
			}
			b.from = (ex*p.dy - ey*p.dx) / cross
			break
		}
		at[n] = b
		n++
	}
	b := &at[n-1]
	if !(b.from <= s[b.k].ln-after) {
		return 0, 1
	}
	// Even if the intersection fits, the tip of a box can protrude past
	// the next bevel when the path turns back. Allow room for the full
	// projection of the half-width at each end. The sine is largest at
	// the last turn up to 90 degrees, and bounded by one thereafter.
	first, last := s[0], s[len(s)-1]
	if first.ln < c.hw || last.ln < c.hw {
		need := c.hw
		if first.dx*last.dx+first.dy*last.dy > 0 {
			need *= way * (first.dx*last.dy - first.dy*last.dx)
		}
		if first.ln < need {
			return 0, -1
		}
		if last.ln < need {
			return 0, 1
		}
	}
	for _, a := range at[1:n] {
		c.l.inner = append(c.l.inner, a.x+a.from*s[a.k].dx, a.y+a.from*s[a.k].dy)
	}
	return b.from, 0
}
