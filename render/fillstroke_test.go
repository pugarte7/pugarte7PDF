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
