package render

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"unsafe"

	"pugarte7pdf/pdf"
)

// The points of a copy, kept in bytes, compose in assembly as in Go, however many there are and wherever they are read.
func TestCopyKernels(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	const w, h = 97, 64
	g := &copiaPuntos{w: w, h: h, p: make([]uint32, w*h)}
	for i := range g.p {
		a := [4]uint32{0, 255, 255, r.Uint32N(256)}[r.IntN(4)]
		c := func() uint32 { return [3]uint32{0, a, r.Uint32N(a + 1)}[r.IntN(3)] }
		g.p[i] = c() | c()<<8 | c()<<16 | a<<24
	}
	for _, modo := range []Fusion{FNormal, FMultiply, FScreen, FDifference, FLuminosity, FHardLight, FHue} {
		for n := 1; n <= 40; n++ {
			d, mk := make([]float32, 4*n), make([]float32, n)
			for i := range n {
				a := [3]float32{0, 1, r.Float32()}[r.IntN(3)]
				for k := range 3 {
					d[4*i+k] = a * [3]float32{0, 1, r.Float32()}[r.IntN(3)]
				}
				d[4*i+3], mk[i] = a, [3]float32{0, 1, r.Float32()}[r.IntN(3)]
			}
			enGo := append([]float32(nil), d...)
			f := filaPuntos{d: &d[0], s: unsafe.Pointer(&g.p[0]), mk: &mk[0], n: n, u: 45<<32 + 1<<31, v: 30<<32 + 1<<31,
				du: int64((r.Float64() - .5) * (1 << 32)), dv: int64((r.Float64() - .5) * (1 << 32)), sw: w, alfa: .8, luz: pesosLuz, octetos: true, mezcla: int64(n%2) * 255}
			o := f
			o.d = &enGo[0]
			o.componerGo(modo)
			f.componer(modo)
			for i := range d {
				if math.Abs(float64(d[i]-enGo[i])) > 2e-5 {
					t.Fatalf("mode %d, %d points, number %d: %v, in Go %v", modo, n, i, d[i&^3:][:4], enGo[i&^3:][:4])
				}
			}
		}
	}
}

// Points are kept within a step of what they are, and a whole area of one colour, on average, as it is.
func TestKeepAndAddPoints(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	l := NuevoLienzo(IRect{0, 0, 23, 9})
	for i := range l.P {
		l.P[i] = r.Float32()
	}
	copia := func(l *Lienzo) *copiaPuntos {
		g := &copiaPuntos{w: l.R.W() + 2, h: l.R.H() + 2, p: make([]uint32, (l.R.W()+2)*(l.R.H()+2))}
		g.guardar(l)
		return g
	}
	at := func(g *copiaPuntos, x, y int) [4]float32 {
		return entre(unsafe.Pointer(&g.p[0]), g.w, int64(x+1)<<32, int64(y+1)<<32, 0)
	}
	g := copia(l)
	for i := range 23 * 9 {
		for k, v := range at(g, i%23, i/23) {
			if math.Abs(float64(v-l.P[4*i+k])) > 1.0/255 {
				t.Fatalf("point %d: %v kept as %v", i, l.P[4*i:][:4], at(g, i%23, i/23))
			}
		}
	}
	for x := range g.w {
		if g.p[x]|g.p[(g.h-1)*g.w+x] != 0 {
			t.Fatal("no transparent border")
		}
	}
	for i := range 40 {
		flat, c := NuevoLienzo(IRect{0, 0, 16, 16}), float32(i)/39
		flat.Llenar(c, c, c)
		g, sum := copia(flat), 0.0
		for j := range 256 {
			sum += float64(at(g, j%16, j/16)[1])
		}
		if d := math.Abs(sum/256 - float64(c)); d > .04/255 {
			t.Errorf("%v kept as %v on average", c, sum/256)
		}
	}
	d := make([]float32, 4*4)
	d[5] = 1
	sumarPuntos(d, l.P[:4*4*5], 5)
	for i := range d {
		v := map[int]float32{5: 1}[i]
		for j := range 5 {
			v += l.P[(i/4*5+j)*4+i%4]
		}
		if math.Abs(float64(d[i]-v)) > 1e-5 {
			t.Errorf("sum %d: %v, not %v", i, d[i], v)
		}
	}
}

