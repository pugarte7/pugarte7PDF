package render

import (
	"fmt"
	"math/rand"
	"testing"
)

// A mask is the luminosity of its group over an opaque backdrop of the colour /BC, black if there is none, or the opacity of the group,
// whatever kind of group it is (11.5).
func TestMaskFormulas(t *testing.T) {
	draw := func(parts []part, alpha, isolated, ko bool, bc float64) (got, want int) {
		s := &scene{}
		res, content := s.write(parts)
		n := s.add(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceRGB /I %v /K %v >> /Resources << %s >>", isolated, ko, res), content)
		mask, c0, a0 := "/S /Alpha", [3]float64{}, 0.
		if !alpha {
			mask, a0 = "/S /Luminosity", 1
			if bc >= 0 {
				mask += fmt.Sprintf(" /BC [%.2f %[1]f 0]", bc)
				c0 = [3]float64{bc, bc, 0}
			}
		}
		c, _, a := composite(c0, a0, parts, isolated, ko)
		m := a
		if !alpha {
			for k := range c {
				c[k] = (1-a)*c0[k] + a*c[k]
			}
			m = .3*c[0] + .59*c[1] + .11*c[2]
		}
		return drawnAt(t, 8, fmt.Sprintf("/ExtGState << /M << /SMask << %s /G %d 0 R >> >> >>", mask, n), "/M gs 0 0 1000 1000 re f", s.objs...)(500, 500)[0], int(255*(1-m) + .5)
	}
	failed := map[string]int{}
	for seed := range 1000 {
		r := rand.New(rand.NewSource(int64(seed)))
		parts, alpha, isolated, ko, bc := randomParts(r, 2), r.Intn(4) == 0, r.Intn(2) == 0, r.Intn(3) == 0, []float64{-1, 0, .5, 1}[r.Intn(4)]
		wrong := func(parts []part) bool {
			got, want := draw(parts, alpha, isolated, ko, bc)
			return max(got-want, want-got) > 3
		}
		if !wrong(parts) {
			continue
		}
		for again := true; again; {
			again = false
			for _, q := range simpler(parts) {
				if len(q) > 0 && wrong(q) {
					parts, again = q, true
					break
				}
			}
		}
		got, want := draw(parts, alpha, isolated, ko, bc)
		failed[fmt.Sprintf("alpha %v, isolated %v, knockout %v, backdrop %.1f, %+v: %v, should be %v", alpha, isolated, ko, bc, parts, got, want)]++
	}
	for s, n := range failed {
		t.Errorf("%d times: %s", n, s)
	}
}

// What /TR gives outside of 0 and 1 is taken to the nearest of them (table 144).
func TestMaskTransferRange(t *testing.T) {
	for _, c := range []struct {
		c0, c1 float64
		want   [3]int
	}{{0, 2, [3]int{128, 128, 255}}, {1, -3, [3]int{255, 255, 255}}, {0, .5, [3]int{191, 191, 255}}} {
		at := drawnAt(t, 100, fmt.Sprintf("/ExtGState << /M << /ca .5 /SMask << /S /Luminosity /G 5 0 R /TR << /FunctionType 2 /Domain [0 1] /C0 [%g] /C1 [%g] /N 1 >> >> >> >>", c.c0, c.c1),
			"/M gs 0 0 1 rg 0 0 1000 1000 re f", [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 500 1000] /Group << /S /Transparency /CS /DeviceGray >>", "1 g 0 0 1000 1000 re f"})
		if v := at(250, 500); !pareceA(v, c.want) {
			t.Errorf("from %g to %g: %v, should be %v", c.c0, c.c1, v, c.want)
		}
	}
}
