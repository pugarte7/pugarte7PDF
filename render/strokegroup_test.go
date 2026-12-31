package render

import "testing"

// near says whether two colours are at most tol levels apart.
func near(a, b [3]int, tol int) bool {
	for k := range a {
		if d := a[k] - b[k]; d < -tol || d > tol {
			return false
		}
	}
	return true
}

// A fill and its stroke are one object: where the stroke covers half of a pixel, what shows in the other half is the fill, and under the
// stroke there is only the backdrop (11.7.4.4).
func TestFillAndStrokeAsOneObject(t *testing.T) {
	const page = "1 .8 .6 rg 0 0 1000 1000 re f "
	back, fill, stroke := [3]float64{1, .8, .6}, [3]float64{.2, .4, .8}, [3]float64{.6, .2, .4}
	const paints = ".2 .4 .8 rg .6 .2 .4 RG "
	for _, c := range []struct {
		name, content string
		x, y          int
		half          float64 // of the pixel that the stroke covers
		alpha         float64
		multiply      bool
	}{
		// Dashes far finer than a pixel cover half of it.
		{"dashes, Multiply", "/M gs " + paints + "400 w [.02 .02] 0 d 100 100 800 800 re B", 500, 200, .5, 1, true},
		{"dashes, opacity", "/H gs " + paints + "400 w [.02 .02] 0 d 100 100 800 800 re B", 500, 200, .5, .5, false},
		// The inner edge of the stroke in the middle of a pixel, which are 10 x 10.
		{"edge, Multiply", "/M gs " + paints + "110 w 150 150 700 700 re B", 200, 500, .5, 1, true},
		{"edge, opacity", "/H gs " + paints + "110 w 150 150 700 700 re B", 200, 500, .5, .5, false},
		{"edge, Multiply, letter", "/M gs " + paints + "110 w 2 Tr BT /F1 700 Tf 150 150 Td (A) Tj ET", 200, 500, .5, 1, true},
		{"edge, opacity, letter", "/H gs " + paints + "110 w 2 Tr BT /F1 700 Tf 150 150 Td (A) Tj ET", 200, 500, .5, .5, false},
		{"inside, Multiply", "/M gs " + paints + "110 w 150 150 700 700 re B", 500, 500, 0, 1, true},
		{"under the stroke, Multiply", "/M gs " + paints + "110 w 150 150 700 700 re B", 170, 500, 1, 1, true},
	} {
		d, p := knockoutDoc(t, page+c.content)
		var want [3]int
		for k := range want {
			f, s := fill[k], stroke[k]
			if c.multiply {
				f, s = f*back[k], s*back[k]
			}
			f, s = back[k]*(1-c.alpha)+f*c.alpha, back[k]*(1-c.alpha)+s*c.alpha
			want[k] = int(255*(f*(1-c.half)+s*c.half) + .5)
		}
		if got := boxPage(t, d, p)(c.x, c.y); !near(got, want, 3) {
			t.Errorf("%s: %v, want %v", c.name, got, want)
		}
	}
}

// When a page has painted too much in groups, the stroke only takes its part of the fill away: less exact, and no copies.
func TestFillAndStrokeWithoutWorkLeft(t *testing.T) {
	d, p := knockoutDoc(t, "/M gs .5 g .5 G 100 w 200 200 600 600 re B")
	for _, spent := range []int64{0, maxTrabajo} {
		c := NuevasCaches()
		l := NuevoLienzo(IRect{0, 0, 100, 100})
		it := nuevoInterprete(d, l, Matriz{.1, 0, 0, .1, 0, 0}, nil, p.Recursos, c, l.R)
		if it.trabajo == nil {
			it.trabajo = &trabajoPagina{}
		}
		it.trabajo.gastado.Store(spent)
		it.gs.Modo = FMultiply
		if got := it.trazoEnGrupo(l.R); got != (spent == 0) {
			t.Errorf("with %d spent: in a group %v", spent, got)
		}
	}
}
