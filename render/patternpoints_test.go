package render

import (
	"bytes"
	"fmt"
	"math"
	"runtime"
	"testing"

	"pugarte7pdf/pdf"
)

const nestedTiling = "/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %g %g] /XStep %g /YStep %g /Matrix [%s] /Resources << %s >>"

func turned(degrees, scale float64) string {
	s, c := math.Sincos(degrees * math.Pi / 180)
	return fmt.Sprintf("%.12f %.12f %.12f %.12f 0 0", c*scale, s*scale, -s*scale, c*scale)
}

// back undoes turned, and leaves the point in the cell that it is in.
func back(x, y, degrees, scale, step float64) (float64, float64) {
	s, c := math.Sincos(degrees * math.Pi / 180)
	x, y = (c*x+s*y)/scale, (-s*x+c*y)/scale
	return x - step*math.Floor(x/step), y - step*math.Floor(y/step)
}

// nestedPage: cells of 20 pixels, on 500 x 500, painted with cells of size pixels.
func nestedPage(outer, inner string, size float64) [][2]string {
	return [][2]string{
		{"", "/Pattern cs /A scn 0 0 1000 1000 re f"},
		{fmt.Sprintf(nestedTiling, 100., 100., 100., 100., turned(10, .4), "/Pattern << /B 6 0 R >> /ExtGState << /Half << /ca .5 /CA .5 >> >>"), outer},
		{fmt.Sprintf(nestedTiling, 20., 20., 20., 20., turned(25, size/4), "/ExtGState << /Half << /ca .5 /CA .5 >> >>"), inner},
	}
}

const (
	outerCell = "/Pattern cs /B scn 0 0 100 100 re f 1 0 0 rg 10 10 30 40 re f 0 0 1 RG 4 w 2 2 96 96 re S"
	innerCell = "0 .6 .2 rg 0 0 20 20 re f 0 g 2 2 m 18 4 l 9 18 l f"
)

// Each pixel is the mean of its points, also where the cells of a pattern are painted with other cells of two pixels.
func TestNestedPatternPoints(t *testing.T) {
	const side = 500
	got, _ := drawOf(t, side, "/Pattern << /A 5 0 R >>", nestedPage(outerCell, innerCell, 2)...)
	colour := func(x, y float64) [3]float64 {
		x, y = back(x, y, 10, .4, 100)
		if x < 4 || y < 4 || x > 96 || y > 96 {
			return [3]float64{0, 0, 255}
		} else if x > 10 && x < 40 && y > 10 && y < 50 {
			return [3]float64{255, 0, 0}
		}
		x, y = back(x, y, 25, .5, 20)
		left := func(ax, ay, bx, by float64) bool { return (bx-ax)*(y-ay)-(by-ay)*(x-ax) > 0 }
		if left(2, 2, 18, 4) && left(18, 4, 9, 18) && left(9, 18, 2, 2) {
			return [3]float64{}
		}
		return [3]float64{0, .6 * 255, .2 * 255}
	}
	worst, sum := 0., 0.
	for y := range side {
		for x := range side {
			var c [3]float64
			for i := range 256 {
				p := colour((float64(x)+(float64(i%16)+.5)/16)*2, 1000-(float64(y)+(float64(i/16)+.5)/16)*2)
				c[0], c[1], c[2] = c[0]+p[0]/256, c[1]+p[1]/256, c[2]+p[2]/256
			}
			for k := range c {
				d := math.Abs(float64(got[3*(y*side+x)+k]) - c[k])
				worst, sum = max(worst, d), sum+d
			}
		}
	}
	if mean := sum / (3 * side * side); worst > 2 || mean > .3 {
		t.Errorf("%.3f levels away from the mean of the points, and %.1f at worst", mean, worst)
	}
}

