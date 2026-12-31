package render

import "testing"

// Two clips in a row whose boxes meet and whose shapes do not leave nothing to paint, however many times the clip is asked: a fill with a
// translucent stroke asks twice, and so does a fill in a knockout group.
func TestClipsThatDoNotMeet(t *testing.T) {
	const two = "0 0 m 500 0 l 0 500 l h W n 1000 1000 m 300 1000 l 1000 300 l h W n "
	res := "/ExtGState << /H << /CA .5 >> /M << /BM /Multiply >> >> /XObject << /X 5 0 R >>"
	group := [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /K true >> /Resources << /ExtGState << /M << /BM /Multiply >> >> >>",
		two + "0 0 1000 1000 re f /M gs"}
	for _, c := range []string{two + "/H gs 700 w 0 0 1000 1000 re B", "/X Do", "/M gs /X Do"} {
		if v := drawnAt(t, 100, res, c, group)(400, 400); v != [3]int{255, 255, 255} {
			t.Errorf("%s: painted outside of the clips: %v", c, v)
		}
	}
}
