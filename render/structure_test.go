package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// rawDoc makes a document out of whole objects, from number 1 on; 1 is the catalog and 2 the page tree.
func rawDoc(t *testing.T, objs ...string) *pdf.Doc {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	at := make([]int, len(objs))
	for i, o := range objs {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, x)
	d, err := pdf.AbrirDatos(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func streamObj(dict, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

// drawn draws page 1 and gives a function that tells the colour of a pixel, from the top left.
func drawn(t *testing.T, d *pdf.Doc, w, h int) func(x, y int) [3]int {
	t.Helper()
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	b := DibujarPagina(d, p, w, h, NuevasCaches())
	return func(x, y int) [3]int {
		i := 3 * (y*w + x)
		return [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}
	}
}

var (
	white = [3]int{255, 255, 255}
	red   = [3]int{255, 0, 0}
	green = [3]int{0, 255, 0}
)

// Which optional content is seen: every case is a square of the property list /X.
func TestOptionalContentRules(t *testing.T) {
	const off, print, design, both = "5 0 R", "6 0 R", "7 0 R", "8 0 R"
	const shut, open = "9 0 R", "10 0 R" // both have a ViewState that says the opposite of their list
	cases := []struct {
		name, props string
		seen        bool
	}{
		{"off", off, false},
		{"null beside off", "<< /Type /OCMD /OCGs [null " + off + "] >>", false},
		{"deleted beside off", "<< /Type /OCMD /OCGs [999 0 R " + off + "] >>", false},
		{"all off, with a null", "<< /Type /OCMD /P /AllOff /OCGs [null " + off + "] >>", true},
		{"only nulls", "<< /Type /OCMD /P /AnyOff /OCGs [null 999 0 R] >>", true},
		{"usage, not listed in AS", print, true},
		{"usage says hide", shut, false},
		{"usage says show", open, true},
		{"only for design", design, true},
		{"design beside off", "<< /Type /OCMD /OCGs [" + design + " " + off + "] >>", false},
		{"design and view", both, false},
	}
	var content, props strings.Builder
	for i, c := range cases {
		fmt.Fprintf(&content, "/OC /P%d BDC 1 0 0 rg %d 0 10 10 re f EMC\n", i, 10*i)
		fmt.Fprintf(&props, "/P%d %s ", i, c.props)
	}
	d := rawDoc(t,
		`<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [5 0 R 6 0 R 7 0 R 8 0 R 9 0 R 10 0 R] /D << /OFF [5 0 R 7 0 R 8 0 R 10 0 R]
			/AS [<< /Event /Print /Category [/Print] /OCGs [6 0 R] >> << /Event /View /Category [/Zoom /View] /OCGs [9 0 R 10 0 R 5 0 R] >>] >> >> >>`,
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d 10] /Contents 4 0 R /Resources << /Properties << %s >> >> >>", 10*len(cases), props.String()),
		streamObj("", content.String()),
		"<< /Type /OCG /Name (off) >>",
		"<< /Type /OCG /Name (print) /Usage << /View << /ViewState /OFF >> >> >>",
		"<< /Type /OCG /Name (design) /Intent /Design >>",
		"<< /Type /OCG /Name (both) /Intent [/Design /View] >>",
		"<< /Type /OCG /Name (shut) /Usage << /View << /ViewState /OFF >> >> >>",
		"<< /Type /OCG /Name (open) /Usage << /View << /ViewState /ON >> >> >>")
	at := drawn(t, d, 10*len(cases), 10)
	for i, c := range cases {
		if got := at(10*i+5, 5) == red; got != c.seen {
			t.Errorf("%s: seen %v", c.name, got)
		}
	}
}

// Visibility expressions nest without a limit of their own, and may share their parts.
func TestVisibilityExpressions(t *testing.T) {
	const links = 60 // each one asks twice for the next
	not := func(n int) string { return strings.Repeat("[/Not ", n) + "5 0 R" + strings.Repeat("]", n) }
	cases := []struct {
		name, rule string
		seen       bool
	}{
		{"even", not(40), false},
		{"odd", not(41), true},
		{"chain to a shown group", "6 0 R", true},
		{"chain to a hidden group", fmt.Sprintf("%d 0 R", 6+links+1), false},
		{"holds itself", fmt.Sprintf("%d 0 R", 6+2*links+2), true},
	}
	var content, props strings.Builder
	for i, c := range cases {
		fmt.Fprintf(&content, "/OC /P%d BDC 1 0 0 rg %d 0 10 10 re f EMC\n", i, 10*i)
		fmt.Fprintf(&props, "/P%d << /Type /OCMD /VE %s >> ", i, c.rule)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [5 0 R] /D << /OFF [5 0 R] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d 10] /Contents 4 0 R /Resources << /Properties << %s >> >> >>", 10*len(cases), props.String()),
		streamObj("", content.String()),
		"<< /Type /OCG /Name (off) >>",
	}
	for _, end := range []string{"[/Not 5 0 R]", "[/Or 5 0 R]"} {
		for range links {
			next := len(objs) + 2
			objs = append(objs, fmt.Sprintf("[/%s %d 0 R %d 0 R]", []string{"Or", "And"}[next%2], next, next))
		}
		objs = append(objs, end)
	}
	self := len(objs) + 1
	objs = append(objs, "[/And"+strings.Repeat(fmt.Sprintf(" %d 0 R", self), 5000)+"]")
	at := drawn(t, rawDoc(t, objs...), 10*len(cases), 10)
	for i, c := range cases {
		if got := at(10*i+5, 5) == red; got != c.seen {
			t.Errorf("%s: seen %v", c.name, got)
		}
	}
}

// An appearance that must not turn with the page hangs, upright, from the upper left corner of its rectangle.
func TestAnnotationFlags(t *testing.T) {
	appearance := form("/BBox [0 0 40 20]", "1 0 0 rg 0 0 20 20 re f 0 1 0 rg 20 0 20 20 re f") // red on the left, green on the right
	page := func(rotate int, annot string) func(x, y int) [3]int {
		return drawn(t, rawDoc(t, "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Rotate %d /Annots [<< /Type /Annot /Rect [80 80 120 100] /AP << /N 4 0 R >> %s >>] >>", rotate, annot),
			appearance), 200, 200)
	}
	// Where the corner (80, 100) of the page falls on the picture once the page is turned.
	corner := map[int][2]int{0: {80, 100}, 90: {100, 80}, 180: {120, 100}, 270: {100, 120}}
	for rotate, c := range corner {
		for _, annot := range []string{"/Subtype /Stamp /F 20", "/Subtype /Text /F 4"} {
			at := page(rotate, annot)
			if l, r := at(c[0]+10, c[1]+10), at(c[0]+30, c[1]+10); l != red || r != green {
				t.Errorf("Rotate %d, %s: %v and %v, not red and green", rotate, annot, l, r)
			}
		}
	}
	if at := page(90, "/Subtype /Stamp /F 4"); at(90, 90) != red || at(90, 110) != green {
		t.Error("an ordinary one no longer turns with the page")
	}
	for annot, want := range map[string][3]int{"/Subtype /Foo /F 1": white, "/Subtype /Foo /F 4": red, "/Subtype /Stamp /F 1": red} {
		if got := page(0, annot)(90, 110); got != want {
			t.Errorf("%s: %v, not %v", annot, got, want)
		}
	}
}
