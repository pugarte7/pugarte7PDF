package render

import "testing"

// A fill that covers the whole clip waits for what is painted after it, and the stroke of the same operator goes over it.
func TestStrokeOverPendingFill(t *testing.T) {
	for _, clip := range []string{"15.5 15.5 969 969 re", "15 500 m 500 985 l 985 500 l 500 15 l h"} {
		for _, op := range []string{"B", "B*", "b", "b*"} {
			at := drawnAt(t, 100, "", clip+" W n 1 0 0 rg 0 0 1 RG 200 w 5 5 990 990 re "+op)
			if v := at(50, 500); v != [3]int{0, 0, 255} {
				t.Errorf("%s in %s: the stroke is %v", op, clip, v)
			}
			if v := at(500, 500); v != [3]int{255, 0, 0} {
				t.Errorf("%s in %s: the fill is %v", op, clip, v)
			}
		}
	}
}

// With /AIS the stroke of B covers as little as it is opaque, and what it leaves of the fill under it is seen.
func TestTranslucentStrokeAsShape(t *testing.T) {
	res := "/ExtGState << /D << /AIS true /CA .25 /BM /Difference >> /M << /AIS true /BM /Multiply /SMask << /S /Luminosity /G 5 0 R >> >> >>"
	gray := [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>", ".5 g 0 0 1000 1000 re f"}
	for _, c := range []struct {
		s    string
		want [3]int // three parts of the fill over white, and one of the stroke
	}{
		{"/D gs 1 0 0 rg 0 1 0 RG", [3]int{64, 191, 255}},
		{"/M gs 1 0 0 rg 0 1 0 RG", [3]int{128, 191, 64}},
	} {
		at := drawnAt(t, 100, res, "1 g 0 0 1000 1000 re f "+c.s+" 200 w 300 300 400 400 re B", gray)
		if v := at(350, 500); !pareceA(v, c.want) {
			t.Errorf("%s: the fill under the stroke is %v, should be %v", c.s, v, c.want)
		}
	}
}