// Where the cells of the inner pattern paint nothing, what the outer cell painted before shows.
func TestNestedPatternGaps(t *testing.T) {
	const side = 200
	for name, outer := range map[string]string{
		"one shape":  "1 0 0 rg 0 0 100 100 re f /Pattern cs /B scn 0 0 100 100 re f",
		"two shapes": "1 0 0 rg 0 0 100 100 re f /Pattern cs /B scn 0 0 100 50 re f 0 50 100 50 re f",
	} {
		for _, size := range []float64{20, 5, 2.5, .25} { // units of an inner cell; an outer one has 40
			got, _ := drawOf(t, side, "/Pattern << /A 5 0 R >>", nestedPage(outer, "0 .6 .2 rg 0 0 10 20 re f", size/2)...)
			sum := 0.
			for y := range side {
				for x := range side {
					stripe := 0.
					for i := range 256 {
						u, v := back((float64(x)+(float64(i%16)+.5)/16)*5, 1000-(float64(y)+(float64(i/16)+.5)/16)*5, 10, .4, 100)
						if u, _ = back(u, v, 25, size/8, 20); u < 10 {
							stripe += 1. / 256
						}
					}
					for k, c := range [3]float64{255 * (1 - stripe), 153 * stripe, 51 * stripe} {
						sum += math.Abs(float64(got[3*(y*side+x)+k]) - c)
					}
				}
			}
			if mean := sum / (3 * side * side); mean > 6 {
				t.Errorf("%s, inner cells of %g units: %.1f levels away from the mean of the points", name, size, mean)
			}
		}
	}
}

// Cells that are too small for the points give their mean colour: what shows of each shape.
func TestNestedPatternMean(t *testing.T) {
	const cell = "0 .6 .2 rg 0 0 20 20 re f 0 g 5 5 10 10 re f 1 g 10 5 10 10 re f"
	_, at := drawOf(t, 500, "/Pattern << /A 5 0 R >>", nestedPage("/Pattern cs /B scn 0 0 100 100 re f 1 0 0 rg 0 0 5 5 re f", cell, .1)...)
	want := [3]int{64, 159, 96} // a quarter is white, and an eighth black
	for _, p := range [][2]float64{{50, 50}, {30, 70}, {80, 20}} {
		s, c := math.Sincos(10 * math.Pi / 180)
		x, y := 500+.4*(c*p[0]-s*p[1]), 500+.4*(s*p[0]+c*p[1]) // on the page there is a corner of a cell not far from the middle
		u, v := back(x, y, 10, .4, 100)
		if u < 8 && v < 8 {
			continue
		}
		if got := at(int(x), int(y)); !pareceA(got, want) {
			t.Errorf("%v at %.0f, %.0f, not %v", got, x, y, want)
		}
	}
}

// If a cell has something else than opaque shapes, or they depend on the device, it is drawn as before.
func TestPatternPointsOnlyShapes(t *testing.T) {
	defer func(v bool) { noPatternPoints = v }(noPatternPoints)
	changes := func(objs [][2]string) bool {
		noPatternPoints = false
		a, _ := drawOf(t, 250, "/Pattern << /A 5 0 R >>", objs...)
		noPatternPoints = true
		b, _ := drawOf(t, 250, "/Pattern << /A 5 0 R >>", objs...)
		for i := range a {
			if d := int(a[i]) - int(b[i]); d < -1 || d > 1 { // cells inside others can come out one level apart from one time to the next
				return true
			}
		}
		return false
	}
	if !changes(nestedPage(outerCell, innerCell, 4)) {
		t.Fatal("the cells are not drawn point by point")
	}
	for _, more := range []string{
		"/Half gs 0 0 9 9 re f", "/Half gs 1 1 9 9 re S", "/Nothing Do", "/Nothing sh", "BT ET", "0 0 5 5 re W n", "[1 2] 0 d 0 0 9 9 re S", "0 w 0 0 9 9 re S",
		"BI /W 1 /H 1 /BPC 8 /CS /G ID x EI",
	} {
		if changes(nestedPage(outerCell+" "+more, innerCell, 4)) {
			t.Errorf("the outer cell changes with %q", more)
		}
		if changes(nestedPage(outerCell, innerCell+" "+more, 4)) {
			t.Errorf("the inner cell changes with %q", more)
		}
	}
	gap := nestedPage(outerCell, innerCell, 4)
	gap[2][0] = fmt.Sprintf(nestedTiling, 18., 18., 20., 20., turned(25, 1), "")
	if changes(gap) {
		t.Error("the page changes with a gap between the cells")
	}
	alone := nestedPage("1 0 0 rg 10 10 30 40 re f 0 0 1 RG 4 w 2 2 96 96 re S", innerCell, 4)
	if changes(alone) {
		t.Error("the page changes with only one pattern")
	}
}

