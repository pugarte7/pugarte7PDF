package render

import (
	"fmt"
	"testing"
)

func stream(dict, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

const wholePage = " 0 0 100 100 re f"

// /DefaultRGB, /DefaultGray and /DefaultCMYK replace the device spaces wherever these are written: named, in an array, or under a special
// space (8.6.5.6). Here they turn red, black and black into blue.
func TestDefaultSpacesEverywhere(t *testing.T) {
	const (
		rgb  = "/DefaultRGB [/DeviceN [/X /Y /Z] /DeviceRGB 7 0 R]"
		gray = "/DefaultGray [/Separation /X /DeviceRGB 8 0 R]"
		cmyk = "/DefaultCMYK [/DeviceN [/W /X /Y /Z] /DeviceRGB 9 0 R]"
	)
	objs := []string{
		stream("/FunctionType 4 /Domain [0 1 0 1 0 1] /Range [0 1 0 1 0 1]", "{ exch 3 -1 roll }"), // 7: red and blue exchanged
		"<< /FunctionType 2 /Domain [0 1] /C0 [0 0 1] /C1 [1 1 1] /N 1 >>",                         // 8
		stream("/FunctionType 4 /Domain [0 1 0 1 0 1 0 1] /Range [0 1 0 1 0 1]", "{ pop pop pop pop 0 0 1 }"),
		"<< /FunctionType 2 /Domain [0 1] /C0 [1 1 1] /C1 [1 0 0] /N 1 >>", // 10: a tint of red
		stream("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9 /Resources << >>", "0 0 9 9 re f"),
		"/DeviceRGB",   // 12
		"[/DeviceRGB]", // 13
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/DeviceRGB]", "\xff\x00\x00"),
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/Indexed /DeviceRGB 1 <0000FFFF0000>]", "\x01"),
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/Separation /T [/DeviceRGB] 10 0 R]", "\xff"),
		"<< /ShadingType 2 /ColorSpace [/Separation /T /DeviceRGB 10 0 R] /Coords [0 0 1 0] /Extend [true true] " + // 17
			"/Function << /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [1] /N 1 >> >>",
		form("/BBox [0 0 100 100] /Resources << /ColorSpace << /A 13 0 R >> >>", "/A cs 1 0 0 sc 0 0 50 100 re f"),
	}
	const resources = " /Pattern << /P 11 0 R >> /XObject << /I1 14 0 R /I2 15 0 R /I3 16 0 R /F 18 0 R >> /Shading << /S 17 0 R >>"
	for _, c := range []struct{ name, spaces, content string }{
		{"rg", rgb, "1 0 0 rg" + wholePage},
		{"g", gray, "0 g" + wholePage},
		{"k", cmyk, "0 0 0 1 k" + wholePage},
		{"device name", rgb, "/DeviceRGB cs 1 0 0 sc" + wholePage},
		{"resource with a name", rgb + " /A /DeviceRGB", "/A cs 1 0 0 sc" + wholePage},
		{"resource with a reference to a name", rgb + " /A 12 0 R", "/A cs 1 0 0 sc" + wholePage},
		{"resource with an array", rgb + " /A [/DeviceRGB]", "/A cs 1 0 0 sc" + wholePage},
		{"resource with a reference to an array", rgb + " /A 13 0 R", "/A cs 1 0 0 sc" + wholePage},
		{"gray array", gray + " /A [/DeviceGray]", "/A cs 0 sc" + wholePage},
		{"cmyk array", cmyk + " /A [/DeviceCMYK]", "/A cs 0 0 0 1 sc" + wholePage},
		{"base of Indexed", rgb + " /A [/Indexed /DeviceRGB 1 <0000FFFF0000>]", "/A cs 1 sc" + wholePage},
		{"gray base of Indexed", gray + " /A [/Indexed /DeviceGray 1 <FF00>]", "/A cs 1 sc" + wholePage},
		{"alternate of Separation", rgb + " /A [/Separation /T /DeviceRGB 10 0 R]", "/A cs 1 sc" + wholePage},
		{"alternate of DeviceN", rgb + " /A [/DeviceN [/T] /DeviceRGB 10 0 R]", "/A cs 1 sc" + wholePage},
		{"base of an Indexed over a Separation", rgb + " /A [/Indexed [/Separation /T [/DeviceRGB] 10 0 R] 1 <00FF>]", "/A cs 1 sc" + wholePage},
		{"under a pattern", rgb + " /A [/Pattern /DeviceRGB]", "/A cs 1 0 0 /P scn" + wholePage},
		{"image", rgb, "100 0 0 100 0 0 cm /I1 Do"},
		{"Indexed image", rgb, "100 0 0 100 0 0 cm /I2 Do"},
		{"Separation image", rgb, "100 0 0 100 0 0 cm /I3 Do"},
		{"inline image", rgb + " /A 13 0 R", "100 0 0 100 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /A /F /AHx ID FF0000> EI"},
		{"inline Indexed image", rgb, "100 0 0 100 0 0 cm BI /W 1 /H 1 /BPC 8 /CS [/I /RGB 1 <0000FFFF0000>] /F /AHx ID 01> EI"},
		{"shading", rgb, "/S sh"},
	} {
		if p := puntoDe(t, 50, 50, "/ColorSpace << "+c.spaces+" >>"+resources, c.content, objs...); !pareceA(p, [3]int{0, 0, 255}) {
			t.Errorf("%s: %v instead of blue", c.name, p)
		}
	}

	// The same array under other resources, without the default, is still red.
	content := "/A cs 1 0 0 sc" + wholePage + " /F Do"
	for x, want := range map[int][3]int{25: {255, 0, 0}, 75: {0, 0, 255}} {
		if p := puntoDe(t, x, 50, "/ColorSpace << "+rgb+" /A 13 0 R >>"+resources, content, objs...); !pareceA(p, want) {
			t.Errorf("a form with its own resources, at %d: %v instead of %v", x, p, want)
		}
	}

	// Lab, Indexed and Pattern cannot be a default space, nor one with other components.
	for _, s := range []string{"/DefaultRGB [/Lab << /WhitePoint [.95 1 1.09] >>]", "/DefaultRGB /DeviceGray"} {
		if p := puntoDe(t, 50, 50, "/ColorSpace << "+s+" >>", "1 0 0 rg"+wholePage, objs...); !pareceA(p, [3]int{255, 0, 0}) {
			t.Errorf("%s: %v instead of red", s, p)
		}
	}
	if p := puntoDe(t, 50, 50, "/ColorSpace << /DefaultGray [/Indexed /DeviceRGB 1 <FF000000FF00>] >>", "0 g"+wholePage, objs...); !pareceA(p, [3]int{0, 0, 0}) {
		t.Errorf("Indexed as the default of gray: %v instead of black", p)
	}
}

