package render

import (
	"fmt"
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
		var at [1]float64
		g.parametros(in(px), in(py), 0, 0, 0, 1, at[:])
		s, ok := at[0], at[0] == at[0]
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

// stops is a stitching function of flat colours, one after another, with those bounds.
func stops(bounds string, colours ...string) string {
	fs, encode := "", ""
	for _, c := range colours {
		fs += " << /FunctionType 2 /Domain [0 1] /N 1 /C0 [" + c + "] /C1 [" + c + "] >>"
		encode += " 0 1"
	}
	return "<< /FunctionType 3 /Domain [0 1] /Bounds [" + bounds + "] /Encode [" + encode + "] /Functions [" + fs + "] >>"
}

// However long the axis is, its colours are where they have to be: of each only a few pixels may be on the page.
func TestLongAxis(t *testing.T) {
	const red, blue = "1 0 0", "0 0 1"
	stripes := stream("/FunctionType 4 /Domain [0 1] /Range [0 1 0 1 0 1]", "{ 2000 mul cvi 2 mod 0 eq { 1 0 0 } { 0 0 1 } ifelse }")
	ramp := "<< /FunctionType 3 /Domain [0 1] /Bounds [.379 .3792] /Encode [0 1 0 1 0 1] /Functions [" +
		"<< /FunctionType 2 /Domain [0 1] /N 1 /C0 [1 0 0] /C1 [1 0 0] >> << /FunctionType 2 /Domain [0 1] /N 1 /C0 [1 0 0] /C1 [0 0 1] >> " +
		"<< /FunctionType 2 /Domain [0 1] /N 1 /C0 [0 0 1] /C1 [0 0 1] >>] >>"
	for _, c := range []struct {
		kind, coords, function string
		want                   map[int][3]int
	}{
		{"2", "-50000 0 50000 0", stops(".50025 .50075", blue, red, blue), map[int][3]int{10: {0, 0, 255}, 24: {0, 0, 255}, 25: {255, 0, 0},
			50: {255, 0, 0}, 74: {255, 0, 0}, 75: {0, 0, 255}, 90: {0, 0, 255}}},
		{"2", "0 0 20000 0", stripes, map[int][3]int{5: {255, 0, 0}, 15: {0, 0, 255}, 25: {255, 0, 0}, 95: {0, 0, 255}}},
		{"2", "-18900 0 31100 0", ramp, map[int][3]int{30: {255, 0, 0}, 49: {255, 0, 0}, 52: {191, 0, 64}, 54: {140, 0, 115}, 55: {115, 0, 140}, 61: {0, 0, 255}, 80: {0, 0, 255}}},
		{"3", "0 0 0 0 0 100000", stops(".00025 .00075", blue, red, blue), map[int][3]int{10: {0, 0, 255}, 24: {0, 0, 255}, 26: {255, 0, 0},
			50: {255, 0, 0}, 74: {255, 0, 0}, 76: {0, 0, 255}, 90: {0, 0, 255}}},
	} {
		resources := "/Shading << /S << /ShadingType " + c.kind + " /ColorSpace /DeviceRGB /Coords [" + c.coords + "] /Function 7 0 R >> >>"
		for x, want := range c.want {
			if p := puntoDe(t, x, 0, resources, "/S sh", c.function); !pareceA(p, want) {
				t.Errorf("%s, at %d: %v instead of %v", c.coords, x, p, want)
			}
		}
	}
}

// What is finer than a pixel shows as its mean, whichever the function it comes from.
func TestFineStops(t *testing.T) {
	const n = 2048 // stripes in 100 pixels
	bounds, colours, samples := "", []string{}, []byte{}
	for i := range n {
		if i > 0 {
			bounds += fmt.Sprintf(" %g", float64(i)/n)
		}
		colours = append(colours, []string{"1 0 0", "0 0 1"}[i%2])
		samples = append(samples, byte(255*(1-i%2)), 0, byte(255*(i%2)))
	}
	for name, function := range map[string]string{
		"stitched": stops(bounds, colours...),
		"sampled":  stream(fmt.Sprintf("/FunctionType 0 /Domain [0 1] /Range [0 1 0 1 0 1] /Size [%d] /BitsPerSample 8", n), string(samples)),
		"program":  stream("/FunctionType 4 /Domain [0 1] /Range [0 1 0 1 0 1]", fmt.Sprintf("{ %d mul cvi 2 mod 0 eq { 1 0 0 } { 0 0 1 } ifelse }", n)),
	} {
		for kind, coords := range map[string]string{"2": "0 0 100 0", "3": "0 0 0 0 0 150"} {
			resources := "/Shading << /S << /ShadingType " + kind + " /ColorSpace /DeviceRGB /Coords [" + coords + "] /Function 7 0 R >> >>"
			for _, x := range []int{0, 13, 50, 77, 99} {
				if p := puntoDe(t, x, 10, resources, "/S sh", function); max(p[0]-128, 128-p[0], p[1], p[2]-128, 128-p[2]) > 20 {
					t.Errorf("%s, type %s, at %d: %v", name, kind, x, p)
				}
			}
		}
	}
}

// Beyond its ends a gradient has the colour of its ends, also when that is a stop of no length: it does not run into the gradient, nor the other
// way around.
func TestGradientEnds(t *testing.T) {
	resources := "/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [20 0 80 0] /Extend [true true] /Function 7 0 R >> >>"
	f := stops("0 1", "0 1 0", "1 0 0", "0 0 1")
	for x, want := range map[int][3]int{5: {255, 0, 0}, 21: {255, 0, 0}, 50: {255, 0, 0}, 78: {255, 0, 0}, 80: {0, 0, 255}, 95: {0, 0, 255}} {
		if p := puntoDe(t, x, 0, resources, "/S sh", f); p != want {
			t.Errorf("at %d: %v instead of %v", x, p, want)
		}
	}
}
