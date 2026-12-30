package render

import (
	"strings"
	"testing"
)

// tinyFonts are F1, simple, and F2, composite, with an A as wide and as high as the em and a space.
func tinyFonts() []boxFont {
	program := boxTrueType(false, []boxCmap{{3, 1, map[int]int{'A': 1, ' ': 2}}}, boxGlyph{}, boxGlyph{"A", [][4]int{{0, 0, 1000, 1000}}}, boxGlyph{})
	return []boxFont{
		{"TrueType", "FontFile2", "/Encoding /WinAnsiEncoding", "/Flags 32", program},
		{"Type0", "FontFile2", "/Encoding /Identity-H /DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Box /DW 1000 " +
			"/CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /CIDToGIDMap /Identity /FontDescriptor 9 0 R >>]", "/Flags 4", program},
	}
}

// Text of a pixel per em is painted as boxes: the gaps that can be seen, of spaces or of the text state, are not a part of them.
func TestTinyTextKeepsGaps(t *testing.T) {
	word, gap := strings.Repeat("A", 20), strings.Repeat(" ", 20)
	cid := strings.NewReplacer("A", "0001", " ", "0002").Replace
	d, p := boxDoc(t, "BT 10 0 0 10 100 0 Tm /F1 1 Tf 0 90 Td ("+word+gap+word+") Tj /F2 1 Tf 0 -10 Td <"+cid(word+gap+word)+"> Tj"+
		" /F1 1 Tf 0 -10 Td 19 Tw ("+word+" "+word+") Tj 0 Tw 0 -10 Td 4 Tc (AAAAAAAAAAAA) Tj"+
		" /F2 1 Tf 0 -10 Td <"+cid("AAAAAAAAAAAA")+"> Tj ET", tinyFonts()...)
	at := boxPage(t, d, p)
	for i, c := range []struct {
		name string
		ink  func(x int) bool
	}{
		{"spaces", func(x int) bool { return x < 200 || x >= 400 }},
		{"spaces, composite", func(x int) bool { return x < 200 || x >= 400 }},
		{"word spacing", func(x int) bool { return x < 200 || x >= 400 }},
		{"character spacing", func(x int) bool { return x%50 < 10 }},
		{"character spacing, composite", func(x int) bool { return x%50 < 10 }},
	} {
		for x := 5; x < 600; x += 10 {
			if got := at(100+x, 905-100*i)[0]; got > 5 && got < 250 || (got < 128) != c.ink(x) {
				t.Errorf("%s: %d at %d", c.name, got, x)
				break
			}
		}
	}
}