// The colorant /None leaves no mark (8.6.6.4 and 5), whatever is painted with it and also as the base of Indexed or of a pattern.
func TestNoneColorant(t *testing.T) {
	const (
		none  = "[/Separation /None /DeviceRGB 7 0 R]"
		nones = "[/DeviceN [/None /None] /DeviceRGB 8 0 R]"
		axial = "/ShadingType 2 /Coords [0 0 100 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /N 1 /C0 [1 1] /C1 [1 1] >>"
	)
	var mesh bitWriter
	for _, v := range [3][2]uint64{{0, 0}, {65535, 0}, {0, 65535}} {
		mesh.put(v[0], 16)
		mesh.put(v[1], 16)
		mesh.put(255, 8)
	}
	objs := []string{
		"<< /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >>",
		stream("/FunctionType 4 /Domain [0 1 0 1] /Range [0 1 0 1 0 1]", "{ pop pop 1 0 0 }"),
		stream("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9 /Resources << >>", "0 0 9 9 re f"),       // 9
		stream("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 90 90] /XStep 90 /YStep 90 /Resources << >>", "0 0 90 90 re f"), // 10
		stream("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9 /Resources << >>", "0 1 1 rg 0 0 9 9 re f"),
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace "+none, "\xff"), // 12
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/Indexed "+none+" 1 <00FF>]", "\x01"),
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace "+nones, "\xff\xff"),
		stream(fmt.Sprintf("/ShadingType 5 /VerticesPerRow 2 /BitsPerCoordinate 16 /BitsPerComponent 8 /Decode [0 100 0 100 0 1] /ColorSpace %s", none), // 15
			string(mesh.b)+string(mesh.b[len(mesh.b)-5:])),
	}
	resources := "/ColorSpace << /A " + none + " /I [/Indexed " + none + " 1 <00FF>] /P [/Pattern " + none + "] >> /Pattern << /T 9 0 R /G 10 0 R /C 11 0 R " +
		"/S << /PatternType 2 /Shading << /Background [1 1] /ColorSpace " + nones + axial + " >> >> /M << /PatternType 2 /Shading 15 0 R >> >> " +
		"/XObject << /I1 12 0 R /I2 13 0 R /I3 14 0 R >> /Shading << /S << /ColorSpace " + nones + axial + " >> /M 15 0 R >>"
	for _, c := range []struct {
		content string
		want    [3]int
	}{
		{"/A cs 1 scn" + wholePage, [3]int{255, 255, 0}},
		{"/I cs 1 sc" + wholePage, [3]int{255, 255, 0}},
		{"/P cs 1 /T scn" + wholePage, [3]int{255, 255, 0}},
		{"/P cs 1 /G scn" + wholePage, [3]int{255, 255, 0}},
		{"/P cs 1 /C scn" + wholePage, [3]int{0, 255, 255}}, // the cells have their own colour
		{"/Pattern cs /S scn" + wholePage, [3]int{255, 255, 0}},
		{"/Pattern cs /M scn" + wholePage, [3]int{255, 255, 0}},
		{"/S sh", [3]int{255, 255, 0}},
		{"/M sh", [3]int{255, 255, 0}},
		{"100 0 0 100 0 0 cm /I1 Do", [3]int{255, 255, 0}},
		{"100 0 0 100 0 0 cm /I2 Do", [3]int{255, 255, 0}},
		{"100 0 0 100 0 0 cm /I3 Do", [3]int{255, 255, 0}},
		{"100 0 0 100 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /A /F /AHx ID FF> EI", [3]int{255, 255, 0}},
	} {
		if p := puntoDe(t, 40, 40, resources, "1 1 0 rg"+wholePage+" "+c.content, objs...); !pareceA(p, c.want) {
			t.Errorf("%s: %v instead of %v", c.content, p, c.want)
		}
	}
}

