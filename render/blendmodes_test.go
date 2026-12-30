package render

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A list of blend modes stands for the first one that is known: what looks for modes to choose how to draw has to read it as gs does.
func TestBlendModeLists(t *testing.T) {
	for _, c := range []struct {
		modes string
		want  [3]int
	}{
		{"/Difference", [3]int{255, 0, 0}},
		{"[/Unknown /Difference]", [3]int{255, 0, 0}},
		{"[/Unknown /AlsoUnknown /Difference /Normal]", [3]int{255, 0, 0}},
		{"[/Unknown]", [3]int{255, 0, 0}},
		{"[/Normal /Difference]", [3]int{255, 0, 0}},
	} {
		// Nothing lies below on the page: the colour stays. Over blue, difference gives magenta.
		res := "/ExtGState << /B << /BM " + c.modes + " >> >> "
		if v := drawnAt(t, 100, res, "/B gs 1 0 0 rg 0 0 1000 1000 re f")(500, 500); v != c.want {
			t.Errorf("%s on the page: %v", c.modes, v)
		}
		want := [3]int{255, 0, 255}
		if strings.HasPrefix(c.modes, "[/Normal") || c.modes == "[/Unknown]" {
			want = [3]int{255, 0, 0}
		}
		group := "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency >> /Resources << " + res + " >>"
		if v := drawnAt(t, 100, "/XObject << /G 5 0 R >>", "0 0 1 rg 0 0 1000 1000 re f /G Do", [2]string{group, "/B gs 1 0 0 rg 0 0 1000 1000 re f"})(500, 500); v != want {
			t.Errorf("%s in a group: %v, should be %v", c.modes, v, want)
		}
	}
}

// However many forms the resources name, a mode in any of them is found, and looking for it costs once.
func TestBlendModeAmongManyForms(t *testing.T) {
	const n = 3000
	var names strings.Builder
	objs := [][2]string{}
	for i := range n {
		fmt.Fprintf(&names, " /F%d %d 0 R", i, 6+i)
		objs = append(objs, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << >>", "0 g"})
	}
	objs[n/2] = [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /ExtGState << /B << /BM /Difference >> >> >>", "/B gs 1 0 0 rg 0 0 1000 1000 re f"}
	all := "/XObject <<" + names.String() + " /G 5 0 R >>"
	group := [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency >> /Resources << " + all + " >>", fmt.Sprintf("/F%d Do", n/2)}
	page, inGroup := fmt.Sprintf("/F%d Do", n/2), "0 0 1 rg 0 0 1000 1000 re f /H gs /G Do"
	for range 4 {
		if v := drawnAt(t, 50, all, page, append([][2]string{group}, objs...)...)(500, 500); v != [3]int{255, 0, 0} {
			t.Fatalf("on the page: %v", v)
		}
		if v := drawnAt(t, 50, all+" /ExtGState << /H << /ca .5 >> >>", inGroup, append([][2]string{group}, objs...)...)(500, 500); !pareceA(v, [3]int{128, 0, 255}) {
			t.Fatalf("in a group: %v", v)
		}
	}
	// Two thousand small half transparent groups with those resources.
	start := time.Now()
	at := drawnAt(t, 50, all+" /ExtGState << /H << /ca .5 >> >>", "/H gs "+strings.Repeat("q /G Do Q ", 2000), append([][2]string{{group[0], "0 1 0 rg 0 0 50 50 re f"}}, objs...)...)
	if v := at(10, 10); !pareceA(v, [3]int{0, 255, 0}) {
		t.Errorf("small groups: %v", v)
	}
	if e := time.Since(start); e > 2*time.Second {
		t.Errorf("2,000 groups in %v", e)
	}
}

// A list of 200,000 modes is read once, not at every gs.
func TestLongBlendModeList(t *testing.T) {
	start := time.Now()
	at := drawnAt(t, 50, "/ExtGState << /B << /BM ["+strings.Repeat("/U ", 200000)+"/Multiply] >> >>", "1 1 0 rg 0 0 1000 1000 re f "+strings.Repeat("/B gs ", 5000)+"0 1 1 rg 0 0 1000 1000 re f")
	if v := at(500, 500); v != [3]int{0, 255, 0} {
		t.Errorf("the mode is not used: %v", v)
	}
	if e := time.Since(start); e > 2*time.Second {
		t.Errorf("5,000 gs in %v", e)
	}
}
