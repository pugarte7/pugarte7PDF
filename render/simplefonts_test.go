package render

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// A code whose character is not in the embedded font draws its .notdef, whatever the kind of font, and advances as much when there
// are no /Widths. The nonbreaking space is the space, so it stays blank.
func TestMissingGlyphDrawsNotdef(t *testing.T) {
	glyphs := []boxGlyph{{".notdef", [][4]int{{100, 0, 900, 200}}}, {"A", [][4]int{{100, 400, 900, 700}}}, {"space", nil}}
	unicode := []boxCmap{{3, 1, map[int]int{'A': 1, ' ': 2}}}
	mac := []boxCmap{{1, 0, map[int]int{'A': 1, ' ': 2}}}
	null := []boxCmap{{3, 1, map[int]int{0: 2, ' ': 2}}} // the A is only in post
	win, macRoman := "/Encoding /WinAnsiEncoding", "/Encoding /MacRomanEncoding"
	for _, c := range []struct {
		name string
		font boxFont
		hex  string
	}{
		{"Type 1", boxFont{"Type1", "FontFile", win, "/Flags 32", boxType1(nil, glyphs...)}, "415A01A0"},
		{"Type 1 Mac", boxFont{"Type1", "FontFile", macRoman, "/Flags 32", boxType1(nil, glyphs...)}, "415A01CA"},
		{"Type1C", boxFont{"Type1", "FontFile3", win, "/Flags 32", boxCFF(glyphs...)}, "415A01A0"},
		{"TrueType", boxFont{"TrueType", "FontFile2", win, "/Flags 32", boxTrueType(false, unicode, glyphs...)}, "415A01A0"},
		{"TrueType Mac", boxFont{"TrueType", "FontFile2", macRoman, "/Flags 32", boxTrueType(false, mac, glyphs...)}, "415A01CA"},
		{"TrueType by name", boxFont{"TrueType", "FontFile2", win, "/Flags 32", boxTrueType(true, null, glyphs...)}, "415A01A0"},
		{"symbolic TrueType", boxFont{"TrueType", "FontFile2", "", "/Flags 4", boxTrueType(false, mac, glyphs...)}, "415A0120"},
	} {
		noWidths := c.font
		noWidths.entries += " /Widths null"
		d, p := boxDoc(t, "BT /F1 100 Tf 0 900 Td <"+c.hex+"41> Tj /F2 100 Tf 0 -200 Td <"+c.hex+"41> Tj ET", c.font, noWidths)
		at := boxPage(t, d, p)
		for i, want := range []struct{ glyph, notdef bool }{{true, false}, {false, true}, {false, true}, {false, false}, {true, false}} {
			for y := 900; y >= 700; y -= 200 {
				if x := 100*i + 50; (at(x, y+55)[0] < 128) != want.glyph || (at(x, y+10)[0] < 128) != want.notdef {
					t.Errorf("%s, code %s, y %d: A %v, .notdef %v", c.name, (c.hex + "41")[2*i:2*i+2], y, at(x, y+55)[0] < 128, at(x, y+10)[0] < 128)
				}
			}
		}
	}
}

// Both hyphens of WinAnsiEncoding are the same glyph (annex D.2, note 5), and the macron has its name in both encodings.
func TestSoftHyphenAndMacron(t *testing.T) {
	low, high, full := [][4]int{{100, 0, 900, 200}}, [][4]int{{100, 700, 900, 900}}, [][4]int{{100, 0, 900, 900}}
	glyphs := []boxGlyph{{".notdef", full}, {"hyphen", low}, {"macron", high}, {"guilsinglright", full}, {"fl", full}, {"lslash", full}}
	standard := map[int]string{0xAD: "guilsinglright", 0xAF: "fl", 0xF8: "lslash"}
	for _, c := range []struct {
		name string
		font boxFont
	}{
		{"Type 1", boxFont{"Type1", "FontFile", "", "/Flags 32", boxType1(standard, glyphs...)}},
		{"Type1C", boxFont{"Type1", "FontFile3", "", "/Flags 32", boxCFF(glyphs...)}},
		{"TrueType", boxFont{"TrueType", "FontFile2", "", "/Flags 32", boxTrueType(false, []boxCmap{{3, 1, map[int]int{'-': 1, 0xAF: 2}}}, glyphs...)}},
		{"TrueType by name", boxFont{"TrueType", "FontFile2", "", "/Flags 32", boxTrueType(true, []boxCmap{{3, 1, map[int]int{'A': 3}}}, glyphs...)}},
	} {
		win, mac := c.font, c.font
		win.entries, mac.entries = "/Encoding /WinAnsiEncoding", "/Encoding /MacRomanEncoding"
		d, p := boxDoc(t, "BT /F1 100 Tf 0 900 Td <2DADAF> Tj /F2 100 Tf <2DF8> Tj ET", win, mac)
		at := boxPage(t, d, p)
		for i, want := range []string{"low", "low", "high", "low", "high"} {
			if x := 100*i + 50; (at(x, 910)[0] < 128) != (want == "low") || (at(x, 980)[0] < 128) != (want == "high") {
				t.Errorf("%s, glyph %d: low %v, high %v, want %s", c.name, i, at(x, 910)[0] < 128, at(x, 980)[0] < 128, want)
			}
		}
	}
}

