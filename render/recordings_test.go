package render

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"pugarte7pdf/pdf"
)

// drawInPieces draws a page of 300 x 300 pixels, with its content interpreted in pieces of that size and no more than limit bytes recorded. It
// gives the drawing and the most that was recorded at once.
func drawInPieces(t *testing.T, resources, content string, piece, limit int, objs ...[2]string) (out []byte, peak int) {
	t.Helper()
	oldU, oldMin, oldMax, oldLimit := umbralLexPar, trozoMin, trozoMax, maxGrabado
	umbralLexPar, trozoMin, trozoMax = 1<<16, piece, piece
	maxGrabado = limit
	picoGrabado.Store(0)
	defer func() { umbralLexPar, trozoMin, trozoMax, maxGrabado = oldU, oldMin, oldMax, oldLimit }()
	d, p := docOf(t, resources, append([][2]string{{"", content}}, objs...)...)
	pieces := cuentaInterPar.Load()
	out = DibujarPagina(d, p, 300, 300, NuevasCaches())
	if cuentaInterPar.Load() == pieces {
		t.Fatal("not interpreted in pieces")
	}
	return out, int(picoGrabado.Load())
}

// A piece that records too much stops while it does, not when it is finished: a few MB of content may give GBs.
func TestPieceStopsRecording(t *testing.T) {
	var b strings.Builder
	b.WriteString("20 w 1 J 1 j 0 0 1 RG 1 0 0 rg\n")
	for i := range 6000 {
		fmt.Fprintf(&b, "%d %d m %d %d %d %d %d %d c B\n", i%1000, i*7%1000, i*31%1000, i*17%1000, i*13%1000, i*5%1000, i*3%1000, i*11%1000)
	}
	want, all := drawInPieces(t, "", b.String(), 1<<17, 1<<40)
	const limit = 4 << 20
	if all < 4*limit {
		t.Fatalf("only %d bytes recorded: nothing is tested", all)
	}
	got, peak := drawInPieces(t, "", b.String(), 1<<17, limit)
	if peak > 2*limit {
		t.Errorf("%d bytes recorded, with a limit of %d", peak, limit)
	}
	if !bytes.Equal(got, want) {
		t.Error("another drawing")
	}
}

// What is painted with a clip holds its coverage, that takes as much as its box, until it is painted.
func TestRecordedClipsWeigh(t *testing.T) {
	const clips = 300
	objs := [][2]string{{"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", ""},
		{"/Type /XObject /Subtype /Image /Width 2 /Height 2 /BitsPerComponent 8 /ColorSpace /DeviceRGB", "abcdefghijkl"}}
	resources := "/Font << /F 5 0 R >> /XObject << /I 6 0 R >> /ExtGState << /A << /ca .5 >> >> /Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB " +
		"/Coords [0 0 1000 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >>"
	for _, c := range []struct{ name, draw string }{
		{"path", "0 0 m 1000 0 l 980 1000 l 0 990 l f"},
		{"stroke", "30 w 0 0 m 1000 1000 l S"},
		{"text", "BT /F 500 Tf 0 300 Td (Hola) Tj ET"},
		{"image", "1000 0 0 1000 0 0 cm /I Do"},
		{"shading", "/S sh"},
		{"alpha", "/A gs 0 0 1000 1000 re f"},
	} {
		var b strings.Builder
		for k := range clips {
			b.WriteString(clipAndColour(k) + strings.Repeat(" ", 400) + c.draw + " Q\n")
		}
		want, all := drawInPieces(t, resources, b.String(), 1<<14, 1<<40, objs...)
		if least := clips * 300 * 300 * 4 / 4; all < least {
			t.Errorf("%s: %d clips weigh only %d bytes, and should be more than %d", c.name, clips, all, least)
		}
		const limit = 8 << 20
		got, peak := drawInPieces(t, resources, b.String(), 1<<14, limit, objs...)
		if peak > 3*limit {
			t.Errorf("%s: %d bytes recorded, with a limit of %d", c.name, peak, limit)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: another drawing", c.name)
		}
	}
}

