package render

import (
	"strings"
	"testing"
)

// /TR and /TR2 change the device colour of what is painted opaquely (10.4, 11.7.5.2).
func TestTransferFunction(t *testing.T) {
	const (
		invert = "<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>"
		square = "1 0 0 rg 0 0 100 100 re f"
		red    = "<< /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >>"
	)
	resources := "/ExtGState << /One << /TR " + invert + " >> /Second << /TR /Identity /TR2 " + invert + " >> /Default << /TR " + invert + " /TR2 /Default >> " +
		"/Four << /TR [" + strings.Repeat(invert+" ", 4) + "] >> /Green << /TR [/Identity " + invert + " /Identity /Identity] >> /None << /TR /Identity >> " +
		"/Half << /ca .5 >> /Multiply << /BM /Multiply >> /Mask << /SMask << /S /Luminosity /G 9 0 R >> >> >> " +
		"/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 100 0] /Extend [true true] /Function " + red + " >> /M 10 0 R >> " +
		"/Pattern << /T 7 0 R /U 11 0 R /H << /PatternType 2 /Shading << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 100 0] /Extend [true true] /Function " + red + " >> >> >> " +
		"/ColorSpace << /P [/Pattern /DeviceRGB] >> /XObject << /F 8 0 R /G 9 0 R /I 12 0 R /J 13 0 R >>"
	cell := func(kind, content string) string {
		return stream("/PatternType 1 /TilingType 1 /BBox [0 0 10 10] /XStep 10 /YStep 10 /Resources << >> /PaintType "+kind, content)
	}
	mesh := ""
	for _, v := range [][2]byte{{0, 0}, {255, 0}, {0, 255}, {255, 255}} {
		mesh += string([]byte{v[0], v[1], 255, 0, 0})
	}
	image := "/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB "
	objs := []string{
		cell("1", "1 0 0 rg 0 0 10 10 re f"), // 7
		form("/BBox [0 0 100 100]", square),
		form("/BBox [0 0 100 100] /Group << /S /Transparency /CS /DeviceRGB /I true >>", square),
		stream("/ShadingType 5 /VerticesPerRow 2 /BitsPerCoordinate 8 /BitsPerComponent 8 /Decode [0 100 0 100 0 1 0 1 0 1] /ColorSpace /DeviceRGB", mesh), // 10
		cell("2", "0 0 10 10 re f"),
		stream(image, "\xff\x00\x00"),
		stream(image+"/SMask 14 0 R", "\xff\x00\x00"),
		stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", "\xff"), // 14
	}
	cyan, plain := [3]int{0, 255, 255}, [3]int{255, 0, 0}
	for _, c := range []struct {
		name, content string
		want          [3]int
	}{
		{"one function", "/One gs " + square, cyan},
		{"TR2 goes before TR", "/Second gs " + square, cyan},
		{"back to the default", "/One gs /Default gs " + square, plain},
		{"four functions", "/Four gs " + square, cyan},
		{"some of them", "/Green gs " + square, [3]int{255, 255, 0}},
		{"identity", "/One gs /None gs " + square, plain},
		{"after Q", "q /One gs Q " + square, plain},
		{"stroke", "/One gs 1 0 0 RG 100 w 0 50 m 100 50 l S", cyan},
		{"small ones", "/One gs 1 0 0 rg " + strings.Repeat("49 49 3 3 re f ", 3), cyan},
		{"clipped", "/One gs 0 0 m 100 0 l 100 100 l 0 100 l h W n " + square, cyan},
		{"image", "/One gs 100 0 0 100 0 0 cm /I Do", cyan},
		{"stencil", "/One gs 1 0 0 rg 100 0 0 100 0 0 cm BI /IM true /W 1 /H 1 /BPC 1 ID \x00 EI", cyan},
		{"shading", "/One gs /S sh", cyan},
		{"mesh", "/One gs /M sh", cyan},
		{"tiling", "/One gs /Pattern cs /T scn 0 0 100 100 re f", cyan},
		{"uncoloured tiling", "/One gs /P cs 1 0 0 /U scn 0 0 100 100 re f", cyan},
		{"shading pattern", "/One gs /Pattern cs /H scn 0 0 100 100 re f", cyan},
		{"form", "/One gs /F Do", cyan},
		{"group", "/One gs /G Do", cyan},
		// What is not fully opaque keeps the function of the page, which is none.
		{"half transparent", "/One gs /Half gs " + square, [3]int{255, 128, 128}},
		{"half transparent group", "/One gs /Half gs /G Do", [3]int{255, 128, 128}},
		{"blended", "/One gs /Multiply gs " + square, plain},
		{"blended group", "/One gs /Multiply gs /G Do", plain},
		{"image with a soft mask", "/One gs 100 0 0 100 0 0 cm /J Do", plain},
		{"soft mask", "/One gs /Mask gs 0 0 1 rg 0 0 100 100 re f", [3]int{178, 178, 255}},
	} {
		if v := puntoDe(t, 50, 50, resources, c.content, objs...); !pareceA(v, c.want) {
			t.Errorf("%s: %v instead of %v", c.name, v, c.want)
		}
	}
}
