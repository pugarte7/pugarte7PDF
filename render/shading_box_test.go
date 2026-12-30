package render

import (
	"strings"
	"testing"
)

// The /BBox of a shading is a clip in its own space: what sh paints under a turned CTM is a turned box, not the one around it.
func TestTurnedShadingBox(t *testing.T) {
	const (
		blue = "/Function << /FunctionType 2 /Domain [0 1] /C0 [0 0 1] /C1 [0 0 1] /N 1 >> /ColorSpace /DeviceRGB /Extend [true true] /BBox [40 40 0 0]"
		disc = "50 48 m 50 60 l 90 60 l 90 10 l 50 10 l h W n "
	)
	var mesh strings.Builder
	for _, v := range [][2]byte{{0, 0}, {255, 0}, {0, 255}, {255, 255}} {
		mesh.Write([]byte{v[0], v[1], 0, 0, 255})
	}
	resources := "/Shading << /Axial << /ShadingType 2 /Coords [0 0 1 0] " + blue + " >> /Radial << /ShadingType 3 /Coords [0 0 0 0 0 1] " + blue + " >> /Mesh 7 0 R >>"
	object := stream("/ShadingType 5 /VerticesPerRow 2 /BitsPerCoordinate 8 /BitsPerComponent 8 /Decode [-90 90 -90 90 0 1 0 1 0 1] /ColorSpace /DeviceRGB /BBox [0 0 40 40]", mesh.String())
	in, out := [3]int{0, 0, 255}, [3]int{255, 255, 0}
	for _, c := range []struct {
		ctm  string
		x, y int
		want [3]int
	}{
		{".70710678 .70710678 -.70710678 .70710678 50 20 cm", 50, 48, in},
		{".70710678 .70710678 -.70710678 .70710678 50 20 cm", 28, 26, out},
		{".70710678 .70710678 -.70710678 .70710678 50 20 cm", 72, 70, out},
		{"1 0 1 1 10 10 cm", 48, 28, in},
		{"1 0 1 1 10 10 cm", 14, 44, out},
		{"0 1 -1 0 60 10 cm", 21, 48, in}, // upright again
		{"0 1 -1 0 60 10 cm", 62, 48, out},
		{disc + ".70710678 .70710678 -.70710678 .70710678 50 20 cm", 55, 48, in},
		{disc + ".70710678 .70710678 -.70710678 .70710678 50 20 cm", 45, 48, out},
		{disc + ".70710678 .70710678 -.70710678 .70710678 50 20 cm", 72, 26, out},
	} {
		for _, name := range []string{"Axial", "Radial", "Mesh"} {
			if v := puntoDe(t, c.x, c.y, resources, "1 1 0 rg 0 0 100 100 re f "+c.ctm+" /"+name+" sh", object); !pareceA(v, c.want) {
				t.Errorf("%s, %s: %v at (%d, %d) instead of %v", name, c.ctm, v, c.x, c.y, c.want)
			}
		}
	}
}
