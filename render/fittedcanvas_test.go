package render

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"pugarte7pdf/pdf"
)

// Groups and masks with the box of the page that paint little take no more pixels than what they paint, whatever they paint it with, and
// thousands of them are drawn at once.
func TestCanvasesTakeWhatIsPainted(t *testing.T) {
	r := IRect{0, 0, 1000, 1000}
	group := func(s string) *pdf.Stream {
		return &pdf.Stream{Raw: []byte(s), Dict: pdf.Dict{"Type": pdf.Name("XObject"), "Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 1000, 1000},
			"Group": pdf.Dict{"S": pdf.Name("Transparency"), "I": true, "CS": pdf.Name("DeviceRGB")}}}
	}
	xo := pdf.Dict{"In": group("0 1 0 rg 300 700 20 20 re f")}
	res := pdf.Dict{"XObject": xo, "ExtGState": pdf.Dict{"H": pdf.Dict{"ca": .5}},
		"Shading": pdf.Dict{"S": pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"), "Coords": pdf.Array{0, 0, 1000, 0}, "Extend": pdf.Array{true, true},
			"Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{1.0, 0.0, 0.0}, "C1": pdf.Array{1.0, 0.0, 0.0}, "N": 1}}}}
	for _, s := range []string{
		"1 0 0 rg 300 700 20 20 re f",
		"300 700 m 320 710 l 305 720 l h f",
		"4 w 305 702 m 307 718 l S",
		"q 300 700 m 320 710 l 300 720 l h W n /S sh Q",
		"q 300 700 m 320 710 l 300 720 l h W n 1 0 0 rg 0 0 1000 1000 re f Q",
		"q 20 0 0 20 300 700 cm BI /W 1 /H 1 /CS /RGB /BPC 8 ID abc EI Q",
		"/H gs /In Do",
	} {
		l := new(Interprete).fittedCanvas(r, nil)
		it := nuevoInterprete(&pdf.Doc{}, l, Matriz{1, 0, 0, -1, 0, 1000}, nil, res, NuevasCaches(), r)
		it.Ejecutar([]byte(s))
		if l.fit(); l.R.W() > 24 || l.R.H() > 24 || l.R.W() == 0 {
			t.Errorf("%s: takes %v", s, l.R)
		} else if p := l.P[4*((290-l.R.Y0)*l.R.W()+306-l.R.X0):]; p[3] == 0 {
			t.Errorf("%s: is not painted", s)
		}
		for _, back := range []float64{0, .5} {
			it := nuevoInterprete(&pdf.Doc{}, NuevoLienzo(r), Matriz{1, 0, 0, -1, 0, 1000}, nil, res, NuevasCaches(), r)
			g := group("1 g 1 G " + s)
			g.Dict["Resources"] = res
			m := it.mascaraSuave(pdf.Dict{"S": pdf.Name("Luminosity"), "G": g, "BC": pdf.Array{back, back, back}})
			if little := m.R.W() <= 24 && m.R.H() <= 24; little != (back == 0) {
				t.Errorf("%s: as a mask over %g takes %v", s, back, m.R)
			}
			if v := m.en(700, 700); v != float32(back) {
				t.Errorf("%s: as a mask over %g, what is not painted is %g", s, back, v)
			}
			if m.en(306, 290) == float32(back) {
				t.Errorf("%s: as a mask over %g is not painted", s, back)
			}
		}
	}
}

// Each of these took a millisecond or more.
func TestThousandsOfPageSizeGroups(t *testing.T) {
	var xo, gs, content strings.Builder
	var objs [][2]string
	kinds := []struct{ group, in, out string }{{"/I true", "", "/M# gs"}, {"", "/B gs", "/A gs"}, {"/K true", "/B gs", "/A gs"},
		{"/I true /K true", "/B gs", "/A gs"}, {"", "/B gs", "/A gs /B gs"}}
	for i := range 4000 {
		x, y, n, k := i%50*20, i/50%40*25, len(objs)+5, kinds[i%len(kinds)]
		fmt.Fprintf(&xo, "/G%d %d 0 R ", i, n)
		fmt.Fprintf(&gs, "/M%d << /SMask << /S /Luminosity /G %d 0 R >> >> ", i, n+1)
		objs = append(objs, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency " + k.group + " >> /Resources << /ExtGState << /B << /BM /Multiply >> >> >>",
			fmt.Sprintf("%s 1 0 0 rg %d %d 20 25 re f", k.in, x, y)},
			[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>", fmt.Sprintf(".5 g %d %d 20 25 re f", x, y)})
		content.WriteString(strings.ReplaceAll("q "+k.out+" /G# Do Q\n", "#", fmt.Sprint(i)))
	}
	t0 := time.Now()
	at := drawnAt(t, 1000, "/ExtGState << /A << /ca .5 >> /B << /BM /Multiply >> "+gs.String()+" >> /XObject << "+xo.String()+" >>", content.String(), objs...)
	if d := time.Since(t0); d > time.Second {
		t.Errorf("drawn in %v", d)
	}
	for i := range 4000 {
		x, y := float64(i%50*20+10), float64(i/50%40*25+12)
		if v := at(x, y); !pareceA(v, [3]int{255, 64, 64}) {
			t.Fatalf("group %d: %v", i, v)
		}
	}
}