// L* goes from 0 to 100 and the others in their /Range; what falls outside is the nearest valid value (8.6.5.4), and the initial colour too.
func TestLabRange(t *testing.T) {
	const narrow = "/ColorSpace << /L [/Lab << /WhitePoint [.9505 1 1.089] /Range [-20 20 -20 20] >>] /D [/Lab << /WhitePoint [.9505 1 1.089] >>] " +
		"/R [/Lab << /WhitePoint [.9505 1 1.089] /Range [100 127 -128 127] >>] >>"
	for content, same := range map[string]string{
		"/L cs 50 100 0 sc":   "/D cs 50 20 0 sc",
		"/L cs 50 0 -100 sc":  "/D cs 50 0 -20 sc",
		"/D cs 60 -300 30 sc": "/D cs 60 -100 30 sc",
		"/D cs 150 60 0 sc":   "/D cs 100 60 0 sc",
		"/D cs -50 60 0 sc":   "/D cs 0 60 0 sc",
		"/R cs":               "/D cs 0 100 0 sc",
	} {
		a, b := puntoDe(t, 50, 50, narrow, content+wholePage), puntoDe(t, 50, 50, narrow, same+wholePage)
		if a != b {
			t.Errorf("%s: %v instead of %v", content, a, b)
		}
	}
	for content, want := range map[string][3]int{"/L cs 50 100 0 sc": {152, 107, 120}, "/L cs 50 0 -100 sc": {98, 120, 153}, "/R cs": {97, 0, 7}} {
		if p := puntoDe(t, 50, 50, narrow, content+wholePage); !pareceA(p, want) {
			t.Errorf("%s: %v instead of %v", content, p, want)
		}
	}
}

