package render

import "testing"

// Four corners of a box are the box only when they go around it: crossed or repeated they are two triangles or one.
func TestQuadWithBoxCorners(t *testing.T) {
	const crossed, twice = "0 0 m 100 100 l 100 0 l 0 100 l h ", "0 0 m 100 0 l 100 100 l 100 100 l h "
	const round = "50 95 m 5 60 l 20 5 l 80 5 l 95 60 l h W n "
	for _, c := range []struct {
		name, content string
		in, out       [2]int // in device pixels: y goes down as it is drawn here without a page matrix
	}{
		{"crossed in a clip", round + "1 0 0 rg " + crossed + "f", [2]int{25, 50}, [2]int{50, 80}},
		{"crossed as a clip", crossed + "W n 1 0 0 rg 0 0 100 100 re f", [2]int{25, 50}, [2]int{50, 80}},
		{"repeated in a clip", round + "1 0 0 rg " + twice + "f", [2]int{70, 40}, [2]int{30, 60}},
		{"repeated as a clip", twice + "W n 1 0 0 rg 0 0 100 100 re f", [2]int{70, 40}, [2]int{30, 60}},
		{"crossed as a second clip", round + crossed + "W n 1 0 0 rg 0 0 100 100 re f", [2]int{25, 50}, [2]int{50, 80}},
	} {
		l := pintar30([]byte(c.content), nil)
		if a, b := alfa30(l, c.in[0], c.in[1]), alfa30(l, c.out[0], c.out[1]); a != 1 || b != 0 {
			t.Errorf("%s: %g inside and %g outside, want 1 and 0", c.name, a, b)
		}
	}
}
