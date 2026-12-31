package render

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"fmt"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// docOf makes a one-page document of 1000 x 1000 with the objects given, from number 4 on (4 is the content of the page), each one a
// dictionary and its data.
func docOf(t *testing.T, resources string, objs ...[2]string) (*pdf.Doc, *pdf.Pagina) {
	t.Helper()
	var b bytes.Buffer
	var at []int
	add := func(s string) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), s)
	}
	b.WriteString("%PDF-1.7\n")
	add("<< /Type /Catalog /Pages 2 0 R >>")
	add("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	add("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 1000 1000] /Contents 4 0 R /Resources << " + resources + " >> >>")
	for _, o := range objs {
		if o[1] == "" {
			add(o[0])
			continue
		}
		add(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", o[0], len(o[1]), o[1]))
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
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	return d, p
}

func deflated(b []byte) string {
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, 6)
	w.Write(b)
	w.Close()
	return z.String()
}

func in85(s string) string {
	var b bytes.Buffer
	w := ascii85.NewEncoder(&b)
	w.Write([]byte(s))
	w.Close()
	return b.String() + "~>"
}

const interParResources = "/Resources << /Font << /F1 5 0 R >> /ExtGState << /GS1 << /ca 0.5 /CA 0.7 >> /GS0 << /ca 1 /CA 1 >> >> " +
	"/ColorSpace << /CS1 /DeviceRGB >> /XObject << /Fm1 6 0 R /Fm2 7 0 R >> >>"

// A huge drawing that comes inside a form or a group is interpreted in pieces by all the cores while it is being decompressed, and gives the
// same as one after another.
func TestBigFormInPieces(t *testing.T) {
	if testing.Short() {
		t.Skip("big content")
	}
	oldU, oldMin, oldMax, oldPar, oldFlow := umbralLexPar, trozoMin, trozoMax, sinInterPar, sinFlujo
	umbralLexPar, trozoMin, trozoMax = 1<<20, 3000, 3000
	defer func() {
		umbralLexPar, trozoMin, trozoMax, sinInterPar, sinFlujo = oldU, oldMin, oldMax, oldPar, oldFlow
	}()
	form := "/Type /XObject /Subtype /Form /BBox [20 -10 990 1010] " + interParResources
	for _, c := range []struct {
		name, page, dict string
		image, a85       bool
		inside           bool // the big form is called from another one
	}{
		{"form", "/Big Do", "", false, false, false},
		{"form with an inline image", "/Big Do 1 0 0 rg 0 0 30 30 re f", "/Matrix [.9 .1 -.1 .9 50 0]", true, false, false},
		{"group", "q 0 0 1000 1000 re 200 200 90 90 re W* n /Big Do Q", "/Group << /S /Transparency >>", false, true, false},
		{"isolated group, half transparent", "0 0 1 rg 100 0 500 1000 re f /Half gs /Big Do", "/Group << /S /Transparency /I true >>", false, false, false},
		{"knockout group", "/Big Do", "/Group << /S /Transparency /K true >>", false, false, false},
		{"form in a form", "/Outer Do", "", false, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			data, filter := deflated(contenidoInterPar(c.image)), "/Filter /FlateDecode"
			if c.a85 {
				data, filter = in85(data), "/Filter [/ASCII85Decode /FlateDecode]"
			}
			d, p := docOf(t, "/ExtGState << /Half << /ca .5 >> >> /XObject << /Big 8 0 R /Outer 9 0 R >>",
				[2]string{"", "1 1 .8 rg 0 0 1000 1000 re f " + c.page},
				[2]string{"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100]", "0 0 1 rg 0 0 60 60 re f 1 0 0 RG 5 w 10 10 m 90 90 l S"},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Group << /S /Transparency >>", "0 1 0 rg 0 0 80 80 re f q 0.5 g 20 20 60 60 re f Q"},
				[2]string{form + " " + c.dict + " " + filter, data},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /XObject << /Big 8 0 R >> >>", "q /Big Do Q"})
			sinInterPar, sinFlujo = true, true
			want := DibujarPagina(d, p, 500, 500, NuevasCaches())
			sinInterPar, sinFlujo = false, false
			before := cuentaInterPar.Load()
			got := DibujarPagina(d, p, 500, 500, NuevasCaches())
			if n := cuentaInterPar.Load() - before; n == 0 && c.name != "knockout group" {
				t.Error("not interpreted in pieces")
			}
			same := 0
			for i := 0; i+2 < len(want); i += 3 {
				if want[i] == want[0] && want[i+1] == want[1] && want[i+2] == want[2] {
					same++
				}
			}
			if same > len(want)/3*3/4 {
				t.Error("nothing is drawn")
			}
			if !bytes.Equal(want, got) {
				n := 0
				for i := range want {
					if want[i] != got[i] {
						n++
					}
				}
				t.Errorf("%d of %d bytes differ", n, len(want))
			}
			d.Cerrar()
		})
	}
}