// copiesPage: a page of 100 x 100 with /X, seven levels of four blended copies each that end in a white square, and content. The extra
// objects go from number 13 on.
func copiesPage(t *testing.T, content string, extra ...string) (*pdf.Doc, *pdf.Pagina) {
	t.Helper()
	group := func(inside int) string {
		c := ""
		for i, p := range []string{"0 0", "50 0", "0 50", "50 50"} {
			c += fmt.Sprintf("q /G%d gs .5 0 0 .5 %s cm /X Do Q ", i, p)
		}
		return form(fmt.Sprintf("/BBox [0 0 100 100] /Group << /S /Transparency /I true >> /Resources << /ExtGState << /G0 << /BM /Screen >> /G1 << /BM /Multiply /ca .5 >> /G2 << /BM /Difference >> /G3 << /BM /Luminosity >> >> /XObject << /X %d 0 R >> >>", inside), c)
	}
	objs := []string{form("/BBox [0 0 100 100] /Group << /S /Transparency /I true >>", "1 0 0 rg 0 0 100 100 re f 0 .5 1 rg 20 10 60 70 re f 1 g 30 30 25 31 re f")}
	for i := range 7 {
		objs = append(objs, group(5+i))
	}
	d := pdfAnotaciones(t, "", append(objs, extra...)...)
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	p.Dict["Contents"] = &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte(content)}
	p.Recursos = pdf.Dict{"XObject": pdf.Dict{"X": pdf.Ref{N: 12}}, "ExtGState": pdf.Dict{"M": pdf.Dict{"BM": pdf.Name("Multiply")}, "D": pdf.Dict{"BM": pdf.Name("Difference")}}}
	return d, p
}

func TestCopiesInPieces(t *testing.T) {
	defer func(v int) { enUnaPieza = v }(enUnaPieza)
	var img [2][]byte
	var n [2]int
	for i, one := range []int{1 << 30, 1 << 10} {
		enUnaPieza = one
		d, p := copiesPage(t, "/X Do /X Do")
		c := NuevasCaches()
		img[i] = DibujarPagina(d, p, 80, 80, c)
		n[i] = len(c.copias)
	}
	if n[0] < 7 || n[0] != n[1] {
		t.Fatalf("%d and %d copies", n[0], n[1])
	}
	for i := range img[0] {
		if a, b := img[0][i], img[1][i]; a != b {
			t.Fatalf("pixel (%d, %d): %d in pieces, %d at once", i/3%80, i/240, b, a)
		}
	}
}

// A large group is copied if it is going to be read more than once; and however little the caches may hold, the page's large
// copies stay until it is done: they would be made again for every piece of it.
func TestWhichCopies(t *testing.T) {
	defer func(a, b, k int) { enUnaPieza, maxBytesPagina, ladoPuntosFijo = a, b, k }(enUnaPieza, maxBytesPagina, ladoPuntosFijo)
	enUnaPieza, maxBytesPagina, ladoPuntosFijo = 1200*1200, 1<<20, 24
	for _, c := range []struct {
		content string
		large   int
	}{
		{"/X Do", 1},                          // 24 points per pixel: a group of 2400 on each side, four times; the ones inside are small
		{"/X Do /X Do", 2},                    // and the whole one, 4800
		{"q 9 0 0 9 -200 -200 cm /X Do Q", 2}, // 1350 and 2700; of the one of 5400, only a part is seen
		{"q .25 0 0 .25 0 0 cm /X Do /X Do Q", 0},
	} {
		d, p := copiesPage(t, c.content)
		cs := NuevasCaches()
		DibujarPagina(d, p, 200, 200, cs)
		large := []int{}
		for _, g := range cs.copias {
			if g.w*g.h > enUnaPieza {
				large = append(large, g.w-2)
			}
		}
		if len(large) != c.large {
			t.Errorf("%s: large copies %v, not %d", c.content, large, c.large)
		}
	}
}

// With more copies than there is room for, the page is drawn as any other.
func TestTooManyCopies(t *testing.T) {
	defer func(a, b int) { maxPuntosCopia, ladoPuntosFijo = a, b }(maxPuntosCopia, ladoPuntosFijo)
	draw := func() ([]byte, int) {
		d, p := copiesPage(t, "/X Do /X Do")
		c := NuevasCaches()
		return DibujarPagina(d, p, 60, 60, c), len(c.copias)
	}
	maxPuntosCopia = 4 << 20
	got, n := draw()
	ladoPuntosFijo = 1
	if want, _ := draw(); n != 0 || !bytes.Equal(got, want) {
		t.Errorf("%d copies left; not drawn as any other page", n)
	}
}