// Reading a cell to know what it paints does not draw its soft masks, at 4096 pixels per side: one is enough to know that it is not opaque.
func TestReadingCellsDrawsNoMasks(t *testing.T) {
	defer func(v bool) { noPatternPoints = v }(noPatternPoints)
	objs := append(nestedPage("/Soft gs "+outerCell, innerCell, 4),
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Group << /S /Transparency /CS /DeviceGray >>", ".5 g 0 0 100 100 re f"})
	objs[1][0] = fmt.Sprintf(nestedTiling, 100., 100., 100., 100., turned(10, .4), "/Pattern << /B 6 0 R >> /ExtGState << /Soft << /SMask << /S /Luminosity /G 7 0 R >> >> >>")
	draw := func(points bool) ([]byte, uint64) {
		noPatternPoints, poolPix, poolCov = !points, almacenPix{}, almacenPix{}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b, _ := drawOf(t, 100, "/Pattern << /A 5 0 R >>", objs...)
		runtime.ReadMemStats(&after)
		return b, after.TotalAlloc - before.TotalAlloc
	}
	want, least := draw(false)
	got, used := draw(true)
	if used > least+16<<20 {
		t.Errorf("%d MB, and %d without reading the cells", used>>20, least>>20)
	}
	for i := range got {
		if d := int(got[i]) - int(want[i]); d < -1 || d > 1 {
			t.Fatalf("%d instead of %d in byte %d", got[i], want[i], i)
		}
	}
}

// A pattern inside itself is not valid, but it ends.
func TestPatternInsideItself(t *testing.T) {
	objs := nestedPage(outerCell, innerCell, 4)
	objs[2] = [2]string{fmt.Sprintf(nestedTiling, 20., 20., 20., 20., turned(25, 1), "/Pattern << /B 6 0 R >>"), "/Pattern cs /B scn 0 0 20 20 re f 0 g 5 5 4 4 re f"}
	drawOf(t, 250, "/Pattern << /A 5 0 R >>", objs...)
}

// The page is the same drawn whole and by bands, with one goroutine or with many.
func TestPatternPointsInBands(t *testing.T) {
	defer func(v bool) { sinBandas = v }(sinBandas)
	var b bytes.Buffer
	b.WriteString("/Pattern cs /A scn 0 0 1000 1000 re f\n")
	for i := range 3000 {
		fmt.Fprintf(&b, "%d %d 3 3 re f\n", i%100*10, i/100*30)
	}
	objs := nestedPage(outerCell, innerCell, 2)
	objs[0][1] = b.String()
	draw := func(whole bool) []byte {
		sinBandas = whole
		d, p := docOf(t, "/Pattern << /A 5 0 R >>", objs...)
		defer d.Cerrar()
		return DibujarPagina(d, p, 1200, 1200, NuevasCaches())
	}
	whole := draw(true)
	for range 3 {
		if !bytes.Equal(draw(false), whole) {
			t.Fatal("by bands it is another drawing")
		}
	}
}

// What shows of each shape is measured the same with its outline and with points.
func TestCellAreas(t *testing.T) {
	d, p := docOf(t, "/Pattern << /A 5 0 R >>", nestedPage(
		"1 0 0 rg 10 10 30 40 re f 0 1 0 rg 50 50 m 90 60 40 95 20 60 c f 0 0 1 RG 4 w 2 2 96 96 re S 1 J 15 w 20 20 m 70 80 l S 0 g 0 0 50 50 re 10 10 30 30 re f* -20 30 60 7 re f", innerCell, 4)...)
	defer d.Cerrar()
	it := nuevoInterprete(d, &Lienzo{R: IRect{0, 0, 100, 100}}, Identidad, nil, d.Dic(p.Dict["Resources"]), NuevasCaches(), IRect{0, 0, 100, 100})
	pattern := it.patron(pdf.Name("A"))
	c := it.shapesOf(pattern, &Color{})
	if c == nil || len(c.shapes) != 6 {
		t.Fatalf("%+v", c)
	}
	c.makeArea()
	c.makeTiles()
	const n = 2000
	count := make([]float64, len(c.shapes)+1)
	for i := range n * n {
		x, y := (float64(i%n)+.5)/n, (float64(i/n)+.5)/n
		count[c.at(c.tiles[int(y*cellTiles)<<8|int(x*cellTiles)], x, y)] += 1. / n / n
	}
	for i, a := range c.area {
		if math.Abs(a-count[i+1]) > 1e-3 {
			t.Errorf("shape %d shows in %.4f of the cell, not in %.4f", i, count[i+1], a)
		}
	}
}
