package render

import (
	"math"
	"math/big"
	"math/rand"
	"testing"

	"pugarte7pdf/pdf"
)

// recordingFunction keeps the points where it is evaluated.
type recordingFunction struct{ at *[][2]float64 }

func (f recordingFunction) NumSalidas() int { return 1 }
func (f recordingFunction) Eval(in, out []float64) {
	*f.at = append(*f.at, [2]float64{in[0], in[1]})
	out[0] = 0
}

// The points where a function-based shading is evaluated are those of the centres of the pixels, but for the rounding of the coordinates of
// the page: with a function that amplifies any error, one more is another drawing.
func TestFunctionShadingPoints(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	rat := func(v float64) *big.Rat { return new(big.Rat).SetFloat64(v) }
	for n := range 400 {
		size, page := 200+r.Intn(1200), float64(100+r.Intn(1400))
		k := float64(size) / page
		ctm := Matriz{k, 0, 0, -k, 0, float64(size)}
		if n%2 == 1 { // /Rotate 90
			ctm = Matriz{0, k, k, 0, 0, 0}
		}
		a := math.Round(1e8*(50+r.Float64()*900)) / 1e8
		m := []any{a, 0.0, 0.0, -a, math.Round(1e6*page*r.Float64()) / 1e6, math.Round(1e6*page*r.Float64()) / 1e6}
		if n%4 >= 2 {
			m[0], m[1], m[2], m[3] = 0.0, a, a, 0.0
		}
		var at [][2]float64
		it := &Interprete{doc: &pdf.Doc{}}
		s := it.fuenteSombreadoEn(&Sombreado{Tipo: 1, F: recordingFunction{&at}, Esp: esGray{}, Dict: pdf.Dict{
			"Domain": pdf.Array{-1e6, 1e6, -1e6, 1e6}, "Matrix": pdf.Array(m)}}, ctm, 1).(*fuenteFuncion)
		x, y := r.Intn(size), r.Intn(size)
		s.Fila(y, x, x+1, make([]float32, 4))
		// In the page, exactly: the size of the page over the pixels is a quotient.
		px := new(big.Rat).Mul(rat(float64(x)+0.5), big.NewRat(int64(page), int64(size)))
		py := new(big.Rat).Mul(rat(float64(size)-float64(y)-0.5), big.NewRat(int64(page), int64(size)))
		if n%2 == 1 {
			px, py = new(big.Rat).Mul(rat(float64(y)+0.5), big.NewRat(int64(page), int64(size))),
				new(big.Rat).Mul(rat(float64(x)+0.5), big.NewRat(int64(page), int64(size)))
		}
		px.Sub(px, rat(m[4].(float64)))
		py.Sub(py, rat(m[5].(float64)))
		u, v := px.Quo(px, rat(a)), py.Quo(py, rat(-a))
		if n%4 >= 2 {
			u, v = v.Neg(v), u
		}
		// One rounding of the page's coordinate, one of the difference with the origin, and those of the scale.
		ulp := math.Nextafter(page, 1e9) - page
		for i, want := range []*big.Rat{u, v} {
			w, _ := want.Float64()
			d, _ := new(big.Rat).Sub(rat(at[0][i]), want).Float64()
			if limit := 1.01*ulp/a + 2.3e-16*math.Abs(w); math.Abs(d) > limit {
				t.Errorf("case %d, %d px of %v, coordinate %d: off by %.2g, more than %.2g", n, size, page, i, d, limit)
			}
		}
	}
}

func TestFraction(t *testing.T) {
	for _, c := range [][3]float64{{0.992, 124, 125}, {-1.008, -126, 125}, {1, 1, 1}, {0.5, 1, 2}, {1000. / 612, 250, 153}, {1.0 / 3, 1, 3}, {41, 41, 1}} {
		if p, q, ok := fraction(c[0]); !ok || p != c[1] || q != c[2] {
			t.Errorf("%v: %v/%v %v", c[0], p, q, ok)
		}
	}
	for _, v := range []float64{math.Pi, math.Sqrt2, 0, 1e9, 1e-9, math.Inf(1), math.NaN()} {
		if p, q, ok := fraction(v); ok {
			t.Errorf("%v is not %v/%v", v, p, q)
		}
	}
}
