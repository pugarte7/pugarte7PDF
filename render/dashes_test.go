package render

import (
	"bytes"
	"fmt"
	"math"
	"pugarte7pdf/pdf"
	"strings"
	"testing"
)

// A path may have any number of dashes. These, twenty times over the same lines, are over five million with their gaps.
func TestMillionsOfDashes(t *testing.T) {
	var b bytes.Buffer
	for range 21 {
		for y := range 99 {
			fmt.Fprintf(&b, "0 %d.5 m 100 %d.5 l ", y, y)
		}
	}
	l := pintar30([]byte("1 w [.04 .04] 0 d "+b.String()+"0 99.5 m 100 99.5 l S"), nil)
	for _, y := range []int{0, 50, 98, 99} {
		if a := alfa30(l, 50, y); a < 0.47 || a > 0.53 {
			t.Errorf("row %d: %.3f, want .5", y, a)
		}
	}
}

// Dashes are not outlined all at once if they are very many, and not even one by one if the caps cover the gaps.
func TestDashesInBoundedMemory(t *testing.T) {
	tr := new(Trazado)
	tr.Mover(30, 30)
	for k := range 400 {
		tr.Linea(float64(30+30*(k%2)), 30+float64(k)*0.1)
	}
	for _, e := range []Estilo{
		{Ancho: 30, Cap: 1, Join: 1, Guiones: []float64{0.5, 0.5}},
		{Ancho: 30, Inglete: 10, Guiones: []float64{0.7, 0.3}},
	} {
		l := NuevasLineas()
		Trazar(tr, Identidad, e, l, IRect{0, 0, 100, 100})
		if n := l.NSegs(); n > 20000 {
			t.Errorf("caps %d: %d segments", e.Cap, n)
		}
		c := Rasterizar(l, IRect{0, 0, 100, 100}, false)
		if in, out := coberturaEn(c, 45, 50), coberturaEn(c, 45, 10); in < 0.99 || out != 0 {
			t.Errorf("caps %d: %g and %g, want 1 and 0", e.Cap, in, out)
		}
	}
}

// Many dashes in a path are the same as in a path for each line.
func TestManyDashesLikeFew(t *testing.T) {
	var lines []string
	for k := range 12 {
		x, y := float64(k%4)*24, float64(k/4)*32
		var b bytes.Buffer
		fmt.Fprintf(&b, "%g %g m ", x+4, y+4)
		for i := 1; i < 14; i++ {
			fmt.Fprintf(&b, "%g %g l ", x+4+16*float64(i%2), y+4+float64(i)*1.6)
		}
		fmt.Fprintf(&b, "%g %g %g %g %g %g c ", x+12, y+34, x-2, y+24, x+20, y+28)
		if k%3 == 0 {
			b.WriteString("h ")
		}
		lines = append(lines, b.String())
	}
	for _, style := range []string{
		".5 w [.2 .3 .1 .15] .1 d ", ".5 w 1 J [0 .6] 0 d ", ".6 w 2 J 1 j [.1 .8] .3 d ", "0 w [.3] 0 d ",
		"q 1 .3 -.2 .9 10 -10 cm .4 w [.25 .2] 0 d ", "q -1 0 0 1 100 0 cm .5 w [.25 .3] 0 d ", "q 1 0 0 .2 0 40 cm .5 w 1 J [.2 .7] 0 d ",
	} {
		one := pintar30([]byte(style+strings.Join(lines, "")+"S"), nil)
		each := pintar30([]byte(style+strings.Join(lines, "S ")+"S"), nil)
		sum, worst := 0.0, 0.0
		for y := range 100 {
			for x := range 100 {
				sum += float64(alfa30(one, x, y))
				worst = max(worst, math.Abs(float64(alfa30(one, x, y)-alfa30(each, x, y))))
			}
		}
		if worst > 0.06 || sum < 100 {
			t.Errorf("%s: %.3f worse, %.0f in all", style, worst, sum)
		}
	}
}

// A closed path of one point is a dot with round caps, dashed or not (8.5.3.2), and nothing without them.
func TestDashedPoint(t *testing.T) {
	for _, c := range []struct {
		style string
		want  float32
	}{{"1 J [5 5] 0 d", 1}, {"1 J [5 5] 2 d", 1}, {"1 J", 1}, {"[5 5] 0 d", 0}} {
		for _, path := range []string{"50 50 m h", "50 50 m 50 50 l"} {
			l := pintar30([]byte("40 w "+c.style+" "+path+" S"), nil)
			if a, out := alfa30(l, 50, 67), alfa30(l, 50, 72); math.Abs(float64(a-c.want)) > 1e-6 || out != 0 {
				t.Errorf("%s %s: %.2f inside and %.2f outside, want %.0f and 0", c.style, path, a, out, c.want)
			}
		}
	}
}

