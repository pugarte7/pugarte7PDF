package render

import (
	"runtime"
	"strings"
	"testing"
)

// A form, a tiling and a glyph that inflate to many blanks are drawn without keeping these.
func TestBlankContents(t *testing.T) {
	const size = 32 << 20
	inflated := func(before, after string) string {
		return deflated([]byte(before + strings.Repeat(" ", size) + after))
	}
	flate := " /Filter /FlateDecode"
	d, p := docOf(t, "/XObject << /X 5 0 R >> /Pattern << /P 6 0 R >> /Font << /F 7 0 R >>",
		[2]string{"", "/X Do /Pattern cs /P scn 400 0 300 1000 re f 0 0 1 rg BT /F 300 Tf 700 0 Td (a) Tj ET"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]" + flate, inflated("1 0 0 rg", "0 0 300 1000 re f")},
		[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9 /Resources << >>" + flate, inflated("0 1 0 rg", "0 0 9 9 re f")},
		[2]string{"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1 1] /FontMatrix [1 0 0 1 0 0] /FirstChar 97 /LastChar 97 /Widths [1] " +
			"/Encoding << /Differences [97 /a] >> /CharProcs << /a 8 0 R >> >>", ""},
		[2]string{flate, inflated("1 0 0 0 1 1 d1", "0 0 1 1 re f")})
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	im := DibujarPagina(d, p, 100, 100, NuevasCaches())
	runtime.ReadMemStats(&b)
	if used := (b.TotalAlloc - a.TotalAlloc) >> 20; used > 3*size>>20/2 {
		t.Errorf("%d MB for contents of %d MB of blanks", used, 3*size>>20)
	}
	for x, want := range map[int][3]uint8{15: {255, 0, 0}, 55: {0, 255, 0}, 85: {0, 0, 255}} {
		if c := im[3*(90*100+x):]; [3]uint8(c[:3]) != want {
			t.Errorf("at %d: %v, want %v", x, c[:3], want)
		}
	}
}
