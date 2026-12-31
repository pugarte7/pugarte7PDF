package render

import (
	"fmt"
	"testing"
)

// Translucent white is white: burning it with black leaves it as it is, though the sums do not give exactly one. Anything darker, burnt
// with black, is black.
func TestBurnTranslucentWhite(t *testing.T) {
	res, s := "/ExtGState << /B << /BM /ColorBurn /ca 1 >>", ""
	for a := 1; a < 100; a++ {
		res += fmt.Sprintf(" /A%d << /ca .%02d >>", a, a)
		s += fmt.Sprintf("/A%d gs %d 0 10 1000 re f ", a, 10*a)
	}
	at := drawnAt(t, 100, "/XObject << /X 5 0 R >>", "/X Do", [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true >> /Resources << " + res + " >> >>",
		"1 g " + s + "/B gs 0 g 0 0 1000 1000 re f"})
	for a := 1; a < 100; a++ {
		if v, want := at(float64(10*a+5), 500), (255*a+50)/100; !pareceA(v, [3]int{want, want, want}) {
			t.Errorf("white of opacity .%02d burnt with black: %v, should be %d", a, v, want)
		}
	}
}
