package render

import (
	"fmt"
	"math"
	"runtime"
	"testing"
)

// nestedTilings gives a page painted with a tiling whose cells are painted with another, and so on for n levels, down to a green one. The
// cells are squares of the given size.
func nestedTilings(n, size int, state string) [][2]string {
	paint := fmt.Sprintf("/Pattern cs /P scn %s 0 0 %d %d re f", state, size, size)
	objs := [][2]string{{"", paint}}
	for i := range n {
		dict := fmt.Sprintf("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %d %d] /XStep %d /YStep %d /Resources << /ExtGState << /Most << /ca .999 >> >>", size, size, size, size)
		if i < n-1 {
			objs = append(objs, [2]string{fmt.Sprintf("%s /Pattern << /P %d 0 R >> >>", dict, 6+i), paint})
		} else {
			objs = append(objs, [2]string{dict + " >>", fmt.Sprintf(".1 .7 .1 rg 0 0 %d %d re f", size, size)})
		}
	}
	return objs
}

// While the last of many cells one inside another is drawn, the ones outside hold neither their canvas nor what they are going to paint.
func TestNestedCellsMemory(t *testing.T) {
	defer func() { espiaOperador = nil }()
	const levels = 30
	for _, c := range []struct {
		name       string
		side, size int
		state      string
		megabytes  int
	}{
		{"tiles", 100, 1000, "", 200},
		{"cells drawn in place", 400, 30000, "", 15},
		{"cells drawn in place, not opaque", 200, 30000, "/Most gs", 15},
	} {
		poolPix, poolCov = almacenPix{}, almacenPix{} // what other tests left there would not count
		var start, deep runtime.MemStats
		espiaOperador = func(op []byte, _ []operando) {
			if string(op) == "rg" {
				runtime.GC()
				runtime.ReadMemStats(&deep)
			}
		}
		runtime.GC()
		runtime.ReadMemStats(&start)
		_, at := drawOf(t, c.side, "/Pattern << /P 5 0 R >> /ExtGState << /Most << /ca .999 >> >>", nestedTilings(levels, c.size, c.state)...)
		if got, want := at(500, 500), [3]int{26, 179, 26}; c.state == "" && !pareceA(got, want) {
			t.Errorf("%s: %v, not %v", c.name, got, want)
		}
		if held := (int(deep.HeapAlloc) - int(start.HeapAlloc)) >> 20; held > c.megabytes {
			t.Errorf("%s: %d MB held by %d levels", c.name, held, levels)
		}
	}
}

// Tilings that paint with others share the cells of these, however deep they are.
func TestNestedCellsAreShared(t *testing.T) {
	const streams = 24
	objs := [][2]string{{"", "/Pattern cs /A scn 0 0 1000 1000 re f"}}
	for i := range streams {
		dict := "/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 100 100] /XStep 100 /YStep 100 /Matrix [.125 0 0 .125 0 0]"
		if i < streams-2 {
			objs = append(objs, [2]string{fmt.Sprintf("%s /Resources << /Pattern << /A %d 0 R /B %d 0 R >> >>", dict, 6+i, 7+i),
				"/Pattern cs /A scn 0 0 50 100 re f /B scn 50 0 50 100 re f"})
		} else {
			objs = append(objs, [2]string{dict + " /Resources << >>", ".1 .7 .1 rg 0 0 100 100 re f"})
		}
	}
	d, p := docOf(t, "/Pattern << /A 5 0 R >>", objs...)
	defer d.Cerrar()
	c := NuevasCaches()
	DibujarPagina(d, p, 640, 640, c) // at this size the cells measure the same at every depth
	if n := len(c.teselas); n > streams+8 {
		t.Errorf("%d cells drawn for %d tilings", n, streams)
	}
}

// A line of width 0 measures a pixel of the page also in a cell inside another.
func TestZeroWidthLineInNestedCell(t *testing.T) {
	const cell = "/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %d %d] /XStep %d /YStep %d /Resources << /Pattern << /B 6 0 R >> >>"
	inner := [2]string{fmt.Sprintf(cell, 40, 40, 40, 40), "0 w 10 0 m 10 40 l 0 30 m 40 30 l S"}
	for _, size := range []int{80, 400} {
		outer := [2]string{fmt.Sprintf(cell, size, size, size, size), fmt.Sprintf("/Pattern cs /B scn 0 0 %d %d re f", size, size)}
		a, _ := drawOf(t, 500, "/Pattern << /A 5 0 R >>", [2]string{"", "/Pattern cs /A scn 0 0 1000 1000 re f"}, outer, inner)
		b, _ := drawOf(t, 500, "/Pattern << /B 6 0 R >>", [2]string{"", "/Pattern cs /B scn 0 0 1000 1000 re f"}, outer, inner)
		if x, y := darkness(a), darkness(b); math.Abs(x-y) > .05*y {
			t.Errorf("cells of %d units: darkness %.4f, and without the ones outside %.4f", size, x, y)
		}
	}
}
