package render

import (
	"fmt"
	"math/rand"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pugarte7pdf/pdf"
)

// knockoutDoc is a page of 1000 x 1000 with content and the fonts F1 (TrueType) and F2 (Type 3), where A is a square, and F3 (Type 3),
// where it is a red one with a green spot. The states: H half transparent, N the same with /TK false, M multiplies, O opaque.
func knockoutDoc(t *testing.T, content string) (*pdf.Doc, *pdf.Pagina) {
	t.Helper()
	program := boxTrueType(false, []boxCmap{{3, 1, map[int]int{'A': 1}}}, boxGlyph{}, boxGlyph{"A", [][4]int{{0, 0, 1000, 1000}}})
	type3 := "/Type /Font /Subtype /Type3 /FontMatrix [.001 0 0 .001 0 0] /FontBBox [0 0 1000 1000] /FirstChar 65 /LastChar 65 /Widths [1000] " +
		"/Encoding << /Differences [65 /A] >> /Resources << >> /CharProcs << /A "
	return docOf(t, "/Font << /F1 5 0 R /F2 8 0 R /F3 9 0 R >> /ExtGState << /H << /ca .5 /CA .5 >> /N << /ca .5 /CA .5 /TK false >> /M << /BM /Multiply >> "+
		"/O << /ca 1 /CA 1 /BM /Normal /TK true >> >>",
		[2]string{"", content},
		[2]string{"<< /Type /Font /Subtype /TrueType /BaseFont /Box /FontDescriptor 6 0 R /FirstChar 65 /LastChar 65 /Widths [1000] /Encoding /WinAnsiEncoding >>"},
		[2]string{"<< /Type /FontDescriptor /FontName /Box /Flags 32 /FontFile2 7 0 R >>"},
		[2]string{"", program},
		[2]string{"<< " + type3 + "10 0 R >> >>"},
		[2]string{"<< " + type3 + "11 0 R >> >>"},
		[2]string{"", "1000 0 0 0 1000 1000 d1 0 0 1000 1000 re f"},
		[2]string{"", "1000 0 d0 1 0 0 rg 0 0 1000 1000 re f 0 1 0 rg 0 0 100 100 re f"})
}

// Where two glyphs of a text object overlap only the later one shows, unless /TK is false (9.3.8).
func TestTextKnockout(t *testing.T) {
	blue, green, red := [3]int{128, 128, 255}, [3]int{128, 255, 128}, [3]int{255, 128, 128}
	for _, c := range []struct {
		name, content       string
		first, both, second [3]int
	}{
		{"one string", "/H gs 0 0 1 rg BT /F1 400 Tf 100 500 Td [(A) 500 (A)] TJ ET", blue, blue, blue},
		{"two colours", "/H gs 0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj 0 1 0 rg 200 0 Td (A) Tj ET", blue, green, green},
		{"opaque later", "/H gs 0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj /M gs 1 g 200 0 Td (A) Tj ET", blue, [3]int{255, 255, 255}, [3]int{255, 255, 255}},
		{"opaque before", "0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj /H gs 0 1 0 rg 200 0 Td (A) Tj ET", [3]int{0, 0, 255}, green, green},
		{"opaque before, Type 3", "BT /F3 400 Tf 100 500 Td (A) Tj /H gs 0 1 0 rg /F1 400 Tf 200 0 Td (A) Tj ET", [3]int{255, 0, 0}, green, green},
		{"opaque before, and strings", "0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj [(\\) ET) <4554>] TJ % ET\n[-2000] TJ /H gs 0 1 0 rg 1 0 0 1 300 500 Tm (A) Tj ET",
			[3]int{0, 0, 255}, green, green},
		{"opaque before, /TK false", "0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj /N gs 0 1 0 rg 200 0 Td (A) Tj ET", [3]int{0, 0, 255}, [3]int{0, 128, 128}, green},
		{"opaque in another text object", "0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj ET BT /H gs 0 1 0 rg 300 500 Td (A) Tj ET", [3]int{0, 0, 255}, [3]int{0, 128, 128}, green},
		{"/TK false", "/N gs 0 0 1 rg BT /F1 400 Tf 100 500 Td [(A) 500 (A)] TJ ET", blue, [3]int{64, 64, 255}, blue},
		{"two text objects", "/H gs 0 0 1 rg BT /F1 400 Tf 100 500 Td (A) Tj ET BT /F1 400 Tf 300 500 Td (A) Tj ET", blue, [3]int{64, 64, 255}, blue},
		{"blend mode", "/M gs .5 g BT /F1 400 Tf 100 500 Td [(A) 500 (A)] TJ ET", [3]int{128, 128, 128}, [3]int{128, 128, 128}, [3]int{128, 128, 128}},
		{"stroked", "/H gs 0 0 1 rg 1 0 0 RG 40 w BT /F1 400 Tf 2 Tr 100 500 Td [(A) 550 (A)] TJ ET", blue, blue, blue},
		{"rotated", "/H gs 0 0 1 rg BT /F1 400 Tf 0 1 -1 0 500 500 Tm (A) Tj 0 1 -1 0 700 500 Tm (A) Tj ET", blue, blue, blue},
		{"Type 3", "/H gs 0 0 1 rg BT /F2 400 Tf 100 500 Td [(A) 500 (A)] TJ ET", blue, blue, blue},
		{"Type 3 in colour", "/H gs BT /F3 400 Tf 100 500 Td [(A) 500 (A)] TJ ET", red, red, red},
		{"mixed fonts", "/H gs 0 0 1 rg BT /F3 400 Tf 100 500 Td (A) Tj /F1 400 Tf 200 0 Td (A) Tj ET", red, blue, blue},
	} {
		d, p := knockoutDoc(t, c.content)
		at := boxPage(t, d, p)
		for i, want := range [][3]int{c.first, c.both, c.second} {
			got := at(200+200*i, 700)
			for k := range want {
				if diff := got[k] - want[k]; diff < -1 || diff > 1 {
					t.Errorf("%s, at %d: %v, want %v", c.name, 200+200*i, got, want)
					break
				}
			}
		}
	}
}

