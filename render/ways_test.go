package render

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"pugarte7pdf/pdf"
)

// waysObjects are the objects of the pages below, from number 5 on: resources with something of everything, that the forms and the cells
// share.
var waysObjects = func() [][2]string {
	const form, cell = "/Type /XObject /Subtype /Form /BBox [0 0 300 300] /Resources 5 0 R ", "/Type /Pattern /PatternType 1 /TilingType 1 /Resources 5 0 R "
	const image = "/Type /XObject /Subtype /Image /BitsPerComponent 8 "
	const blue = "/Function << /FunctionType 2 /Domain [0 1] /C0 [1 .8 0] /C1 [0 .2 .9] /N 1 >> /ColorSpace /DeviceRGB /Extend [true false] "
	photo := make([]byte, 3*16*16)
	for i := range photo {
		photo[i] = byte('0' + (i*7+i/48*13)%70)
	}
	return [][2]string{
		{"<< /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> /F3 6 0 R >> " +
			"/ExtGState << /Half << /ca .5 /CA .6 >> /Full << /ca 1 /CA 1 >> /Mul << /BM /Multiply >> /Dif << /BM /Difference >> /Lum << /BM /Luminosity >> /Norm << /BM /Normal >> " +
			"/SL << /SMask << /S /Luminosity /G 12 0 R >> >> /SA << /SMask << /S /Alpha /G 13 0 R >> >> /None << /SMask /None >> /AIS << /AIS true >> /NoAIS << /AIS false >> " +
			"/NoTK << /TK false >> /TK << /TK true >> /TR << /TR << /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >> >> /NoTR << /TR2 /Default >> " +
			"/Dash << /D [[30 10] 0] /LW 9 >> /Font << /Font [6 0 R 60] >> >> " +
			"/ColorSpace << /Sep [/Separation /Spot /DeviceCMYK << /FunctionType 2 /Domain [0 1] /C0 [0 0 0 0] /C1 [0 .9 .4 .1] /N 1 >>] /Idx [/Indexed /DeviceRGB 2 <FF0000 00FF00 0000FF>] " +
			"/PRGB [/Pattern /DeviceRGB] /RGBs /DeviceRGB >> " +
			"/Pattern << /P1 20 0 R /P2 21 0 R /P3 << /PatternType 2 /Shading 24 0 R >> /P4 << /PatternType 2 /Matrix [.8 .3 -.3 .8 100 0] /Shading 25 0 R >> /P5 22 0 R /P6 23 0 R >> " +
			"/Shading << /S1 24 0 R /S2 25 0 R /S3 26 0 R >> /Properties << /Off 27 0 R /On 28 0 R >> " +
			"/XObject << /X1 10 0 R /X2 11 0 R /X3 14 0 R /X4 12 0 R /X5 15 0 R /X6 16 0 R /X7 17 0 R /X8 18 0 R /X9 13 0 R /I1 29 0 R /I2 30 0 R /I3 31 0 R /I4 32 0 R >> >>", ""},
		{"<< /Type /Font /Subtype /Type3 /FontBBox [0 -3 8 14] /FontMatrix [.1 0 0 .1 0 0] /FirstChar 97 /LastChar 99 /Widths [8 8 8] /Resources 5 0 R " +
			"/Encoding << /Differences [97 /a /b /c] >> /CharProcs << /a 7 0 R /b 8 0 R /c 9 0 R >> >>", ""},
		{"", "8 0 0 -2 7 7 d1 q 7 0 0 9 0 -2 cm BI /W 4 /H 4 /BPC 1 /IM true ID 0q9Q EI Q"},
		{"", "8 0 d0 .8 .1 .4 rg 0 -3 m 7 0 l 4 14 l f 1 1 2 2 re S"},
		{"", "8 0 0 0 7 7 d1 0 0 m 7 7 l S 1 w 0 7 m 7 0 l S q"},
		{form + "/Matrix [1 .1 0 1 0 0]", ".5 0 0 rg 20 20 m 280 40 l 90 240 l f q 50 50 100 180 re W n .1 .6 .9 rg 0 0 300 300 re f Q BT /F1 60 Tf 30 130 Td (dentro) Tj ET"},
		{"/Type /XObject /Subtype /Form /BBox [0 0 300 300]", "20 20 200 100 re f 100 100 150 150 re S BT 20 200 Td (hereda) Tj ET"},
		{form + "/Group << /S /Transparency /I true /CS /DeviceRGB >>", "0 .6 .2 rg 20 20 m 280 40 l 90 280 l f .8 g 60 60 90 90 re f"},
		{form + "/Group << /S /Transparency >>", "/Half gs 0 g 10 10 200 200 re f 100 100 190 190 re f"},
		{form + "/Group << /S /Transparency >>", "/Mul gs 1 .7 .2 rg 20 20 200 200 re f .2 .9 1 rg 100 100 180 180 re f"},
		{form + "/Group << /S /Transparency /K true >>", "/Half gs 1 0 0 rg 20 20 200 200 re f 0 0 1 rg 100 100 180 180 re f"},
		{form + "/Group << /S /Transparency /I true /K true >>", "/Half gs /Dif gs 1 0 0 rg 20 20 200 200 re f 0 0 1 rg 100 100 180 180 re f"},
		{form + "/Group << /S /Transparency /I true >>", "/X3 Do /Half gs q .5 0 0 .5 140 0 cm /X4 Do Q q .5 0 0 .5 0 140 cm /X5 Do Q"},
		{form + "/OC 27 0 R", "0 0 300 300 re f"},
		{"null", ""},
		{cell + "/PaintType 1 /BBox [0 0 90 90] /XStep 90.3 /YStep 90.7", ".2 .5 .9 rg 10 10 40 40 re f q 50 0 0 50 30 30 cm /I1 Do Q"},
		{cell + "/PaintType 2 /BBox [0 0 40 40] /XStep 40 /YStep 50", "0 0 m 40 20 l 10 40 l f 5 w 0 40 m 40 0 l S"},
		{cell + "/PaintType 1 /BBox [0 0 700 700] /XStep 710 /YStep 720 /Matrix [.9 .2 -.2 .9 30 40]", "1 .9 .6 rg 0 0 700 700 re f .7 .1 .1 rg 100 100 m 600 200 l 300 650 l f"},
		{cell + "/PaintType 1 /BBox [0 0 120 120] /XStep 120 /YStep 120", "/Mul gs .9 .6 .6 rg 0 0 80 80 re f .6 .9 .6 rg 40 40 80 80 re f"},
		{"<< /ShadingType 2 /Coords [100 100 900 700] " + blue + ">>", ""},
		{"<< /ShadingType 3 /Coords [500 500 50 600 500 400] " + blue + ">>", ""},
		{"<< /ShadingType 1 /ColorSpace /DeviceRGB /Matrix [1000 0 0 1000 0 0] /Function << /FunctionType 4 /Domain [0 1 0 1] /Range [0 1 0 1 0 1] /Length 24 >> >>", ""},
		{"<< /Type /OCG /Name (off) >>", ""},
		{"<< /Type /OCG /Name (on) >>", ""},
		{image + "/Width 16 /Height 16 /ColorSpace /DeviceGray", string(photo[:256])},
		{image + "/Width 16 /Height 16 /ColorSpace /DeviceRGB /SMask 29 0 R", string(photo)},
		{"/Type /XObject /Subtype /Image /ImageMask true /BitsPerComponent 1 /Width 16 /Height 16", string(photo[:32])},
		{image + "/Width 16 /Height 16 /ColorSpace /DeviceRGB /Mask [48 60 48 118 48 118]", string(photo)},
	}
}()

