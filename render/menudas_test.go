package render

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"testing"
)

// Muchas marcas del mismo color que se pisan tapan lo que su unión, y no más.
func TestMenudasUnion(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	negro, rojo := Color{}, Color{r: 1}
	pinta := func(it *Interprete, x, y, d float64, c *Color) {
		if !it.pintarDiminuto([]float64{x, y, x + d, y, x + d, y + d, x, y + d}, c, 1) {
			t.Fatal("no se pinta")
		}
	}
	for _, borde := range []float64{5.125, 5.5, 5.875} {
		a := NuevoLienzo(IRect{0, 0, 12, 12})
		a.Llenar(1, 1, 1)
		it := Interprete{dest: a}
		for range 40000 {
			d := 0.3
			pinta(&it, 1+r.Float64()*(borde-1-d), 1+r.Float64()*(9-d), d, &negro)
		}
		a.vaciarCola()
		for y := 2; y < 9; y++ {
			f := a.P[4*12*y:]
			if v := 1 - float64(f[4*5]); math.Abs(v-(borde-5)) > 0.07 {
				t.Errorf("borde en %v: tapa %.3f", borde, v)
			}
			if f[4*3] != 0 || f[4*6] != 1 {
				t.Errorf("borde en %v: %v dentro y %v fuera", borde, f[4*3], f[4*6])
			}
		}
	}
	// Otro color encima tapa lo suyo, y el primero otra vez encima vuelve a contar entero.
	a := NuevoLienzo(IRect{0, 0, 4, 4})
	a.Llenar(1, 1, 1)
	it := Interprete{dest: a}
	pinta(&it, 1, 1, 0.5, &negro)
	pinta(&it, 1, 1, 0.5, &rojo)
	pinta(&it, 1, 1, 0.5, &negro)
	a.vaciarCola()
	if v := a.P[4*5+1]; math.Abs(float64(v)-0.75*0.75*0.75) > 1e-3 {
		t.Errorf("tres colores alternados dejan %v", v)
	}
}

// Las rayas de un rayado muy fino, cada una con su f, oscurecen lo mismo que todas en un trazado, también si van al paso de una rejilla.
func TestRayadoFinoRayaARaya(t *testing.T) {
	for _, c := range [][3]float64{{0.0075, 0.11, 0.125}, {0.07, 0.05, 0.125}, {0.01, 0.02, 0.0625}, {0.07, 0.06, 0.25}, {0.063, 0.3, 0.5}} {
		var b bytes.Buffer
		for y := 20.0; y < 30; y += 0.5 {
			for x := 20 + c[0]; x < 30; x += c[2] {
				fmt.Fprintf(&b, "%g %g %g .5 re f %g %g .5 %g re f\n", x, y, c[1], y+30, x, c[1])
			}
		}
		l := pintar30(b.Bytes(), nil)
		want := float32(c[1] / c[2])
		for _, p := range [][2]int{{25, 25}, {55, 25}, {22, 28}, {52, 28}} {
			if a := alfa30(l, p[0], p[1]); a < want-0.05 || a > want+0.05 {
				t.Errorf("rayas de %g cada %g: en %v cubren %.3f, tenía que ser %.3f", c[1], c[2], p, a, want)
			}
		}
	}
}
