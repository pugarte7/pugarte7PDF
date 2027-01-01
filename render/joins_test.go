package render

import (
	"fmt"
	"math"
	"testing"
)

// A round join is only the pie slice on the outer side of the corner (ISO 32000-1, table 55). Where a dash starts or ends right next to
// the corner, a whole circle would stick out behind it.
func TestRoundJoinIsASlice(t *testing.T) {
	for _, c := range []struct {
		name, content string
		full, empty   [][2]int
	}{
		{"there and back", "20 w 1 j [10 1000] 975 d 20 50 m 60 50 l 20 50 l S", [][2]int{{57, 50}, {65, 50}, {60, 57}}, [][2]int{{52, 50}, {53, 45}, {72, 50}}},
		{"right angle", "20 w 1 j [30 1000] 0 d 45 50 m 50 50 l 50 90 l S", [][2]int{{47, 42}, {56, 44}, {42, 60}}, [][2]int{{42, 48}, {43, 45}, {58, 42}}},
		{"other way round", "20 w 1 j [30 1000] 0 d 45 50 m 50 50 l 50 10 l S", [][2]int{{47, 57}, {56, 55}, {42, 40}}, [][2]int{{42, 52}, {43, 55}, {58, 58}}},
		{"flipped", "1 0 0 -1 0 100 cm 20 w 1 j [30 1000] 0 d 45 50 m 50 50 l 50 90 l S", [][2]int{{47, 57}, {56, 55}, {42, 40}}, [][2]int{{42, 52}, {43, 55}, {58, 58}}},
		// The cap is half a circle (table 54): behind a last segment shorter than the radius there is nothing.
		{"round cap", "20 w 1 J 2 j 20 50 m 50 50 l 50 52 l S", [][2]int{{45, 50}, {50, 58}, {57, 55}}, [][2]int{{58, 47}, {57, 45}}},
	} {
		l := pintar30([]byte(c.content), nil)
		for _, p := range c.full {
			if a := alfa30(l, p[0], p[1]); a < 0.99 {
				t.Errorf("%s: (%d, %d) is not painted: %g", c.name, p[0], p[1], a)
			}
		}
		for _, p := range c.empty {
			if a := alfa30(l, p[0], p[1]); a > 0.01 {
				t.Errorf("%s: (%d, %d) is painted: %g", c.name, p[0], p[1], a)
			}
		}
	}
}

// Caps, dots and round joins have the area they should at any width: a polygon inside the circle would leave every stroke a little thin.
func TestRoundArea(t *testing.T) {
	for _, r := range []float64{1.2, 2, 4.7, 10, 17} {
		disc := math.Pi * r * r
		for _, c := range []struct {
			name      string
			points    []float64
			cap, join int
			area, arc float64 // the length of its round edge, in radians
		}{
			{"dot", []float64{50, 50, 50, 50}, 1, 0, disc, 2 * math.Pi},
			{"caps", []float64{30.3, 40.1, 60.3, 55.1}, 1, 0, disc + 2*r*math.Hypot(30, 15), 2 * math.Pi},
			{"join", []float64{25, 25, 70, 25, 70, 70}, 0, 1, disc/4 + 2*r*90 - r*r, math.Pi / 2},
		} {
			var tr Trazado
			tr.Mover(c.points[0], c.points[1])
			for i := 2; i < len(c.points); i += 2 {
				tr.Linea(c.points[i], c.points[i+1])
			}
			l := NuevasLineas()
			Trazar(&tr, Identidad, Estilo{Ancho: 2 * r, Cap: c.cap, Join: c.join, Inglete: 10}, l)
			area := 0.0
			for _, v := range Rasterizar(l, IRect{0, 0, 100, 100}, false).A {
				area += float64(v)
			}
			if off := (area - c.area) / (c.arc * r); math.Abs(off) > 0.01 {
				t.Errorf("%s of radius %g: its round edge is %.3f px away on average", c.name, r, off)
			}
		}
	}
}

// A circle of any size stays within a tenth of a pixel of the real one.
func TestBigCircles(t *testing.T) {
	for _, r := range []float64{3, 40, 90, 400, 1000} {
		var tr Trazado
		tr.Mover(1200, 1200)
		tr.Linea(1200, 1200)
		l := NuevasLineas()
		Trazar(&tr, Identidad, Estilo{Ancho: 2 * r, Cap: 1, Inglete: 10}, l)
		worst := 0.0
		for k := 0; k+3 < len(l.S); k += 4 {
			mx, my := (l.S[k]+l.S[k+2])/2, (l.S[k+1]+l.S[k+3])/2
			worst = max(worst, r-math.Hypot(mx-1200, my-1200))
		}
		if len(l.S) == 0 || worst > 0.11 {
			t.Errorf("radius %g: %d numbers, %.3f px away from the circle", r, len(l.S), worst)
		}
	}
}

// A sharp miter goes where the tangents of its curves say, and it is under the limit or over it as they do: a slight error in them moves the tip a
// lot. Here 1/sin(half the angle) is 9.2, or 10.8.
func TestMiterBetweenCurves(t *testing.T) {
	for _, c := range []struct {
		dy   float64
		tip  bool
		name string
	}{{2.17, true, "under"}, {1.85, false, "over"}} {
		s := fmt.Sprintf("8 w 10 M 10 50 m 20 49 30.1 %.2f 50 50 c 30.1 %.2f 20 51 10 50 c S", 50-c.dy, 50+c.dy)
		if a := alfa30(pintar30([]byte(s), nil), 70, 50); (a > 0.99) != c.tip || (a < 0.01) == c.tip {
			t.Errorf("%s the limit: %g at 20 from the corner", c.name, a)
		}
	}
}