// A page that only calls a huge form is not a small page: in bands, every core would interpret all of it.
func TestBigFormNotInBands(t *testing.T) {
	big := make([]byte, maxContenidoBandas+1)
	for i := range big {
		big[i] = " \n"[i%2]
	}
	for _, size := range []int{1000, 3000} {
		for _, length := range []int{1000, len(big)} {
			d, p := docOf(t, "/XObject << /F 5 0 R >>", [2]string{"", "/F Do"},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency >>", "1 0 0 rg 0 0 500 500 re f" + string(big[:length])})
			k := float64(size) / 1000
			out := dibujarPorBandas(d, p, size, size, Matriz{k, 0, 0, -k, 0, float64(size)}, [2]float64{float64(size), float64(size)}, p.Recursos, NuevasCaches())
			if inBands := out != nil; inBands != (length == 1000) {
				t.Errorf("%d px, form of %d bytes: in bands %v", size, length, inBands)
			}
		}
	}
}

// What limits the work of nested forms is the ones that repeat: a drawing of any size may come in a form inside another.
func TestHugeNestedForm(t *testing.T) {
	big := bytes.Repeat([]byte("  \n "), maxTrabajo/4+1)
	copy(big, "0 0 1 rg 0 0 1000 1000 re f")
	d, p := docOf(t, "/XObject << /A 5 0 R >>", [2]string{"", "/A Do"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /XObject << /B 6 0 R >> >>", "/B Do"},
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]", string(big)})
	if out := DibujarPagina(d, p, 100, 100, NuevasCaches()); out[0] != 0 || out[2] != 255 {
		t.Errorf("the form is not drawn: %v", out[:3])
	}
}

// Pieces are recorded faster than they are painted, and a few MB of text may give hundreds of geometry: what waits to be painted has a
// limit, however small, and the drawing is the same.
func TestRecordedPiecesHaveALimit(t *testing.T) {
	oldU, oldMin, oldMax, oldLimit := umbralLexPar, trozoMin, trozoMax, maxGrabado
	umbralLexPar, trozoMin, trozoMax = 1<<18, 16<<10, 16<<10
	defer func() { umbralLexPar, trozoMin, trozoMax, maxGrabado = oldU, oldMin, oldMax, oldLimit }()
	var b bytes.Buffer
	b.WriteString("3 w 1 j 1 J 0 0 1 RG /Half gs\n")
	for i := range 24000 {
		fmt.Fprintf(&b, "%d %d m", i%1000, i*7%1000)
		for j := range 20 {
			fmt.Fprintf(&b, " %d %d l", (i*31+j*97)%1000, (i*17+j*53)%1000)
		}
		b.WriteString(" S\n")
	}
	var want []byte
	for _, limit := range []int{1 << 40, 2 << 20, 0} {
		d, p := docOf(t, "/ExtGState << /Half << /CA .5 >> >>", [2]string{"", b.String()})
		maxGrabado = limit
		picoGrabado.Store(0)
		before := cuentaInterPar.Load()
		out := DibujarPagina(d, p, 300, 300, NuevasCaches())
		if cuentaInterPar.Load() == before {
			t.Fatal("not interpreted in pieces")
		}
		t.Logf("limit %d MB: up to %.1f MB recorded", limit>>20, float64(picoGrabado.Load())/(1<<20))
		if want == nil {
			want = out
			if picoGrabado.Load() < 18<<20 {
				t.Errorf("only %d bytes were waiting: nothing is tested", picoGrabado.Load())
			}
		} else if !bytes.Equal(want, out) {
			t.Errorf("limit %d: another drawing", limit)
		} else if picoGrabado.Load() > int64(limit+12<<20) {
			t.Errorf("limit %d: %d bytes recorded", limit, picoGrabado.Load())
		}
	}
}

// Pieces that start with a clip in force and draw groups and masks at that same level of q give the same as one after another.
func TestGroupsAndMasksInPieces(t *testing.T) {
	oldU, oldMin, oldMax, oldPar, oldFlow := umbralLexPar, trozoMin, trozoMax, sinInterPar, sinFlujo
	umbralLexPar, trozoMin, trozoMax = 1<<16, 3000, 3000
	defer func() {
		umbralLexPar, trozoMin, trozoMax, sinInterPar, sinFlujo = oldU, oldMin, oldMax, oldPar, oldFlow
	}()
	var page strings.Builder
	page.WriteString("50 50 900 500 re 50 550 500 400 re W n\n")
	for i := range 5000 {
		fmt.Fprintf(&page, "0 .%d 1 rg %d %d 9 9 re f\n", i%10, i%100*10, i/100*20)
		if i%50 == 0 {
			fmt.Fprintf(&page, "/M%d gs %d 0 40 1000 re f /None gs ", i/50%3, i/5)
		}
		if i%100 == 0 {
			page.WriteString("/G Do ")
		}
	}
	const form = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true /CS /DeviceGray >> "
	inside := func(n int) string {
		return form + fmt.Sprintf("/Resources << /ExtGState << /D << /BM /Difference >> >> /XObject << /X %d 0 R >> >>", n)
	}
	d, p := docOf(t, "/ExtGState << /None << /SMask /None >> /M0 << /SMask << /S /Luminosity /G 8 0 R >> >> /M1 << /SMask << /S /Luminosity /G 9 0 R >> >> /M2 << /SMask << /S /Alpha /G 9 0 R >> >> >> /XObject << /G 5 0 R >>",
		[2]string{"", page.String()}, [2]string{inside(6), "/D gs 1 0 0 rg 300 300 200 200 re f /X Do"}, [2]string{inside(7), "/D gs 0 1 0 rg 350 350 200 200 re f /X Do"},
		[2]string{inside(7), "/D gs 0 0 1 rg 400 400 200 200 re f"}, [2]string{form, ".5 g 0 0 1000 500 re f"}, [2]string{form, ".2 g 0 0 1000 1000 re f"})
	sinInterPar, sinFlujo = true, true
	want := DibujarPagina(d, p, 200, 200, NuevasCaches())
	sinInterPar, sinFlujo = false, false
	before := cuentaInterPar.Load()
	got := DibujarPagina(d, p, 200, 200, NuevasCaches())
	if cuentaInterPar.Load() == before {
		t.Error("not interpreted in pieces")
	}
	if n, _ := differences(want, bytes.Repeat([]byte{255}, len(want))); n < len(want)/10 {
		t.Error("nothing is drawn")
	}
	if !bytes.Equal(want, got) {
		n, worst := differences(want, got)
		t.Errorf("%d values differ, up to %d levels", n, worst)
	}
}

// One piece may record gigabytes by itself, a canvas for each of its groups or the pixels under each clip: what waits to be
// painted has a limit there too.
func TestHeavyPieceHasALimit(t *testing.T) {
	oldU, oldMin, oldMax, oldLimit := umbralLexPar, trozoMin, trozoMax, maxGrabado
	umbralLexPar, trozoMin, trozoMax = 1<<14, 32<<10, 32<<10
	defer func() { umbralLexPar, trozoMin, trozoMax, maxGrabado = oldU, oldMin, oldMax, oldLimit }()
	for name, line := range map[string]string{
		"groups": "q 1 0 0 1 %d %d cm /X Do Q\n",
		"clips":  "q 1 0 0 1 %d %d cm 0 0 m 300 100 l 100 300 l h W n 1 0 0 rg 0 0 300 300 re f Q\n",
	} {
		var b strings.Builder
		b.WriteString("/H gs\n")
		for i := range 3000 {
			fmt.Fprintf(&b, line, i*37%700, i*53%700)
		}
		var want []byte
		for _, limit := range []int{1 << 40, 2 << 20} {
			d, p := docOf(t, "/ExtGState << /H << /ca .5 >> >> /XObject << /X 5 0 R >>", [2]string{"", b.String()},
				[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 300 300] /Group << /S /Transparency /I true >> ", "0 0 1 rg 0 0 200 200 re f 1 0 0 rg 100 100 200 200 re f"})
			maxGrabado = limit
			picoGrabado.Store(0)
			before := cuentaInterPar.Load()
			out := DibujarPagina(d, p, 200, 200, NuevasCaches())
			if cuentaInterPar.Load() == before {
				t.Fatal("not interpreted in pieces")
			}
			t.Logf("%s, limit %d MB: up to %.1f MB recorded", name, limit>>20, float64(picoGrabado.Load())/(1<<20))
			if want == nil {
				want = out
			} else if !bytes.Equal(want, out) {
				t.Errorf("%s, limit %d: another drawing", name, limit)
			} else if picoGrabado.Load() > int64(8*limit) {
				t.Errorf("%s, limit %d: %d bytes recorded", name, limit, picoGrabado.Load())
			}
		}
	}
}