// waysDoc makes a page with that content. After a line %%OBJECT n comes another one for the stream n.
func waysDoc(t testing.TB, content string) (*pdf.Doc, *pdf.Pagina) {
	t.Helper()
	parts := strings.Split(content, "%%OBJECT ")
	content = parts[0]
	others := map[string]string{}
	for _, p := range parts[1:] {
		n, c, _ := strings.Cut(p, "\n")
		others[n] = c
	}
	var b bytes.Buffer
	var at []int
	add := func(o [2]string) {
		at = append(at, b.Len())
		if o[1] == "" {
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), o[0])
		} else {
			fmt.Fprintf(&b, "%d 0 obj\n<< %s /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(at), o[0], len(o[1]), o[1])
		}
	}
	b.WriteString("%PDF-1.7\n")
	add([2]string{"<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [27 0 R 28 0 R] /D << /OFF [27 0 R] >> >> >>"})
	add([2]string{"<< /Type /Pages /Kids [3 0 R] /Count 1 >>"})
	add([2]string{"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 1000 1000] /Contents 4 0 R /Resources 5 0 R >>"})
	add([2]string{"", content + "\n"})
	for i, o := range waysObjects {
		if c := others[strconv.Itoa(5+i)]; c != "" && o[1] != "" {
			o[1] = c
		}
		add(o)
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

// way: how to draw a page. The zero value is in sequence and at once.
type way struct {
	piece int // octets of each piece; 0, none
	limit int // octets that may wait recorded; 0, the usual
	band  int // rows of each band; 0, none
	late  int // contents one inside another from which canvases are late, plus one; 0, the usual
}

func (w way) draw(t testing.TB, content string, side int) []byte {
	t.Helper()
	oU, oMin, oMax, oLimit, oPar, oLex := umbralLexPar, trozoMin, trozoMax, maxGrabado, sinInterPar, sinLexPar
	oBands, oBytes, oEst, oPix, oCopies, oLate, oFew := sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas, minPixCopias, lateDepth, maxPocosBandas
	defer func() {
		umbralLexPar, trozoMin, trozoMax, maxGrabado, sinInterPar, sinLexPar = oU, oMin, oMax, oLimit, oPar, oLex
		sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas, minPixCopias, lateDepth, maxPocosBandas = oBands, oBytes, oEst, oPix, oCopies, oLate, oFew
	}()
	sinLexPar, sinBandas = w.piece == 0, w.band == 0
	if w.piece > 0 {
		umbralLexPar, trozoMin, trozoMax = 1, w.piece, w.piece
	}
	if w.limit > 0 {
		maxGrabado = w.limit
	}
	if w.band > 0 {
		minPixBandas, minPixCopias, bytesBanda, maxEstimadoBandas, maxPocosBandas = 1, 1, 2*16*side*w.band, time.Hour, time.Hour
	}
	if w.late > 0 {
		lateDepth = w.late - 1
	}
	padding := "%" + strings.Repeat("-", minContenidoSaltos) + "\n" // long enough to be skipped over in bands
	d, p := waysDoc(t, strings.ReplaceAll(content, "%%OBJECT ", padding+"%%OBJECT ")+padding)
	defer d.Cerrar()
	return DibujarPagina(d, p, side, side, NuevasCaches())
}

func (w way) String() string {
	return fmt.Sprintf("piece %d, limit %d, band %d, late %d", w.piece, w.limit, w.band, w.late)
}

// randomPage gives a page with something of everything, that now and then gives other contents to its forms, cells and glyphs.
func randomPage(r *rand.Rand, n int) string {
	var b strings.Builder
	randomContent(r, &b, n)
	for range r.IntN(5) {
		o := []int{7, 8, 10, 12, 13, 14, 17, 20, 22, 23}[r.IntN(10)]
		fmt.Fprintf(&b, "%%%%OBJECT %d\n", o)
		if o < 10 {
			b.WriteString([]string{"8\n0\nd0\n", "8\n0\n0\n0\n8\n8\nd1\n"}[r.IntN(2)] + ".01\n0\n0\n.01\n0\n0\ncm\n")
		}
		randomContent(r, &b, 1+r.IntN(15))
	}
	return b.String()
}

// randomContent writes n things, some of them wrong, a token per line so that it can be cut anywhere.
func randomContent(r *rand.Rand, b *strings.Builder, n int) {
	x := func() string {
		if r.IntN(3) == 0 {
			return fmt.Sprintf("%.2f", r.Float64()*1040-20)
		}
		return strconv.Itoa(r.IntN(1040) - 20)
	}
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	f := func() string { return fmt.Sprintf("%.2f", r.Float64()) }
	put := func(s string) { b.WriteString(strings.ReplaceAll(s, " ", "\n") + "\n") }
	path := func() {
		switch r.IntN(6) {
		case 0, 1:
			put(fmt.Sprintf("%s %s %d %d re", x(), x(), r.IntN(500), r.IntN(500)))
		case 2:
			put(x() + " " + x() + " m " + x() + " " + x() + " l " + x() + " " + x() + " l " + pick("h", ""))
		case 3:
			put(x() + " " + x() + " m " + x() + " " + x() + " " + x() + " " + x() + " " + x() + " " + x() + " c " + x() + " " + x() + " l")
		case 4:
			put(x() + " " + x() + " " + x() + " " + x() + " " + pick("v", "y") + " " + pick("h", ""))
		case 5:
			put(x() + " " + x() + " " + pick("m", "l"))
		}
	}
	paint := func() { put(pick("f", "f", "f*", "S", "B", "B*", "b", "b*", "s", "n")) }
	for range n {
		switch r.IntN(35) {
		case 0, 1, 2:
			put("q")
		case 3, 4, 5:
			put("Q")
		case 6:
			put(fmt.Sprintf("%.2f %.2f %.2f %.2f %d %d cm", .7+r.Float64()/2, r.Float64()/5, -r.Float64()/5, .7+r.Float64()/2, r.IntN(90)-30, r.IntN(90)-30))
		case 7, 8, 9, 10:
			path()
			paint()
		case 11:
			path()
		case 12:
			paint()
		case 13, 14, 15:
			path()
			put(pick("W", "W*"))
			if r.IntN(9) > 0 {
				paint()
			}
			if r.IntN(3) > 0 {
				put(pick("0 0 1000 1000 re f", "-50 -50 1100 1100 re f", "/X4 Do", "/S1 sh", "-50 -50 1100 1100 re f 0 .3 .8 rg -50 -50 1100 1100 re f"))
			}
		case 16, 17:
			put(f() + " " + f() + " " + f() + " " + pick("rg", "RG"))
		case 18:
			put(pick(f()+" g", f()+" G", f()+" "+f()+" 0 .2 k", "/Sep cs "+f()+" scn", "/Idx cs 2 sc", "/Sep CS "+f()+" SC", "/RGBs cs 0 1 0 sc", "/Nada cs"))
		case 19:
			put(pick("/Pattern cs /P1 scn", "/PRGB cs .3 .6 .1 /P2 scn", "/Pattern cs /P3 scn", "/Pattern CS /P4 SCN", "/Pattern cs /P5 scn", "/Pattern cs /P6 scn", "/PRGB CS 0 0 1 /P2 SCN"))
		case 20:
			put(fmt.Sprintf("%.1f w %d J %d j", r.Float64()*40, r.IntN(3), r.IntN(3)))
		case 21:
			b.WriteString(pick("[30 20]\n5\nd\n", "[]\n0\nd\n", "[4]\n0\nd\n"))
		case 22, 23:
			put("/" + pick("Half", "Full", "Full", "Mul", "Dif", "Lum", "Norm", "Norm", "SL", "SA", "None", "None", "AIS", "NoAIS", "NoTK", "TK", "TR", "NoTR", "Dash", "Font") + " gs")
		case 24, 25:
			put(fmt.Sprintf("BT /F%s %d Tf %s %s Td", pick("1", "1", "3"), 20+r.IntN(200), x(), x()))
			for range r.IntN(4) {
				b.WriteString(pick("(abc)\nTj\n", "[(ab)\n-300\n(c)]\nTJ\n", "5\n-40\nTd\n", "(Hola)\nTj\n", "40\nTL\nT*\n", "(b)\n'\n", "1\n2\n(ca)\n\"\n", ".4\ng\n", "1\n0\n.2\n1\n200\n300\nTm\n"))
			}
			if r.IntN(9) > 0 {
				put("ET")
			}
		case 26:
			b.WriteString(pick("(suelto)\nTj\n", "2\nTr\n", "7\nTr\n", "0\nTr\n", "0\nTr\n", "5\nTc\n", "80\nTz\n", "10\nTs\n", "BT\n", "ET\n"))
		case 27, 28, 29:
			put("q " + fmt.Sprintf("1 %.2f %.2f 1 %s %s cm", r.Float64()-.5, r.Float64()-.5, x(), x()) + " /X" + strconv.Itoa(1+r.IntN(10)) + " Do Q")
		case 30:
			put(fmt.Sprintf("q %d %d %d %d %s %s cm /I%d Do Q", 50+r.IntN(400), r.IntN(90)-45, r.IntN(90)-45, 50+r.IntN(400), x(), x(), 1+r.IntN(4)))
		case 31:
			put(pick("/S1 sh", "q 0 0 400 400 re W n /S2 sh Q", "/Nada sh"))
		case 32:
			put(pick("/OC /Off BDC", "/OC /On BDC", "/P BMC", "EMC", "EMC", "EMC"))
		case 33:
			b.WriteString(pick("% a comment (q\n", "1\n2\n", "(a)\n", "<<\n/A\n[1\n2]\n>>\n", "<6162\n63>\n", "nada\n", "1.2.3\n--4\n", "/N\n/M\nDP\n", "]\n>\n", "(a\\)b(\n)\\\\)\nTj\n", "/P\n<<\n/A\n(])\n>>\nBDC\n"))
		case 34:
			put(fmt.Sprintf("q %d %d %d %d %s %s cm", 50+r.IntN(400), r.IntN(90)-45, r.IntN(90)-45, 50+r.IntN(400), x(), x()))
			b.WriteString(pick("BI\n/W\n4\n/H\n4\n/BPC\n8\n/CS\n/G\nID 0 Q\nEIa\nf (b] EI", "BI /W 4 /H 4 /BPC 1 /IM true ID 0q9Q\nEI", "BI\n/W 2\n/H 2\n/BPC 8\n/CS /RGB\n/F /AHx\nID FF00 00 00FF00\n0000FF 80\n8080>\nEI", "BI /W 9 ID EI") + "\nQ\n")
		}
	}
}

// unlike says how two drawings differ.
func unlike(a, b []byte) (n, worst int) {
	for i := range a {
		if e := max(int(a[i])-int(b[i]), int(b[i])-int(a[i])); e > 0 {
			n, worst = n+1, max(worst, e)
		}
	}
	return n, worst
}

// patch finds 3x3 pixels together where two drawings differ by more than a level. The edges of a clip, narrower, may come out painted
// twice when several pieces use it, and are not blended alike in the bands.
func patch(a, b []byte, side int) (x, y int, found bool) {
	run := make([]int, side*side) // rows of three pixels that differ, down to each one
	for y := range side {
		n := 0
		for x := range side {
			i := y*side + x
			if _, worst := unlike(a[3*i:3*i+3], b[3*i:3*i+3]); worst <= 1 {
				n = 0
				continue
			}
			if n++; n < 3 {
				continue
			}
			run[i] = 1
			if y > 0 {
				run[i] += run[i-side]
			}
			if run[i] == 3 {
				return x - 2, y - 2, true
			}
		}
	}
	return 0, 0, false
}

// waysCases are contents that once came out different in some way. The tokens are separated by one space.
var waysCases = []struct{ name, content string }{
	{"clip that leaves nothing", "708 594 m 1012 970 l 419 304 l W* f* 829 141 474 430 re W f* -50 -50 1100 1100 re f"},
	{"cut with a fill pending", "199 141 155 136 re W n -50 -50 1100 1100 re f 170 130 150 150 re W n 0 0 50 50 re f"},
	{"no current point", "100 100 700 300 re B* 100 900 900 200 v b"},
	{"no current point after a skip", "406 797 401 165 re B* 959 725 918 220 v b"},
	{"group with a transfer function", "/TR gs /X7 Do"},
	{"group and then another clip", "100 100 m 900 200 l 500 900 l h W n q /X5 Do /X8 Do Q 300 100 m 600 900 l 100 500 l h W n 0 g 0 0 200 200 re f"},
	{"group and then a clip in a frame", "100.5 100.5 700 700 re W n q .9 .2 -.2 .9 200 100 cm /X5 Do Q 300 100 m 600 900 l 100 500 l h W n"},
	{"cells and then another colour", "/P2 scn 329 89 m 853 512 l 721 939 l f 0 .3 .8 rg"},
	{"nested states and a clip", "100 100 m 900 200 l 500 900 l h W n 0 0 q q Q 300 100 m 600 900 l 100 500 l h W n Q .5 g 0 0 1000 1000 re f"},
	{"glyphs out of their boxes", "/Half gs BT /F3 139 Tf 179 305.96 Td (cac) Tj -50 0 Td (aca) Tj ET"},
	{"glyph with a fixed colour", "/F3 500 Tf (b) Tj %%OBJECT 8 8 0 0 -2 7 7 d1 1 0 0 rg 0 0 5 5 re f 0 G 0 1 0 RG 5 5 2 2 re B"},
	{"path open before an inline image", "100 100 m 600 100 l 900 300 l 600 600 l n 457 762 m 870 939 l 600 990 l 383 883 l f BI /W 1 /H 1 /BPC 8 /CS /G ID a EI" +
		" %" + strings.Repeat("-", 1<<14)}, // the pieces shrink near the end
	{"text that clips after its state", "q 900 400 50 50 re W n BT /F1 500 Tf 7 Tr (ab) Tj Q ET 0 0 1000 1000 re f"},
}

// tokenPerLine leaves the content ready to be cut after each token.
func tokenPerLine(content string) string {
	return strings.ReplaceAll(strings.ReplaceAll(content, " ", "\n"), "%%OBJECT\n", "%%OBJECT ") + "\n"
}

func TestSameInAllWays(t *testing.T) {
	for _, c := range waysCases {
		t.Run(c.name, func(t *testing.T) {
			content := tokenPerLine(c.content)
			for _, side := range []int{100, 300} {
				want := way{}.draw(t, content, side)
				for _, w := range []way{{piece: 7}, {piece: 9}, {piece: 23}, {piece: 33}, {piece: 63}, {piece: 90}, {piece: 400}, {band: 16}, {band: 19}, {band: 48}, {late: 1}} {
					if n, worst := unlike(want, w.draw(t, content, side)); n > 0 {
						t.Errorf("%v, %d px: %d values differ, up to %d levels", w, side, n, worst)
					}
				}
			}
		})
	}
}

func TestRandomPages(t *testing.T) {
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 1))
		content, side := randomPage(r, 5+r.IntN(90)), 60+r.IntN(60)
		want := way{}.draw(t, content, side)
		for _, w := range []way{{piece: 1 + r.IntN(300)}, {piece: 1 + r.IntN(300), limit: 1 + r.IntN(200000)}, {band: 16 + r.IntN(40)}, {late: 1}, {}} {
			if x, y, found := patch(want, w.draw(t, content, side), side); found {
				t.Errorf("seed %d, %v, %d px: another colour at %d,%d", seed, w, side, x, y)
			}
		}
	}
}