// Glyph names lead to a character through the Adobe Glyph List (9.6.6.4); where Unicode has the sign twice, the font may have either.
func TestAdobeGlyphNames(t *testing.T) {
	list, err := os.ReadFile("glyphlist.txt")
	if err != nil {
		t.Fatal(err)
	}
	wrong := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(list)), "\n") {
		name, code, _ := strings.Cut(line, ";")
		if want, err := strconv.ParseUint(code, 16, 32); err == nil && runaDeNombre(name) != rune(want) {
			wrong = append(wrong, name)
		}
	}
	if len(wrong) > 0 {
		t.Errorf("%d names wrong: %.200q", len(wrong), wrong)
	}
	for name, r := range map[string]rune{"afii1001": 0, "zzz": 0, "A.sc": 'A', "uni0410": 0x410, "u1D400": 0x1D400, "middot.alt": 0xB7} {
		if got := runaDeNombre(name); got != r {
			t.Errorf("%s is %X, want %X", name, got, r)
		}
	}

	box := [][4]int{{100, 0, 900, 900}}
	names := []string{"Delta", "Omega", "mu", "macron", "middot", "afii10017", "uni0394", "increment"}
	differences := "/Encoding << /Differences [65 /" + strings.Join(names, " /") + "] >>"
	first := map[int]int{0x2206: 1, 0x2126: 1, 0xB5: 1, 0xAF: 1, 0xB7: 1, 0x410: 1}
	second := map[int]int{0x394: 1, 0x3A9: 1, 0x3BC: 1, 0x2C9: 1, 0x2219: 1, 0x410: 1}
	mac := map[int]int{0xC6: 1, 0xBD: 1, 0xB5: 1, 0xF8: 1, 0xE1: 1}
	type1 := []boxGlyph{{".notdef", nil}}
	for _, n := range []string{"increment", "Omegagreek", "uni03BC", "overscore", "periodcentered", "uni0410"} {
		type1 = append(type1, boxGlyph{n, box})
	}
	for _, c := range []struct {
		name string
		font boxFont
	}{
		{"one code", boxFont{"TrueType", "FontFile2", differences, "/Flags 32", boxTrueType(false, []boxCmap{{3, 1, first}}, boxGlyph{}, boxGlyph{"", box})}},
		{"the other", boxFont{"TrueType", "FontFile2", differences, "/Flags 32", boxTrueType(false, []boxCmap{{3, 1, second}}, boxGlyph{}, boxGlyph{"", box})}},
		{"Mac", boxFont{"TrueType", "FontFile2", differences, "/Flags 32", boxTrueType(false, []boxCmap{{1, 0, mac}}, boxGlyph{}, boxGlyph{"", box})}},
		{"Type 1", boxFont{"Type1", "FontFile", differences, "/Flags 32", boxType1(nil, type1...)}},
	} {
		d, p := boxDoc(t, "BT /F1 100 Tf 0 900 Td (ABCDEFGH) Tj ET", c.font)
		at := boxPage(t, d, p)
		for i, n := range names {
			if want := c.name != "Mac" || n != "afii10017"; (at(100*i+50, 950)[0] < 128) != want {
				t.Errorf("%s: %s drawn %v, want %v", c.name, n, !want, want)
			}
		}
	}
}

// Every code of the encodings of the PDF has a glyph name.
func TestEncodingNames(t *testing.T) {
	expert, _ := codificacionDe(nil, pdf.Dict{"Subtype": pdf.Name("Type1"), "Encoding": pdf.Name("MacExpertEncoding")})
	count := 0
	for _, n := range expert {
		if n != "" {
			count++
		}
	}
	for c, want := range map[int]string{0o40: "space", 0o104: "Ethsmall", 0o126: "ff", 0o141: "Asmall", 0o176: "Tildesmall", 0o240: "", 0o373: "Ringsmall"} {
		if expert[c] != want {
			t.Errorf("MacExpertEncoding, code %o: %q, want %q", c, expert[c], want)
		}
	}
	if count != 165 {
		t.Errorf("MacExpertEncoding has %d codes, want 165", count)
	}
	for name, table := range map[string][256]uint16{"WinAnsiEncoding": winAnsi, "MacRomanEncoding": macRoman} {
		for c, r := range table {
			if n := nombreDeRuna(rune(r)); r != 0 && (n == "" || strings.HasPrefix(n, "uni")) {
				t.Errorf("%s, code %X: %q", name, c, n)
			}
		}
	}
}