// Strokes that overlap where the outlines do not, also in the modes that add to the clip.
func TestTextKnockoutOfStrokes(t *testing.T) {
	for mode, want := range map[int][3]int{1: {255, 128, 128}, 2: {255, 128, 128}, 5: {255, 128, 128}, 6: {255, 128, 128}} {
		d, p := knockoutDoc(t, fmt.Sprintf("/H gs 0 0 1 rg 1 0 0 RG 60 w BT /F1 400 Tf %d Tr 100 500 Td [(A) -50 (A)] TJ ET", mode))
		if got := boxPage(t, d, p)(510, 700); got != want {
			t.Errorf("mode %d: %v, want %v", mode, got, want)
		}
	}
}

// A Type 3 glyph knocks out as a whole: what it is made of is composed as when it overlaps nothing.
func TestTextKnockoutKeepsGlyphsWhole(t *testing.T) {
	d, p := knockoutDoc(t, "/H gs BT /F3 400 Tf 100 500 Td (A) Tj 200 0 Td (A) Tj 0 -500 Td (A) Tj ET")
	at := boxPage(t, d, p)
	want := at(320, 20)
	for _, x := range []int{120, 320} {
		if got := at(x, 520); got != want {
			t.Errorf("spot at %v: %v, want %v", x, got, want)
		}
	}
}

// Glyphs that say they are smaller than they are do not lose what is out of their box.
func TestTextKnockoutWithShortBoxes(t *testing.T) {
	d, p := docOf(t, "/Font << /F1 5 0 R >> /ExtGState << /H << /ca .5 >> >>",
		[2]string{"", "/H gs BT /F1 400 Tf 100 500 Td [(A) 1000 (A) 500 (A)] TJ ET BT /F1 400 Tf 100 50 Td [(B) 1000 (B) 500 (B)] TJ ET"},
		[2]string{"<< /Type /Font /Subtype /Type3 /FontMatrix [.001 0 0 .001 0 0] /FontBBox [0 0 1 1] /FirstChar 65 /LastChar 66 /Widths [1000 1000] " +
			"/Encoding << /Differences [65 /A /B] >> /Resources << >> /CharProcs << /A 6 0 R /B 7 0 R >> >>"},
		[2]string{"", "1000 0 d0 1 0 0 rg 0 0 1000 1000 re f 0 1 0 rg 0 0 100 100 re f"},
		[2]string{"", "1000 0 0 0 9 9 d1 0 0 1000 500 re f 0 500 1000 500 re f 0 0 m 0 0 l S"})
	at := boxPage(t, d, p)
	for _, x := range []int{200, 400, 600} {
		if got := at(x, 700); got != [3]int{255, 128, 128} {
			t.Errorf("d0 at %d: %v", x, got)
		}
		if got := at(x, 250); got != [3]int{128, 128, 128} {
			t.Errorf("d1 at %d: %v", x, got)
		}
	}
}

