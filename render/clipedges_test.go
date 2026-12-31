package render

import (
	"strings"
	"testing"
)

const slantedClip = "725 575 m 175 400 l 750 -50 l h W n "

// The edge of a clip shows the last thing painted in it over what was there before the clip, also when a long content is drawn by pieces and
// the clip lasts from one to the next.
func TestClipEdgesAcrossPieces(t *testing.T) {
	a, b, c := umbralLexPar, trozoMin, trozoMax
	defer func() { umbralLexPar, trozoMin, trozoMax = a, b, c }()
	const page = "0 0 1000 1000 re f "
	for _, s := range []string{
		slantedClip + page + page,
		"q " + slantedClip + page + "Q q " + slantedClip + page + "0 1 0 rg " + page + "Q 0 0 1 rg 0 0 90 90 re f ",
		slantedClip + page + "0 1 0 rg 0 0 m 1000 0 l 500 1000 l h f ",
		slantedClip + "q q " + page + "Q 0 1 0 rg " + page + "Q " + page,
	} {
		s = strings.ReplaceAll(s, " ", "\n") // a piece starts with a line
		draw := func(threshold, size int) []byte {
			umbralLexPar, trozoMin, trozoMax = threshold, size, size
			d, p := docOf(t, "", [2]string{"", s})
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

// A form that fills the clip hides the one before it, also in the edge of the clip.
func TestFormsThatFillTheClip(t *testing.T) {
	const form = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]"
	at := drawnAt(t, 100, "/XObject << /A 5 0 R /B 6 0 R >>", "0 0 1000 1000 re f "+slantedClip+"/A Do /B Do",
		[2]string{form, "1 1 0 rg 0 0 1000 1000 re f"}, [2]string{form, "0 0 1000 1000 re f"})
	for i := range 100 * 100 {
		if v := at(float64(i%100*10+5), float64(i/100*10+5)); v[0] > 8 {
			t.Fatalf("the first form shows at %d, %d: %v", i%100, i/100, v)
		}
	}
}
