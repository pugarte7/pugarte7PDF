package render

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"math/rand"
	"pugarte7pdf/pdf"
	"slices"
	"testing"
)

// coverageOf is what some polygons cover of each pixel of the 100x100 canvas of pintar30, exact along x and with n lines a pixel.
func coverageOf(polys [][]float64, evenOdd bool, n int) []float64 {
	type crossing struct {
		x    float64
		turn int
	}
	out, rows, lines := make([]float64, 100*100), make([][]crossing, 100*n), float64(n)
	for _, p := range polys {
		for i := 0; i < len(p); i += 2 {
			j, turn := (i+2)%len(p), 1
			x0, y0, x1, y1 := p[i], p[i+1], p[j], p[j+1]
			if y1 < y0 {
				x0, y0, x1, y1, turn = x1, y1, x0, y0, -1
			}
			for k := max(0, int(math.Ceil(y0*lines-0.5))); k < len(rows) && (float64(k)+0.5)/lines < y1; k++ {
				rows[k] = append(rows[k], crossing{x0 + ((float64(k)+0.5)/lines-y0)*(x1-x0)/(y1-y0), turn})
			}
		}
	}
	for k, c := range rows {
		slices.SortFunc(c, func(a, b crossing) int { return cmp.Compare(a.x, b.x) })
		turns := 0
		for i := range c {
			if turns&1 != 0 || turns != 0 && !evenOdd {
				for a, b := max(0, c[i-1].x), min(100, c[i].x); a < b; {
					x := math.Floor(a)
					e := min(b, x+1)
					out[k/n*100+int(x)] += (e - a) / lines
					a = e
				}
			}
			turns += c[i].turn
		}
	}
	return out
}

// contentOf is a path with those polygons.
func contentOf(polys [][]float64) string {
	var b bytes.Buffer
	for _, p := range polys {
		for i := 0; i < len(p); i += 2 {
			fmt.Fprintf(&b, "%.5f %.5f %c ", p[i], p[i+1], "ml"[min(i, 1)])
		}
		b.WriteString("h ")
	}
	return b.String()
}

// strokeOf is what a stroke with butt caps and bevel joins covers: a box for each segment and a triangle for each corner.
func strokeOf(p []float64, closed bool, width float64) [][]float64 {
	var out [][]float64
	n := len(p) / 2
	normal := func(i int) (float64, float64) {
		j := (i + 1) % n
		dx, dy := p[2*j]-p[2*i], p[2*j+1]-p[2*i+1]
		d := math.Hypot(dx, dy) * 2 / width
		return -dy / d, dx / d
	}
	last := n - 1
	if closed {
		last = n
	}
	for i := range last {
		x0, y0, x1, y1 := p[2*i], p[2*i+1], p[2*((i+1)%n)], p[2*((i+1)%n)+1]
		nx, ny := normal(i)
		out = append(out, []float64{x0 + nx, y0 + ny, x1 + nx, y1 + ny, x1 - nx, y1 - ny, x0 - nx, y0 - ny})
		if i+1 < last || closed {
			mx, my := normal((i + 1) % n)
			if nx*my-ny*mx > 0 { // the outer side is the other one
				nx, ny, mx, my = -mx, -my, -nx, -ny
			}
			// Match the winding of the segment boxes. A bevel may overlap another box.
			out = append(out, []float64{x1, y1, x1 + nx, y1 + ny, x1 + mx, y1 + my})
		}
	}
	return out
}

func regular(cx, cy, r, turn float64, n, step int) []float64 {
	var p []float64
	for k := range n {
		s, c := math.Sincos(turn + 2*math.Pi*float64(k*step)/float64(n))
		p = append(p, cx+r*c, cy+r*s)
	}
	return p
}

func reversed(p []float64) []float64 {
	var q []float64
	for i := len(p) - 2; i >= 0; i -= 2 {
		q = append(q, p[i], p[i+1])
	}
	return q
}

