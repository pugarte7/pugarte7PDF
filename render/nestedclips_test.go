package render

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// blobAt is a closed path of straight sides around (x, y), off the grid.
func blobAt(x, y, r float64) string {
	var b strings.Builder
	for k := range 24 {
		s, c := math.Sincos(math.Pi * (float64(k) + .3) / 12)
		d := r * (1 + .15*math.Sin(1.7*float64(k)))
		fmt.Fprintf(&b, "%.3f %.3f %c ", x+d*c, y+d*s, "ml"[min(k, 1)])
	}
	return b.String() + "h "
}

const (
	coverAll  = "-5 -5 70 70 re f "                          // may stay pending
	coverPath = "-5 -5 m 70 -9 l 66 71 l 30 80 l -8 66 l f " // not a rectangle
)

// A clip painted over with one colour, and what is painted later with one inside it, leave in the edges of both the part of each colour.
func TestInnerClipsOverFills(t *testing.T) {
	outer, inner := blobAt(30, 30, 22), blobAt(31, 28, 12)
	frame := "10.5 9.7 36.2 38.1 re "
	const red, green, blue = "1 0 0 rg ", "0 1 0 rg ", "0 0 1 rg "
	r, g, b := [3]float64{1, 0, 0}, [3]float64{0, 1, 0}, [3]float64{0, 0, 1}
	clip := "W n "
	sh := pdf.Dict{"Shading": pdf.Dict{"S": pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"),
		"Coords": pdf.Array{0, 0, 60, 0}, "Extend": pdf.Array{true, true},
		"Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{0.0, 1.0, 0.0}, "C1": pdf.Array{0.0, 1.0, 0.0}, "N": 1}}}}
	for _, c := range []struct {
		name, outer, inner string
		draw               string // O and I are the clips
		ring, middle       [3]float64
	}{
		{"path in the same q", outer, inner, "q O " + red + coverAll + "I " + green + coverPath + "Q", r, g},
		{"shading in the same q", outer, inner, "q O " + red + coverAll + "I /S sh Q", r, g},
		{"rectangles in the same q", frame, "20.3 15.6 12.5 20.4 re ", "q O " + red + coverAll + "I " + green + coverPath + "Q", r, g},
		{"three colours in the same q", outer, inner, "q O " + red + coverAll + "I " + blue + coverAll + green + coverPath + "Q", r, g},
		{"painted before", outer, inner, "q O " + blue + coverPath + red + coverAll + "I " + green + coverAll + "Q", r, g},
		{"painted before and later", outer, inner, "q O " + blue + coverPath + red + coverAll + "I " + blue + coverAll + green + coverPath + "Q", r, g},
		{"in its own q", outer, inner, "q O " + red + coverAll + "q I " + green + coverPath + "Q Q", r, g},
		{"the same clip twice", outer, outer, "q O " + red + coverAll + "q I " + green + coverPath + "Q Q", r, g},
		{"the outer one again", outer, inner, "q O " + red + coverAll + "q I " + green + coverAll + "Q " + blue + coverPath + "Q", b, b},
		{"a frame filled in its own q", frame, frame, "q O q " + red + coverAll + "Q " + green + coverPath + "Q", g, g},
		{"a frame narrowed in its own q", frame, inner, "q O q " + red + coverAll + "I " + blue + coverAll + "Q " + green + coverPath + "Q", g, g},
	} {
		for _, back := range []float64{1, 0} {
			paper := fmt.Sprintf("%g g -5 -5 70 70 re f ", back)
			set := strings.NewReplacer("O ", c.outer+clip, "I ", c.inner+clip)
			got := lienzoCon(60, 60, paper+set.Replace(c.draw), sh)
			whole := lienzoCon(60, 60, set.Replace("q O 0 g "+coverAll+"Q"), nil)
			part := lienzoCon(60, 60, set.Replace("q O I 0 g "+coverAll+"Q"), nil)
			worst, at := 0.0, 0
			for i := 0; i < len(got.P); i += 4 {
				ko, ki := 1-float64(whole.P[i]), 1-float64(part.P[i])
				for j := range 3 {
					want := ki*c.middle[j] + (ko-ki)*c.ring[j] + (1-ko)*back
					if d := math.Abs(float64(got.P[i+j]) - want); d > worst {
						worst, at = d, i/4
					}
				}
			}
			if worst > .01 {
				t.Errorf("%s, on %g: %.3f off at %d, %d", c.name, back, worst, at%60, at/60)
			}
		}
	}
}

// Nothing is seen through two clips that have nothing in common, though their boxes do.
func TestClipsApart(t *testing.T) {
	const clips = "10 10 m 90 10 l 10 90 l h W n 90 90 m 90 14 l 14 90 l h W n "
	for _, draw := range []string{
		"100 0 0 100 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /G ID \x00 EI",
		"100 0 0 100 0 0 cm BI /W 1 /H 1 /IM true ID \x00 EI",
		"70 70 -70 70 50 -20 cm BI /W 1 /H 1 /BPC 8 /CS /G ID \x00 EI",
		"0 0 100 100 re f", "50.2 50.3 1 1 re f", "0 0 m 100 100 l S",
	} {
		l := pintar30([]byte(clips+draw), nil)
		for i := 3; i < len(l.P); i += 4 {
			if l.P[i] > 0 {
				t.Errorf("%q is seen at %d,%d", draw, i/4%100, i/400)
				break
			}
		}
	}
}

// The box of a clip shrinks when what it leaves is worked out, and that may happen with something half painted: none of it may stay
// where the box was.
func TestClipBoxShrinksWhilePainting(t *testing.T) {
	const (
		nothing = "0 0 m 40 0 l 0 40 l h W n 40 40 m 40 5 l 5 40 l h W n "          // two triangles that do not meet
		corner  = "0 0 40 20 re 0 20 20 20 re W n 0 0 20 20 re 20 20 20 20 re W n " // only their common square, whole
	)
	var long, thin strings.Builder
	for k := range 5000 {
		s, c := math.Sincos(float64(k) / 500)
		fmt.Fprintf(&long, "%.3f %.3f %c ", 20+45*c, 20+45*s, "ml"[min(k, 1)])
		fmt.Fprintf(&thin, "0 %.3f m 40 %.3f l ", float64(k)/125, float64(k)/125+.3)
	}
	image := &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Image"), "Width": 1, "Height": 1, "BitsPerComponent": 8, "ColorSpace": pdf.Name("DeviceRGB")},
		Raw: []byte{255, 0, 0}}
	res := pdf.Dict{"ExtGState": pdf.Dict{"H": pdf.Dict{"ca": 0.5}}}
	group := func(content string) *pdf.Stream {
		return &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 40, 40}, "Resources": res,
			"Group": pdf.Dict{"S": pdf.Name("Transparency"), "K": true}}, Raw: []byte(content)}
	}
	for _, clip := range []struct {
		name, ops string
		in        bool // something is left at 10, 10
	}{{"nothing", nothing, false}, {"corner", corner, true}} {
		for _, c := range []struct{ name, paint string }{
			{"image", "60 0 0 60 -10 -10 cm /I Do"},
			{"long fill", "1 0 0 rg " + long.String() + "f"},
			{"thin strokes", ".01 w " + thin.String() + "S"},
			{"knockout group", "/X Do"},
		} {
			content := "q " + clip.ops + c.paint + " Q"
			if c.paint == "/X Do" {
				content = c.paint
			}
			l := lienzoCon(40, 40, content, pdf.Dict{"XObject": pdf.Dict{"I": image, "X": group(clip.ops + "/H gs 1 0 0 rg -5 -5 m 45 -5 l 60 60 l -5 45 l f")}})
			for _, p := range [][2]int{{10, 10}, {30, 10}, {10, 30}, {30, 30}} {
				got := l.P[4*((39-p[1])*40+p[0])+1] < .99
				if want := clip.in && p == [2]int{10, 10}; got != want {
					t.Errorf("%s through %s: at %v something painted is %v, want %v", c.name, clip.name, p, got, want)
				}
			}
		}
	}
}
