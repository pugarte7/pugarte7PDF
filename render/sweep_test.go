package render

import (
	"math"
	"testing"
)

// The two y coordinates that nearly coincide will be swept as one. At
// that height a nearly horizontal edge can still be several pixels from
// its endpoint. Its successor must start at its own x, in the right order.
func TestSteepEdgeAtSharedHeight(t *testing.T) {
	shape := []float64{10, 0, 10, .499, 40, .5002, 40, 1, 50, 1, 50, 0}
	mark := []float64{45, .5, 45, 1, 47, 1, 47, .5}
	for _, evenOdd := range []bool{false, true} {
		l := NuevasLineas()
		for _, p := range [][]float64{shape, mark, mark} {
			poligono(l, Identidad, p)
		}
		l.mirar = true
		c := Rasterizar(l, IRect{0, 0, 60, 1}, evenOdd).entera()
		for x := 11; x < 39; x++ {
			if got := c.A[x-c.R.X0]; math.Abs(float64(got)-.5) > .002 {
				t.Errorf("evenOdd=%t at x=%d: got %g, want half covered", evenOdd, x, got)
				break
			}
		}
	}
}

// There is no vertex inside the second row, yet two diagonals cross there.
// Opposite windings can then cover the same pixel in different parts of the
// row. Their areas must be added, even if they look separate at each height.
func TestOppositeWindingsAcrossACrossing(t *testing.T) {
	p := []float64{16, 1, 25, 0, 22, 3, 21, .5, 14, 3, 23, 5}
	for _, evenOdd := range []bool{false, true} {
		l := NuevasLineas()
		poligono(l, Identidad, p)
		l.mirar = true
		c := Rasterizar(l, IRect{0, 0, 30, 6}, evenOdd).entera()
		want := coverageOf([][]float64{p}, evenOdd, 256)
		for i, got := range c.A {
			x, y := c.R.X0+i%c.R.W(), c.R.Y0+i/c.R.W()
			if w := want[y*100+x]; math.Abs(float64(got)-w) > .005 {
				t.Errorf("evenOdd=%t at (%d,%d): coverage %g, want %g", evenOdd, x, y, got, w)
			}
		}
	}
}

// A start just beyond the merge tolerance must either get a separate cut
// or be picked up by the previous one. Rounding just the cuts to float32
// would leave the second rectangle waiting until the row is over.
func TestCloseRowStarts(t *testing.T) {
	l := NuevasLineas()
	box := func(x, y float64) { poligono(l, Identidad, []float64{x, y, x + 2, y, x + 2, 1, x, 1}) }
	box(1, .25)
	box(1, .25)
	top := math.Nextafter(.25+sameY, 1)
	box(6, top)
	l.mirar = true
	c := Rasterizar(l, IRect{0, 0, 10, 1}, false).entera()
	if got := c.A[6-c.R.X0]; math.Abs(float64(got)-(1-top)) > .00001 {
		t.Errorf("second rectangle covers %g, want %g", got, 1-top)
	}
}
