package render

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// What ends where its clip does covers of each pixel what the clip does, and not the square of that.
func TestShapesThatEndWithTheirClip(t *testing.T) {
	grey := func(ink float64) [3]int {
		v := int(math.Round(255 * (1 - ink)))
		return [3]int{v, v, v}
	}
	for _, c := range []struct {
		name, content string
		x, y          int
		ink           float64
	}{ // a pixel is 10 x 10
		{"same box", "205 205 500 500 re W n 205 205 500 500 re f", 200, 400, .5},
		{"same box, corner", "205 205 500 500 re W n 205 205 500 500 re f", 200, 200, .25},
		{"box that sticks out", "205 205 500 500 re W n 203 100 900 900 re f", 200, 400, .5},
		{"box inside", "203 205 500 500 re W n 205 205 498 500 re f", 200, 400, .5},
		{"other side of the pixel", "205 205 500 500 re W n 100 100 107 900 re f", 200, 400, .2},
		{"box that does not touch", "205 205 500 500 re W n 100 100 103 900 re f", 200, 400, 0},
		{"form", "/F Do", 200, 400, .5},
		{"form in a form", "/G Do", 200, 400, .5},
		{"turned", ".6 .8 -.8 .6 500 100 cm 0 0 505 505 re W n 0 0 505 505 re f", 520, 120, -1},
		{"stroke", "205 205 500 500 re W n 100 w 255 205 m 255 705 l S", 200, 400, .5},
		{"twice", "205 205 500 500 re W n 1 0 0 rg 205 205 500 500 re f 0 g 205 205 500 500 re f", 200, 400, .5},
		{"thin", "0 402 1000 3 re W n 0 402 1000 3 re f", 500, 400, .3},
		{"thin in a thin one", "0 402 1000 3 re W n 0 400 1000 4 re W n 0 0 1000 1000 re f", 500, 400, .2},
		{"thin, turned", ".96 .28 -.28 .96 0 0 cm 0 402 1000 3 re W n 0 402 1000 3 re f", -1, -1, 0},
	} {
		d, p := docOf(t, "/XObject << /F 5 0 R /G 6 0 R >>", [2]string{"", c.content},
			[2]string{"/Type /XObject /Subtype /Form /BBox [205 205 705 705]", "205 205 500 500 re f"},
			[2]string{"/Type /XObject /Subtype /Form /BBox [205 205 705 705] /Resources << /XObject << /F 5 0 R >> >>", "/F Do"})
		at := boxPage(t, d, p)
		if c.x < 0 { // what it covers in all, which is its area
			sum := 0.
			for y := 5; y < 1000; y += 10 {
				for x := 5; x < 1000; x += 10 {
					sum += 255 - float64(at(x, y)[0])
				}
			}
			d, p := docOf(t, "", [2]string{"", strings.Replace(c.content, "0 402 1000 3 re W n ", "", 1)})
			at, want := boxPage(t, d, p), 0.
			for y := 5; y < 1000; y += 10 {
				for x := 5; x < 1000; x += 10 {
					want += 255 - float64(at(x, y)[0])
				}
			}
			if math.Abs(sum-want) > want/100 {
				t.Errorf("%s: %.0f, want %.0f as without a clip", c.name, sum, want)
			}
			continue
		}
		want := grey(c.ink)
		if c.ink < 0 { // the same as without a clip
			d, p := docOf(t, "", [2]string{"", strings.Replace(c.content, "0 0 505 505 re W n ", "", 1)})
			want = boxPage(t, d, p)(c.x, c.y)
		}
		if got := at(c.x, c.y); !near(got, want, 2) {
			t.Errorf("%s: %v, want %v", c.name, got, want)
		}
	}
}

// Forty thousand groups of a fifth of a pixel, each painted up to its box, next to each other: together they are all but solid.
func TestTinyFormsSideBySide(t *testing.T) {
	for _, turn := range []string{"1 0 0 1 0 0", ".96 .28 -.28 .96 100 0"} {
		var s strings.Builder
		fmt.Fprintf(&s, "%s cm ", turn)
		for i := range 40000 {
			fmt.Fprintf(&s, "q .02 0 0 .02 %d %d cm /F Do Q ", 300+2*(i%200), 300+2*(i/200))
		}
		for _, group := range []string{"", "/Group << /S /Transparency /I true >>"} {
			d, p := docOf(t, "/XObject << /F 5 0 R >>", [2]string{"", s.String()}, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100] " + group, "0 0 100 100 re f"})
			at := boxPage(t, d, p)
			if got := at(450, 550); got[0] > 255*36/100+3 { // 1 - (24/25)^25 of the ink, if each is painted for itself
				t.Errorf("%q, %q: %v, want at most a third of the paper", turn, group, got)
			}
		}
	}
}

// The outline of a clip is only that of a convex polygon.
func TestClipOutline(t *testing.T) {
	star := make([]float64, 0, 10)
	for k := range 5 {
		s, c := math.Sincos(float64(k) * 4 * math.Pi / 5)
		star = append(star, 10*c, 10*s)
	}
	for _, c := range []struct {
		name    string
		p       []float64
		convex  bool
		upright bool
	}{
		{"box", []float64{0, 0, 4, 0, 4, 3, 0, 3}, true, true},
		{"box the other way", []float64{0, 0, 0, 3, 4, 3, 4, 0}, true, true},
		{"triangle", []float64{0, 0, 0, 3, 4, 3}, true, false},
		{"arrow", []float64{0, 0, 4, 0, 1, 1, 0, 4}, false, false},
		{"star", star, false, false},
		{"line", []float64{0, 0, 4, 0, 2, 0}, false, false},
		{"not a number", []float64{0, 0, math.NaN(), 0, 4, 4}, false, false},
	} {
		o := outlineOf(c.p)
		if (o != nil) != c.convex || o != nil && o.upright != c.upright {
			t.Errorf("%s: %+v", c.name, o)
			continue
		}
		if o != nil && (!o.has(c.p) || o.has([]float64{9, 9}) || o.has([]float64{-1, 1}) || !o.hasBox(Rect{1, 1.5, 1.2, 1.6})) {
			t.Errorf("%s: what is inside is wrong", c.name)
		}
	}
}
