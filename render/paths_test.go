package render

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// Four corners of a box are the box only when they go around it: crossed or repeated they are two triangles or one.
func TestQuadWithBoxCorners(t *testing.T) {
	const crossed, twice = "0 0 m 100 100 l 100 0 l 0 100 l h ", "0 0 m 100 0 l 100 100 l 100 100 l h "
	const round = "50 95 m 5 60 l 20 5 l 80 5 l 95 60 l h W n "
	for _, c := range []struct {
		name, content string
		in, out       [2]int // in device pixels: y goes down as it is drawn here without a page matrix
	}{
		{"crossed in a clip", round + "1 0 0 rg " + crossed + "f", [2]int{25, 50}, [2]int{50, 80}},
		{"crossed as a clip", crossed + "W n 1 0 0 rg 0 0 100 100 re f", [2]int{25, 50}, [2]int{50, 80}},
		{"repeated in a clip", round + "1 0 0 rg " + twice + "f", [2]int{70, 40}, [2]int{30, 60}},
		{"repeated as a clip", twice + "W n 1 0 0 rg 0 0 100 100 re f", [2]int{70, 40}, [2]int{30, 60}},
		{"crossed as a second clip", round + crossed + "W n 1 0 0 rg 0 0 100 100 re f", [2]int{25, 50}, [2]int{50, 80}},
	} {
		l := pintar30([]byte(c.content), nil)
		if a, b := alfa30(l, c.in[0], c.in[1]), alfa30(l, c.out[0], c.out[1]); a != 1 || b != 0 {
			t.Errorf("%s: %g inside and %g outside, want 1 and 0", c.name, a, b)
		}
	}
}

// circleOf is a circle in four curves that begins on the right.
func circleOf(x, y, r float64) string {
	k := 0.5522847498 * r
	return fmt.Sprintf("%f %f m %f %f %f %f %f %f c %f %f %f %f %f %f c %f %f %f %f %f %f c %f %f %f %f %f %f c h ", x+r, y,
		x+r, y+k, x+k, y+r, x, y+r, x-k, y+r, x-r, y+k, x-r, y, x-r, y-k, x-k, y-r, x, y-r, x+k, y-r, x+r, y-k, x+r, y)
}

// A curve is one segment, without corners: whatever the join, a pen as wide as it may be goes along it square to it.
func TestStrokedCurves(t *testing.T) {
	for _, scale := range []float64{0.6, 0.8, 1, 1.3, 1.6} {
		var first *Lienzo
		for join := range 3 {
			l := pintar30(fmt.Appendf(nil, "%g 0 0 %g 0 0 cm %d j 10 M 14 w 10 25 m 75 38 75 24 10 37 c S", scale, scale, join), nil)
			if first == nil {
				first = l
			} else if !slices.Equal(l.P, first.P) {
				t.Errorf("scale %g: with the join %d the curve is another", scale, join)
			}
		}
	}
	sector := func(from, to, in, out float64) []float64 {
		var p []float64
		for k := 0; k <= 40; k++ {
			s, c := math.Sincos(from + (to-from)*float64(k)/40)
			p = append(p, 50+out*c, 50+out*s)
		}
		for k := 40; k >= 0; k-- {
			s, c := math.Sincos(from + (to-from)*float64(k)/40)
			p = append(p, 50+in*c, 50+in*s)
		}
		return p
	}
	var dashes [][]float64
	for s := 0.0; s < 40*math.Pi; s += 7 {
		dashes = append(dashes, sector(s/20, min(s+3, 40*math.Pi)/20, 6, 34))
	}
	for _, c := range []struct {
		name, content string
		want          [][]float64
	}{
		{"a circle smaller than the pen", "60 w " + circleOf(50, 50, 0.5) + "S", [][]float64{regular(50, 50, 30.5, 0, 400, 1)}},
		{"a quarter of a circle smaller than the pen", "60 w 50.5 50 m 50.5 50.27614 50.27614 50.5 50 50.5 c S", [][]float64{sector(0, math.Pi/2, 0, 30.5), sector(math.Pi, 1.5*math.Pi, 0, 29.5)}},
		{"wide dashes along a circle", "28 w 1 j [3 4] 0 d " + circleOf(50, 50, 20) + "S", dashes},
	} {
		l, want := pintar30([]byte(c.content), nil), coverageOf(c.want, false, 64)
		worst, wx, wy := 0.0, 0, 0
		for y := range 100 {
			for x := range 100 {
				if d := math.Abs(float64(alfa30(l, x, y)) - want[y*100+x]); d > worst {
					worst, wx, wy = d, x, y
				}
			}
		}
		if worst > 0.15 {
			t.Errorf("%s: %.3f at %d,%d, want %.3f", c.name, alfa30(l, wx, wy), wx, wy, want[wy*100+wx])
		}
	}
}

