package render

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"pugarte7pdf/pdf"
)

// Row by row, clip and mask let through the same as their whole coverages multiplied.
func TestPointFilter(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	page := IRect{8, 12, 8 + 72, 12 + 48}
	for i := range 400 {
		l := NuevoLienzo(page)
		it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, nil, NuevasCaches(), page)
		c := ""
		for range r.IntN(3) {
			x, y := float64(page.X0)+80*r.Float64()-4, float64(page.Y0)+50*r.Float64()-4
			if r.IntN(4) == 0 { // a sliver
				c += fmt.Sprintf("%f %f %f %f re W n ", x, y, .3*r.Float64(), 50*r.Float64())
				continue
			}
			for k := range 3 + r.IntN(5) {
				c += fmt.Sprintf("%f %f %s ", float64(page.X0)+80*r.Float64()-4, float64(page.Y0)+56*r.Float64()-4, [2]string{"m", "l"}[min(k, 1)])
			}
			c += [2]string{"W n ", "W* n "}[r.IntN(2)]
		}
		it.Ejecutar([]byte(c))
		var mask *Cobertura
		if r.IntN(3) > 0 {
			few := &Cobertura{R: IRect{0, 0, 18, 12}, A: make([]float32, 18*12)}
			for i := range few.A {
				few.A[i] = [3]float32{0, 1, r.Float32()}[r.IntN(3)]
			}
			mask = &Cobertura{R: page, poca: few}
		}
		it.gs.Mascara = mask
		f := it.filtroPuntos()
		zone := f.en(it.limite().Interseca(IRect{page.X0 + r.IntN(9), page.Y0 + r.IntN(9), page.X1 - r.IntN(9), page.Y1 - r.IntN(9)}))
		if zone.Vacio() {
			continue
		}
		rows := f.filas()
		got := make([][]float32, zone.H())
		for y := range got {
			got[y] = make([]float32, zone.W())
			mk, a, b := rows.fila(zone.Y0 + y)
			if a < b {
				copy(got[y][a:b], mk[a:b])
			}
		}
		rows.soltar()
		want := it.mascaraConRecorte()
		for y := range got {
			for x, v := range got[y] {
				w := float32(1)
				if want != nil {
					w = 0
					if px, py := zone.X0+x, zone.Y0+y; px >= want.R.X0 && px < want.R.X1 && py >= want.R.Y0 && py < want.R.Y1 {
						w = want.A[(py-want.R.Y0)*want.R.W()+px-want.R.X0]
					}
				}
				if math.Abs(float64(v-w)) > 1e-5 {
					t.Fatalf("case %d, %q, mask %v: %v at %d,%d and the whole coverage gives %v", i, c, mask != nil, v, x, y, w)
				}
			}
		}
	}
}