// Glyphs outside the page, or flat, are nobody's business.
func TestTextKnockoutOutsideThePage(t *testing.T) {
	d, p := knockoutDoc(t, "/H gs BT /F1 400 Tf 1 0 0 1 -9000 -7000 Tm (AAA) Tj 1 0 0 0 100 100 Tm (AA) Tj ET BT 1 0 0 1 3000 -7000 Tm (AAA) Tj ET")
	if got := boxPage(t, d, p)(500, 500); got != [3]int{255, 255, 255} {
		t.Errorf("page: %v, want white", got)
	}
}

// The same drawing in bands and in pieces as in one go, with text objects of many overlapping glyphs cut anywhere.
func TestTextKnockoutInParts(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var s strings.Builder
	s.WriteString("1 1 .8 rg 0 0 1000 1000 re f\n")
	for s.Len() < 200<<10 {
		fmt.Fprintf(&s, "/%s gs BT %.2f %.2f %.2f rg /F%d %d Tf\n", []string{"H", "M", "N", "O"}[r.Intn(4)], r.Float64(), r.Float64(), r.Float64(), 1+r.Intn(3), 5+r.Intn(60))
		for range 1 + r.Intn(30) {
			if r.Intn(4) == 0 {
				fmt.Fprintf(&s, "%.2f %.2f %.2f rg\n", r.Float64(), r.Float64(), r.Float64())
			}
			if r.Intn(20) == 0 {
				fmt.Fprintf(&s, "/%s gs\n", []string{"H", "M", "O"}[r.Intn(3)])
			}
			fmt.Fprintf(&s, "1 %.2f 0 1 %d %d Tm [(A) %d (AA)] TJ\n", r.Float64()-.5, r.Intn(1000), r.Intn(1000), r.Intn(900))
		}
		s.WriteString("ET\n")
	}
	d, p := knockoutDoc(t, s.String())
	oldBands, oldBytes, oldTime, oldPix, oldCopies := sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas, minPixCopias
	oldU, oldMin, oldMax := umbralLexPar, trozoMin, trozoMax
	defer func() {
		sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas, minPixCopias = oldBands, oldBytes, oldTime, oldPix, oldCopies
		umbralLexPar, trozoMin, trozoMax = oldU, oldMin, oldMax
		espiaOperador = nil
	}()
	draw := func() []byte { return DibujarPagina(d, p, 600, 600, NuevasCaches()) }
	sinBandas = true
	want := draw()
	compare := func(name string, got []byte) {
		worst, n := 0, 0
		for i := range want {
			if diff := max(int(want[i])-int(got[i]), int(got[i])-int(want[i])); diff > 0 {
				worst, n = max(worst, diff), n+1
			}
		}
		// Glyphs of the same paint that touch are painted as one path, or not if between them there is another, that in some band is not:
		// the pixels they share may change a little.
		if worst > 8 || worst > 1 && n > len(want)/10000 {
			t.Errorf("%s: %d bytes differ, by up to %d", name, n, worst)
		}
	}
	umbralLexPar, trozoMin, trozoMax = 1<<16, 5000, 5000
	before := cuentaInterPar.Load()
	compare("in pieces", draw())
	if cuentaInterPar.Load() == before {
		t.Error("not drawn in pieces")
	}
	umbralLexPar = oldU
	sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas, minPixCopias = false, 2*16*600*40, time.Hour, 1<<10, 1<<10
	var texts atomic.Int64
	espiaOperador = func(op []byte, _ []operando) {
		if string(op) == "BT" {
			texts.Add(1)
		}
	}
	compare("in bands", draw())
	if once := int64(strings.Count(s.String(), "BT")); texts.Load() < 3*once {
		t.Errorf("not drawn in bands: %d text objects of %d", texts.Load(), once)
	}
}