// Read between its points, a turned copy of a shape has the area it should in each pixel; one that is all grain is read as it is, or
// its colours would average.
func TestReadBetweenPoints(t *testing.T) {
	const n, k = 256, 8
	l := NuevoLienzo(IRect{0, 0, n, n})
	for i := range n * n {
		dentro := float32(min(max(100.5-math.Hypot(float64(i%n)+.5-128, float64(i/n)+.5-128), 0), 1))
		copy(l.P[4*i:], []float32{dentro, 0, 0, dentro})
	}
	g := &copiaPuntos{w: n + 2, h: n + 2, p: make([]uint32, (n+2)*(n+2))}
	g.guardar(l)
	g.elegirMezcla()
	if g.mezcla != 255 {
		t.Error("a large shape is not read between its points")
	}
	sin, cos := math.Sincos(.3)
	off := func() (e float64) {
		dst := NuevoLienzo(IRect{0, 0, n, n})
		leerPuntos(dst, g, Matriz{1, 0, 0, 1, -128, -128}.Mul(Matriz{cos, sin, -sin, cos, 0, 0}).Mul(Matriz{1, 0, 0, 1, 128, 128}))
		for y := 0; y < n; y += k {
			for x := 0; x < n; x += k {
				var got, want float64
				for i := range k * k {
					j := (y+i/k)*n + x + i%k
					got, want = got+float64(dst.P[4*j]), want+float64(l.P[4*j]) // a disc: turning it changes nothing
				}
				e += math.Abs(got-want) / (k * k)
			}
		}
		return e
	}
	between := off()
	g.mezcla = 0
	if nearest := off(); between > nearest/2 {
		t.Errorf("the edge is off by %.4f, and by %.4f reading the nearest point", between, nearest)
	}
	r := rand.New(rand.NewPCG(7, 8))
	for i := range g.p {
		g.p[i] = r.Uint32() | 255<<24
	}
	g.mezcla = 0
	if g.elegirMezcla(); g.mezcla != 0 {
		t.Error("grain is read between its points")
	}
	for i := range g.p {
		g.p[i] = [2]uint32{0, 1<<32 - 1}[i%g.w/10%2]
	}
	if g.elegirMezcla(); g.mezcla != 0 {
		t.Error("stripes ten points wide are read between their points")
	}
}

// Only what the copies need goes point by point: what follows is drawn as in any other page, in the state it would have.
func TestAfterCopies(t *testing.T) {
	at := func(img []byte, x, y int) string { return fmt.Sprint(img[3*((199-2*y)*200+2*x):][:3]) }
	for _, c := range []struct{ content, want string }{
		{"0 0 1 rg q /X Do Q 10 10 80 80 re f", "[0 0 255]"},
		{"10 10 80 80 re W n 0 1 0 rg /X Do 0 0 100 100 re f", "[0 255 0]"},
		{"q 0 0 1 rg /X Do Q 10 10 80 80 re f", "[0 0 0]"},
		{"/X Do 1 1 0 rg 10 10 80 80 re f /M gs 0 1 1 rg 10 10 80 80 re f", "[0 255 0]"},
		{"(/X Do) pop 1 0 0 rg /X Do 10 10 80 80 re f", "[255 0 0]"},
		{"q .2 0 0 .2 0 0 cm /X Do Q /D gs 1 0 0 rg 30 30 40 40 re f", "[255 0 0]"}, // over nothing: the paper does not count
	} {
		d, p := copiesPage(t, c.content)
		cs := NuevasCaches()
		img := DibujarPagina(d, p, 200, 200, cs)
		if len(cs.copias) == 0 {
			t.Fatalf("%s: not drawn point by point", c.content)
		}
		if got := at(img, 50, 50); got != c.want {
			t.Errorf("%s: %s at the centre, not %s", c.content, got, c.want)
		}
		if edge := at(img, 5, 50); strings.HasPrefix(c.content, "10") != (edge == "[255 255 255]") && !strings.Contains(c.content, "/D") {
			t.Errorf("%s: %s out of the clip", c.content, edge)
		}
	}
}

// What a copy uses is let go of when it is done, but not the masks of the group it is for: here, in the cell of a pattern.
func TestMaskWhileCopying(t *testing.T) {
	defer func(v int) { ladoPuntosFijo = v }(ladoPuntosFijo)
	ladoPuntosFijo = 8
	d, p := copiesPage(t, "/X Do 1 g 0 0 100 100 re f /Y Do /Y Do",
		form("/BBox [0 0 100 100] /Group << /S /Transparency /CS /DeviceGray >>", "1 g 0 0 50 100 re f"),
		"<< /Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 20 20] /XStep 20 /YStep 20 /Resources << /XObject << /X 12 0 R >> >> /Length 24 >>\nstream\n.19 0 0 .19 0 0 cm /X Do\nendstream",
		form("/BBox [0 0 100 100] /Group << /S /Transparency /I true >> /Resources << /Pattern << /P 14 0 R >> /ExtGState << /S << /SMask << /S /Luminosity /G 13 0 R >> >> >> >>",
			"/S gs /Pattern cs /P scn 0 0 100 100 re f"))
	p.Recursos["XObject"].(pdf.Dict)["Y"] = pdf.Ref{N: 15}
	cs := NuevasCaches()
	img := DibujarPagina(d, p, 100, 100, cs)
	if len(cs.copias) == 0 {
		t.Fatal("not drawn point by point")
	}
	for _, x := range []int{25, 75} { // the mask lets the left half through
		if got := fmt.Sprint(img[3*(51*100+x):][:3]); (got == "[255 255 255]") != (x == 75) {
			t.Errorf("%s at %d", got, x)
		}
	}
}
