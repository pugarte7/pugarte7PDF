package render

import (
	"fmt"
	"testing"
)

// A cell painted on a canvas that takes its memory late is as it would be on another.
func TestLateCellsLookTheSame(t *testing.T) {
	defer func(n int) { lateDepth = n }(lateDepth)
	const all = "/Pattern << /Small 6 0 R /Blend 7 0 R /Large 8 0 R /Plain 9 0 R >> /XObject << /G 10 0 R /I 11 0 R >> " +
		"/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 1000 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >> " +
		"/ExtGState << /Half << /ca .5 /CA .5 >> /Multiply << /BM /Multiply >> /Darken << /BM /Darken >> /Soft << /SMask << /S /Luminosity /G 12 0 R >> >> >>"
	cell := func(size, step float64) string {
		return fmt.Sprintf("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %g %g] /XStep %g /YStep %g /Resources << %s >>", size, size, step, step, all)
	}
	shapes := map[string]string{
		"fills, lines and clips": ".9 .9 .2 rg 0 0 1000 1000 re f .2 .4 .8 rg 100 100 m 900 200 l 500 900 l f 0 .6 0 RG 30 w 100 900 m 900 100 l S " +
			"q 500 500 m 950 500 l 500 950 l h W n 1 0 0 rg 0 0 1000 1000 re f Q 1 0 1 rg 3 3 5 5 re f",
		"a tiling inside another": "/Pattern cs /Small scn 100 100 m 900 200 l 500 900 l f /Pattern CS /Small SCN 60 w 100 900 m 900 900 l S",
		"cells that blend":        "1 1 0 rg 0 0 1000 1000 re f /Pattern cs /Blend scn 100 100 800 800 re f /Darken gs .5 .7 .9 rg 0 0 500 1000 re f",
		"cells in place":          "/Pattern cs /Large scn 0 0 1000 1000 re f /Half gs /Large scn 200 200 m 900 300 l 400 900 l f",
		"touching cells in place": "/Pattern cs /Plain scn 0 0 1000 1000 re f",
		"groups and masks":        "/Half gs /G Do /Soft gs .2 .8 .2 rg 0 0 1000 1000 re f",
		"images and shadings":     "q 800 0 0 800 100 100 cm /I Do Q q 0 0 500 500 re W n /S sh Q q .7 .7 -.7 .7 500 0 cm 300 0 0 300 0 0 cm /I Do Q",
	}
	for name, shape := range shapes {
		draw := func(depth int) []byte {
			lateDepth = depth
			b, _ := drawOf(t, 300, "/Pattern << /P 5 0 R >>",
				[2]string{"", ".9 1 .9 rg 0 0 1000 1000 re f /Pattern cs .7 0 0 .7 0 0 cm /P scn 0 0 1500 1500 re f"},
				[2]string{cell(1000, 1000) + " /Matrix [.4 .02 -.02 .4 0 0]", shape},
				[2]string{cell(150, 150), ".9 .3 .1 rg 0 0 90 90 re f .5 G 5 w 20 20 m 140 100 l S"},
				[2]string{cell(150, 150), "/Multiply gs .3 .9 .9 rg 0 0 90 90 re f .9 .4 .9 rg 40 40 80 80 re f"},
				[2]string{cell(9000, 9500), ".1 .3 .9 rg 0 0 700 700 re f /Pattern cs /Small scn 300 300 600 600 re f"},
				[2]string{cell(700, 700) + " /Matrix [9 1 -1 9 0 0]", ".1 .3 .9 rg 0 0 40 40 re f 1 0 0 rg 20 20 70 70 re f"},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency >> /Resources << " + all + " >>",
					"1 0 0 rg 100 100 500 500 re f /Multiply gs 0 1 1 rg 300 300 500 500 re f /Pattern cs /Small scn 0 0 1000 300 re f"},
				[2]string{"/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceGray /BitsPerComponent 8", "\x00\x60\xc0\xff"},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>", ".5 g 0 0 1000 700 re f"})
			return b
		}
		if mean, worst := distance(draw(0), draw(1000), 300); worst > 0 {
			t.Errorf("%s: %.3f away, and %.3f in the worst row", name, mean, worst)
		}
	}
}
