package render

import "testing"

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
