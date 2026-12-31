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

// wake paints on a late canvas what it has recorded. From then on it is like any other.
func (c *Lienzo) wake() {
	if !c.late {
		return
	}
	c.sellar()
	cmds := c.grab.cmds
	c.late, c.grab, c.P = false, nil, tomarPix(4*c.R.W()*c.R.H(), true)
	for _, cmd := range cmds {
		if cmd.cola != nil {
			c.adoptarCola(cmd.cola)
		} else {
			c.directo(cmd.f)
		}
	}
}

// finish leaves in the pixels of c all that has been painted on it.
func (c *Lienzo) finish() {
	c.wake()
	c.vaciarCola()
}

// lighten wakes a late canvas whose recording takes more than its pixels would.
func (c *Lienzo) lighten() {
	if c.late && c.grab.peso > 16*c.R.W()*c.R.H() {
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
