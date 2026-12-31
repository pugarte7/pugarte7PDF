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
			if mean, worst := distance(got, want, 700); mean > .02 || worst > .8 {
				t.Errorf("%s, turned %g: %.3f away from the drawing without cells, and %.2f in the worst row", c.name, angle, mean, worst)
			}
		}
	}
}

// The box of a cell can measure many steps, and what it paints be far from the origin of the pattern.
func TestCellBoxOfManySteps(t *testing.T) {
	for _, c := range []struct{ name, dict, cell string }{
		{"one square", "/BBox [0 0 612 792] /XStep 10 /YStep 10", "0 0 1 rg 300 400 10 10 re f"},
		{"turned", "/BBox [0 0 612 792] /XStep 10 /YStep 10 /Matrix [.8 .6 -.6 .8 0 0]", "0 0 1 rg 300 400 10 10 re f"},
		{"two halves", "/BBox [-5000 -5000 5000 5000] /XStep 10 /YStep 10", "0 0 1 rg 300 400 5 10 re 375 400 5 10 re f"},
		{"cells drawn in place", "/BBox [0 0 30000 300000] /XStep 30000 /YStep 50", "0 0 1 rg 0 150000 30000 50 re f"},
	} {
		b, _ := drawOf(t, 100, "/Pattern << /P 5 0 R >>", [2]string{"", "1 1 0 rg 0 0 1000 1000 re f /Pattern cs /P scn 0 0 1000 1000 re f"},
			[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /Resources << >> " + c.dict, c.cell})
		for i := 0; i < len(b); i += 3 {
			if b[i] > 2 || b[i+1] > 2 || b[i+2] < 253 {
				t.Errorf("%s: %v at pixel %d, and it is all blue", c.name, b[i:i+3], i/3)
				break
			}
		}
	}
}

// Copies of a cell that are too much work do not leave the rest of the page without its forms.
func TestTooManyCopiesOfCell(t *testing.T) {
	_, at := drawOf(t, 100, "/Pattern << /P 5 0 R >> /XObject << /X 6 0 R >>",
		[2]string{"", "/Pattern cs /P scn 0 0 1000 1000 re f /X Do"},
		[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /Resources << >> /BBox [0 0 400 400] /XStep 10 /YStep 10",
			"0 0 1 rg 0 0 400 400 re f" + strings.Repeat(" ", 1<<16)},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /XObject << /Y 7 0 R >> >>", "/Y Do"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]", "1 0 0 rg 0 0 500 500 re f"})
	if a, b := at(250, 250), at(750, 750); a != [3]int{255, 0, 0} || b != [3]int{0, 0, 255} {
		t.Errorf("the form is %v and the pattern %v", a, b)
	}
}

// An uncoloured cell only gives the shape: its colour operators do nothing (8.7.3.3). A coloured one keeps its own colours, also when it paints
// a Type 3 glyph that only gives the shape.
func TestCellColourOperators(t *testing.T) {
	const cell = "/PatternType 1 /TilingType 1 /BBox [0 0 50 50] /XStep 50 /YStep 50 "
	image := [2]string{"/Type /XObject /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB", "\xff\x00\x00"}
	for _, c := range []struct {
		name, content string
		want          [3]int
	}{
		{"rg", "1 0 0 rg 0 0 50 50 re f", [3]int{0, 0, 255}},
		{"cs and scn", "/DeviceRGB cs 1 0 0 scn 0 0 50 50 re f", [3]int{0, 0, 255}},
		{"RG", "1 0 0 RG 200 w 0 0 m 50 50 l S", [3]int{0, 0, 255}},
		{"in a form", "/F Do", [3]int{0, 0, 255}},
		{"an image", "50 0 0 50 0 0 cm /I Do", [3]int{255, 0, 0}},
		{"a coloured cell", "/Pattern cs /Q scn 0 0 50 50 re f", [3]int{0, 0, 255}},
	} {
		_, at := drawOf(t, 100, "/ColorSpace << /C [/Pattern /DeviceRGB] >> /Pattern << /P 5 0 R >>", [2]string{"", "/C cs 0 0 1 /P scn 0 0 1000 1000 re f"},
			[2]string{cell + "/PaintType 2 /Resources << /XObject << /I 6 0 R /F 7 0 R >> /Pattern << /Q 8 0 R >> >>", c.content}, image,
			[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 50 50]", "0 1 0 rg 0 0 50 50 re f"},
			[2]string{cell + "/PaintType 1 /Resources << >>", "0 1 0 rg 0 0 50 50 re f"})
		if got := at(500, 500); got != c.want {
			t.Errorf("%s: %v, not %v", c.name, got, c.want)
		}
	}
	_, at := drawOf(t, 100, "/Font << /F 5 0 R >> /Pattern << /P 6 0 R >>", [2]string{"", "/Pattern cs /P scn BT /F 1000 Tf (a) Tj ET"},
		[2]string{"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1000 1000] /FontMatrix [.001 0 0 .001 0 0] /FirstChar 97 /LastChar 97 /Widths [1000]" +
			" /Encoding << /Type /Encoding /Differences [97 /a] >> /CharProcs << /a 7 0 R >> /Resources << >> >>", ""},
		[2]string{cell + "/PaintType 1 /Resources << >>", "0 1 0 rg 0 0 50 50 re f"},
		[2]string{"", "1000 0 0 0 1000 1000 d1 0 0 1000 1000 re f*"})
	if got := at(500, 500); got != [3]int{0, 255, 0} {
		t.Errorf("a Type 3 glyph painted with a coloured cell: %v", got)
	}
}

// A cell starts with the state in effect when the content that has the pattern among its resources began (8.7.3.1).
func TestCellInitialState(t *testing.T) {
	const cell = "/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %d %d] /XStep %d /YStep %d /Resources << >>"
	for _, size := range []int{50, 700} { // from a tile and in place
		dict := fmt.Sprintf(cell, size, size, size, size)
		content := fmt.Sprintf("0 %d m %d %d l S 0 0 %d %d re f", size*3/4, size, size*3/4, size, size/2)
		_, at := drawOf(t, 100, "/XObject << /X 5 0 R >> /Pattern << /P 7 0 R >> /ExtGState << /H << /ca .5 /CA .5 >> >>", [2]string{"", fmt.Sprintf(
			"%d w 0 .6 0 RG 1 .5 0 rg q 0 0 300 1000 re W n /X Do Q 0 0 1 RG 1 0 0 rg q /H gs 300 0 300 1000 re W n /X Do Q q 600 0 400 1000 re W n /Pattern cs /P scn 0 0 1000 1000 re f Q", size)},
			[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /Pattern << /P 6 0 R >> >>", "1 w 0 g 0 G /Pattern cs /P scn 0 0 1000 1000 re f"},
			[2]string{dict, content}, [2]string{dict, content})
		up := 40 // in the half of the line
		if size == 700 {
			up = 560
		}
		for _, c := range []struct {
			name string
			x, y int
			want [3]int
		}{
			{"line of the first form", 150, up, [3]int{0, 153, 0}}, {"fill of the first form", 150, 10, [3]int{255, 128, 0}},
			{"line of the second", 450, up, [3]int{127, 127, 255}}, {"fill of the second", 450, 10, [3]int{255, 127, 127}},
			{"nothing on the page", 750, up, [3]int{255, 255, 255}}, {"fill on the page", 750, 10, [3]int{0, 0, 0}},
		} {
			if got := at(c.x, c.y); !pareceA(got, c.want) {
				t.Errorf("cells of %d, %s: %v, not %v", size, c.name, got, c.want)
			}
		}
	}
}

// A cell can start with a pattern as its colour. That pattern keeps its size, whatever the scale at which the cell is drawn.
func TestCellInheritsPattern(t *testing.T) {
	const tile = "/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %d %d] /XStep %d /YStep %d /Resources << >>"
	red, blue, white := [3]int{255, 0, 0}, [3]int{0, 0, 255}, [3]int{255, 255, 255}
	for _, side := range []int{100, 500, 1000} {
		for _, c := range []string{"0 0 160 200 re f", "160 w 80 0 m 80 200 l S"} {
			_, at := drawOf(t, side, "/Pattern << /P 5 0 R >> /XObject << /F 6 0 R >>",
				[2]string{"", "/Pattern cs /P scn /Pattern CS /P SCN /F Do"},
				[2]string{fmt.Sprintf(tile, 80, 80, 80, 80), "1 0 0 rg 0 0 40 80 re f 0 0 1 rg 40 0 40 80 re f"},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /Pattern << /Q 7 0 R >> >>", "/Pattern cs /Q scn 0 0 1000 1000 re f"},
				[2]string{fmt.Sprintf(tile, 200, 200, 200, 200), c})
			for i, want := range [][3]int{red, blue, red, blue, white} {
				if got := at(420+40*i, 500); got != want {
					t.Errorf("%s on %d pixels, stripe %d: %v, want %v", c, side, i, got, want)
				}
			}
		}
	}
}

// Cells much longer than a page and a few pixels high, or less, keep their ink.
func TestLongThinCells(t *testing.T) {
	for _, h := range []float64{.02, .3, .9, 1.5, 2.5, 3.5, 4.5} { // in pixels
		for _, flip := range []bool{false, true} {
			w, h := 30000., h*5
			box, half := fmt.Sprintf("/BBox [0 0 %g %g] /XStep %g /YStep %g", w, h, w, h), fmt.Sprintf("%g %g", w, h/2)
			if flip {
				box, half = fmt.Sprintf("/BBox [0 0 %g %g] /XStep %g /YStep %g", h, w, h, w), fmt.Sprintf("%g %g", h/2, w)
			}
			b, _ := drawOf(t, 200, "/Pattern << /P 5 0 R >>", [2]string{"", "/Pattern cs /P scn 0 0 1000 1000 re f"},
				[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /Resources << >> " + box, "0 g 0 0 " + half + " re f"})
			if d := darkness(b); math.Abs(d-.5) > .02 {
				t.Errorf("cells of %.2f pixels, across %v: %.3f of ink, and half of them is black", h/5, flip, d)
			}
		}
	}
}

// The /Background of a shading pattern is also outside the /BBox of the shading, which only clips the shading (11.6.7).
func TestShadingBackgroundOutsideBox(t *testing.T) {
	const f = "/Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >> /BBox [100 100 400 400] /Background [0 .6 0] /ColorSpace /DeviceRGB"
	for name, sh := range map[string]string{
		"axial":  "/ShadingType 2 /Coords [0 0 300 0] " + f,
		"radial": "/ShadingType 3 /Coords [200 200 0 200 200 90] " + f,
	} {
		_, at := drawOf(t, 100, "/Pattern << /P << /PatternType 2 /Shading << "+sh+" >> >> >> /Shading << /S << "+sh+" >> >>",
			[2]string{"", "1 1 0 rg 0 0 1000 1000 re f /Pattern cs /P scn 0 0 1000 500 re f 1 0 0 1 0 500 cm /S sh"})
		for _, c := range []struct {
			what string
			x, y int
			want [3]int
		}{
			{"the shading", 200, 200, [3]int{255, 0, 0}}, {"what it does not reach", 350, 200, [3]int{0, 153, 0}}, {"outside the box", 700, 200, [3]int{0, 153, 0}},
			{"outside the box of sh, which has no background", 700, 700, [3]int{255, 255, 0}},
		} {
			if got := at(c.x, c.y); got != c.want {
				t.Errorf("%s, %s: %v, not %v", name, c.what, got, c.want)
			}
		}
	}
}
