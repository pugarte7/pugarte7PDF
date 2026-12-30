package render

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// drawnAt draws a page of 1000 x 1000 units at side px and gives the colour at a point in units. The objects go from number 5 on.
func drawnAt(t *testing.T, side int, resources, content string, objs ...[2]string) func(x, y float64) [3]int {
	t.Helper()
	d, p := docOf(t, resources, append([][2]string{{"", content + "\n"}}, objs...)...)
	b := DibujarPagina(d, p, side, side, NuevasCaches())
	return func(x, y float64) [3]int {
		i := 3 * (min(side-1, int((1000-y)*float64(side)/1000))*side + min(side-1, int(x*float64(side)/1000)))
		return [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}
	}
}

// The work of nested contents is what they repeat, and what the page can draw in time is drawn: neither many uses of a group as big as the
// page nor a long content used many times leave anything out.
func TestNestedWorkIsDrawn(t *testing.T) {
	const n = 35
	var uses strings.Builder
	for i := range n * n {
		fmt.Fprintf(&uses, "q 1 0 0 1 %d %d cm /G Do Q\n", i%n*28, i/n*28)
	}
	form := "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /XObject << /G 6 0 R >> /ExtGState << /H << /ca .5 >> >> >>"
	at := drawnAt(t, 1000, "/XObject << /F 5 0 R >>", "/F Do", [2]string{form, uses.String()},
		[2]string{"/Type /XObject /Subtype /Form /BBox [-1000 -1000 1000 1000] /Group << /S /Transparency /I true >>", "1 0 0 rg 0 0 29 29 re f"})
	for i := range n * n {
		if v := at(float64(i%n*28+14), float64(i/n*28+14)); v != [3]int{255, 0, 0} {
			t.Fatalf("group %d of %d is not drawn: %v", i+1, n*n, v)
		}
	}
	// 100 uses of a content of 1 MB, almost all of it blanks.
	uses.Reset()
	uses.WriteString("/H gs\n")
	for i := range 100 {
		fmt.Fprintf(&uses, "q 1 0 0 1 %d %d cm /G Do Q\n", i%10*100, i/10*100)
	}
	long := "0 0 1 rg 0 0 101 101 re f" + strings.Repeat(" ", 1<<20)
	for _, group := range []string{"/Group << /S /Transparency /I true >>", "/Group << /S /Transparency >>"} {
		at = drawnAt(t, 100, "/XObject << /F 5 0 R >>", "/F Do", [2]string{form, uses.String()},
			[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 101 101] " + group, long})
		for i := range 100 {
			if v := at(float64(i%10*100+50), float64(i/10*100+50)); !pareceA(v, [3]int{128, 128, 255}) {
				t.Fatalf("%s: use %d of 100 is not drawn: %v", group, i+1, v)
			}
		}
	}
}

// Eight levels that each call the next one ten times would take minutes: it can be told beforehand, and no time is lost trying.
func TestHopelessRepetition(t *testing.T) {
	objs := [][2]string{{"", "/X Do"}}
	for i := range 8 {
		objs = append(objs, [2]string{fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /XObject << /X %d 0 R >> >>", 6+i), strings.Repeat("/X Do ", 10)})
	}
	objs = append(objs, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]", "0 0 9 9 re f"})
	d, p := docOf(t, "/XObject << /X 5 0 R >>", objs...)
	t0 := time.Now()
	DibujarPagina(d, p, 100, 100, NuevasCaches())
	if s := time.Since(t0); s > plazoTrabajo/2 {
		t.Errorf("%v", s)
	}
}
