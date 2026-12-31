package render

// Canvases that take their memory late.
//
// The cells of a tiling can be painted with another tiling, and those with another, for hundreds of levels. If the canvas of each level were
// there while the ones inside are drawn, they would take gigabytes. So with lateDepth contents one inside another, what is painted on it is
// recorded, as in interpar.go, and painted when the cell is over: by then the ones inside are made.
var lateDepth = 5

// cellCanvas gives a canvas for the cells of a tiling. It has to be finished before its pixels are read.
func (it *Interprete) cellCanvas(r IRect) *Lienzo {
	if it.prof < lateDepth {
		return NuevoLienzo(r)
	}
	return &Lienzo{R: r, late: true, grab: &grabacion{}}
}

// Groups and masks may have the box of the page and paint very little. Their canvas is also late, until it is known which part of it is enough,
// if it has at least minFitted pixels and what is painted on it does not take more than maxRecorded bytes.
var minFitted = 1 << 15

const maxRecorded = 1 << 18

// fittedCanvas gives a canvas for a group or a mask. It starts transparent, or with what start puts in it.
func (it *Interprete) fittedCanvas(r IRect, start func(c *Lienzo)) *Lienzo {
	l := &Lienzo{R: r, late: true, fitted: true, start: start, grab: &grabacion{}}
	if it.puntos > 0 || r.W()*r.H() < minFitted {
		l.wake()
	}
	return l
}

// reach gives the pixels of c that may have been painted.
func (c *Lienzo) reach() IRect {
	if !c.late {
		return c.R
	}
	c.sellar()
	var r IRect
	for _, cmd := range c.grab.cmds {
		r = r.Une(cmd.r)
		if cmd.cola != nil {
			for i := range cmd.cola.elems {
				r = r.Une(cmd.cola.elems[i].r.rect())
			}
		}
	}
	return c.R.Interseca(r)
}

// fit is finish for them: it leaves the canvas with only those pixels.
func (c *Lienzo) fit() { c.fitTo(c.reach()) }

func (c *Lienzo) fitTo(r IRect) {
	if c.late {
		c.R = r
	}
	c.finish()
}

// wake paints on a late canvas what it has recorded. From then on it is like any other.
func (c *Lienzo) wake() {
	if !c.late {
		return
	}
	c.sellar()
	cmds := c.grab.cmds
	c.late, c.fitted, c.grab, c.P = false, false, nil, tomarPix(4*c.R.W()*c.R.H(), c.start == nil)
	if c.start != nil {
		c.start(c)
		c.start = nil
	}
	for _, cmd := range cmds {
		if cmd.cola != nil {
			c.adoptarCola(cmd.cola)
		} else {
			c.directo(cmd.r, cmd.f)
		}
	}
}

// finish leaves in the pixels of c all that has been painted on it.
func (c *Lienzo) finish() {
	c.wake()
	c.vaciarCola()
}

// lighten wakes a late canvas whose recording, with n bytes more, is not worth it: it would take more than its pixels.
func (c *Lienzo) lighten(n int) {
	if c.late && (c.grab.peso > 16*c.R.W()*c.R.H() || c.fitted && c.grab.peso+n > maxRecorded) {
		c.wake()
	}
}

// makeTile draws the cell of a tiling as soon as it is chosen as a colour, deep inside others. When it is used, the coverage of what is painted
// with it would be waiting at each level.
func (it *Interprete) makeTile(col *Color) {
	p := col.Patron
	if p == nil || p.Tipo != 1 || it.prof < lateDepth || it.soloEstado || it.oculto > 0 {
		return
	}
	D := p.M.Mul(p.Base)
	if sx, sy := it.medidaCelda(p, D); !celdaDirecta(D, sx, sy) {
		it.fuentePatron(p, col, IRect{})
	}
}