// A white point that is not that of the screen is adapted as a whole, with the method of Bradford like the ICC profiles, not X, Y and Z each on its
// own: the saturated colours of a space in D50 change by tens of levels.
func TestWhitePoint(t *testing.T) {
	const (
		d50   = "/WhitePoint [.9642 1 .8249]"
		d65   = "/WhitePoint [.9505 1 1.089]"
		a     = "/WhitePoint [1.0985 1 .3558]"
		bases = "/ColorSpace << /L [/Lab << " + d50 + " /Range [-128 127 -128 127] >>] /L65 [/Lab << " + d65 + " /Range [-128 127 -128 127] >>] " +
			"/LA [/Lab << " + a + " >>] /C [/CalRGB << " + d50 + " /Gamma [2.2 2.2 2.2] /Matrix [.4360747 .2225045 .0139322 .3850649 .7168786 .0971045 .1430804 .0606169 .7141733] >>] " +
			"/C65 [/CalRGB << " + d65 + " /Gamma [2.2 2.2 2.2] /Matrix [.4124 .2126 .0193 .3576 .7152 .1192 .1805 .0722 .9505] >>] >>"
	)
	for content, want := range map[string][3]int{
		"/L cs 70 -20 -35 sc":   {76, 183, 234},
		"/L cs 22 52 -73 sc":    {64, 2, 166},
		"/L cs 50 0 0 sc":       {119, 119, 119},
		"/LA cs 50 0 0 sc":      {119, 119, 119},
		"/LA cs 100 0 0 sc":     {255, 255, 255},
		"/L65 cs 70 -20 -35 sc": {37, 184, 234},
		"/C cs 0 1 0 sc":        {0, 255, 0},
		"/C cs 1 0 0 sc":        {255, 0, 0},
		"/C cs .5 .2 .8 sc":     {128, 48, 205}, // 2.2 is not quite the curve of sRGB
		"/C65 cs .5 .2 .8 sc":   {128, 48, 205}, // 2.2 is not quite the curve of sRGB
	} {
		if p := puntoDe(t, 50, 50, bases, content+wholePage); !pareceA(p, want) {
			t.Errorf("%s: %v instead of %v", content, p, want)
		}
	}
}

// cs and CS with the name of nothing change neither the space nor the colour, as in other readers: the standard says nothing.
func TestUnknownSpace(t *testing.T) {
	const resources = "/ColorSpace << /Gone 99 0 R /Known [/Separation /T /DeviceRGB 7 0 R] >>"
	tint := "<< /FunctionType 2 /Domain [0 1] /C0 [1 1 1] /C1 [0 1 0] /N 1 >>"
	for _, c := range []struct {
		content string
		want    [3]int
	}{
		{"1 .5 0 rg /Nope cs " + wholePage, [3]int{255, 128, 0}},
		{"1 .5 0 rg /Nope cs 0 0 1 scn " + wholePage, [3]int{0, 0, 255}},
		{"1 .5 0 rg /Gone cs " + wholePage, [3]int{255, 128, 0}},
		{"/Known cs .5 scn /Nope cs " + wholePage, [3]int{128, 255, 128}},
		{"1 .5 0 RG /Nope CS 100 w 0 50 m 100 50 l S", [3]int{255, 128, 0}},
		{"1 .5 0 rg /Known cs " + wholePage, [3]int{0, 255, 0}},
		{"1 .5 0 rg /DeviceRGB cs " + wholePage, [3]int{0, 0, 0}},
	} {
		if v := puntoDe(t, 50, 50, resources, c.content, tint); !pareceA(v, c.want) {
			t.Errorf("%s: %v instead of %v", c.content, v, c.want)
		}
	}
}

// CalCMYK was never finished: its colours are those of DeviceCMYK (note 1 of 8.6.5.1).
func TestCalCMYK(t *testing.T) {
	want := puntoDe(t, 50, 50, "", "1 0 .5 0 k"+wholePage)
	for _, space := range []string{"/CalCMYK", "[/CalCMYK << /WhitePoint [.95 1 1.09] >>]"} {
		if v := puntoDe(t, 50, 50, "/ColorSpace << /X "+space+" >>", "/X cs 1 0 .5 0 sc"+wholePage); v != want {
			t.Errorf("%s: %v instead of %v", space, v, want)
		}
	}
}
