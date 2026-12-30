package render

import "testing"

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
