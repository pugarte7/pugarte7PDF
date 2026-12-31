package render

import (
	"fmt"
	"testing"
)

// What is inside a group may take its blend modes and its opacity from the page, when it has no /Resources: the group is drawn as what it
// is all the same.
func TestGroupsOfFormsWithoutResources(t *testing.T) {
	res := "/ExtGState << /M << /BM /Multiply >> /H << /ca .5 >> /N << /BM /Normal /ca 1 >> >> /XObject << /I 5 0 R /K 6 0 R /I3 7 0 R >>"
	group := "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /%s true >> /Resources << /XObject << /F 8 0 R >> /Font << /T 9 0 R >> >>"
	const paint = "/M gs 1 1 0 rg 0 0 500 1000 re f /N gs 0 1 0 rg 500 0 500 1000 re f /H gs 1 0 0 rg 500 0 500 1000 re f "
	is := func(kind string) string { return fmt.Sprintf(group, kind) }
	objs := [][2]string{{is("I"), "/F Do "}, {is("K"), "/F Do "}, {is("I"), "BT /T 1000 Tf (a) Tj ET "}, {"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]", paint},
		{"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1000 1000] /FontMatrix [.001 0 0 .001 0 0] /CharProcs << /a 10 0 R >> /Encoding << /Differences [97 /a] >> /FirstChar 97 /LastChar 97 /Widths [1000] >>", ""},
		{"", "1000 0 d0 " + paint}}
	for _, c := range []struct {
		name        string
		left, right [3]int
	}{
		{"I", [3]int{255, 255, 0}, [3]int{128, 128, 0}},
		{"K", [3]int{0, 255, 0}, [3]int{128, 128, 128}},
		{"I3", [3]int{255, 255, 0}, [3]int{128, 128, 0}},
	} {
		at := drawnAt(t, 50, res, "0 1 1 rg 0 0 1000 1000 re f /"+c.name+" Do", objs...)
		if l, r := at(250, 500), at(750, 500); !pareceA(l, c.left) || !pareceA(r, c.right) {
			t.Errorf("group %s: %v and %v, should be %v and %v", c.name, l, r, c.left, c.right)
		}
	}
}