// W without a path clips nothing, but a path of one point leaves nothing to paint in.
func TestClipWithNothingBefore(t *testing.T) {
	for content, want := range map[string]float32{
		"W n":                           1,
		"W* n":                          1,
		"10 10 80 80 re W n W n":        1,
		"60 60 80 80 re W n W n":        0,
		"50 50 m W n":                   0,
		"W 10 10 80 80 re n":            1,
		"W 60 60 80 80 re n":            0,
		"60 60 80 80 re n W n":          1,
		"q W n Q 10 10 80 80 re W* n h": 1,
	} {
		l := pintar30([]byte(content+" 1 0 0 rg 0 0 100 100 re f"), nil)
		if a := alfa30(l, 50, 50); a != want {
			t.Errorf("%s: %g in the middle, want %g", content, a, want)
		}
	}
}

// A curve thousands of times bigger than the page goes through its points too, filled, stroked and as a clip.
func TestHugeCurves(t *testing.T) {
	const k, at = 0.5522847498, 0.37
	unit := [8]float64{1, 0, 1, k, k, 1, 0, 1} // a quarter of a circle
	x, y := enCubica(unit[0], unit[2], unit[4], unit[6], at), enCubica(unit[1], unit[3], unit[5], unit[7], at)
	nx, ny := x/math.Hypot(x, y), y/math.Hypot(x, y)
	for _, r := range []float64{1e5, 1e6, 1e7, 1e8} {
		var c [8]float64 // through the middle of a pixel
		for i := range c {
			c[i] = 50.5 + r*(unit[i]-[2]float64{x, y}[i%2])
		}
		arc := fmt.Sprintf("%f %f m %f %f %f %f %f %f c ", c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7])
		sector := arc + fmt.Sprintf("%f %f l h ", 50.5-r*x, 50.5-r*y)
		for _, d := range []struct {
			name, content string
			in            [3]bool // painted inside the circle, on the curve and out
		}{
			{"stroked", "4 w " + arc + "S", [3]bool{false, true, false}},
			{"stroked thin", ".3 w " + arc + "S", [3]bool{false, true, false}},
			{"filled", sector + "f", [3]bool{true, true, false}},
			{"clip", sector + "W n 0 0 100 100 re f", [3]bool{true, true, false}},
		} {
			l := lienzoCon(100, 100, d.content, nil)
			for i, off := range []float64{-4, -.5, 4} {
				if d.in[1] && !d.in[0] && i == 1 {
					off = 0
				}
				got := l.P[4*((99-int(50.5+off*ny))*100+int(50.5+off*nx))] < .95
				if got != d.in[i] {
					t.Errorf("%s, radius %g: %g px out of the curve something painted is %v, want %v", d.name, r, off, got, d.in[i])
				}
			}
		}
	}
}

// Painted at once, the stroke goes over the fill, also over one that covers all of the clip and could wait for another.
func TestStrokeOverFillOfClip(t *testing.T) {
	for _, clip := range []string{"5.5 5.5 20 20 re W n ", "4 4 m 28 4 l 26 27 l 4 26 l h W n ", ""} {
		for _, op := range []string{"B", "B*", "b", "b*"} {
			l := lienzoCon(30, 30, clip+"1 0 0 rg 0 0 1 RG 10 w 3 3 25 25 re "+op, nil)
			for _, c := range []struct {
				x, y int
				v    [3]float32
			}{{7, 15, [3]float32{0, 0, 1}}, {15, 7, [3]float32{0, 0, 1}}, {15, 15, [3]float32{1, 0, 0}}} {
				if v := [3]float32(l.P[4*((29-c.y)*30+c.x):]); v != c.v {
					t.Errorf("%s with the clip %q: %v at %d, %d, want %v", op, clip, v, c.x, c.y, c.v)
				}
			}
		}
	}
}
