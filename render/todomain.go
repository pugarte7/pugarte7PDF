package render

import "math"

// toDomain takes points of the canvas to the domain of a function-based shading. The function may amplify the last bit of its variables
// (a fractal does), so the two matrices are undone one after the other, each with as few roundings as possible. The inverse of their
// product adds up the errors of all its coefficients.
type toDomain struct {
	page     Matriz // canvas to the space of the shading
	num, den [2]float64
	exact    bool // the scales of page are the quotients num/den
	swapped  bool // x comes from y and y from x
	x0, y0   float64
	domain   Matriz // the inverse of /Matrix, without its translation
}

func newToDomain(matrix, ctm Matriz) *toDomain {
	page, ok := inverseOnce(ctm)
	if !ok {
		return nil
	}
	t := &toDomain{page: page, x0: matrix[4], y0: matrix[5]}
	matrix[4], matrix[5] = 0, 0
	if t.domain, ok = inverseOnce(matrix); !ok {
		return nil
	}
	i, j := 0, 3 // where the scale of each axis is
	if ctm[0] == 0 && ctm[3] == 0 {
		t.swapped, i, j = true, 1, 2
	} else if ctm[1] != 0 || ctm[2] != 0 {
		return t
	}
	n0, d0, ok0 := fraction(ctm[i])
	n1, d1, ok1 := fraction(ctm[j])
	if ok0 && ok1 {
		t.exact, t.num, t.den = true, [2]float64{d0, d1}, [2]float64{n0, n1}
		k, l := ctm[4], ctm[5]
		if t.swapped {
			k, l = l, k
		}
		t.page[4], t.page[5] = -k*d0/n0, -l*d1/n1
	}
	return t
}

func (t *toDomain) apply(x, y float64) (float64, float64) {
	if t.exact {
		if t.swapped {
			x, y = y, x
		}
		x, y = x*t.num[0]/t.den[0]+t.page[4], y*t.num[1]/t.den[1]+t.page[5]
	} else {
		x, y = t.page.Aplicar(x, y)
	}
	return t.domain.Vector(x-t.x0, y-t.y0)
}

// inverseOnce is the inverse of m. If m keeps the directions of the axes or swaps them, every coefficient is rounded only once.
func inverseOnce(m Matriz) (Matriz, bool) {
	inv, ok := m.Inversa()
	switch {
	case !ok:
	case m[1] == 0 && m[2] == 0:
		inv = Matriz{1 / m[0], 0, 0, 1 / m[3], -m[4] / m[0], -m[5] / m[3]}
	case m[0] == 0 && m[3] == 0:
		inv = Matriz{0, 1 / m[2], 1 / m[1], 0, -m[5] / m[1], -m[4] / m[2]}
	}
	return inv, ok
}

// fraction finds the quotient of two integers that v is the rounding of: a scale is often a number of pixels over a length of the page, or
// a number with a few decimals. They are small, so that they can multiply a coordinate without rounding it.
func fraction(v float64) (num, den float64, ok bool) {
	const limit = 1 << 20
	x := math.Abs(v)
	p0, q0, p, q := 0.0, 1.0, 1.0, 0.0
	for r := x; ; {
		a := math.Floor(r)
		p0, q0, p, q = p, q, a*p+p0, a*q+q0
		if !(p < limit && q < limit) {
			return 0, 0, false
		}
		if p > 0 && p/q == x {
			return math.Copysign(p, v), q, true
		}
		r = 1 / (r - a)
	}
}
