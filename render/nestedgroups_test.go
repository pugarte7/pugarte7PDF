package render

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"
)

// Every level of a nest of groups or masks has a canvas until the ones inside are finished. Past a limit the rest of the nest is drawn a
// strip at a time, and the drawing stays the same.
func TestDeepNestsHaveALimit(t *testing.T) {
	defer func(n, m int) { maxNido, minFitted = n, m }(maxNido, minFitted)
	minFitted = 1 << 40 // as if there were too much to paint for a late canvas
	const levels = 30
	for name, c := range map[string]struct{ group, state string }{
		"isolated":         {"/I true", "/ca .9"},
		"not isolated":     {"", "/ca .9"},
		"knockout":         {"/K true", "/ca .9"},
		"blended":          {"/I true", "/ca .9 /BM /Difference"},
		"blended knockout": {"/I true /K true", "/ca .9 /BM /Screen"},
		"masks":            {"/CS /DeviceGray", "/SMask << /S /Luminosity /G %d 0 R >>"},
	} {
		paint := func(i int) string {
			return fmt.Sprintf(".%d .%d .5 rg %d %d m %d 190 l 180 %d l f", i%10, 9-i%10, 5+i*3, 5+i*5, 40+i*4, 10+i*6)
		}
		var objs [][2]string
		for i := range levels {
			dict := "/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Group << /S /Transparency " + c.group + " >> /Resources << "
			body := paint(i)
			if i+1 < levels {
				next := 6 + i
				if name == "masks" {
					dict += fmt.Sprintf("/ExtGState << /H << "+c.state+" >> >>", next)
					body = "1 g 0 0 200 200 re f /H gs " + body
				} else {
					dict += fmt.Sprintf("/XObject << /X %d 0 R >> /ExtGState << /H << %s >> >>", next, c.state)
					body = "/H gs " + body + " /X Do 3 w 9 9 170 150 re S"
				}
			}
			objs = append(objs, [2]string{dict + " >> ", body})
		}
		resources, content := "/XObject << /X 5 0 R >>", "5 0 0 5 0 0 cm .2 .8 .4 rg 60 60 80 80 re f /X Do"
		if name == "masks" {
			resources, content = "/ExtGState << /H << /SMask << /S /Luminosity /G 5 0 R >> >> >>", "5 0 0 5 0 0 cm /H gs "+paint(3)
		}
		var want []byte
		var all uint64
		for _, limit := range []int{1 << 40, 4 << 20} {
			d, p := docOf(t, resources, append([][2]string{{"", content}}, objs...)...)
			maxNido, poolPix = limit, almacenPix{}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			out := DibujarPagina(d, p, 200, 200, NuevasCaches())
			runtime.ReadMemStats(&after)
			used := after.TotalAlloc - before.TotalAlloc
			t.Logf("%s, limit %d MB: %.1f MB", name, limit>>20, float64(used)/(1<<20))
			if want == nil {
				want, all = out, used
			} else if !bytes.Equal(want, out) {
				t.Errorf("%s: another drawing in strips", name)
			} else if used > all/2 {
				t.Errorf("%s: %d bytes with a limit, %d without", name, used, all)
			}
		}
	}
}