// A pixel is as dark as the part of it inside the outline, however many times it goes around and whichever way.
func TestWindingsInAPixel(t *testing.T) {
	rnd := rand.New(rand.NewSource(3))
	at := func(margin float64) float64 { return margin + rnd.Float64()*(100-2*margin) }
	var twice, rings, dots, tiles, ties, slivers, bars, waves [][]float64
	twice = [][]float64{regular(50, 50, 40, 0.1, 5, 1), regular(50, 50, 40, 0.1, 5, 1)}
	for k := 1; k < 100; k++ {
		rings = append(rings, regular(50.3, 49.8, 0.45*float64(k), 0, 40, 1))
	}
	for range 700 {
		dots = append(dots, regular(30+rnd.Float64()*20, 30+rnd.Float64()*20, 0.5, 0, 8, 1))
	}
	for k := range 33000 {
		x, y := 4+float64(k%200)*0.45, 5+float64(k/200)*0.5
		p := []float64{x, y, x + 0.45, y, x + 0.45, y + 0.5, x, y + 0.5}
		if (k+k/200)%2 == 1 {
			p = reversed(p)
		}
		tiles = append(tiles, p)
	}
	for range 400 {
		x, y, a := at(5), at(5), 0.3+rnd.Float64()
		ties = append(ties, []float64{x, y, x + a, y + a, x + a, y, x, y + a})
	}
	for k := range 300 {
		x, y, s := at(20), at(20), rnd.Float64()*2*math.Pi
		p := []float64{x, y, x + 15*math.Cos(s), y + 15*math.Sin(s), x + 15*math.Cos(s+0.01), y + 15*math.Sin(s+0.01)}
		if k%2 == 1 {
			p = reversed(p)
		}
		slivers = append(slivers, p)
	}
	for k := range 120 {
		x := 10 + float64(k)*0.63
		bar := []float64{x, 10, x + 0.2, 10, x + 0.2, 90, x, 90}
		bars = append(bars, bar, bar)
	}
	for k := range 8 {
		var there, back []float64
		for x := 5.0; x <= 95; x += 0.7 {
			there = append(there, x, 10+float64(k)*11+3*math.Sin(x+float64(k)))
			back = append(back, x+0.1, there[len(there)-1]+0.2)
		}
		waves = append(waves, append(there, reversed(back)...), append(reversed(back), there...))
	}
	var stars, starred [][]float64
	for range 60 {
		p := regular(at(5), at(5), 1+rnd.Float64(), rnd.Float64(), 5, 2)
		stars, starred = append(stars, p), append(starred, strokeOf(p, true, 0.6)...)
	}
	for _, c := range []struct {
		name, paint string
		path, want  [][]float64
	}{
		{"a figure twice, even-odd", "f*", twice, twice},
		{"thin rings, even-odd", "f*", rings, rings},
		{"dots one on another", "f", dots, dots},
		{"tiles of both windings", "f", tiles, tiles},
		{"tiny bow ties", "f", ties, ties},
		{"slivers of both windings", "f", slivers, slivers},
		{"thin bars, twice", "f", bars, bars},
		{"waves of both windings", "f", waves, waves},
		{"small stars, stroked", "S", stars, starred},
	} {
		want := coverageOf(c.want, c.paint == "f*", 64)
		for _, how := range []string{"", "/M gs ", "q 0 10 m 0 0 l 100 0 l 100 100 l 0 100 l h W n "} {
			l := pintar30([]byte(how+".6 w 2 j "+contentOf(c.path)+c.paint), pdf.Dict{"ExtGState": pdf.Dict{"M": pdf.Dict{"BM": pdf.Name("Multiply")}}})
			worst, wx, wy := 0.0, 0, 0
			for y := range 100 {
				for x := range 100 {
					if d := math.Abs(float64(alfa30(l, x, y)) - want[y*100+x]); d > worst {
						worst, wx, wy = d, x, y
					}
				}
			}
			if worst > 0.03 {
				t.Errorf("%s (%q): %.3f at %d,%d, want %.3f", c.name, how, alfa30(l, wx, wy), wx, wy, want[wy*100+wx])
			}
		}
	}
}

// A line drawn over itself is as dark as once, with any number of points.
func TestLongStrokeOverItself(t *testing.T) {
	var pairs, there, caps bytes.Buffer
	for y := range 80 {
		fmt.Fprintf(&there, "10 %d.5 m ", y+10)
		for k := 1; k < 900; k++ {
			fmt.Fprintf(&there, "%.2f %d.5 l ", 10+math.Abs(float64((k+400)%800-400))/5, y+10)
		}
		for k := range 400 {
			x := 10 + float64(k%200)*0.4
			fmt.Fprintf(&pairs, "%.2f %d.5 m %.2f %d.5 l ", x, y+10, x+0.4, y+10)
		}
		for k := range 108 {
			x := 10 + float64(k%54)*1.5
			fmt.Fprintf(&caps, "%.2f %d.5 m %.2f %d.5 l %.2f %d.5 l %.2f %d.5 l ", x, y+10, x+1.4, y+10, x+0.7, y+10, x+1.5, y+10)
		}
	}
	for _, c := range []struct{ name, content string }{
		{"one line of many points", there.String()},
		{"many pieces with round caps", "1 J " + pairs.String()},
		{"lines with round caps", "1 J 1 j " + caps.String()},
		{"one piece, five times", ".3 w 10 50.5 m 90 50.5 l 10 50.5 m 90 50.5 l 10 50.5 m 90 50.5 l 10 50.5 m 90 50.5 l 10 50.5 m 90 50.5 l "},
	} {
		l := pintar30([]byte(".3 w "+c.content+"S"), nil)
		for x := 15; x < 85; x++ {
			if a := alfa30(l, x, 50); a < 0.29 || a > 0.31 {
				t.Errorf("%s: %.3f at %d, want .3", c.name, a, x)
				break
			}
		}
	}
}

// Edges that are nearly horizontal go through many pixels while the sweep goes a little down: it cannot skip where they cross.
func TestNearlyHorizontalEdgesCross(t *testing.T) {
	zigzag := func(steps int, height float64) []float64 {
		var p []float64
		for k := range steps {
			p = append(p, 10+80*float64(k%2), 40+height*float64(k)/float64(steps))
		}
		return p
	}
	for _, c := range []struct {
		name string
		path [][]float64
	}{
		{"a zigzag closed by a line that crosses it", [][]float64{zigzag(800, 20)}},
		{"two zigzags", [][]float64{zigzag(400, 10), reversed(zigzag(271, 9))}},
		{"long bow ties", [][]float64{{5, 40.1, 95, 40.13, 5, 40.13, 95, 40.1}, {5, 50.31, 95, 50.7, 5, 50.72, 95, 50.3}}},
	} {
		for _, paint := range []string{"f", "f*"} {
			want := coverageOf(c.path, paint == "f*", 2048)
			l := pintar30([]byte(contentOf(c.path)+paint), nil)
			worst, at := 0.0, 0
			for i, v := range want {
				if d := math.Abs(float64(alfa30(l, i%100, i/100)) - v); d > worst {
					worst, at = d, i
				}
			}
			if worst > 0.03 {
				t.Errorf("%s, %s: %.3f off at %d,%d", c.name, paint, worst, at%100, at/100)
			}
		}
	}
}
