package render

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// What is seen through a rectangle, whatever it is, covers of each pixel at its edges the part that the rectangle does.
func TestRectangleClipEdges(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	const image = "BI /W 1 /H 1 /BPC 8 /CS /G ID \x00 EI"
	draws := []struct{ name, content string }{
		{"fill", "0 g -10 -10 1100 1100 re f"},
		{"path", "0 g -10 -10 m 1100 -20 l 1100 1100 l -10 1090 l f"},
		{"image", "q 1100 0 0 1100 -10 -10 cm " + image + " Q"},
		{"stroke", "0 G 2000 w 0 500 m 1000 500 l S"},
		{"over another colour", "1 0 0 rg -10 -10 1100 1100 re f 0 g -10 -10 m 1100 -20 l 1100 1100 l -10 1090 l f"},
		{"over another colour, filled", "1 0 0 rg -10 -10 m 1100 -20 l 1100 1100 l -10 1090 l f 0 g -10 -10 1100 1100 re f"},
		{"form", "/F Do"},
	}
	for round := range 5 * len(draws) * 6 {
		// In pixels, which are 10 x 10.
		b := Rect{10 + r.Float64()*10, 10 + r.Float64()*10, 60 + r.Float64()*10, 60 + r.Float64()*10}
		if round%11 == 0 { // less than a row of intervals
			b.Y0 = math.Ceil(b.Y0) - r.Float64()/8
			b.Y1 = math.Floor(b.Y1) + r.Float64()/8
		}
		rect := func(b Rect) string {
			return fmt.Sprintf("%.5f %.5f %.5f %.5f re W n ", 10*b.X0, 10*b.Y0, 10*(b.X1-b.X0), 10*(b.Y1-b.Y0))
		}
		clips := []struct{ name, content string }{
			{"a rectangle", rect(b)},
			{"in a bigger one", rect(Rect{b.X0 - 3.3, b.Y0 - .2, b.X1 + .1, b.Y1 + 5}) + rect(b)},
			{"what two leave", rect(Rect{b.X0, b.Y0 - 3.3, b.X1 + 5.1, b.Y1}) + rect(Rect{b.X0 - .4, b.Y0, b.X1, b.Y1 + .3})},
			{"in a filled one", rect(Rect{5.3, 5.3, 80.2, 80.2}) + "1 g -10 -10 1100 1100 re f " + rect(b)},
			{"in one that is not a rectangle", "20 10 m 980 20 l 970 980 l 10 970 l h W n " + rect(b)},
		}
		c, w := clips[round%len(clips)], draws[round/len(clips)%len(draws)]
		d, p := docOf(t, "/XObject << /F 5 0 R >>", [2]string{"", c.content + w.content},
			[2]string{"/Type /XObject /Subtype /Form /BBox [-10 -10 1100 1100]", "0 g -10 -10 1100 1100 re f"})
		at := boxPage(t, d, p)
		for y := range 100 {
			for x := range 100 {
				in := func(a, b float64, k int) float64 { return max(min(b, float64(k+1))-max(a, float64(k)), 0) }
				want := int(math.Round(255 * (1 - in(b.X0, b.X1, x)*in(b.Y0, b.Y1, y))))
				if got := at(10*x+5, 10*y+5); !near(got, [3]int{want, want, want}, 2) {
					t.Fatalf("%s, %s %v: %v at %d, %d, want %d", w.name, c.name, b, got, x, y, want)
				}
			}
		}
	}
}
