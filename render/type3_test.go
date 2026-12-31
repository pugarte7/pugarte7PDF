package render

import (
	"fmt"
	"testing"
)

// type3Page draws content on a page of 1000 x 1000 where F1 is a Type 3 font, with the extra entries given, whose A is glyph, 1000 units
// a side. resources are those of the page; more objects go from number 7 on.
func type3Page(t *testing.T, resources, font, glyph, content string, more ...[2]string) func(x, y int) [3]int {
	t.Helper()
	d, p := docOf(t, "/Font << /F1 5 0 R >> "+resources, append([][2]string{
		{"", content},
		{"<< /Type /Font /Subtype /Type3 /FontMatrix [.001 0 0 .001 0 0] /FontBBox [0 0 1000 1000] /FirstChar 65 /LastChar 65 " +
			"/Widths [1000] /Encoding << /Differences [65 /A] >> /CharProcs << /A 6 0 R >> " + font + " >>"},
		{"", glyph}}, more...)...)
	return boxPage(t, d, p)
}

// After d1 a glyph only gives a shape, and also its strokes take the colour of the text (table 113).
func TestType3StrokesTakeTheTextColour(t *testing.T) {
	line := " 400 w 0 500 m 1000 500 l S"
	content := "/H gs 1 .5 0 rg 0 0 1 RG BT /F1 1000 Tf (A) Tj ET"
	for _, c := range []struct {
		glyph, alpha string
		want         [3]int
	}{
		{"1000 0 0 0 1000 1000 d1" + line, "1", [3]int{255, 128, 0}},
		{"1000 0 0 0 1000 1000 d1" + line, ".5", [3]int{255, 191, 128}},
		{"1000 0 d0" + line, "1", [3]int{0, 0, 255}},
	} {
		at := type3Page(t, "/ExtGState << /H << /ca "+c.alpha+" >> >>", "/Resources << >>", c.glyph, content)
		if got := at(500, 500); got != c.want {
			t.Errorf("%s, alpha %s: %v, want %v", c.glyph, c.alpha, got, c.want)
		}
	}
}

