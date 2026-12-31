package render

import (
	"fmt"
	"strings"
	"testing"
)

// A path that is filled and becomes the clip at once (W f): when something opaque covers the clip later, nothing of the fill is left in the
// pixels of its edge. So the page is the same as with W n.
func TestFillThatClips(t *testing.T) {
	const side = 100
	objs := func(page string) [][2]string {
		return [][2]string{
			{"", page},
			{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]", "0 0 1 rg 0 0 1000 1000 re f"},
			{"/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8", "\x00\x00\xff"},
			{"/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 10 10] /XStep 10 /YStep 10 /Resources << >>", "0 0 1 rg 0 0 10 10 re f"},
		}
	}
	const resources = "/XObject << /Form 5 0 R /Image 6 0 R >> /Pattern << /P 7 0 R >> /Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB " +
		"/Coords [0 0 1000 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /C0 [0 0 1] /C1 [0 0 1] /N 1 >> >> >>"
	star := func(rule string) string { return "120 130 m 890 310 l 300 905 l 430 80 l 760 870 l h " + rule }
	holes := func(rule string) string { return "0 0 1000 1000 re 203 217 m 711 344 l 422 803 l h " + rule }
	clips := map[string]func(fill bool) string{
		"nonzero":    func(f bool) string { return star(map[bool]string{true: "W f", false: "W n"}[f]) },
		"nonzero, F": func(f bool) string { return star(map[bool]string{true: "W F", false: "W n"}[f]) },
		"even-odd":   func(f bool) string { return holes(map[bool]string{true: "W* f*", false: "W* n"}[f]) },
		"in a clip":  func(f bool) string { return star("W n q ") + holes(map[bool]string{true: "W* f*", false: "W* n"}[f]) },
		"same level": func(f bool) string { return star("W n ") + holes(map[bool]string{true: "W* f*", false: "W* n"}[f]) },
		"transparent": func(f bool) string {
			return "/Half gs " + holes(map[bool]string{true: "W* f*", false: "W* n"}[f]) + " /Full gs"
		},
		"twice": func(f bool) string {
			return star(map[bool]string{true: "W f", false: "W n 0 0 1000 1000 re f"}[f]) + " 1 1 0 rg " + holes(map[bool]string{true: "W* f*", false: "W* n"}[f])
		},
	}
	covers := map[string]string{
		"rectangle":    "0 0 1 rg 0 0 1000 1000 re f",
		"polygon":      "0 0 1 rg 0 0 m 1000 0 l 1000 1000 l 0 1000 l h f",
		"two":          "1 0 1 rg 0 0 1000 1000 re f 0 0 1 rg -50 -50 1100 1100 re f",
		"stroke":       "0 0 1 RG 3000 w 0 0 m 1000 1000 l S",
		"form":         "/Form Do",
		"image":        "q 1000 0 0 1000 0 0 cm /Image Do Q",
		"inline image": "q 1000 0 0 1000 0 0 cm BI /W 1 /H 1 /CS /RGB /BPC 8 ID \x00\x00\xff EI Q",
		"shading":      "/S sh",
		"tiling":       "/Pattern cs /P scn 0 0 1000 1000 re f",
		"clipped":      "q 500 -900 m 1900 500 l 500 1900 l -900 500 l h W n 0 0 1 rg 0 0 1000 1000 re f Q",
		"after q":      "q 0 0 1 rg 0 0 1000 1000 re f Q",
	}
	draw := func(contents string) []byte {
		b, _ := drawOf(t, side, resources+" /ExtGState << /Half << /ca .5 >> /Full << /ca 1 >> >>", objs(contents)...)
		return b
	}
	// How far both pages are in the pixels of the edge. A clip is measured in four rows per pixel and a fill exactly: a few may differ.
	compare := func(name, page string, clip func(bool) string, cover string) {
		t.Helper()
		got, want := draw(fmt.Sprintf(page, clip(true), cover)), draw(fmt.Sprintf(page, clip(false), cover))
		worst, edge, sum := 0, 0, 0
		for i := range got {
			d := int(got[i]) - int(want[i])
			d = max(d, -d)
			worst, sum = max(worst, d), sum+d
			if i%3 == 2 && want[i] > 8 && want[i] < 247 {
				edge++
			}
		}
		if edge < 100 {
			t.Errorf("%s: only %d pixels in the edge, nothing is tested", name, edge)
		}
		if worst > 16 || sum > edge {
			t.Errorf("%s: %d levels away from the page with W n at worst, %.2f on average", name, worst, float64(sum)/float64(3*edge))
		}
	}
	const page = "1 0 0 rg 0 0 1000 1000 re f q 1 g %s 0 g %s"
	for cn, clip := range clips {
		for pn, cover := range covers {
			compare(cn+", "+pn, page, clip, cover)
		}
	}
	// The same in long contents, which are drawn in pieces: the clip is made in one and used there, in another or in several.
	minWas, sizeMin, sizeMax := umbralLexPar, trozoMin, trozoMax
	umbralLexPar, trozoMin, trozoMax = 1<<14, 3000, 3000
	defer func() { umbralLexPar, trozoMin, trozoMax = minWas, sizeMin, sizeMax }()
	long := strings.Repeat("q 2 0 0 2 0 0 cm Q 3 w 1 J\n", 1<<13/26)
	some := "0 1 0 rg 100 100 300 700 re f 400 200 m 800 300 l 600 800 l h f "
	for name, page := range map[string]string{
		"cover in another piece":  "1 0 0 rg 0 0 1000 1000 re f " + long + "q 1 g %s 0 g " + long + long + "%s",
		"cover in several pieces": "1 0 0 rg 0 0 1000 1000 re f " + long + "q 1 g %s 0 g " + some + long + some + long + "%[2]s " + long + "%[2]s",
		"at the start":            "1 0 0 rg 0 0 1000 1000 re f q 1 g %s 0 g " + some + long + "q 5 w " + long + "%s Q" + long,
	} {
		for cn, clip := range clips {
			for pn, cover := range covers {
				if pn == "inline image" {
					continue // it ends the pieces
				}
				before := cuentaInterPar.Load()
				compare(cn+", "+pn+", "+name, page, clip, cover)
				if cuentaInterPar.Load() < before+2 {
					t.Fatalf("%s: not drawn in pieces", name)
				}
			}
		}
	}
}
