package render

import "math"

// Pixels that touching cells share, when they are drawn in place.
//
// Each cell is clipped on its own, so what is behind shows a little in the pixels that the border of two of them crosses, and of a line on the
// border each cell leaves there more or less than its half. Those pixels are taken from two strips drawn apart and finer, one along each of
// the borders: in them the border falls between two texels, and the clip cuts none.

// joint is one of those pixels, and what has to be in it once the cells are painted.
type joint struct {
	pix int
	v   [4]float32
}

const (
	jointScale = 4 // texels for each pixel in a strip, and samples for each side of a pixel
	maxStrip   = 1 << 16
)

func (c *Lienzo) putJoints(js []joint) {
	if len(js) == 0 {
		return
	}
	c.finish()
	c.ultimo, c.pieces = nil, nil
	for _, j := range js {
		copy(c.P[j.pix:], j.v[:])
	}
}

// joints gives the pixels of zone crossed by the borders of the cells of p. The cells touch, and one of them is cell.
func (it *Interprete) joints(p *Patron, col *Color, pt int, dest *Lienzo, zone IRect, cell Rect) []joint {
	D := p.M.Mul(p.Base)
	inv, ok := D.Inversa()
	if !ok {
		return nil
	}
	// At the edge of the page there is no other cell to see.
	zone = zone.Interseca(dest.R).Interseca(IRect{it.pagina.X0 + 1, it.pagina.Y0 + 1, it.pagina.X1 - 1, it.pagina.Y1 - 1})
	var (
		js     []joint
		strips [2]*tesela
		start  = [2]float64{cell.X0, cell.Y0}
		size   = [2]float64{cell.X1 - cell.X0, cell.Y1 - cell.Y0}
		px     = [2]float64{math.Hypot(D[0], D[1]), math.Hypot(D[2], D[3])} // pixels for each unit
		// What the two coordinates of the pattern grow to the next pixel and to the next row, and between the middle of a pixel and its corners.
		dx, dy = [2]float64{inv[0], inv[1]}, [2]float64{inv[2], inv[3]}
		half   = [2]float64{(math.Abs(dx[0]) + math.Abs(dy[0])) / 2, (math.Abs(dx[1]) + math.Abs(dy[1])) / 2}
	)
	// The coordinates of the middle of a pixel, from the first corner of cell.
	middle := func(x, y int) (c [2]float64) {
		c[0], c[1] = inv.Aplicar(float64(x)+.5, float64(y)+.5)
		return [2]float64{c[0] - start[0], c[1] - start[1]}
	}
	// The border across the pixel whose middle is at c, and whether there is one. Less than a hundredth of the pixel does not count.
	crossed := func(c [2]float64, axis int) (float64, bool) {
		k := math.Round(c[axis]/size[axis]) * size[axis]
		return k, math.Abs(c[axis]-k) < .98*half[axis]
	}
	add := func(axis, x, y int) {
		c := middle(x, y)
		k, ok := crossed(c, axis)
		if !ok {
			return
		}
		if axis == 1 {
			if _, done := crossed(c, 0); done {
				return
			}
		}
		if strips[axis] == nil {
			if !it.spare(2 * int64(len(it.c.contenido(it.doc, p.St)))) {
				return
			}
			strips[axis] = it.borderStrip(p, col, pt, cell, axis, px, half[axis])
		}
		s, along := strips[axis], 1-axis
		// Texels for each unit, and where the pixel begins.
		var q, o [2]float64
		length := [2]int{s.w, s.h}
		q[axis], q[along] = jointScale*px[axis], float64(length[along])/size[along]
		o[axis] = (c[axis]-k)*q[axis] + float64(length[axis])/2
		o[along] = (c[along] - math.Floor(c[along]/size[along])*size[along]) * q[along]
		var du, dv [2]float64 // to the next sample of a row and of a column
		for i := range 2 {
			du[i], dv[i] = dx[i]*q[i]/jointScale, dy[i]*q[i]/jointScale
			o[i] -= (jointScale-1)/2.*(du[i]+dv[i]) + .5
		}
		read := func(t *tesela) [4]float32 {
			return t.muestraTesela(o[0], o[1], du[0], du[1], dv[0], dv[1], jointScale)
		}
		pix := 4 * ((y-dest.R.Y0)*dest.R.W() + x - dest.R.X0)
		v := read(s)
		var back [4]float32
		if !dest.late { // on that one there is nothing yet
			copy(back[:], dest.P[pix:])
		}
		if s.sobre[0] != nil {
			black, white := read(s.sobre[0]), read(s.sobre[1])
			for i := range 3 {
				v[i] += back[3]*(black[i]-v[i]) + back[i]*(white[i]-black[i])
			}
		} else {
			for i := range 3 {
				v[i] += back[i] * (1 - v[3])
			}
		}
		v[3] += back[3] * (1 - v[3])
		js = append(js, joint{pix, v})
	}
	for y := zone.Y0; y < zone.Y1; y++ {
		first := middle(zone.X0, y)
		for axis := range 2 {
			a, b := first[axis], first[axis]+dx[axis]*float64(zone.W()-1)
			for k := math.Ceil((min(a, b) - half[axis]) / size[axis]); k*size[axis] <= max(a, b)+half[axis]; k++ {
				x0, x1 := 0., float64(zone.W()-1)
				if dx[axis] != 0 {
					u, v := (k*size[axis]-half[axis]-a)/dx[axis], (k*size[axis]+half[axis]-a)/dx[axis]
					x0, x1 = max(x0, math.Floor(min(u, v))), min(x1, math.Ceil(max(u, v)))
				}
				for x := x0; x <= x1; x++ {
					add(axis, zone.X0+int(x), y)
				}
			}
		}
	}
	return js
}

// borderStrip draws what there is on both sides of the border of cell where the coordinate axis is constant, up to half, and all along it.
func (it *Interprete) borderStrip(p *Patron, col *Color, pt int, cell Rect, axis int, px [2]float64, half float64) *tesela {
	size := [2]float64{cell.X1 - cell.X0, cell.Y1 - cell.Y0}
	along := 1 - axis
	var n [2]int
	var T Matriz
	side := int(math.Ceil(2*half*px[axis]*jointScale)) + 2
	n[axis] = 2 * side
	n[along] = int(min(math.Ceil(size[along]*px[along]*jointScale), maxStrip))
	q := [2]float64{}
	q[axis], q[along] = jointScale*px[axis], float64(n[along])/size[along]
	T = Matriz{q[0], 0, 0, q[1], -cell.X0 * q[0], -cell.Y0 * q[1]}
	T[4+axis] += float64(side)
	k, _ := it.claveTesela(p, col)
	k.borde = int8(1 + axis)
	return copiaBandas(it, it.c.teselas, k, func() *tesela {
		contenido := it.c.contenido(it.doc, p.St)
		return it.variantes(p, n[0], n[1], func(l *Lienzo) {
			for i := -1.; i <= 0; i++ {
				m := Identidad
				m[4+axis] = i * size[axis]
				h := it.celda(p, col, pt, l, m.Mul(T), nil)
				h.inTile(p, T)
				h.enCopia, h.soloAlfa, h.velado = true, false, false
				h.recortarCaja([]float64{cell.X0, cell.Y0, cell.X1, cell.Y1})
				h.Ejecutar(contenido)
			}
		})
	}, func(t *tesela) { it.c.marcar(&t.usada) })
}
