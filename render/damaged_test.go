package render

import (
	"fmt"
	"testing"

	"pugarte7pdf/pdf"
)

const plainRed = "<< /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >>"

// A function that lacks part of its samples, of its program or of its limits is not valid.
func TestCutFunctions(t *testing.T) {
	const sampled, program = "/FunctionType 0 /Domain [0 1] /Range [0 1 0 1 0 1] /Size [2] /BitsPerSample 8", "/FunctionType 4 /Domain [0 1] /Range [0 1 0 1 0 1]"
	for _, c := range []struct {
		name, object string
		valid        bool
	}{
		{"samples", stream(sampled, "\xff\x00\x00\xff\x00\x00"), true},
		{"one sample less", stream(sampled, "\xff\x00\x00\xff\x00"), false},
		{"no samples", stream(sampled, ""), false},
		{"program", stream(program, "{ pop 1 0 0 } "), true},
		{"program and something else", stream(program, "{ pop 1 0 0 } } 7 {"), true},
		{"program without its end", stream(program, "{ pop 1 0 0 "), false},
		{"program without its start", stream(program, "pop 1 0 0 }"), false},
		{"program that ends in a block", stream(program, "{ pop 1 0 0 true { 2 mul }"), false},
		{"pieces", "<< /FunctionType 3 /Domain [0 1] /Functions [" + plainRed + plainRed + "] /Bounds [.5] /Encode [0 1 0 1] >>", true},
		{"pieces without limits", "<< /FunctionType 3 /Domain [0 1] /Functions [" + plainRed + plainRed + "] /Encode [0 1 0 1] >>", false},
	} {
		d, _ := docOf(t, "", [2]string{"", "0 g"}, [2]string{c.object, ""})
		if f := NuevasCaches().funcion(d, pdf.Ref{N: 5}); (f != nil) != c.valid {
			t.Errorf("%s: valid %v, want %v", c.name, f != nil, c.valid)
		}
	}
}

// shadingWith paints a shading with that function over a green page, with sh and as a pattern with a blue background.
func shadingWith(t *testing.T, function string, objs ...string) (direct, pattern [3]int) {
	t.Helper()
	const resources, page = "/Shading << /S 7 0 R >> /Pattern << /P << /PatternType 2 /Shading 7 0 R >> >>", "0 1 0 rg 0 0 100 100 re f "
	objs = append([]string{"<< /ShadingType 2 /ColorSpace /DeviceRGB /Background [0 0 1] /Coords [0 0 60 0] /Function " + function + " >>"}, objs...)
	return puntoDe(t, 40, 50, resources, page+"/S sh", objs...), puntoDe(t, 80, 50, resources, page+"/Pattern cs /P scn 0 0 100 100 re f", objs...)
}

// Without a function that gives all its components, a shading paints nothing, and neither does its background.
func TestShadingWithoutFunction(t *testing.T) {
	const gray = "<< /FunctionType 2 /Domain [0 1] /C0 [.5] /C1 [.5] /N 1 >>"
	green := [3]int{0, 255, 0}
	for _, c := range []struct {
		name, function string
		direct         [3]int // green: nothing is painted
	}{
		{"valid", plainRed, [3]int{255, 0, 0}},
		{"three of one component", "[" + gray + gray + gray + "]", [3]int{128, 128, 128}},
		{"null", "null", green},
		{"missing", "99 0 R", green},
		{"without type", "<< /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >>", green},
		{"two of one component", "[" + gray + gray + "]", green},
		{"one of three that is not valid", "[" + gray + " null " + gray + "]", green},
		{"empty list", "[]", green},
	} {
		background := [3]int{0, 0, 255}
		if c.direct == green {
			background = green
		}
		if direct, pattern := shadingWith(t, c.function); !pareceA(direct, c.direct) || !pareceA(pattern, background) {
			t.Errorf("%s: %v and %v instead of %v and %v", c.name, direct, pattern, c.direct, background)
		}
	}
}

