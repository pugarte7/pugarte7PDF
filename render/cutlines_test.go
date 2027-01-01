package render

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

// What a shape leaves in each pixel once cut to a box is what it has inside the box, whichever way it goes in and out.
func TestCutLines(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const side, n = 6, 48 // pixels, and points in each one along x and y
	for round := range 300 {
		var ps []Polilinea
		for range 1 + r.IntN(3) {
			var p []float64
			for range 3 + r.IntN(5) {
				x, y := r.Float64()*10-2, r.Float64()*10-2
				if r.IntN(3) == 0 { // edges along the axes, and along those of the box
					x = math.Round(x)
				}
				if k := len(p); k > 0 && r.IntN(3) == 0 {
					y = p[k-1]
				}
				p = append(p, x, y)
			}
			ps = append(ps, Polilinea{P: p, Cerrada: true})
		}
		b := Rect{r.Float64() * 3, r.Float64() * 3, 3 + r.Float64()*3, 3 + r.Float64()*3}
		if r.IntN(4) == 0 {
			b.Y1 = b.Y0 + r.Float64()*.3
		}
		for _, evenOdd := range []bool{false, true} {
			l := NuevasLineas()
			LineasRelleno(ps, l)
			l.lookAt(ps)
			if !l.cutTo(b) {
				t.Fatal("not cut")
			}
			if q := l.Caja(); !l.Vacia() && !(q.X0 >= b.X0 && q.Y0 >= b.Y0 && q.X1 <= b.X1 && q.Y1 <= b.Y1) {
				t.Fatalf("round %d: %v sticks out of %v", round, q, b)
			}
			var got [side][side]float64
			if cov := Rasterizar(l, IRect{0, 0, side, side}, evenOdd); cov != nil {
				for y := cov.R.Y0; y < cov.R.Y1; y++ {
					for x := cov.R.X0; x < cov.R.X1; x++ {
						got[y][x] = float64(cov.A[(y-cov.R.Y0)*cov.R.W()+x-cov.R.X0])
					}
				}
			}
			for y := range side {
				for x := range side {
					in := 0
					for i := range n * n {
						px, py := float64(x)+(float64(i%n)+.5)/n, float64(y)+(float64(i/n)+.5)/n
						if px < b.X0 || px > b.X1 || py < b.Y0 || py > b.Y1 {
							continue
						}
						if w := windingAt(ps, px, py); evenOdd && w&1 != 0 || !evenOdd && w != 0 {
							in++
						}
					}
					if want := float64(in) / (n * n); math.Abs(got[y][x]-want) > .05 {
						t.Fatalf("round %d, even-odd %v, pixel %d %d: %.3f, want %.3f\n%v in %v", round, evenOdd, x, y, got[y][x], want, ps, b)
					}
				}
			}
		}
	}
}

func windingAt(ps []Polilinea, x, y float64) (w int) {
	for _, p := range ps {
		n := len(p.P)
		for i := 0; i < n; i += 2 {
			j := (i + 2) % n
			x0, y0, x1, y1 := p.P[i], p.P[i+1], p.P[j], p.P[j+1]
			if (y0 <= y) == (y1 <= y) || x0+(y-y0)/(y1-y0)*(x1-x0) > x {
				continue
			}
			if y0 < y1 {
				w++
			} else {
				w--
			}
		}
	}
	return w
}

// Tables ruled with hairlines of which each cell only shows its half: the two halves make the whole line.
func TestHalfAHairline(t *testing.T) {
	for _, c := range []struct {
		name          string
		width, at, up float64 // of the line and where it goes, in pixels, and how far the clip goes up from there
		points        bool    // the clip has them along its sides
	}{
		{"half a line", .3, 40.5, .15, false},
		{"half a line between two rows", .3, 40, .15, false},
		{"half a line in two rows", .8, 40.2, .4, false},
		{"a line wider than its clip", 3, 40.5, .3, false},
		{"points along the sides", .3, 40.5, .15, true},
		{"clip a little off the line", .3, 40.5, .05, false},
	} {
		for _, side := range []string{"above", "both"} {
			var s strings.Builder
			half := func(y0, y1 float64) {
				if c.points {
					fmt.Fprintf(&s, "q 900 %g m 900 %g l 100 %g l 100 %g l 100 %g l 900 %g l h W n ", 10*(y0+y1)/2, 10*y1, 10*y1, 10*(y0+y1)/2, 10*y0, 10*y0)
				} else {
					fmt.Fprintf(&s, "q 100 %g m 900 %g l 900 %g l 100 %g l h W n ", 10*y0, 10*y0, 10*y1, 10*y1)
				}
				fmt.Fprintf(&s, "%g w 100 %g m 900 %g l S Q ", 10*c.width, 10*c.at, 10*c.at)
			}
			half(c.at, c.at+c.up)
			ink := min(c.up, c.width/2)
			if side == "both" {
				half(c.at-c.up, c.at)
			}
			d, p := docOf(t, "", [2]string{"", s.String()})
			at := boxPage(t, d, p)
			sum := 0.
			for y := 355; y < 450; y += 10 {
				v := 1 - float64(at(500, y)[0])/255
				sum += v
			}
			// Drawn one after the other in the same row, the second covers a part of the first.
			lo, hi := ink, ink
			if side == "both" {
				lo, hi = 2*ink-ink*ink, 2*ink
			}
			if sum < lo-.012 || sum > hi+.012 {
				t.Errorf("%s, %s: %.3f of a pixel, want %.3f to %.3f", c.name, side, sum, lo, hi)
			}
		}
	}
}