// The patterns of a Type 3 font are in glyph space, that of its contents; those it takes from the page, in that of the page (8.7.2).
func TestType3PatternSpace(t *testing.T) {
	axial := [2]string{"<< /PatternType 2 /Shading << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 1000 0] /Function << /FunctionType 2 " +
		"/Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >>"}
	tiling := [2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 1000 1000] /XStep 1000 /YStep 1000 /Resources << >>",
		"1 0 0 rg 0 0 500 1000 re f 0 0 1 rg 500 0 500 1000 re f"}
	pattern := "/Pattern << /P 7 0 R >>"
	for _, c := range []struct {
		name, page, font string
		pattern          [2]string
		x                int
		want             [3]int
	}{
		{"axial of the font", "", "/Resources << " + pattern + " >>", axial, 845, [3]int{140, 0, 115}},
		{"axial of the page", pattern, "", axial, 505, [3]int{126, 0, 129}},
		{"tiling of the font", "", "/Resources << " + pattern + " >>", tiling, 820, [3]int{255, 0, 0}},
		{"tiling of the page", pattern, "", tiling, 820, [3]int{0, 0, 255}},
	} {
		at := type3Page(t, c.page, c.font, "1000 0 d0 /Pattern cs /P scn 0 0 1000 1000 re f",
			"BT /F1 100 Tf 800 500 Td (A) Tj -300 0 Td (A) Tj ET", c.pattern)
		got := at(c.x, 550)
		for k := range got {
			if diff := got[k] - c.want[k]; diff < -2 || diff > 2 {
				t.Errorf("%s: %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}

// A form or a Type 3 font without /Resources finds its names in the page, not in the form that uses it (7.8.3); what the page does not
// have, there.
func TestMissingResourcesAreThoseOfThePage(t *testing.T) {
	form := func(resources string) string {
		return "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] " + resources
	}
	paint := func(colour string) [2]string {
		return [2]string{form("/Resources << >>"), colour + " rg 0 0 1000 1000 re f"}
	}
	text, nested := "BT /F1 1000 Tf (A) Tj ET", "/Nested Do"
	inside := func(extra string) string {
		return form("/Resources << /Font << /F1 5 0 R >> /XObject << /Nested 9 0 R " + extra + " >> >>")
	}
	at := type3Page(t, "/XObject << /Drawing 7 0 R /X0 10 0 R /X1 11 0 R /X2 12 0 R /X3 13 0 R /X4 14 0 R >>", "", "1000 0 d0 /Drawing Do",
		"q .1 0 0 .1 0 0 cm /X0 Do Q q .1 0 0 .1 100 0 cm /X1 Do Q q .1 0 0 .1 200 0 cm /X2 Do Q q .1 0 0 .1 300 0 cm /X3 Do Q q .1 0 0 .1 400 0 cm /X4 Do Q",
		paint("0 1 0"), paint("1 0 0"),
		[2]string{form(""), "/Drawing Do"},
		[2]string{inside(""), text}, [2]string{inside("/Drawing 8 0 R"), text},
		[2]string{inside(""), nested}, [2]string{inside("/Drawing 8 0 R"), nested},
		[2]string{form("/Resources << /XObject << /Nested 15 0 R /Only 16 0 R >> >>"), nested},
		[2]string{form(""), "/Only Do"}, paint("0 0 1"))
	green := [3]int{0, 255, 0}
	for i, want := range [][3]int{green, green, green, green, {0, 0, 255}} {
		if got := at(50+100*i, 50); got != want {
			t.Errorf("form %d: %v, want %v", i, got, want)
		}
	}
}

// A pattern cell kept for other pages is not used in one whose resources give other things to the forms in it.
func TestMissingResourcesInACopy(t *testing.T) {
	d, p := docOf(t, "/Pattern << /P 5 0 R >> /XObject << /Drawing 7 0 R /Other 8 0 R >>",
		[2]string{"", "/Pattern cs /P scn 0 0 1000 1000 re f"},
		[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 100 100] /XStep 100 /YStep 100 /Resources << /XObject << /Nested 6 0 R >> >>", "/Nested Do"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100]", "/Drawing Do"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << >>", "0 1 0 rg 0 0 100 100 re f"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << >>", "1 0 0 rg 0 0 100 100 re f"})
	c := NuevasCaches()
	x := d.Dic(p.Recursos["XObject"])
	for _, want := range [][3]byte{{0, 255, 0}, {255, 0, 0}} {
		if got := [3]byte(DibujarPagina(d, p, 100, 100, c)); got != want {
			t.Errorf("%v, want %v", got, want)
		}
		x["Drawing"] = x["Other"]
	}
}

// Text in hidden optional content is not drawn, whatever its rendering mode (8.11.3.1); of these, only 3 counts in a Type 3 font.
func TestHiddenType3Text(t *testing.T) {
	for mode := range 8 {
		for _, c := range []struct {
			group string
			want  [3]int
		}{{"/Hidden", [3]int{255, 255, 255}}, {"/Shown", [3]int{0, 0, 255}}} {
			if mode == 3 {
				c.want = [3]int{255, 255, 255}
			}
			at := type3Page(t, "/Properties << /Hidden << /Type /OCMD /OCGs 7 0 R /P /AllOff >> /Shown 7 0 R >>", "", "1000 0 d0 0 0 1 rg 0 0 1000 1000 re f",
				fmt.Sprintf("1 g 0 0 1000 1000 re f /OC %s BDC BT /F1 400 Tf %d Tr (A) Tj ET EMC", c.group, mode), [2]string{"<< /Type /OCG /Name (Layer) >>"})
			if got := at(200, 200); got != c.want {
				t.Errorf("mode %d, %s: %v, want %v", mode, c.group, got, c.want)
			}
		}
	}
}

// A coloured glyph gives only its shape to a d1 glyph, and to an uncoloured cell, that shows it: their colours are ignored (8.6.8).
func TestColouredGlyphInAShape(t *testing.T) {
	const text = "BT /F2 1000 Tf (A) Tj ET"
	font := "/Resources << /Font << /F2 7 0 R >> /XObject << /Form 9 0 R >> >>"
	for _, c := range []struct{ glyph, content string }{
		{"1000 0 0 0 1000 1000 d1 " + text, "0 0 1 rg BT /F1 1000 Tf (A) Tj ET"},
		{"1000 0 0 0 1000 1000 d1 /Form Do", "0 0 1 rg BT /F1 1000 Tf (A) Tj ET"},
		{"1000 0 d0", "/Uncoloured cs 0 0 1 /Cell scn 0 0 1000 1000 re f"},
	} {
		at := type3Page(t, "/ColorSpace << /Uncoloured [/Pattern /DeviceRGB] >> /Pattern << /Cell 10 0 R >>", font, c.glyph, c.content,
			[2]string{"<< /Type /Font /Subtype /Type3 /FontMatrix [.001 0 0 .001 0 0] /FontBBox [0 0 1000 1000] /FirstChar 65 /LastChar 65 " +
				"/Widths [1000] /Encoding << /Differences [65 /A] >> /CharProcs << /A 8 0 R >> /Resources << >> >>"},
			[2]string{"", "1000 0 d0 0 1 0 rg 0 1 0 RG 500 w 250 250 500 500 re B"},
			[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] " + font, text},
			[2]string{"/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 1000 1000] /XStep 1000 /YStep 1000 " + font, text})
		for _, x := range []int{100, 500} {
			if got := at(x, 500); got != [3]int{0, 0, 255} {
				t.Errorf("%s, at %d: %v, want blue", c.glyph, x, got)
			}
		}
	}
}

// Outside the description of a glyph d1 means nothing (table 113): the colours after it count.
func TestStrayD1(t *testing.T) {
	form := "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << >>"
	stray := "1000 0 0 0 1000 1000 d1 0 1 0 rg 0 0 1000 1000 re f"
	for _, content := range []string{stray, "/Form Do", "BT /F1 1000 Tf (A) Tj ET", "/Pattern cs /Cell scn 0 0 1000 1000 re f"} {
		at := type3Page(t, "/XObject << /Form 7 0 R >> /Pattern << /Cell 8 0 R >>", "", "1000 0 d0 /Form Do", "0 0 1 rg "+content, [2]string{form, stray},
			[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 1000 1000] /XStep 1000 /YStep 1000 /Resources << >>", stray})
		if got := at(500, 500); got != [3]int{0, 255, 0} {
			t.Errorf("%s: %v, want green", content, got)
		}
	}
}