// Stroked text looks like its outline stroked as a path, also where the stroke runs over itself and with dashes finer than a pixel.
func TestStrokedTextIsLikeItsPath(t *testing.T) {
	var comb [][4]int
	path := ""
	for x := 0; x < 1000; x += 25 {
		comb = append(comb, [4]int{x, 0, x + 10, 900})
		a, b := 200+float64(x)/2, 205+float64(x)/2
		path += fmt.Sprintf("%g 200 m %g 650 l %g 650 l %g 200 l h ", a, a, b, b)
	}
	font := boxFont{"TrueType", "FontFile2", "/Encoding /WinAnsiEncoding", "/Flags 32", boxTrueType(false, []boxCmap{{3, 1, map[int]int{'A': 1}}}, boxGlyph{}, boxGlyph{"A", comb})}
	for _, c := range []struct{ name, state string }{
		{"round joins", "1 j 17 w"},
		{"fine dash", "[.004 .012] 0 d 60 w"},
		{"translucent, filled", "/G gs 1 0 0 rg 7 w"},
	} {
		text, stroke := " BT /F1 500 Tf 1 Tr 200 200 Td (A) Tj ET", " S"
		if strings.HasSuffix(c.name, "filled") {
			text, stroke = strings.Replace(text, "1 Tr", "2 Tr", 1), " B"
		}
		image := func(content string) []byte {
			d, p := boxDoc(t, content, font)
			p.Recursos["ExtGState"] = pdf.Dict{"G": pdf.Dict{"CA": 0.5, "ca": 0.5}}
			return DibujarPagina(d, p, 200, 200, NuevasCaches())
		}
		got, want := image(c.state+text), image(c.state+" "+path+stroke)
		worst, inked := 0, false
		for i := range got {
			worst = max(worst, int(got[i])-int(want[i]), int(want[i])-int(got[i]))
			inked = inked || want[i] < 200
		}
		if worst > 1 || !inked {
			t.Errorf("%s: %d levels away from the path (inked %v)", c.name, worst, inked)
		}
	}
}

// MacExpertEncoding, as the encoding or as the base of one, with the glyphs of a Type 1 font or through a cmap.
func TestMacExpertEncoding(t *testing.T) {
	glyphs := []boxGlyph{{".notdef", nil}, {"Asmall", [][4]int{{100, 0, 900, 200}}}, {"ff", [][4]int{{100, 700, 900, 900}}}}
	program := boxTrueType(false, []boxCmap{{3, 1, map[int]int{0xF761: 1, 0xFB00: 2}}}, glyphs...)
	encoding, base := "/Encoding /MacExpertEncoding", "/Encoding << /BaseEncoding /MacExpertEncoding /Differences [65 /ff] >>"
	d, p := boxDoc(t, "BT /F1 100 Tf 0 900 Td <6156> Tj /F2 100 Tf <6141> Tj /F3 100 Tf <6156> Tj ET",
		boxFont{"Type1", "FontFile", encoding, "/Flags 4", boxType1(nil, glyphs...)},
		boxFont{"Type1", "FontFile", base, "/Flags 4", boxType1(nil, glyphs...)},
		boxFont{"TrueType", "FontFile2", encoding, "/Flags 4", program})
	at := boxPage(t, d, p)
	for i := range 6 {
		if low, high := at(100*i+50, 910)[0] < 128, at(100*i+50, 980)[0] < 128; low != (i%2 == 0) || high != (i%2 == 1) {
			t.Errorf("glyph %d: Asmall %v, ff %v", i, low, high)
		}
	}
}

