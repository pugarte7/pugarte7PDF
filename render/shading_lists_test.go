package render

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// Lists with far more numbers than a shading, a mask or a layer needs, used many times: only the first ones are read, or all of them once.
func TestLongShadingLists(t *testing.T) {
	const n, uses = 50000, 400
	long := func(first, more string) [2]string {
		return [2]string{"[" + first + strings.Repeat(" "+more, n) + "]", ""}
	}
	const axial = "/ShadingType 2 /ColorSpace /DeviceRGB /Function << /FunctionType 2 /N 1 /Domain [0 1] /C0 [0 0 1] /C1 [0 0 1] >> "
	var layers strings.Builder
	for i := range uses {
		fmt.Fprintf(&layers, "/L%d << /Type /OCMD /OCGs 5 0 R >> ", i)
	}
	for _, c := range []struct {
		name, resources, use string // # in use is the number of the use
		steps                int64  // groups looked at, at most
		objs                 [][2]string
	}{
		{"coordinates", "/Shading << /S << " + axial + "/Coords 5 0 R >> >>", "/S sh", 0, [][2]string{long("0 0 10 0", "0")}},
		{"domain", "/Shading << /S << " + axial + "/Coords [0 0 10 0] /Domain 5 0 R >> >>", "/S sh", 0, [][2]string{long("0 1", "0")}},
		{"box", "/Shading << /S << " + axial + "/Coords [0 0 10 0] /BBox 5 0 R >> >>", "/S sh", 0, [][2]string{long("0 0 10 10", "0")}},
		{"background", "/Pattern << /P << /PatternType 2 /Shading << " + axial + "/Coords [900 0 1000 0] /Background 5 0 R >> >> >>",
			"/Pattern cs /P scn 0 0 10 10 re f", 0, [][2]string{long("0 0 1", "0")}},
		{"matrix and domain of a function", "/Shading << /S << /ShadingType 1 /ColorSpace /DeviceRGB /Matrix 5 0 R /Domain 6 0 R /Function 7 0 R >> >>", "/S sh", 0,
			[][2]string{long("10 0 0 10 0 0", "0"), long("0 10 0 10", "0"), {"/FunctionType 4 /Domain [0 10 0 10] /Range [0 1 0 1 0 1]", "{ pop pop 0 0 1 }"}}},
		{"decode of a mesh", "/Shading << /S 6 0 R >>", "/S sh", 0, [][2]string{long("0 40 0 40 0 1 0 1 0 1", "0"),
			{"/ShadingType 4 /ColorSpace /DeviceRGB /BitsPerCoordinate 8 /BitsPerComponent 1 /BitsPerFlag 8 /Decode 5 0 R", "\x00\x00\x00\x20\x00\xff\x00\x20\x00\x00\xff\x20"}}},
		{"backdrop of a mask", "/ExtGState << /M << /SMask << /S /Luminosity /G 6 0 R /BC 5 0 R >> >> >>", "/M gs 0 0 1 rg 0 0 10 10 re f", 0,
			[][2]string{long("0", "0"), {"/Subtype /Form /BBox [0 0 10 10] /Group << /S /Transparency /CS /DeviceGray >>", "1 g 0 0 10 10 re f"}}},
		{"groups of a layer", "/Properties << /L << /Type /OCMD /OCGs 5 0 R >> >>", "0 0 1 rg /OC /L BDC 0 0 10 10 re f EMC", 2 * n, [][2]string{long("", "null")}},
		{"groups of many layers", "/Properties << " + layers.String() + ">>", "0 0 1 rg /OC /L# BDC 0 0 10 10 re f EMC", 100 * maxPasosOC, [][2]string{long("", "null")}},
	} {
		var page strings.Builder
		for i := range uses {
			fmt.Fprintf(&page, "q 1 0 0 1 %d %d cm 0 0 10 10 re W n %s Q\n", i%20*50, i/20*50, strings.Replace(c.use, "#", fmt.Sprint(i), 1))
		}
		d, p := docOf(t, c.resources, append([][2]string{{"", page.String()}}, c.objs...)...)
		caches := NuevasCaches()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b := DibujarPagina(d, p, 200, 200, caches)
		runtime.ReadMemStats(&after)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 50 {
			t.Errorf("%s: %d MB asked for", c.name, mb)
		}
		if k := caches.capas(d).pasos.Load(); k > c.steps {
			t.Errorf("%s: %d groups looked at", c.name, k)
		}
		if i := 3 * (199*200 + 40); b[i] > 5 || b[i+1] > 5 || b[i+2] < 250 {
			t.Errorf("%s: %v is not blue", c.name, b[i:i+3])
		}
	}
}
