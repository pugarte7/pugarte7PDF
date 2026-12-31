package render

import (
	"math"
	"math/rand"
	"testing"
)

// One outline of horizontal and vertical edges that goes over itself.
func TestStraightLoopOverItself(t *testing.T) {
	rnd := rand.New(rand.NewSource(9))
	eighths := func(from, to int) float64 { return float64(from*8+rnd.Intn((to-from)*8)) / 8 }
	for n := range 60 {
		var p []float64
		x, y := eighths(10, 90), eighths(10, 90)
		x0 := x
		for range 2 + n%5 {
			p = append(p, x, y)
			x = eighths(10, 90)
			p = append(p, x, y)
			y = eighths(10, 90)
		}
		p = append(p, x, y, x0, y)
		want := coverageOf([][]float64{p}, false, 8)
		l := pintar30([]byte(contentOf([][]float64{p})+"f"), nil)
		for k, w := range want {
			if a := float64(alfa30(l, k%100, k/100)); math.Abs(a-w) > 1e-3 {
				t.Errorf("loop %d: %.4f at %d,%d, want %.4f", n, a, k%100, k/100, w)
				break
			}
		}
	}
}

// edgesOf is an outline as the fills have it: its horizontal edges, last.
func edgesOf(p []float64) (s []float64, flat int) {
	var last []float64
	for i := 0; i < len(p); i += 2 {
		j := (i + 2) % len(p)
		if e := []float64{p[i], p[i+1], p[j], p[j+1]}; p[i+1] == p[j+1] {
			last = append(last, e...)
		} else {
			s = append(s, e...)
		}
	}
	return append(s, last...), len(last)
}

// apart says the same as looking at each pair of edges.
func TestApartLikeEachPair(t *testing.T) {
	eachPair := func(s []float64) bool {
		side := func(ax, ay, bx, by, cx, cy float64) float64 { return (bx-ax)*(cy-ay) - (cx-ax)*(by-ay) }
		for ; len(s) > 4; s = s[4:] {
			ax, ay, bx, by := s[0], s[1], s[2], s[3]
			for k := 4; k < len(s); k += 4 {
				cx, cy, dx, dy := s[k], s[k+1], s[k+2], s[k+3]
				if max(cx, dx) < min(ax, bx) || min(cx, dx) > max(ax, bx) || max(cy, dy) < min(ay, by) || min(cy, dy) > max(ay, by) ||
					cx == bx && cy == by || dx == ax && dy == ay {
					continue
				}
				if side(ax, ay, bx, by, cx, cy)*side(ax, ay, bx, by, dx, dy) <= 0 && side(cx, cy, dx, dy, ax, ay)*side(cx, cy, dx, dy, bx, by) <= 0 {
					return false
				}
			}
		}
		return true
	}
	rnd := rand.New(rand.NewSource(4))
	var yes, no int
	for n := range 40000 {
		var p []float64
		k := 3 + rnd.Intn(38)
		switch n % 4 {
		case 0: // a blob, that crosses itself if it is very uneven
			uneven := rnd.Float64() * 1.2
			for i := range k {
				s, c := math.Sincos(2 * math.Pi * (float64(i) + uneven*rnd.Float64()) / float64(k))
				r := 1 - rnd.Float64()*uneven/2
				p = append(p, 50+40*r*c, 50+40*r*s)
			}
		case 1: // on a grid: many touch
			for range 3 + rnd.Intn(5) {
				p = append(p, float64(rnd.Intn(6)), float64(rnd.Intn(6)))
			}
		case 2: // a comb
			for i := range k {
				p = append(p, float64(i), 10*float64(i%2)+rnd.Float64()*3)
			}
			p = append(p, float64(k)+1, 20, -1, 20+rnd.Float64()-.5-float64(n%8/4)*12)
		default:
			for range 3 + rnd.Intn(4) {
				p = append(p, rnd.Float64(), rnd.Float64())
			}
		}
		s, _ := edgesOf(p)
		want := eachPair(s)
		if want {
			yes++
		} else {
			no++
		}
		if apart(s) != want {
			t.Fatalf("%d: apart says %v of %v", n, !want, p)
		}
	}
	if yes < 5000 || no < 5000 {
		t.Errorf("%d apart and %d not: too few to tell", yes, no)
	}
}
