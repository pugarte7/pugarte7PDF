package render

import (
	"math"
	"math/rand"
	"testing"
)

// Radial gradients whose circles touch from inside, with coordinates of two decimals: the quadratic term of the equation is 0, but not once the
// coordinates have been rounded.
func TestRadialTangentCircles(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	// In hundredths, where everything is exact.
	in := func(n int) float64 { return float64(n) / 100 }
	for range 20000 {
		x0, y0, r0, dr := rng.Intn(60000), rng.Intn(80000), rng.Intn(3)*rng.Intn(9000), 1+rng.Intn(20000)
		dx, dy := dr, 0
		if rng.Intn(2) == 0 {
			dx, dy = 0, -dr
		}
		g := &fuenteGradiente{tipo: 3, c: [6]float64{in(x0), in(y0), in(r0), in(x0 + dx), in(y0 + dy), in(r0 + dr)}, ext: [2]bool{true, true}}
		px, py := rng.Intn(60000), rng.Intn(80000)
		b, c := (px-x0)*dx+(py-y0)*dy+r0*dr, (px-x0)*(px-x0)+(py-y0)*(py-y0)-r0*r0
		s, ok := g.parametro(in(px), in(py))
		if b == 0 {
			continue // on the tangent
		}
		want := float64(c) / float64(2*b)
		if wantOk := float64(r0)+want*float64(dr) >= 0; ok != wantOk || ok && math.Abs(s-min(max(want, 0), 1)) > 1e-6 {
			t.Fatalf("%v at %v %v: %v %v instead of %v %v", g.c, in(px), in(py), s, ok, want, wantOk)
		}
	}
	// One of the finder's: green in the middle, blue around.
	for x, want := range map[int][3]int{50: {0, 153, 0}, 98: {0, 0, 255}} {
		p := puntoDe(t, x, 50, "/Shading << /S << /ShadingType 3 /ColorSpace /DeviceRGB /Coords [15.15 50 0 50.2 50 35.05] /Extend [true true] /Function << "+
			"/FunctionType 3 /Domain [0 1] /Bounds [.25 .75] /Encode [0 1 0 1 0 1] /Functions [7 0 R 8 0 R 9 0 R] >> >> >>", "/S sh",
			"<< /FunctionType 2 /Domain [0 1] /N 1 /C0 [1 0 0] /C1 [1 0 0] >>", "<< /FunctionType 2 /Domain [0 1] /N 1 /C0 [0 .6 0] /C1 [0 .6 0] >>",
			"<< /FunctionType 2 /Domain [0 1] /N 1 /C0 [0 0 1] /C1 [0 0 1] >>")
		if !pareceA(p, want) {
			t.Errorf("at %d: %v instead of %v", x, p, want)
		}
	}
}

// Two points are not circles: nothing is painted (table 81).
func TestRadialBetweenPoints(t *testing.T) {
	for _, r := range []struct {
		coords string
		want   [3]int
	}{{"[20 80 0 80 20 0]", [3]int{255, 255, 255}}, {"[20 80 0 80 20 9]", [3]int{255, 0, 0}}, {"[20 80 9 80 20 0]", [3]int{255, 0, 0}}} {
		// The centres are on corners of pixels: the line between them goes through the middle of (50, 49).
		if p := puntoDe(t, 50, 49, "/Shading << /S << /ShadingType 3 /ColorSpace /DeviceRGB /Coords "+r.coords+" /Extend [true true] /Function << "+
			"/FunctionType 2 /Domain [0 1] /N 1 /C0 [1 0 0] /C1 [1 0 0] >> >> >>", "/S sh"); !pareceA(p, r.want) {
			t.Errorf("%s: %v instead of %v", r.coords, p, r.want)
		}
	}
}
