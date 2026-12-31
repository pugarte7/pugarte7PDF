package render

import (
	"fmt"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// The ink of tiny text is what its outlines cover, whichever way each one turns.
func TestTinyTextOppositeContours(t *testing.T) {
	bar := func(y int, back bool) string {
		if back {
			return fmt.Sprintf("0 %d rmoveto 500 0 rlineto 0 200 rlineto -500 0 rlineto 0 -200 rlineto ", y)
		}
		return fmt.Sprintf("0 %d rmoveto 0 200 rlineto 500 0 rlineto 0 -200 rlineto -500 0 rlineto ", y)
	}
	f := cffFont{glyphs: []string{".notdef", "endchar", "A", "100 0 rmoveto " + bar(0, false) + bar(400, true) + "endchar", "B", "100 0 rmoveto " + bar(0, false) + bar(400, false) + "endchar"}}
	var c strings.Builder
	c.WriteString("BT /F 4 Tf 4 TL 0 1000 Td\n")
	for i := range 250 {
		fmt.Fprintf(&c, "(%s) '\n", strings.Repeat("AB"[i/125:i/125+1], 360))
	}
	d, p := docOf(t, "/Font << /F 5 0 R >>", [2]string{"", c.String() + "ET"},
		[2]string{"<< /Type /Font /Subtype /Type1 /FirstChar 65 /LastChar 66 /Widths [700 700] /FontDescriptor << /Flags 32 /FontFile3 6 0 R >> >>", ""},
		[2]string{"/Subtype /Type1C", string(f.bytes())})
	b := DibujarPagina(d, p, 200, 200, NuevasCaches())
	mean := func(y0, y1 int) float64 {
		n := 0
		for _, v := range b[3*200*y0 : 3*200*y1] {
			n += int(v)
		}
		return float64(n) / float64(3*200*(y1-y0))
	}
	if a, b := mean(10, 90), mean(110, 190); a > 200 || a-b > 4 || b-a > 4 {
		t.Errorf("mean %.1f with a bar the other way round, %.1f without", a, b)
	}
	if g := leerFuente(d, d.Dic(pdf.Ref{N: 5})).glifoDe('A'); g.tinta < .19 || g.tinta > .21 {
		t.Errorf("ink %g, not .2", g.tinta)
	}
}
