package render

import (
	"math"
	"testing"
)

// A short diagonal can disappear from the inner border. If the next corner
// turns back too early, though, the tip of the first segment still sticks out
// past the bevel. Compare both directions with the union of the actual boxes
// and bevel triangles, independently of the stroker.
func TestInnerBorderAtShortTurns(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   []float64
		simple bool
	}{
		{"cut across two turns", []float64{10, 30, 40, 30, 40.1, 30.1, 40.1, 60, 10, 60}, true},
		{"bevel after a short side", []float64{10, 30, 40, 30, 41, 29.25, 42, 55, 10, 55}, false},
		{"turn back", []float64{10, 30, 40, 30, 40.5, 30.5, 40.5, 31, 40, 31.5, 10, 31.5}, false},
	} {
		for _, path := range [][]float64{tc.path, reversed(tc.path)} {
			var tr Trazado
			tr.Mover(path[0], path[1])
			for i := 2; i < len(path); i += 2 {
				tr.Linea(path[i], path[i+1])
			}
			tr.Cerrar()
			const width = 7
			l := NuevasLineas()
			Trazar(&tr, Identidad, Estilo{Ancho: width, Join: 2}, l)
			if tc.simple && l.pisa {
				t.Errorf("%s: unnecessary loops on the inside", tc.name)
			}
			c := Rasterizar(l, IRect{0, 0, 100, 100}, false).entera()
			want := coverageOf(strokeOf(path, true, width), false, 128)
			worst, at := 0., 0
			for i, w := range want {
				x, y, got := i%100, i/100, 0.
				if x >= c.R.X0 && x < c.R.X1 && y >= c.R.Y0 && y < c.R.Y1 {
					got = float64(c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0])
				}
				if d := math.Abs(w - got); d > worst {
					worst, at = d, i
				}
			}
			if worst > .01 {
				t.Errorf("%s: coverage error %.4f at (%d,%d)", tc.name, worst, at%100, at/100)
			}
		}
	}
}
