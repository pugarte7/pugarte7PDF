package render

import "math"

// A turned image has soft edges. Where two of them meet, each covers a part of the pixels they share, and painting one
// over the other the background would still show there. The second one covers those pixels whole. (An image that is not
// turned is stretched to whole pixels instead: see ajustarPixeles.)

// tolSeam: how far apart, in pixels, two sides can be and still be the same one. Files round what they write.
const tolSeam = 1.0 / 8

// maxTurned: how many images back a neighbour is looked for. A row of tiles fits.
const maxTurned = 512

// turnedSides is where one fell: its corners in order, and which way round they go.
type turnedSides struct {
	box  Rect
	p    [4][2]float64
	sign float64
}

// lastTurned are the last ones painted on a canvas.
type lastTurned struct {
	l    []turnedSides
	next int
}

func (t *lastTurned) add(u turnedSides) {
	if len(t.l) < maxTurned {
		t.l = append(t.l, u)
		return
	}
	t.l[t.next] = u
	t.next = (t.next + 1) % maxTurned
}

func newTurnedSides(m Matriz) turnedSides {
	u := turnedSides{box: Rect{0, 0, 1, 1}.Transformar(m), sign: math.Copysign(1, m.Det())}
	u.p = [4][2]float64{{m[4], m[5]}, {m[4] + m[0], m[5] + m[1]}, {m[4] + m[0] + m[2], m[5] + m[1] + m[3]}, {m[4] + m[2], m[5] + m[3]}}
	return u
}

// meets tells if the side k of n, or a stretch of it, is a side of u with u on the other hand, or the other way round.
func (n *turnedSides) meets(k int, u *turnedSides) bool {
	a, b := n.p[k], n.p[(k+1)%4]
	dx, dy := b[0]-a[0], b[1]-a[1]
	l := math.Hypot(dx, dy)
	if !(l > 0) {
		return false
	}
	dx, dy = dx/l, dy/l
	for j := range u.p {
		c, d := u.p[j], u.p[(j+1)%4]
		s, t := (c[0]-a[0])*dx+(c[1]-a[1])*dy, (d[0]-a[0])*dx+(d[1]-a[1])*dy
		if (s-t)*n.sign*u.sign <= 0 {
			continue // both on the same hand, or square to it
		}
		from, to := max(0, min(s, t)), min(l, max(s, t))
		if to-from < min(1, l/2) || to-from < min(l, math.Abs(s-t))-2*tolSeam {
			continue // the pieces of a picture share a whole side of one of them
		}
		// How far the other side is from this one at both ends of the stretch.
		p, q := (c[1]-a[1])*dx-(c[0]-a[0])*dy, (d[1]-a[1])*dx-(d[0]-a[0])*dy
		at := func(x float64) float64 { return p + (q-p)*(x-s)/(t-s) }
		if math.Abs(at(from)) <= tolSeam && math.Abs(at(to)) <= tolSeam {
			return true
		}
	}
	return false
}

// coverSeams gives m, where an opaque image is about to be painted, with the sides it shares with earlier ones moved out
// until they cover every pixel the other one covers in part.
func (it *Interprete) coverSeams(m Matriz) Matriz {
	turned := (m[1] != 0 || m[2] != 0) && (m[0] != 0 || m[3] != 0)
	if !turned || it.enGlifo || it.gs.AlfaR < 1 || it.gs.Modo != FNormal {
		return m
	}
	n := newTurnedSides(m)
	c := it.dest
	if c.turned == nil {
		c.turned = &lastTurned{}
	}
	var meets [4]bool
	for i := range c.turned.l {
		u := &c.turned.l[i]
		if u.box.X0 > n.box.X1+1 || u.box.X1 < n.box.X0-1 || u.box.Y0 > n.box.Y1+1 || u.box.Y1 < n.box.Y0-1 {
			continue
		}
		for k := range meets {
			meets[k] = meets[k] || n.meets(k, u)
		}
	}
	c.turned.add(n)
	// In units of the image: a side moves the width of a pixel seen along it.
	out := func(k int) float64 {
		dx, dy := n.p[(k+1)%4][0]-n.p[k][0], n.p[(k+1)%4][1]-n.p[k][1]
		if !meets[k] {
			return 0
		}
		return (math.Abs(dx) + math.Abs(dy)) * (1 + tolSeam) / math.Abs(m.Det())
	}
	x0, x1, y0, y1 := -out(3), 1+out(1), -out(0), 1+out(2)
	return Matriz{x1 - x0, 0, 0, y1 - y0, x0, y0}.Mul(m)
}