// A piece that has recorded too much may be holding the beginning of a clip that ends in the next one.
func TestSplitClipsAndFullPieces(t *testing.T) {
	var b strings.Builder
	for k := range 400 {
		fmt.Fprintf(&b, "q %.2f .5 0 rg %d %d 90 90 re f\n", float64(k%7)/7, k*7%900, k*13%900)
		for i := range 40 {
			fmt.Fprintf(&b, "%d %d %c\n", (k*31+i*i*17)%1000, (k*11+i*57)%1000, "ml"[min(i, 1)])
		}
		b.WriteString("h W n 0 .2 1 rg 0 0 1000 1000 re f Q\n")
	}
	want, _ := drawInPieces(t, "", b.String(), 5000, 1<<40)
	done := make(chan bool)
	go func() {
		got, _ := drawInPieces(t, "", b.String(), 5000, 1)
		done <- bytes.Equal(got, want)
	}()
	select {
	case equal := <-done:
		if !equal {
			t.Error("another drawing")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("stuck")
	}
}

// A path that is open where the pieces end, at an inline image, does not take what was in the one before.
func TestPathBeforeInlineImage(t *testing.T) {
	content := strings.Repeat("0 g\n", 1<<14) + "0 500 m 1000 500 l 500 1000 l\nn 100 100 200 200 re\n" +
		"q 50 0 0 50 800 100 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q\nf"
	want, _ := drawInPieces(t, "", content, 1<<12, 1<<40)
	for _, piece := range []int{8, 16, 24, 32} {
		if got, _ := drawInPieces(t, "", content, piece, 1<<40); !bytes.Equal(got, want) {
			t.Errorf("another drawing in pieces of %d", piece)
		}
	}
}

// The clip of a state that is saved twice in a row stays as it was when the inner one makes it smaller.
func TestClipSavedTwiceInPieces(t *testing.T) {
	content := strings.Repeat("0 g\n", 1<<14) + "100 100 m\n900 100 l\n500 900 l\nW n\nq q\nQ\nW n\nQ\n1 0 0 rg\n0 0 1000 1000 re\nf"
	for _, piece := range []int{1, 8, 12, 16, 24, 1 << 12} {
		got, _ := drawInPieces(t, "", content, piece, 1<<40)
		if c := [3]byte(got[3*(180*300+150):]); c != [3]byte{255, 0, 0} {
			t.Errorf("in pieces of %d: %v", piece, c)
		}
	}
}

// What a piece leaves for later has the clip of when it was drawn, not what a W after it makes of it.
func TestClipOfWhatIsRecorded(t *testing.T) {
	const own = "/ExtGState << /M << /BM /Multiply >> /H << /ca .5 >> >> /Font << /F << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >>"
	for _, paint := range []string{
		"/H gs q /G Do Q", "/M gs q /G Do Q", "/H gs 1 0 0 rg q BT /F 900 Tf 200 100 Td (H) Tj 50 0 Td 0 0 1 rg (H) Tj ET Q", "/Pattern cs /P scn q 0 0 1000 1000 re f Q",
	} {
		content := strings.Repeat("0 g\n", 1<<14) + ".9 g 0 0 1000 1000 re f 100 100 m 900 100 l 500 900 l h W n " + paint + " 0 0 9 9 re W n\n"
		draw := func(piece int) [3]byte {
			got, _ := drawInPieces(t, own+" /XObject << /G 5 0 R >> /Pattern << /P 6 0 R >>", content, piece, 1<<40,
				[2]string{"/Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency >> /Resources << " + own + " >>", "/M gs 1 0 0 rg 0 0 1000 1000 re f"},
				[2]string{"/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 500 500] /XStep 500 /YStep 500 /Resources << " + own + " >>", "/M gs 1 0 0 rg 0 0 500 500 re f"})
			return [3]byte(got[3*(180*300+110):])
		}
		if c := draw(1 << 12); c == [3]byte{230, 230, 230} {
			t.Errorf("%s: %v, without its colour", paint, c)
		}
	}
}

func clipAndColour(k int) string {
	return fmt.Sprintf("q %d 20 m 980 %d l %d 960 l 30 %d l h W n %.2f %.2f .5 rg ", 100+k*7%800, 100+k*11%800, 100+k*13%800, 100+k*17%800,
		float64(k%7)/7, float64(k%11)/11)
}

// Of a clip filled with a colour only its shape is recorded, not its pixels.
func TestRecordedClipFills(t *testing.T) {
	const clips = 40
	var b strings.Builder
	for k := range clips {
		b.WriteString(clipAndColour(k) + "0 0 1000 1000 re f Q\n")
	}
	r := IRect{0, 0, 1000, 1000}
	l := &Lienzo{R: r, bordes: true, grab: &grabacion{}}
	it := nuevoInterprete(&pdf.Doc{}, l, Matriz{1, 0, 0, -1, 0, 1000}, nil, nil, NuevasCaches(), r)
	inUse := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC() // pools go in the second one
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := inUse()
	it.Ejecutar([]byte(b.String()))
	l.sellar()
	if n := int(inUse() - before); n > clips*r.W()*r.H() {
		t.Errorf("%d clips filled hold %d bytes", clips, n)
	}
	out := NuevoLienzo(r)
	for _, c := range l.grab.cmds {
		if c.cola != nil {
			out.adoptarCola(c.cola)
		} else {
			out.directo(c.r, c.f)
		}
	}
	out.vaciarCola()
	if p := out.P[4*(500*1000+500):]; p[3] != 1 || p[2] != .5 {
		t.Errorf("not painted: %v", p[:4])
	}
}
