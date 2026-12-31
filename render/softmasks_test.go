package render

import (
	"fmt"
	"math/rand"
	"testing"

	"pugarte7pdf/pdf"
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

// Masks that use two masks each, many floors deep: each one is drawn once, and not once per way of getting to it.
func TestMaskTower(t *testing.T) {
	const form = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >> /Resources << %s >>"
	uses := func(n int) string {
		return fmt.Sprintf("/ExtGState << /A << /SMask << /S /Luminosity /G %d 0 R >> >> /B << /SMask << /S /Luminosity /G %d 0 R >> >> >>", n, n+1)
	}
	const halves = "q /A gs 1 g 0 0 500 1000 re f Q q /B gs 1 g 500 0 500 1000 re f Q"
	objs := [][2]string{}
	for range 2 {
		objs = append(objs, [2]string{fmt.Sprintf(form, ""), "1 g 200 200 600 600 re f"})
	}
	for floor := range 40 {
		for range 2 {
			objs = append(objs, [2]string{fmt.Sprintf(form, uses(5+2*floor)), halves})
		}
	}
	at := drawnAt(t, 100, uses(5+2*40), "1 0 0 rg /A gs 0 0 500 1000 re f /B gs 500 0 500 1000 re f", objs...)
	if a, b, out := at(300, 500), at(700, 500), at(100, 500); a != [3]int{255, 0, 0} || b != a || out != [3]int{255, 255, 255} {
		t.Errorf("%v and %v inside, %v outside", a, b, out)
	}
}

// Objects that take turns with some masks do not draw them again each time, whichever dictionary names them.
func TestMasksInTurns(t *testing.T) {
	const form = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>"
	res, objs := "", [][2]string{{"", ""}}
	for i := range 6 {
		res += fmt.Sprintf("/M%d << /SMask << /S /Luminosity /G %d 0 R >> >> ", i, 5+i%5)
		objs = append(objs, [2]string{form, fmt.Sprintf(".%d g 0 0 900 900 re f", 1+i)})
	}
	d, p := docOf(t, "/ExtGState << "+res+">>", objs...)
	it := nuevoInterprete(d, NuevoLienzo(IRect{0, 0, 100, 100}), Matriz{.1, 0, 0, -.1, 0, 100}, nil, p.Recursos, NuevasCaches(), IRect{0, 0, 100, 100})
	masks := []*Cobertura{}
	for turn := range 12 {
		it.estadoExterno(pdf.Name(fmt.Sprintf("M%d", turn%6)))
		masks = append(masks, it.gs.Mascara)
	}
	for turn, m := range masks {
		if m != masks[turn%6%5] {
			t.Errorf("turn %d draws its mask again", turn)
		}
	}
	it.gs.CTM = it.gs.CTM.Mul(Matriz{1, 0, 0, 1, 5, 0})
	if it.estadoExterno("M0"); it.gs.Mascara == masks[0] {
		t.Error("the mask does not move with its coordinates")
	}
}

// However many masks a page has, only so much of them is kept, and what was asked for last stays.
func TestMaskMemory(t *testing.T) {
	defer func(v int) { maxBytesMascaras = v }(maxBytesMascaras)
	maxBytesMascaras = 1 << 20 // about 25 masks
	d, p := docOf(t, "/ExtGState << /M << /SMask << /S /Luminosity /G 5 0 R >> >> >>", [2]string{"", ""},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>", "1 g 0 0 900 900 re f"})
	it := nuevoInterprete(d, NuevoLienzo(IRect{0, 0, 100, 100}), Matriz{.1, 0, 0, -.1, 0, 100}, nil, p.Recursos, NuevasCaches(), IRect{0, 0, 100, 100})
	first := (*Cobertura)(nil)
	for i := range 100 {
		it.gs.CTM = Matriz{.1, 0, 0, -.1, 0, 100}
		if it.estadoExterno("M"); first == nil {
			first = it.gs.Mascara
		}
		if it.gs.Mascara != first {
			t.Fatalf("the mask in use is let go of after %d others", i)
		}
		it.gs.CTM = Matriz{.1, 0, 0, -.1, float64(i) / 100, 100}
		it.estadoExterno("M")
		if m := &it.trabajo.mascaras; m.octetos > maxBytesMascaras || len(m.hechas) > 30 {
			t.Fatalf("%d masks kept, %d bytes", len(m.hechas), m.octetos)
		}
	}
}