// A list with a single function that gives all the components is that function, as in other readers: the standard says nothing.
func TestListOfOneFunction(t *testing.T) {
	want := [3]int{255, 51, 102}
	if direct, _ := shadingWith(t, "[<< /FunctionType 2 /Domain [0 1] /C0 [1 .2 .4] /C1 [1 .2 .4] /N 1 >>]"); !pareceA(direct, want) {
		t.Errorf("%v instead of %v", direct, want)
	}
}

// A colour space that cannot be understood is not one: cs leaves the colour as it was, and images and shadings with it are not painted.
// A soft mask still counts: it can only be gray.
func TestUnusableSpaces(t *testing.T) {
	const page = "0 1 0 rg 0 0 100 100 re f "
	green := [3]int{0, 255, 0}
	for _, space := range []string{"/Nope", "[/Nope]", "[]", "3", "/Lab", "[/ICCBased null]", "[/ICCBased 8 0 R]", "[/ICCBased 9 0 R]",
		"[/Indexed /DeviceRGB 255]", "[/Indexed /Nope 1 <FF00000000FF>]", "[/Indexed [/Indexed /DeviceRGB 1 <FF00000000FF>] 1 <0100>]", "[/Indexed /Pattern 1 <0100>]",
		"[/Separation /T /DeviceRGB]", "[/Separation /T /Nope " + plainRed + "]", "[/Separation /T /Pattern " + plainRed + "]", "[/DeviceN [] /DeviceRGB " + plainRed + "]",
		"[/Separation /T /DeviceRGB null]", "[/DeviceN [/T /U] /DeviceRGB 99 0 R]", "[/Indexed /DeviceRGB 1 99 0 R]"} {
		resources := "/ColorSpace << /X " + space + " >> /XObject << /I 7 0 R /J 10 0 R >> /Shading << /S << /ShadingType 2 /ColorSpace " + space +
			" /Coords [0 0 100 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >> >> >>"
		image := stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace "+space, "\xff\x00\x00")
		for _, content := range []string{"/X cs 0 0 100 100 re f", "0 1 0 RG /X CS 200 w 0 0 m 100 100 l S", "q 100 0 0 100 0 0 cm /I Do Q", "/S sh", "q 100 0 0 100 0 0 cm /J Do Q",
			"q 100 0 0 100 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /X /F /AHx ID FF0000> EI Q"} {
			if v := puntoDe(t, 50, 50, resources, page+content, image, stream("/N 2", "xx"), stream("", "xx"),
				stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 11 0 R", "\xff\x00\x00"),
				stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace "+space, "\x00")); !pareceA(v, green) {
				t.Errorf("%s, %s: %v instead of %v", space, content, v, green)
			}
		}
	}
}

// Table 89: an image needs its colour space, and without one no reader paints it. A stencil has none, and that of a soft mask is known;
// a JBIG2 is black and white, and other readers paint it.
func TestImageWithoutSpace(t *testing.T) {
	const page, use = "0 1 0 rg 0 0 100 100 re f ", "0 0 1 rg 100 0 0 100 0 0 cm "
	const image = "/Subtype /Image /Width 1 /Height 1 "
	green, blue, black := [3]int{0, 255, 0}, [3]int{0, 0, 255}, [3]int{}
	objs := []string{
		stream(image+"/BitsPerComponent 8", "\xff\x00\x00"),
		stream(image+"/BitsPerComponent 8 /ColorSpace 99 0 R", "\xff\x00\x00"),
		stream(image+"/BitsPerComponent 1", "\x00"),
		stream(image+"/ImageMask true", "\x00"),
		stream(image+"/BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 12 0 R", "\x00\x00\xff"),
		stream(image+"/BitsPerComponent 8", "\xff"),
		stream(image+"/BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 14 0 R", "\x00\x00\xff"),
		stream(image+"/BitsPerComponent 8", "\x00"),
		stream(image+"/BitsPerComponent 1 /Filter /JBIG2Decode", jbig2Page(1, 1)),
	}
	for _, c := range []struct {
		content string
		want    [3]int
	}{
		{"/I7 Do", green}, {"/I8 Do", green}, {"/I9 Do", green}, {"/I10 Do", blue}, {"/I11 Do", blue}, {"/I13 Do", green}, {"/I15 Do", black},
		{"BI /W 1 /H 1 /BPC 8 /F /AHx ID FF> EI", green}, {"BI /W 1 /H 1 /IM true /F /AHx ID 00> EI", blue},
	} {
		if v := puntoDe(t, 50, 50, "/XObject << /I7 7 0 R /I8 8 0 R /I9 9 0 R /I10 10 0 R /I11 11 0 R /I13 13 0 R /I15 15 0 R >>", page+use+c.content, objs...); !pareceA(v, c.want) {
			t.Errorf("%s: %v instead of %v", c.content, v, c.want)
		}
	}
}

