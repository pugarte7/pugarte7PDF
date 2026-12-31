package render

import (
	"fmt"
	"testing"
)

// group draws a page of side x side where a shape is filled with the pattern, and the same page with a group that is not isolated and has
// the cells written out in that shape.
func (p tiling) group(t *testing.T, side int, before, state, shape string) (tiled, grouped []byte) {
	t.Helper()
	tiled, _ = drawOf(t, side, "/Pattern << /P 5 0 R >> "+p.resources, [2]string{"", before + " " + state + " /Pattern cs /P scn " + shape + " f"}, p.object())
	grouped, _ = drawOf(t, side, "/XObject << /G 5 0 R >> "+p.resources, [2]string{"", before + " " + state + " /G Do"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency >> /Resources << " + p.resources + " >>",
			shape + " W n " + p.written()})
	return tiled, grouped
}

// distance gives how far from each other two drawings are: the mean, and the mean in the row where it is worst.
func distance(a, b []byte, side int) (mean, worst float64) {
	for y := range side {
		n := 0
		for i := 3 * side * y; i < 3*side*(y+1); i++ {
			n += max(int(a[i])-int(b[i]), int(b[i])-int(a[i]))
		}
		m := float64(n) / float64(3*side)
		mean, worst = mean+m/float64(side), max(worst, m)
	}
	return mean, worst
}

// What a cell paints blends with the page as if it were painted there: the tiling is a group that is not isolated (8.7.3.1, 11.6.7).
func TestCellBlendsWithPage(t *testing.T) {
	const page = "1 1 0 rg 0 0 1000 1000 re f 0 .5 1 rg 300 300 400 400 re f"
	const all, corner = "0 0 1000 1000 re", "100 100 m 900 200 l 400 950 l h"
	const states = "/ExtGState << /B << /BM /%s >> /Half << /ca .5 >> /Screen << /BM /Screen >> /K << /ca .7 >> >>"
	blending := func(mode string, step, angle float64) tiling {
		s := step / 8
		return tiling{step: step, angle: angle, resources: fmt.Sprintf(states, mode),
			cell: fmt.Sprintf("/K gs .1 .6 .8 rg %g %g %g %g re f /B gs 1 .3 .6 rg %g %g %g %g re f", s, s, 5*s, 5*s, 3*s, 3*s, 4*s, 4*s)}
	}
	for _, c := range []struct {
		name, mode   string
		side         int
		step, angle  float64
		state, shape string
	}{
		{"small cells", "Multiply", 200, 20, 0, "", all},
		{"small turned cells", "Multiply", 200, 22, .5, "", all},
		{"a shape", "Multiply", 200, 40, 0, "", corner},
		{"half opaque", "Multiply", 200, 40, 0, "/Half gs", corner},
		{"under a mode", "Multiply", 200, 40, 0, "/Screen gs", corner},
		{"cells drawn in place", "Multiply", 300, 700, .3, "", all},
		{"drawn in place, half opaque", "Multiply", 300, 700, .3, "/Half gs", corner},
		{"drawn in place, under a mode", "Multiply", 300, 700, .3, "/Screen gs", corner},
		{"screen", "Screen", 200, 40, 0, "", all},
		{"hard light", "HardLight", 200, 40, 0, "", all},
		{"exclusion", "Exclusion", 200, 40, 0, "", all},
		{"darken", "Darken", 200, 40, 0, "", all},
		{"darken, half opaque", "Darken", 200, 40, 0, "/Half gs", corner},
		{"luminosity", "Luminosity", 200, 40, 0, "", all},
		{"difference, turned", "Difference", 200, 40, .5, "", all},
		{"darken, a part of a big page", "Darken", 1200, 20, 0, "", "250 250 450 450 re"},
	} {
		a, b := blending(c.mode, c.step, c.angle).group(t, c.side, page, c.state, c.shape)
		if mean, worst := distance(a, b, c.side); mean > .3 || worst > 1 {
			t.Errorf("%s: %.2f away from the group with the cells, and %.2f in the worst row", c.name, mean, worst)
		}
	}

	// Under a pixel, the mean of the cell. Of 64 parts, 32 are bare, 16 have the first square, 7 the second and 9 both.
	p := blending("Multiply", 16, 0)
	_, at := drawOf(t, 50, "/Pattern << /P 5 0 R >>", [2]string{"", page + " /Pattern cs /P scn " + all + " f"}, p.object())
	if got, want := at(100, 100), [3]int{192, 201, 50}; !pareceA(got, want) {
		t.Errorf("cells under a pixel: %v, not %v", got, want)
	}
}