// The pass over the state says whether a piece counts, and may wait for the path that the piece before has left open; that one waits, when
// there is much recorded, until what it has given is painted.
func TestOpenPathWithLittleRoom(t *testing.T) {
	content := strings.Repeat("10 10 200 200 re f\n", 60) + "100 100 m 900 200 l\n" + strings.Repeat(" ", 60) + "500 900 l h W n .5 g 0 0 1000 1000 re f\n"
	want := way{}.draw(t, content, 100)
	for piece := 1140; piece < 1240; piece += 20 {
		if n, worst := unlike(want, way{piece: piece, limit: 500}.draw(t, content, 100)); n > 0 {
			t.Errorf("pieces of %d: %d values differ, up to %d levels", piece, n, worst)
		}
	}
}

// Clips narrowed in place and only when they are used, fills that wait and groups drawn twice as large leave the same as the plain contents
// beside each one.
func TestAsPlainContents(t *testing.T) {
	const curve = "647 910 m 393 316 3 808 108 180 c 750 379 l"
	for _, c := range []struct{ name, content, same string }{
		{"box that shrinks", "0 0 m 1000 0 l 0 1000 l h W n 100 100 200 200 re 800 800 100 100 re W n q 1000 0 0 1000 0 0 cm /I1 Do Q",
			"100 100 200 200 re W n q 1000 0 0 1000 0 0 cm /I1 Do Q"},
		{"nothing left", curve + " W n 172 267 m 844 853 l W n q 1000 0 0 1000 0 0 cm /I1 Do Q", "n"},
		{"group after another clip", curve + " W n q 2 0 0 2 100 100 cm /X7 Do Q 150 200 m 400 500 l 600 250 l W n 2 0 0 2 150 150 cm /X7 Do",
			curve + " W n q 2 0 0 2 100 100 cm /X7 Do Q q 150 200 m 400 500 l 600 250 l W n 2 0 0 2 150 150 cm /X7 Do Q"},
		{"stroke over the fill", "100 100 m 500 900 l 900 100 l W n 1 0 0 rg 80 w 100 100 800 800 re B",
			"100 100 m 500 900 l 900 100 l W n 1 0 0 rg 80 w 100 100 800 800 re f 100 100 800 800 re S"},
		{"pattern of the page in a deep group", "/P5 scn /X4 Do %%OBJECT 12\n0 0 300 300 re f", "/P5 scn 0 0 300 300 re f"},
	} {
		if x, y, found := patch(way{}.draw(t, c.same, 200), way{}.draw(t, c.content, 200), 200); found {
			t.Errorf("%s: another colour at %d,%d", c.name, x, y)
		}
	}
}

// A segment with no current point is an error (8.5.2.1), and leaves nothing.
func TestSegmentsWithoutCurrentPoint(t *testing.T) {
	blank := way{}.draw(t, "n", 100)
	for _, c := range []string{"900 900 l 900 100 l S", "100 100 900 900 900 100 c f", "900 900 900 100 v f", "100 900 900 100 y S",
		"100 100 m 100 900 l n 900 900 900 100 v f", "100 100 800 800 re n 500 900 l 900 100 l S"} {
		if n, _ := unlike(blank, way{}.draw(t, c, 100)); n > 0 {
			t.Errorf("%s: %d values painted", c, n)
		}
	}
}
