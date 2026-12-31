package render

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// Streams of a few hundred bytes that inflate to megabytes: a page reads what it can use of them, and not all of each one.
func TestInflatedStreams(t *testing.T) {
	const streams, size = 40, 4 << 20
	defer func(n int) { maxInflado = n }(maxInflado)
	maxInflado = 2 << 20
	for _, c := range []struct{ name, data, fill, dict, kind, entry, use string }{
		{"mesh", "\x00\x00\x00\x00\x00\xff\x00\x00\x00\x00\xff\x00", "\x00",
			"/ShadingType 4 /ColorSpace /DeviceGray /BitsPerCoordinate 8 /BitsPerComponent 8 /BitsPerFlag 8 /Decode [0 40 0 40 0 1]", "Shading", "%d 0 R", "/N%d sh"},
		{"profile", string(perfilRGB(1.8)), "\x00", "/N 3", "ColorSpace", "[/ICCBased %d 0 R]", "/N%d cs .5 .2 .9 sc 0 0 40 40 re f"},
		{"program", "{ pop .5 .2 .9 }", " ", "/FunctionType 4 /Domain [0 1] /Range [0 1 0 1 0 1]", "ColorSpace", "[/Separation /X /DeviceRGB %d 0 R]", "/N%d cs 1 sc 0 0 40 40 re f"},
		{"samples", "\x80\x30\xf0", "\x00", "/FunctionType 0 /Domain [0 1] /Range [0 1 0 1 0 1] /BitsPerSample 8 /Encode [0 0] /Size [1398101]", "ColorSpace",
			"[/Separation /X /DeviceRGB %d 0 R]", "/N%d cs 1 sc 0 0 40 40 re f"},
	} {
		draw := func(fill int) []byte {
			data := deflated([]byte(deflated([]byte(c.data + strings.Repeat(c.fill, fill)))))
			var list, page strings.Builder
			objs := [][2]string{{"", ""}}
			for i := range streams {
				fmt.Fprintf(&list, "/N%d "+c.entry+" ", i, i+5)
				fmt.Fprintf(&page, "q 1 0 0 1 %d %d cm "+c.use+" Q\n", i%20*50, i/20*50, i)
				objs = append(objs, [2]string{fmt.Sprintf("%s /K %d /Filter [/FlateDecode /FlateDecode]", c.dict, i), data})
			}
			objs[0][1] = page.String()
			d, p := docOf(t, "/"+c.kind+" << "+list.String()+">>", objs...)
			return DibujarPagina(d, p, 200, 200, NuevasCaches())
		}
		want := draw(0)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := draw(size)
		runtime.ReadMemStats(&after)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 120 {
			t.Errorf("%s: %d MB asked for", c.name, mb)
		}
		if !bytes.Equal(got, want) || got[3*(198*200+2)] == 255 {
			t.Errorf("%s: not drawn as without what is left over", c.name)
		}
	}
}
