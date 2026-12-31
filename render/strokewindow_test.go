package render

import (
	"math/rand"
	"testing"
)

// Drawn point by point, or in strips, the pieces of a stroke that fall outside the window are left out: what is inside has to come out the
// same as with all of them, whichever pieces are missing.
func TestStrokeInAWindow(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	const side = 60
	for i := range 3000 {
		var tr Trazado
		c := func() float64 { return r.Float64()*(2*side) - side/2 }
		tr.Mover(c(), c())
		for range 1 + r.Intn(6) {
			if r.Intn(4) == 0 {
				tr.Curva(c(), c(), c(), c(), c(), c())
			} else {
				tr.Linea(c(), c())
			}
		}
		closed := r.Intn(3) > 0
		if closed {
			tr.Cerrar()
		}
		e := Estilo{Ancho: 1 + 6*r.Float64(), Cap: r.Intn(3), Join: r.Intn(3), Inglete: 1 + 9*r.Float64(), fino: 1}
		all := IRect{0, 0, side, side}
		draw := func(lim IRect) *Cobertura { return cubreTrazo(&tr, Identidad, e, NuevasLineas(), lim) }
		at := func(c *Cobertura, x, y int) float32 {
			if c == nil || x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
				return 0
			}
			return c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0]
		}
		whole := draw(all)
		e.fino = 2
		w := IRect{r.Intn(side), r.Intn(side), 0, 0}
		w.X1, w.Y1 = min(side, w.X0+1+r.Intn(20)), min(side, w.Y0+1+r.Intn(20))
		piece := draw(w)
	window:
		for y := w.Y0; y < w.Y1; y++ {
			for x := w.X0; x < w.X1; x++ {
				if a, b := at(whole, x, y), at(piece, x, y); a-b > .05 || b-a > .05 { // where edges cross, each row is only nearly right
					t.Errorf("path %d, closed %v, join %d, window %v: %.2f at (%d, %d), should be %.2f", i, closed, e.Join, w, b, x, y, a)
					break window
				}
			}
		}
	}
}