// A line of width 0 is one pixel wide (8.4.3.2), also where the matrix stretches one direction more than the other.
func TestThinnestLineStretched(t *testing.T) {
	for _, m := range []string{"", "50 0 0 1 0 0 cm ", "50 0 0 .02 0 0 cm ", "0 50 .02 0 0 0 cm ", "-50 0 0 1 100 0 cm "} {
		for _, dash := range []string{"", "[10000] 0 d "} {
			mt := Identidad
			if m != "" {
				fmt.Sscan(m, &mt[0], &mt[1], &mt[2], &mt[3], &mt[4], &mt[5])
			}
			inv, _ := mt.Inversa()
			var b bytes.Buffer
			for i, p := range [][2]float64{{20.5, 20.5}, {80.5, 20.5}, {80.5, 80.5}, {20.5, 80.5}} {
				x, y := inv.Aplicar(p[0], p[1])
				fmt.Fprintf(&b, "%.8f %.8f %c ", x, y, "ml"[min(i, 1)])
			}
			l := pintar30([]byte("0 w "+dash+m+b.String()+"s"), nil)
			for _, p := range [][3]int{{50, 20, 1}, {50, 19, 0}, {50, 21, 0}, {50, 80, 1}, {20, 50, 1}, {19, 50, 0}, {21, 50, 0}, {80, 50, 1}, {78, 50, 0}, {82, 50, 0}} {
				if a := alfa30(l, p[0], p[1]); math.Abs(float64(a)-float64(p[2])) > 0.02 {
					t.Errorf("%s%s: %.2f at %d,%d, want %d", m, dash, a, p[0], p[1], p[2])
				}
			}
		}
	}
}

// A dashed line of width 0 that goes out of sight in a gap leaves no dash anywhere else.
func TestThinDashesOutOfSight(t *testing.T) {
	l := pintar30([]byte("0 w 1 J [20 20] 0 d .5 0 0 .5 0 0 cm 20 60 m 250 60 l 250 100 l S"), nil)
	if a := alfa30(l, 15, 30) + alfa30(l, 15, 29); a < 0.9 {
		t.Errorf("%.2f in the first dash", a)
	}
	for y := range 100 {
		for x := range 100 {
			if a := alfa30(l, x, y); a > 0 && (y < 28 || y > 31) {
				t.Fatalf("%.2f at %d,%d, far from the line", a, x, y)
			}
		}
	}
}

// The outline of a letter with dashes much finer than a pixel has their ink, like that of a path.
func TestFinelyDashedLetter(t *testing.T) {
	font := pdf.Dict{"Font": pdf.Dict{"F": pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type1"), "BaseFont": pdf.Name("Helvetica")}}}
	l := pintar30([]byte("BT /F 90 Tf 1 Tr 8 w [.02 .02] 0 d 20 20 Td (I) Tj ET"), font)
	most := float32(0)
	for y := range 100 {
		for x := range 100 {
			most = max(most, alfa30(l, x, y))
		}
	}
	if most < 0.49 || most > 0.51 {
		t.Errorf("%.3f, want .5", most)
	}
}

// Where a dash begins or ends at a corner there is no join and its cap looks along its own line, though the lengths do not add up exactly: the
// line is like one for each side.
func TestDashesAtCorners(t *testing.T) {
	directions := [][2]float64{{1, 0}, {.6, .8}, {-.8, .6}, {-.6, -.8}, {0, 1}, {.8, -.6}, {.6, -.8}, {0, -1}, {-1, 0}, {-.6, .8}}
	for _, caps := range []string{"0 J", "1 J", "2 J"} {
		for _, phase := range []string{"0", "2.1"} { // the dashes begin at the corners, or end there
			var line, sides strings.Builder
			x, y := 50.1, 50.1
			fmt.Fprintf(&line, "%.2f %.2f m ", x, y)
			for i := range 40 {
				v, length := directions[(i*7+i/10)%10], 4.2*float64(1+i%4)
				a, b := x+v[0]*length, y+v[1]*length
				if a < 10 || a > 90 || b < 10 || b > 90 {
					a, b = x-v[0]*length, y-v[1]*length
				}
				fmt.Fprintf(&line, "%.4f %.4f l ", a, b)
				fmt.Fprintf(&sides, "%.4f %.4f m %.4f %.4f l ", x, y, a, b)
				x, y = a, b
			}
			state := "10 0 0 10 0 0 cm 1.5 w 9 M " + caps + " [2.1] " + phase + " d "
			one, many := drawnAt(t, 500, "", state+line.String()+"S"), drawnAt(t, 500, "", state+sides.String()+"S")
			bad := 0
			for i := range 500 * 500 {
				x, y := float64(2*(i%500)+1), float64(2*(i/500)+1)
				if v := one(x, y)[0] - many(x, y)[0]; v > 40 || v < -40 {
					bad++
				}
			}
			if bad > 0 {
				t.Errorf("%s, phase %s: %d pixels are not those of the sides on their own", caps, phase, bad)
			}
		}
	}
}