// A mesh whose numbers do not have one of the sizes of tables 82 to 84 is not valid.
func TestMeshBits(t *testing.T) {
	green, red := [3]int{0, 255, 0}, [3]int{255, 0, 0}
	for _, c := range []struct {
		kind, flag, coordinate, component int
		want                              [3]int
	}{
		{4, 8, 8, 8, red}, {4, 2, 8, 8, red}, {4, 0, 8, 8, green}, {4, 3, 8, 8, green}, {4, 16, 8, 8, green}, {4, 8, 7, 8, green}, {4, 8, 0, 8, green}, {4, 8, 8, 7, green},
		{4, 8, 8, 24, green}, {5, 0, 8, 8, red}, {5, 0, 9, 8, green}, {6, 8, 8, 8, red}, {6, 1, 8, 8, green}, {7, 8, 8, 8, red}, {7, 12, 8, 8, green},
	} {
		var w bitWriter
		put := func(points [][2]float64, colours int) {
			for i, p := range points {
				if c.kind == 4 || i == 0 && c.kind > 5 {
					w.put(0, c.flag)
				}
				w.put(uint64(p[0]), c.coordinate)
				if w.put(uint64(p[1]), c.coordinate); colours == 0 {
					w.put(1<<c.component-1, c.component)
				}
				if c.kind == 4 {
					w.pad()
				}
			}
			for range colours {
				w.put(1<<c.component-1, c.component)
			}
		}
		switch c.kind {
		case 4:
			put([][2]float64{{0, 0}, {120, 0}, {0, 120}}, 0)
		case 5:
			put([][2]float64{{0, 0}, {120, 0}, {0, 120}, {120, 120}}, 0)
		case 6:
			put(outline(0, 0, 99)[:12], 4)
		case 7:
			put(outline(0, 0, 99), 4)
		}
		mesh := stream(fmt.Sprintf("/ShadingType %d /ColorSpace [/Separation /T /DeviceRGB %s] /BitsPerFlag %d /BitsPerCoordinate %d /BitsPerComponent %d /VerticesPerRow 2 /Decode [0 %d 0 %[6]d 0 1]",
			c.kind, plainRed, c.flag, c.coordinate, c.component, 1<<c.coordinate-1), string(w.b))
		if v := puntoDe(t, 30, 30, "/Shading << /S 7 0 R >>", "0 1 0 rg 0 0 100 100 re f /S sh", mesh); !pareceA(v, c.want) {
			t.Errorf("type %d, bits %d, %d and %d: %v instead of %v", c.kind, c.flag, c.coordinate, c.component, v, c.want)
		}
	}
}

// There are seven types of shading: another number paints nothing, not even the background.
func TestShadingType(t *testing.T) {
	green := [3]int{0, 255, 0}
	for _, kind := range []string{"0", "8", "-2", "/X", "null"} {
		shading := "<< /ShadingType " + kind + " /ColorSpace /DeviceRGB /Background [0 0 1] /Coords [0 0 100 0] /Function " + plainRed + " >>"
		if v := puntoDe(t, 50, 50, "/Pattern << /P << /PatternType 2 /Shading 7 0 R >> >>", "0 1 0 rg 0 0 100 100 re f /Pattern cs /P scn 0 0 100 100 re f", shading); !pareceA(v, green) {
			t.Errorf("type %s: %v instead of %v", kind, v, green)
		}
	}
}
