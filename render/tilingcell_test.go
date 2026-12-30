package render

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// tiling is a pattern whose square cells touch.
type tiling struct {
	step            float64
	angle           float64
	cell, resources string
	dict            string // more entries
}

func (p tiling) matrix() string {
	s, c := math.Sincos(p.angle)
	return fmt.Sprintf("%.6f %.6f %.6f %.6f 3 5", c, s, -s, c)
}

func (p tiling) object() [2]string {
	return [2]string{fmt.Sprintf("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %g %g] /XStep %g /YStep %g /Matrix [%s] /Resources << %s >> %s",
		p.step, p.step, p.step, p.step, p.matrix(), p.resources, p.dict), p.cell}
}

// written gives the contents of a page of 1000 x 1000 with the cells drawn one by one. They are not clipped: what they paint has to be inside.
func (p tiling) written() string {
	var b strings.Builder
	fmt.Fprintf(&b, "q %s cm\n", p.matrix())
	n := int(1500/p.step) + 1
	i0 := -n
	if p.angle == 0 {
		i0, n = -1, int(1000/p.step)+1
	}
	for i := i0; i <= n; i++ {
		for j := i0; j <= n; j++ {
			fmt.Fprintf(&b, "q 1 0 0 1 %g %g cm %s Q\n", float64(i)*p.step, float64(j)*p.step, p.cell)
		}
	}
	return b.String() + "Q"
}

// both draws the page as a tiling, over the contents before, and with its cells written out.
func (p tiling) both(t *testing.T, side int, before string) (tiled, written []byte) {
	t.Helper()
	tiled, _ = drawOf(t, side, "/Pattern << /P 5 0 R >> "+p.resources, [2]string{"", before + " /Pattern cs /P scn 0 0 1000 1000 re f"}, p.object())
	written, _ = drawOf(t, side, p.resources, [2]string{"", before + " " + p.written()})
	return tiled, written
}

// darkness of a drawing: 0, white; 1, black.
func darkness(b []byte) float64 {
	n := 0
	for _, v := range b {
		n += 255 - int(v)
	}
	return float64(n) / float64(255*len(b))
}

// A line of width 0 measures a pixel of the page also inside a cell, whatever the scale at which the cell is drawn.
func TestZeroWidthLineInCell(t *testing.T) {
	for _, c := range []struct {
		name string
		side int
		p    tiling
	}{
		{"8 texels a pixel", 250, tiling{step: 16}},
		{"7 texels a pixel", 250, tiling{step: 22}},
		{"turned", 250, tiling{step: 22, angle: .5}},
		{"4 texels a pixel", 500, tiling{step: 400}},
		{"2 texels a pixel", 800, tiling{step: 500}},
		{"cells drawn in place", 500, tiling{step: 480, angle: .5}},
	} {
		s := c.p.step / 4
		c.p.cell = fmt.Sprintf("0 w %g %g m %g %g l %g %g m %g %g l S", s, s, s, 3*s, 2*s, s, 3*s, 3*s)
		a, b := c.p.both(t, c.side, "")
		if x, y := darkness(a), darkness(b); math.Abs(x-y) > .05*y {
			t.Errorf("%s: darkness %.4f, and written out %.4f", c.name, x, y)
		}
	}
}

// Big cells that touch are drawn in place. In the pixels that two of them share there is neither a seam nor less of what is painted on the
// border.
func TestTouchingCellsInPlace(t *testing.T) {
	const states = "/ExtGState << /B << /BM /Multiply >> /Half << /ca .5 >> >>"
	const page = "1 .8 .6 rg 0 0 1000 1000 re f "
	for _, c := range []struct {
		name, cell, whole string // whole is what all the cells together paint: GRID, the lines of their borders; ALL, everything
		before, state     string
	}{
		{"lines on the border", "4 w 0 0 300.3 300.3 re S", "4 w GRID S", "", ""},
		{"lines cut by the border", "4 w 0 1 m 300.3 1 l 1 0 m 1 300.3 l S", "1 0 0 1 1.5 1.5 cm 3 w GRID S", "", ""},
		{"solid", "0 .3 1 rg 0 0 300.3 300.3 re f", "0 .3 1 rg ALL f", page, ""},
		{"solid beyond the cell", "0 .3 1 rg -50 -50 500 500 re f", "0 .3 1 rg ALL f", page, ""},
		{"solid with lines", "0 .3 1 rg 0 0 300.3 300.3 re f 1 G 4 w 0 0 300.3 300.3 re S", "0 .3 1 rg ALL f 1 G 4 w GRID S", page, ""},
		{"solid, half opaque", "0 .3 1 rg 0 0 300.3 300.3 re f", "/Half gs 0 .3 1 rg ALL f", page, "/Half gs"},
		{"solid that blends", "/B gs 0 .3 1 rg 0 0 300.3 300.3 re f", "/B gs 0 .3 1 rg ALL f", page, ""},
	} {
		for _, angle := range []float64{0, .3} {
			p := tiling{step: 300.3, angle: angle, cell: c.cell, resources: states}
			grid := ""
			for i := -5; i <= 8; i++ {
				at := float64(i) * p.step
				grid += fmt.Sprintf("%g -2000 m %g 3000 l -2000 %g m 3000 %g l ", at, at, at, at)
			}
			whole := strings.NewReplacer("GRID", grid, "ALL", "-2000 -2000 5000 5000 re").Replace(c.whole)
			got, _ := drawOf(t, 700, "/Pattern << /P 5 0 R >> "+states, [2]string{"", c.before + c.state + " /Pattern cs /P scn 0 0 1000 1000 re f"}, p.object())
			want, _ := drawOf(t, 700, states, [2]string{"", c.before + p.matrix() + " cm " + whole})
			if mean, worst := apart(got, want, 700); mean > .02 || worst > .8 {
				t.Errorf("%s, turned %g: %.3f away from the drawing without cells, and %.2f in the worst row", c.name, angle, mean, worst)
			}
		}
	}
}
