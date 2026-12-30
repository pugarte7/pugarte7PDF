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

// Render modes 1 and 2 paint with the stroking colour, at any size.
func TestTinyTextIsStroked(t *testing.T) {
	text := strings.Repeat("A", 20)
	hex := strings.Repeat("0001", 20)
	d, p := boxDoc(t, "1 0 0 RG 5 w BT 0 0 1 rg 1 Tr /F1 10 Tf 100 900 Td ("+text+") Tj /F2 10 Tf 0 -100 Td <"+hex+"> Tj"+
		" 1 g 2 Tr /F1 10 Tf 0 -100 Td ("+text+") Tj /F2 10 Tf 0 -100 Td <"+hex+"> Tj ET", tinyFonts()...)
	at := boxPage(t, d, p)
	for i, name := range []string{"stroked", "stroked, composite", "filled and stroked", "filled and stroked, composite"} {
		if c := at(205, 905-100*i); c[0] < 250 || c[1] > 128 || c[2] > 128 {
			t.Errorf("%s: %v, want red", name, c)
		}
	}
}

// A font size below the pixel says nothing of glyphs that are many ems large.
func TestSmallSizeOfBigGlyph(t *testing.T) {
	fonts := tinyFonts()
	program := boxTrueType(false, []boxCmap{{3, 1, map[int]int{'A': 1}}}, boxGlyph{}, boxGlyph{"A", [][4]int{{0, 0, 10000, 30000}, {20000, 0, 30000, 30000}}})
	fonts[0].program, fonts[1].program = program, program
	d, p := boxDoc(t, "BT /F1 10 Tf 100 600 Td (A) Tj /F2 10 Tf 0 -400 Td <0001> Tj ET", fonts...)
	at := boxPage(t, d, p)
	for _, y := range []int{605, 895, 205, 495} {
		if a, b, c := at(150, y)[0], at(250, y)[0], at(350, y)[0]; a > 5 || b < 250 || c > 5 {
			t.Errorf("at %d: %d %d %d, want black, white, black", y, a, b, c)
		}
	}
}
