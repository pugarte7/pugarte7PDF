package render

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// Lines that come from very far away are only followed in the rows where they are over the pixels: each row sees a few of the thousands that
// there may be.
func TestFarLinesInFewRows(t *testing.T) {
	w := new(windings)
	w.start(0, 0, 100, 0, 100)
	w.add([]float64{-1e7, 10, 1e7, 90, 1e7, 20, -1e7, 95, -1e7, -300, 50, 50, 50, 50, 1e7, 1e4})
	if len(w.edges) != 4 {
		t.Fatalf("%d edges, want 4", len(w.edges))
	}
	for _, e := range w.edges {
		if rows := min(e.end, 100) - max(e.y, 0); rows > 1 {
			t.Errorf("an edge from %.2f to %.2f goes through %.0f rows", e.y, e.end, rows)
		}
	}
}

// What they cover does not change.
func TestFarLinesLikeNearOnes(t *testing.T) {
	rnd := rand.New(rand.NewSource(5))
	var bars, wedges [][]float64
	for k := range 150 {
		far, y0, y1 := math.Pow(10, 2.5+4*rnd.Float64()), rnd.Float64()*100, rnd.Float64()*100
		bar := []float64{-far, y0, far, y1, far, y1 + 0.5, -far, y0 + 0.5}
		wedge := []float64{rnd.Float64() * 100, y0, far, y1, far, y1 + far*0.01}
		if k%2 == 1 {
			bar, wedge = reversed(bar), reversed(wedge)
		}
		if k%3 == 0 { // the same, from top to bottom
			for i := 0; i < len(bar); i += 2 {
				bar[i], bar[i+1] = bar[i+1], bar[i]
			}
		}
		bars = append(bars, bar)
		if k < 30 {
			wedges = append(wedges, wedge)
		}
	}
	for _, c := range []struct {
		name, paint string
		polys       [][]float64
	}{{"bars", "f", bars}, {"bars, even-odd", "f*", bars}, {"wedges", "f", wedges}, {"wedges, even-odd", "f*", wedges}} {
		want := coverageOf(c.polys, c.paint == "f*", 64)
		l := pintar30([]byte(contentOf(c.polys)+c.paint), nil)
		worst, sum, wx, wy := 0.0, 0.0, 0, 0
		for y := range 100 {
			for x := range 100 {
				d := math.Abs(float64(alfa30(l, x, y)) - want[y*100+x])
				if sum += d; d > worst {
					worst, wx, wy = d, x, y
				}
			}
		}
		if worst > 0.08 || sum > 0.006*100*100 { // where many cross in a pixel it is not exact
			t.Errorf("%s: %.3f at %d,%d, want %.3f; %.4f off on average", c.name, alfa30(l, wx, wy), wx, wy, want[wy*100+wx], sum/1e4)
		}
	}
}

// At 10^16 units there are two from a number to the next: a dash of half a unit takes nowhere. The line has to end all the same.
func TestDashesTooFarToTellApart(t *testing.T) {
	done := make(chan struct{})
	go func() {
		pintar30([]byte("2 w [.5 .5] 0 d -10000000000000000 50 m 10000000000000000 50 l S"), nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it does not end")
	}
}