// Codes the PDF's encoding speaks of are its own: with no such glyph in the font they draw .notdef (9.6.6.2), not what the font has
// at that code. The other codes are the font's.
func TestEncodingWinsOverTheFont(t *testing.T) {
	low, high := [][4]int{{100, 0, 900, 200}}, [][4]int{{100, 700, 900, 900}}
	own := boxType1(map[int]string{1: "A", 65: "A", 200: "A"}, boxGlyph{".notdef", low}, boxGlyph{"A", high})
	for _, c := range []struct{ encoding, program, want string }{
		{"/WinAnsiEncoding", own, "low high low"},
		{"<< /Differences [65 /zzz] >>", own, "high low high"},
		{"<< /Differences [65 /.notdef] >>", own, "high low high"},
		{"<< /Differences [66 /zzz] >>", own, "high high high"},
		{"null", own, "high high high"},
		{"<< /Differences [66 /zzz] >>", boxType1(nil, boxGlyph{".notdef", low}, boxGlyph{"A", high}), "low high low"},
	} {
		d, p := boxDoc(t, "BT /F1 100 Tf 0 900 Td <0141C8> Tj ET", boxFont{"Type1", "FontFile", "/Encoding " + c.encoding, "/Flags 4", c.program})
		at := boxPage(t, d, p)
		for i, want := range strings.Fields(c.want) {
			if a, b := at(100*i+50, 910)[0] < 128, at(100*i+50, 980)[0] < 128; a != (want == "low") || b != (want == "high") {
				t.Errorf("%s, glyph %d: low %v, high %v, want %s", c.encoding, i, a, b, want)
			}
		}
	}
}

// In an encoding dictionary of a TrueType font without BaseEncoding, what /Differences leaves out is StandardEncoding (9.6.6.4), and
// the codes that has no name for go to the cmap as they are. So do all of a symbolic font, whatever its encoding says.
func TestEncodingDictionaryWithoutBase(t *testing.T) {
	low, high := [][4]int{{100, 0, 900, 200}}, [][4]int{{100, 700, 900, 900}}
	glyphs := []boxGlyph{{".notdef", nil}, {"", low}, {"", high}}
	for _, c := range []struct {
		name  string
		flags int
		cmap  boxCmap
		want  string // of codes 27 quoteright, A4 fraction, 80, C9 and 41, which is "B" by /Differences
	}{
		{"Unicode", 32, boxCmap{3, 1, map[int]int{0x2019: 1, 0x27: 2, 0x2044: 1, 0xA4: 2, 0x20AC: 2, 0xC9: 1, 'B': 1, 'A': 2}}, "low low none low low"},
		{"Mac", 32, boxCmap{1, 0, map[int]int{0xD5: 1, 0x27: 2, 0xDA: 1, 0xDB: 2, 0xA4: 2, 0x80: 1, 0x83: 2, 0xC9: 1, 'B': 1, 'A': 2}}, "low low low low low"},
		{"symbolic", 4, boxCmap{1, 0, map[int]int{0xD5: 2, 0x27: 1, 0xDA: 2, 0xDB: 2, 0xA4: 1, 0x80: 1, 0x83: 2, 0xC9: 1, 'B': 1, 'A': 2}}, "low low low low high"},
	} {
		font := boxFont{"TrueType", "FontFile2", "/Encoding << /Differences [65 /B] >>", fmt.Sprint("/Flags ", c.flags), boxTrueType(false, []boxCmap{c.cmap}, glyphs...)}
		d, p := boxDoc(t, "BT /F1 100 Tf 0 900 Td <27A480C941> Tj ET", font)
		at := boxPage(t, d, p)
		for i, want := range strings.Fields(c.want) {
			if a, b := at(100*i+50, 910)[0] < 128, at(100*i+50, 980)[0] < 128; a != (want == "low") || b != (want == "high") {
				t.Errorf("%s, glyph %d: low %v, high %v, want %s", c.name, i, a, b, want)
			}
		}
	}
}

// In a font that is not embedded, a code that its encoding gives no name draws nothing. Without /Widths it advances as .notdef does.
func TestCodesWithoutACharacter(t *testing.T) {
	differences := pdf.Dict{"Differences": pdf.Array{65, pdf.Name("B")}}
	for _, c := range []struct {
		font     string
		encoding any
		advance  float64
	}{
		{"Helvetica", nil, 278}, {"Times-Roman", nil, 250}, {"Courier", nil, 600}, {"Symbol", nil, 250},
		{"Helvetica", differences, 278}, {"Helvetica", pdf.Name("WinAnsiEncoding"), 278},
	} {
		codes := []int{0x07}
		if c.encoding != pdf.Name("WinAnsiEncoding") {
			codes = append(codes, 0x80, 0x92)
		}
		f := leerFuente(&pdf.Doc{}, pdf.Dict{"Subtype": pdf.Name("Type1"), "BaseFont": pdf.Name(c.font), "Encoding": c.encoding})
		for _, code := range codes {
			if g := f.glifoDe(code); g != nil && g.tr != nil && !g.tr.Vacio() {
				t.Errorf("%s, %v: code %02x draws something", c.font, c.encoding, code)
			}
			if got := f.ancho(code); math.Abs(got-c.advance) > 1 {
				t.Errorf("%s, %v: code %02x advances %.0f, want %.0f", c.font, c.encoding, code, got, c.advance)
			}
		}
	}
}
