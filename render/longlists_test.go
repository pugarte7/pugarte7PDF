package render

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// Lists with far more numbers than what they are for needs, or simply long, are not converted, copied nor printed each time what has them
// is used.
func TestLongListsUsedManyTimes(t *testing.T) {
	const n, uses = 50000, 500
	long := func(first string) string { return "[" + first + strings.Repeat(" 1", n) + "]" }
	const form = "/Type /XObject /Subtype /Form "
	const group = "/Group << /S /Transparency /I true /CS /DeviceGray >> "
	const blue = "0 0 1 rg 0 0 10 10 re f"
	for _, c := range []struct {
		name, resources, start, use string
		objs                        [][2]string
	}{
		{"matrix and box of a form", "/XObject << /X 5 0 R >>", "", "/X Do", [][2]string{{form + "/Matrix 6 0 R /BBox 7 0 R", blue}, {long("2")}, {long("0 0 10 10")}}},
		{"matrix and box of a group", "/ExtGState << /H << /ca .5 >> >> /XObject << /X 5 0 R >>", "/H gs", "/X Do", [][2]string{{form + group + "/Matrix 6 0 R /BBox 7 0 R", blue}, {long("2")}, {long("0 0 10 10")}}},
		{"matrix and box of a pattern", "/Pattern << /P 5 0 R >>", "/Pattern cs", "/P scn 0 0 10 10 re f",
			[][2]string{{"/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /XStep 10 /YStep 10 /Resources << >> /Matrix 6 0 R /BBox 7 0 R", blue}, {long("2")}, {long("0 0 10 10")}}},
		{"matrix and box of a mask", "/ExtGState << /M << /SMask << /S /Luminosity /G 5 0 R >> >> >>", "0 0 1 rg", "/M gs 0 0 10 10 re f",
			[][2]string{{form + group + "/Matrix 6 0 R /BBox 7 0 R", "1 g 0 0 10 10 re f"}, {long("2")}, {long("0 0 10 10")}}},
		{"dashes of a graphics state", "/ExtGState << /D << /D [5 0 R 0] >> >>", "0 0 1 rg", "/D gs 0 0 10 10 re f", [][2]string{{long("1")}}},
		{"dashes and small groups", "/XObject << /X 5 0 R >>", long("1") + " 0 d", "/X Do", [][2]string{{form + group + "/BBox [0 0 10 10]", blue}}},
	} {
		page := c.start + "\n"
		for i := range uses {
			page += fmt.Sprintf("q 1 0 0 1 %d %d cm %s Q\n", i%25*40, i/25*50, c.use)
		}
		d, p := docOf(t, c.resources, append([][2]string{{"", page}}, c.objs...)...)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b := DibujarPagina(d, p, 200, 200, NuevasCaches())
		runtime.ReadMemStats(&after)
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 50 {
			t.Errorf("%s: %d MB asked for", c.name, mb)
		}
		if i := 3 * (199*200 + 41); b[i] > 130 || b[i+2] != 255 {
			t.Errorf("%s: nothing drawn, %v", c.name, b[i:i+3])
		}
	}
}
