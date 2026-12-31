package render

import (
	"strings"
	"testing"
)

// A long content is drawn by pieces, and a clip lasts from one to the next: what waits for its turn inside it, be it a fill or a group, is
// drawn with the clip there was then, wherever the content is cut.
func TestClipsAcrossPieces(t *testing.T) {
	a, b, c := umbralLexPar, trozoMin, trozoMax
	defer func() { umbralLexPar, trozoMin, trozoMax = a, b, c }()
	const triangle = "700 250 m 500 600 l 400 100 l h W n "
	form := [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /XObject << /G 6 0 R >> >>", "q /G Do Q 775 625 m 100 200 l 0 850 l h W n "}
	group := [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /K true >> /Resources << /ExtGState << /H << /ca .5 >> >> >>",
		"/H gs 0 0 1000 1000 re f "}
	for _, s := range []string{
		"200 0 800 625 re W n 0.6 0 0 rg 0 0 1000 1000 re f " + triangle + "0 1 0 rg 0 0 1000 1000 re f ",
		"200 0 800 625 re W n 0.6 0 0 rg 0 0 1000 1000 re f " + triangle,
		"725 575 m 175 400 l 750 -50 l h W n /F Do ",
		"725 575 m 175 400 l 750 -50 l h W n q /G Do Q " + triangle,
	} {
		s = strings.ReplaceAll(s, " ", "\n") // a piece starts with a line
		draw := func(threshold, size int) []byte {
			umbralLexPar, trozoMin, trozoMax = threshold, size, size
			d, p := docOf(t, "/XObject << /F 5 0 R /G 6 0 R >>", [2]string{"", s}, form, group)
			return DibujarPagina(d, p, 60, 60, NuevasCaches())
		}
		whole := draw(1<<30, 1)
		for size := 6; size < len(s); size += 7 {
			wrong := 0
			for k, v := range draw(1, size) {
				if d := int(v) - int(whole[k]); d > 8 || d < -8 {
					wrong++
				}
			}
			if wrong > 0 {
				t.Errorf("%q: %d values are others in pieces of %d", s, wrong, size)
				break
			}
		}
	}
}
