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
func TestClipWithoutPath(t *testing.T) {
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
