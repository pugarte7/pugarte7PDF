package render

import (
	"fmt"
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
