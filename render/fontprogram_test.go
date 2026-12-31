package render

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"

	"pugarte7pdf/pdf"
)

// Font programs written by hand, to test their readers.

var type1Ops = map[string]string{"hstem": "\x01", "vstem": "\x03", "vmoveto": "\x04", "rlineto": "\x05", "hlineto": "\x06", "vlineto": "\x07",
	"rrcurveto": "\x08", "closepath": "\x09", "callsubr": "\x0a", "return": "\x0b", "hsbw": "\x0d", "endchar": "\x0e", "rmoveto": "\x15",
	"hmoveto": "\x16", "seac": "\x0c\x06", "sbw": "\x0c\x07", "div": "\x0c\x0c", "callothersubr": "\x0c\x10", "pop": "\x0c\x11",
	"setcurrentpoint": "\x0c\x21"}

var type2Ops = map[string]string{"hstem": "\x01", "vstem": "\x03", "vmoveto": "\x04", "rlineto": "\x05", "rrcurveto": "\x08", "callsubr": "\x0a",
	"return": "\x0b", "endchar": "\x0e", "rmoveto": "\x15", "hmoveto": "\x16", "callgsubr": "\x1d", "dotsection": "\x0c\x00", "and": "\x0c\x03",
	"or": "\x0c\x04", "not": "\x0c\x05", "abs": "\x0c\x09", "add": "\x0c\x0a", "sub": "\x0c\x0b", "div": "\x0c\x0c", "neg": "\x0c\x0e",
	"eq": "\x0c\x0f", "drop": "\x0c\x12", "put": "\x0c\x14", "get": "\x0c\x15", "ifelse": "\x0c\x16", "random": "\x0c\x17", "mul": "\x0c\x18",
	"dup": "\x0c\x1b", "exch": "\x0c\x1c", "index": "\x0c\x1d", "roll": "\x0c\x1e", "hflex": "\x0c\x22", "flex": "\x0c\x23", "flex1": "\x0c\x25"}

// psCharstring assembles numbers and operators; the numbers with a point are 16.16.
func psCharstring(ops map[string]string, text string) []byte {
	var b []byte
	for _, w := range strings.Fields(text) {
		if op, ok := ops[w]; ok {
			b = append(b, op...)
			continue
		}
		f, err := strconv.ParseFloat(w, 64)
		if err != nil {
			panic("psCharstring: " + w)
		}
		v := int(f)
		switch {
		case strings.Contains(w, "."):
			v = int(math.Round(f * 65536))
			b = append(b, 255, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
		case v >= -107 && v <= 107:
			b = append(b, byte(v+139))
		case v >= 108 && v <= 1131:
			b = append(b, byte(247+(v-108)>>8), byte(v-108))
		case v >= -1131 && v <= -108:
			b = append(b, byte(251+(-v-108)>>8), byte(-v-108))
		default:
			panic("psCharstring: " + w)
		}
	}
	return b
}

// psRect is a charstring body that draws the rectangle [x0, x1] x [y0, y1] from the point (x, y).
func psRect(x, y, x0, y0, x1, y1 int) string {
	return fmt.Sprintf("%d %d rmoveto 0 %d rlineto %d 0 rlineto 0 %d rlineto ", x0-x, y0-y, y1-y0, x1-x0, y0-y1)
}

// psBar is a charstring that goes to (x, 0) and comes back, so that no reader adds a closing line; barLength reads it from an outline.
func psBar(x int) string { return fmt.Sprintf("0 0 rmoveto %d 0 rlineto %d 0 rlineto endchar", x, -x) }

func barLength(tr *Trazado) (x int) {
	if s := psPoints(tr); s != "" {
		if n, _ := fmt.Sscanf(s, "| 0,0 %d,0 0,0", &x); n == 0 {
			return -2
		}
		return x
	}
	return -1
}

// type1Font is a Type 1 program to be.
type type1Font struct {
	clear    string // what comes before /Encoding
	encoding string // the entry, up to its def; StandardEncoding if empty
	subrs    []string
	put, nd  string   // what the font calls its noaccess put and its noaccess def; NP and ND if empty
	salt     string   // the four bytes before the encrypted part
	glyphs   []string // name and charstring of each one
}

func (f type1Font) bytes() []byte {
	cipher := func(s string, r uint16) string {
		b := []byte(s)
		for i, c := range b {
			b[i] = c ^ byte(r>>8)
			r = (uint16(b[i])+r)*52845 + 22719
		}
		return string(b)
	}
	or := func(s, def string) string {
		if s == "" {
			return def
		}
		return s
	}
	put, nd := or(f.put, "NP"), or(f.nd, "ND")
	var p strings.Builder
	fmt.Fprintf(&p, "%sdup /Private 8 dict dup begin\n/RD {string currentfile exch readstring pop} executeonly def\n/%s {noaccess def} executeonly def\n"+
		"/%s {noaccess put} executeonly def\n/lenIV 4 def\n", or(f.salt, "\x80\x00\x00\x00"), nd, put)
	entry := func(s string) string {
		b := cipher("\x00\x00\x00\x00"+string(psCharstring(type1Ops, s)), 4330)
		return fmt.Sprintf("%d RD %s", len(b), b)
	}
	if f.subrs != nil {
		fmt.Fprintf(&p, "/Subrs %d array\n", len(f.subrs))
		for i, s := range f.subrs {
			fmt.Fprintf(&p, "dup %d %s %s\n", i, entry(s), put)
		}
		p.WriteString(nd + "\n")
	}
	fmt.Fprintf(&p, "2 index /CharStrings %d dict dup begin\n", len(f.glyphs)/2)
	for i := 0; i < len(f.glyphs); i += 2 {
		fmt.Fprintf(&p, "/%s %s %s\n", f.glyphs[i], entry(f.glyphs[i+1]), nd)
	}
	p.WriteString("end\nend\nreadonly put\nnoaccess put\ndup /FontName get exch definefont pop\nmark currentfile closefile\n")
	return []byte("%!PS-AdobeFont-1.0: Test 001.000\n" + f.clear + "11 dict begin\n/FontName /Test def\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/Encoding " +
		or(f.encoding, "StandardEncoding def") + "\ncurrentdict end\ncurrentfile eexec\n" + cipher(p.String(), 55665) +
		"\n" + strings.Repeat(strings.Repeat("0", 64)+"\n", 8) + "cleartomark\n")
}

// cffFont is a CFF font program to be.
type cffFont struct {
	glyphs        []string // name, or CID if cid, and charstring of each one
	cid           bool
	matrix        []float64 // FontMatrix of the Top DICT, if any
	fdMatrix      []float64 // and that of the FDs
	fds           int       // how many there are, all with the same Private; 1 if 0
	fdSelect      string    // the table; all of them the first FD if empty
	charset       int       // a predefined charset, if not 0, instead of the one of the glyphs
	encoding      string    // the table; StandardEncoding if empty
	subrs, gsubrs []string
}

func cffIndex(items [][]byte) []byte {
	b := []byte{byte(len(items) >> 8), byte(len(items))}
	if len(items) == 0 {
		return b
	}
	b = append(b, 4)
	at := 1
	for _, x := range append([][]byte{nil}, items...) {
		at += len(x)
		b = binary.BigEndian.AppendUint32(b, uint32(at))
	}
	return append(b, bytes.Join(items, nil)...)
}

// cffEntry writes an entry of a DICT. The whole numbers always take five bytes: an offset does not move what follows.
func cffEntry(op int, v ...float64) (b []byte) {
	for _, x := range v {
		if x == math.Trunc(x) {
			b = binary.BigEndian.AppendUint32(append(b, 29), uint32(int32(x)))
			continue
		}
		s := strings.NewReplacer("e-", "c", "e+", "b", ".", "a", "-", "e").Replace(strconv.FormatFloat(x, 'e', -1, 64)) + "f"
		h, err := hex.DecodeString(s + "f"[:len(s)%2])
		if err != nil {
			panic(err)
		}
		b = append(append(b, 30), h...)
	}
	if op >= 1200 {
		b = append(b, 12)
	}
	return append(b, byte(op%1200))
}

func (f cffFont) bytes() []byte {
	var names, cs [][]byte
	charset := []byte{0}
	for i := 0; i < len(f.glyphs); i += 2 {
		cs = append(cs, psCharstring(type2Ops, f.glyphs[i+1]))
		sid, _ := strconv.Atoi(f.glyphs[i])
		if !f.cid {
			if sid = slices.Index(cadenasCFF(), f.glyphs[i]); sid < 0 {
				sid = len(cadenasCFF()) + len(names)
				names = append(names, []byte(f.glyphs[i]))
			}
		}
		if i > 0 {
			charset = append(charset, byte(sid>>8), byte(sid))
		}
	}
	index := func(texts []string) []byte {
		var c [][]byte
		for _, x := range texts {
			c = append(c, psCharstring(type2Ops, x))
		}
		return cffIndex(c)
	}
	private := cffEntry(20, 0)
	if f.subrs != nil {
		private = cffEntry(19, 6) // right after it
	}
	var at [6]float64 // charset, encoding, CharStrings, FDSelect, FDArray, Private
	size := float64(len(private))
	var fd []byte
	for {
		var top []byte
		if f.cid {
			top = cffEntry(1230, 391, 392, 0)
			names = [][]byte{[]byte("Adobe"), []byte("Identity")}
		}
		if f.matrix != nil {
			top = append(top, cffEntry(1207, f.matrix...)...)
		}
		top = append(append(top, cffEntry(15, at[0])...), cffEntry(17, at[2])...)
		if f.cid {
			top = append(append(top, cffEntry(1237, at[3])...), cffEntry(1236, at[4])...)
			fd = cffEntry(18, size, at[5])
			if f.fdMatrix != nil {
				fd = append(cffEntry(1207, f.fdMatrix...), fd...)
			}
		} else {
			top = append(append(top, cffEntry(16, at[1])...), cffEntry(18, size, at[5])...)
		}
		b := slices.Concat([]byte{1, 0, 4, 4}, cffIndex([][]byte{[]byte("Test")}), cffIndex([][]byte{top}), cffIndex(names), index(f.gsubrs))
		was := at
		fdSelect := []byte(f.fdSelect)
		if f.fdSelect == "" {
			fdSelect = make([]byte, 1+len(cs))
		}
		for i, x := range [][]byte{charset, []byte(f.encoding), cffIndex(cs), fdSelect, cffIndex(slices.Repeat([][]byte{fd}, max(1, f.fds))),
			slices.Concat(private, index(f.subrs))} {
			at[i] = float64(len(b))
			b = append(b, x...)
		}
		if f.charset != 0 {
			at[0] = float64(f.charset)
		}
		if f.encoding == "" {
			at[1] = 0
		}
		if at == was {
			return b
		}
	}
}

// openType puts a CFF in an OpenType font, with all the tables of a whole one. The cmap goes from characters to glyphs.
func openType(f cffFont, upem int, cmap map[rune]int, more tablasTT) []byte {
	be := binary.BigEndian
	ng := len(f.glyphs) / 2
	head, hhea := make([]byte, 54), make([]byte, 36)
	be.PutUint16(head[18:], uint16(upem))
	be.PutUint16(hhea[34:], uint16(ng))
	sub := be.AppendUint32(be.AppendUint32(be.AppendUint32([]byte{0, 12, 0, 0}, uint32(16+12*len(cmap))), 0), uint32(len(cmap)))
	for _, r := range slices.Sorted(maps.Keys(cmap)) {
		sub = be.AppendUint32(be.AppendUint32(be.AppendUint32(sub, uint32(r)), uint32(r)), uint32(cmap[r]))
	}
	t := tablasTT{"CFF ": f.bytes(), "head": head, "hhea": hhea, "hmtx": make([]byte, 4*ng), "maxp": {0, 0, 0x50, 0, byte(ng >> 8), byte(ng)},
		"cmap": append([]byte{0, 0, 0, 1, 0, 3, 0, 10, 0, 0, 0, 12}, sub...), "post": append([]byte{0, 3}, make([]byte, 30)...)}
	maps.Copy(t, more)
	dir := be.AppendUint16([]byte("OTTO"), uint16(len(t)))
	dir = append(dir, make([]byte, 6)...)
	var data []byte
	for _, k := range slices.Sorted(maps.Keys(t)) {
		dir = be.AppendUint32(append(append(dir, k...), 0, 0, 0, 0), uint32(12+16*len(t)+len(data)))
		dir = be.AppendUint32(dir, uint32(len(t[k])))
		data = append(append(data, t[k]...), make([]byte, -len(t[k])&3)...)
	}
	return append(dir, data...)
}

// pdfFont prepares a font whose descriptor is object 6, and its program, object 7.
func pdfFont(t *testing.T, dict, file string, program []byte, more ...[2]string) *Tipo {
	t.Helper()
	d, _ := docOf(t, "/Font << /F 5 0 R >>", append([][2]string{{"", " "}, {"<< /Type /Font /BaseFont /Test " + dict + " >>", ""},
		{"<< /Type /FontDescriptor /FontName /Test /Flags 32 /" + file + " 7 0 R >>", ""}, {"/Subtype /OpenType", string(program)}}, more...)...)
	f := leerFuente(d, d.Dic(pdf.Ref{N: 5}))
	if f.susti {
		t.Fatal("the program of the font is not read")
	}
	return f
}

// glyphPoints gives the points of a glyph, in thousandths: x0,y0 x1,y1... with a bar before each contour.
func glyphPoints(p *programaFuente, name string) string {
	tr, _ := p.contorno(p.glifoNombre(name))
	return psPoints(tr)
}

func psPoints(tr *Trazado) string {
	var s []string
	k := 0
	for _, op := range tr.Ops {
		n := map[uint8]int{opMover: 1, opLinea: 1, opCurva: 3}[op]
		if op == opMover {
			s = append(s, "|")
		}
		for ; n > 0; n-- {
			s = append(s, fmt.Sprintf("%g,%g", math.Round(tr.P[k]*1000)+0, math.Round(tr.P[k+1]*1000)+0)) // +0: no -0
			k += 2
		}
	}
	return strings.Join(s, " ")
}

func readType1(t *testing.T, f type1Font) *programaFuente {
	t.Helper()
	p, err := leerType1(f.bytes())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// seac puts the accent at adx from the side bearing point of the composite itself, which may not be 0.
func TestSeacSidebearing(t *testing.T) {
	p := readType1(t, type1Font{glyphs: []string{
		".notdef", "0 700 hsbw endchar",
		"A", "50 700 hsbw " + psRect(50, 0, 50, 0, 650, 700) + "closepath endchar",
		"acute", "250 700 hsbw " + psRect(250, 0, 250, 750, 450, 900) + "closepath endchar",
		"Aacute", "200 700 hsbw 250 50 0 65 194 seac",
		"Agrave", "0 700 hsbw 250 250 0 65 194 seac",
		"Atilde", "200 0 700 0 sbw 250 50 10 65 194 seac"}})
	base := glyphPoints(p, "A")
	for name, accent := range map[string]string{"Aacute": glyphPoints(p, "acute"), "Agrave": glyphPoints(p, "acute"), "Atilde": "| 250,760 250,910 450,910 450,760"} {
		if s := glyphPoints(p, name); s != base+" "+accent {
			t.Errorf("%s: %s, want %s %s", name, s, base, accent)
		}
	}
}

// The flex of an accent ends in setcurrentpoint, whose point is in the coordinates of the accent, not of the composite.
func TestSeacFlex(t *testing.T) {
	p := readType1(t, type1Font{
		subrs: []string{"3 0 callothersubr pop pop setcurrentpoint return", "0 1 callothersubr return", "0 2 callothersubr return", "return"},
		glyphs: []string{
			".notdef", "0 700 hsbw endchar",
			"A", "0 700 hsbw " + psRect(0, 0, 50, 0, 650, 700) + "closepath endchar",
			"acute", "0 700 hsbw 250 750 rmoveto 0 150 rlineto 1 callsubr 100 0 rmoveto 2 callsubr -60 0 rmoveto 2 callsubr 30 20 rmoveto 2 callsubr " +
				"30 0 rmoveto 2 callsubr 30 0 rmoveto 2 callsubr 30 -20 rmoveto 2 callsubr 40 0 rmoveto 2 callsubr 50 450 900 0 callsubr " +
				"0 -150 rlineto closepath endchar",
			"Aacute", "0 700 hsbw 0 100 40 65 194 seac"}})
	const alone = "| 250,750 250,900 290,900 320,920 350,920 380,920 410,900 450,900 450,750"
	if s := glyphPoints(p, "acute"); s != alone {
		t.Fatalf("the accent alone: %s", s)
	}
	const moved = "| 350,790 350,940 390,940 420,960 450,960 480,960 510,940 550,940 550,790"
	if s := glyphPoints(p, "Aacute"); s != glyphPoints(p, "A")+" "+moved {
		t.Errorf("%s, want %s", s, moved)
	}
}

// A PDF font with an OpenType program draws the same as with its bare CFF.
func TestOpenTypeCFF(t *testing.T) {
	const letter = "50 0 rmoveto 0 700 rlineto 600 0 rlineto 0 -700 rlineto endchar"
	const simple = "/Subtype /Type1 /FontDescriptor 6 0 R "
	for _, c := range []struct {
		name, dict string
		font       cffFont
		want       string // the letter B
	}{
		{"flex", simple, cffFont{glyphs: []string{".notdef", "endchar",
			"B", "0 0 rmoveto 50 10 50 20 50 0 50 0 50 -20 50 -10 50 flex 0 100 rlineto endchar"}},
			"| 0,0 50,10 100,30 150,30 200,30 250,10 300,0 300,100"},
		{"flex1", simple, cffFont{glyphs: []string{".notdef", "endchar",
			"B", "0 0 rmoveto 50 10 50 20 50 0 50 0 50 -20 50 flex1 0 100 rlineto endchar"}},
			"| 0,0 50,10 100,30 150,30 200,30 250,10 300,0 300,100"},
		{"seac", simple, cffFont{glyphs: []string{".notdef", "endchar",
			"B", "30 200 65 194 endchar", "A", letter, "acute", "0 0 rmoveto 10 0 rlineto 0 10 rlineto endchar"}},
			"| 50,0 50,700 650,700 650,0 | 30,200 40,200 40,210"},
		{"fractions", simple, cffFont{glyphs: []string{".notdef", "endchar",
			"B", "0 0 rmoveto " + strings.Repeat("2.5 3.5 rlineto ", 4) + "endchar"}},
			"| 0,0 3,4 5,7 8,11 10,14"},
		{"dotsection", simple, cffFont{glyphs: []string{".notdef", "endchar", "B", "0 0 rmoveto dotsection 100 0 rlineto endchar"}}, "| 0,0 100,0"},
		{"arithmetic", simple, cffFont{glyphs: []string{".notdef", "endchar", "B", "0 0 rmoveto 60 40 add 50 sub 2 mul 0 rlineto endchar"}}, "| 0,0 100,0"},
		{"no endchar", simple, cffFont{glyphs: []string{".notdef", "endchar", "B", "0 0 rmoveto 100 0 rlineto"}}, "| 0,0 100,0"},
		{"slant", simple, cffFont{matrix: []float64{0.0005, 0, 0.00025, 0.0005, 0, 0}, glyphs: []string{".notdef", "endchar", "B", letter}},
			"| 25,0 200,350 500,350 325,0"},
		{"names", simple + "/Encoding << /Differences [66 /B.sc] >>", cffFont{glyphs: []string{".notdef", "endchar",
			"B", letter, "B.sc", "0 0 rmoveto 100 0 rlineto endchar"}}, "| 0,0 100,0"},
		{"encoding", simple, cffFont{encoding: "\x00\x02A\x42", glyphs: []string{".notdef", "endchar",
			"B", letter, "A", "0 0 rmoveto 100 0 rlineto endchar"}}, "| 0,0 100,0"},
	} {
		bare := pdfFont(t, c.dict, "FontFile3", c.font.bytes())
		if s := psPoints(bare.glifoDe('B').tr); s != c.want {
			t.Errorf("%s, bare: %s, want %s", c.name, s, c.want)
		}
		wrapped := pdfFont(t, c.dict, "FontFile3", openType(c.font, 1000, map[rune]int{'B': 1}, nil))
		if s := psPoints(wrapped.glifoDe('B').tr); s != c.want {
			t.Errorf("%s: %s, want %s", c.name, s, c.want)
		}
	}
}

// The size of the glyphs is that of the FontMatrix; if it is the default one, that of the units of the OpenType font.
func TestOpenTypeSize(t *testing.T) {
	thousandth, half := []float64{0.001, 0, 0, 0.001, 0, 0}, []float64{0.0005, 0, 0, 0.0005, 0, 0}
	for _, c := range []struct {
		matrix, fdMatrix []float64
		cid              bool
		upem             int
		want             int
	}{
		{nil, nil, false, 1000, 100},
		{nil, nil, false, 2000, 50},
		{thousandth, nil, false, 2000, 50},
		{half, nil, false, 1000, 50},
		{half, nil, false, 4000, 50},
		{nil, nil, true, 2000, 50},
		{nil, thousandth, true, 2000, 50},
		{nil, half, true, 1000, 50},
		{half, []float64{0.5, 0, 0, 0.5, 0, 0}, true, 1000, 25},
		{nil, nil, false, 0, 100},
	} {
		font := cffFont{matrix: c.matrix, fdMatrix: c.fdMatrix, cid: c.cid, glyphs: []string{".notdef", "endchar", "34", psBar(100)}}
		dict, code := "/Subtype /Type0 /Encoding /Identity-H /DescendantFonts [<< /Type /Font /Subtype /CIDFontType0 /FontDescriptor 6 0 R >>]", 34
		if !c.cid {
			font.glyphs[2] = "B"
			dict, code = "/Subtype /Type1 /FontDescriptor 6 0 R", 'B'
		}
		f := pdfFont(t, dict, "FontFile3", openType(font, c.upem, map[rune]int{'B': 1}, nil))
		if x := barLength(f.glifoDe(code).tr); x != c.want {
			t.Errorf("%v %v, %d units: %d, want %d", c.matrix, c.fdMatrix, c.upem, x, c.want)
		}
	}
}

// Which glyph a CID is (9.7.4.2): the charset says it in a CIDFontType0; in a CIDFontType2 it is a glyph index, after its CIDToGIDMap.
// One with no glyph shows that of CID 0 (9.7.6.3).
func TestCFFCIDs(t *testing.T) {
	glyphs := func(names ...string) (g []string) {
		for i, n := range names {
			g = append(g, n, psBar(100*i))
		}
		return g
	}
	cids := cffFont{cid: true, glyphs: glyphs("0", "3", "700", "1200")}
	names := cffFont{glyphs: glyphs(".notdef", "A", "B", "C")}
	stream := [2]string{"", string(append(make([]byte, 1402), 0, 1, 0, 9))} // CID 701 is glyph 1, and 702, one that is not there
	for _, c := range []struct {
		what, subtype, toGID string
		font                 cffFont
		wrapped              bool
		cid                  int
		want                 int
	}{
		{"wrapped, charset", "CIDFontType0", "", cids, true, 700, 200},
		{"wrapped, a glyph index", "CIDFontType0", "", cids, true, 1, 0},
		{"wrapped, names", "CIDFontType0", "", names, true, 3, 300},
		{"wrapped, type 2", "CIDFontType2", "/CIDToGIDMap /Identity", cids, true, 2, 200},
		{"wrapped, type 2, map", "CIDFontType2", "/CIDToGIDMap 8 0 R", cids, true, 701, 100},
		{"wrapped, type 2, map, names", "CIDFontType2", "/CIDToGIDMap 8 0 R", names, true, 701, 100},
		{"bare, charset", "CIDFontType0", "", cids, false, 1200, 300},
		{"bare, map of a type 2", "CIDFontType0", "/CIDToGIDMap 8 0 R", cids, false, 1200, 300},
		{"bare, type 2", "CIDFontType2", "", cids, false, 1200, 300},
		{"bare, type 2, map", "CIDFontType2", "/CIDToGIDMap 8 0 R", cids, false, 701, 100},
		{"bare, names, no glyph", "CIDFontType0", "", names, false, 4, 0},
		{"wrapped, type 2, no glyph", "CIDFontType2", "/CIDToGIDMap /Identity", cids, true, 4, 0},
		{"wrapped, type 2, map, no glyph", "CIDFontType2", "/CIDToGIDMap 8 0 R", names, true, 702, 0},
	} {
		b := c.font.bytes()
		if c.wrapped {
			b = openType(c.font, 1000, map[rune]int{'A': 1}, nil)
		}
		f := pdfFont(t, "/Subtype /Type0 /Encoding /Identity-H /DescendantFonts [<< /Type /Font /Subtype /"+c.subtype+" /FontDescriptor 6 0 R "+c.toGID+" >>]",
			"FontFile3", b, stream)
		if x := barLength(f.glifoDe(c.cid).tr); x != c.want {
			t.Errorf("%s: %d, want %d", c.what, x, c.want)
		}
	}
}

// With no names to go by, or in a TrueType dictionary, the cmap of the OpenType font says the glyph (9.6.6.4).
func TestOpenTypeSimpleByCmap(t *testing.T) {
	font := cffFont{glyphs: []string{".notdef", "endchar", "A", psBar(100), "B", psBar(200),
		"odd", psBar(300)}}
	cids := cffFont{cid: true, glyphs: slices.Clone(font.glyphs)}
	cids.glyphs[2], cids.glyphs[4], cids.glyphs[6] = "34", "35", "36"
	const enc = " /FontDescriptor 6 0 R /Encoding << /BaseEncoding /WinAnsiEncoding /Differences [67 /odd] >>"
	for _, c := range []struct {
		what, dict string
		font       cffFont
		want       [3]int // A, B, C
	}{
		{"TrueType", "/Subtype /TrueType" + enc, font, [3]int{200, 100, 300}},
		{"Type 1", "/Subtype /Type1" + enc, font, [3]int{100, 200, 300}},
		{"CIDs", "/Subtype /Type1 /FontDescriptor 6 0 R /Encoding /WinAnsiEncoding", cids, [3]int{200, 100, -1}},
	} {
		f := pdfFont(t, c.dict, "FontFile2", openType(c.font, 1000, map[rune]int{'A': 2, 'B': 1}, nil))
		for i, want := range c.want {
			if x := barLength(f.glifoDe('A' + i).tr); x != want {
				t.Errorf("%s, %c: %d, want %d", c.what, 'A'+i, x, want)
			}
		}
	}
}

// An OpenType font with the outlines of both kinds, and tagged as one with CFF, is drawn with the CFF; if that is broken, with the others.
func TestOpenTypeBoth(t *testing.T) {
	tt := leerTablasTT(goregular.TTF)
	font := cffFont{glyphs: []string{".notdef", "endchar", "B", psBar(100)}}
	const dict = "/Subtype /Type1 /FontDescriptor 6 0 R /Encoding /WinAnsiEncoding"
	if x := barLength(pdfFont(t, dict, "FontFile3", openType(font, 0, nil, tt)).glifoDe('B').tr); x != 49 { // 2048 units
		t.Errorf("both: %d", x)
	}
	want := psPoints(pdfFont(t, dict, "FontFile2", goregular.TTF).glifoDe('B').tr)
	tt["CFF "] = []byte{1, 0, 4, 4, 0, 1, 1, 9, 9}
	if s := psPoints(pdfFont(t, dict, "FontFile3", openType(font, 0, nil, tt)).glifoDe('B').tr); s != want {
		t.Errorf("a broken CFF: %.60s, want %.60s", s, want)
	}
}

// A glyph program with too much work is not drawn, whatever it is made of, and does not keep others from being drawn.
func TestCharstringLimits(t *testing.T) {
	thousand := func(s string) string { return strings.Repeat(s, 1000) }
	// Five million numbers, by two levels of subroutines.
	subrs := []string{thousand("0 ") + "hstem return", thousand("0 callsubr ") + "return"}
	const million = "1 callsubr "
	t1 := readType1(t, type1Font{subrs: subrs, glyphs: []string{".notdef", "0 0 hsbw endchar",
		"A", "0 700 hsbw " + strings.Repeat(million, 5) + psBar(100), "B", "0 700 hsbw " + million + psBar(200)}})
	biased := strings.NewReplacer("0 callsubr", "-107 callgsubr", "1 callsubr", "-106 callgsubr")
	cff, err := leerCFF(cffFont{gsubrs: []string{subrs[0], biased.Replace(subrs[1])}, glyphs: []string{".notdef", "endchar",
		"A", biased.Replace(strings.Repeat(million, 5)) + psBar(100), "B", biased.Replace(million) + psBar(200)}}.bytes())
	if err != nil {
		t.Fatal(err)
	}
	for kind, p := range map[string]*programaFuente{"Type 1": t1, "CFF": cff} {
		p.pasos = &atomic.Int64{}
		length := func(name string) int {
			tr, _ := p.contorno(p.glifoNombre(name))
			return barLength(tr)
		}
		if a, b := length("A"), length("B"); a != -1 || b != 200 {
			t.Errorf("%s: %d and %d, want -1 and 200", kind, a, b)
		}
		// Once the document has spent its share, only those of a usual size.
		p.pasos.Store(maxPasosContornos)
		if b, notdef := length("B"), length(".notdef"); b != -1 || notdef != -1 {
			t.Errorf("%s, nothing left: %d, want -1", kind, b)
		}
	}
}

// A CFF does not give more work than its size: the ranges of an FDSelect do not go back, the FDs with the same subroutines share them,
// a DICT has a limited stack, and a CID that is not there is not looked for glyph by glyph.
func TestCFFBounded(t *testing.T) {
	p, err := leerCFF(cffFont{cid: true, fds: 3, fdSelect: "\x03\x00\x04" + "\x00\x00\x00" + "\x00\x02\x01" + "\x00\x00\x02" + "\x00\x03\x01" + "\x00\x04",
		subrs: []string{"return"}, glyphs: []string{"0", "endchar", "1", "endchar", "2", "endchar", "3", "endchar"}}.bytes())
	if err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprint(p.fdSel); s != "[0 0 2 1]" {
		t.Errorf("FDs %s, want [0 0 2 1]", s)
	}
	if &p.fdSubrs[0][0] != &p.fdSubrs[2][0] {
		t.Error("the subroutines are repeated")
	}
	if n := len(dicCFF(append(bytes.Repeat([]byte{139}, 1000), 5))[5]); n > 100 {
		t.Errorf("%d operands", n)
	}
	backwards := []string{"0", "endchar"}
	for cid := 60000; cid > 0; cid-- {
		backwards = append(backwards, strconv.Itoa(cid), "endchar")
	}
	if p, err = leerCFF(cffFont{cid: true, glyphs: backwards}.bytes()); err != nil {
		t.Fatal(err)
	}
	if g := p.glifoCID(59999); g != 2 {
		t.Errorf("CID 59999 is glyph %d, want 2", g)
	}
	start := time.Now()
	for i := range 1 << 18 {
		p.glifoCID(1<<16 + i)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("a quarter of a million missing CIDs take %v", d)
	}
}

// What is encrypted starts after the eexec that is a word of the program, and its first byte can be any but a space, a tab or an end of line.
func TestType1Eexec(t *testing.T) {
	for what, f := range map[string]type1Font{
		"first byte 00": {salt: "\xd9\x00\x00\x00"},
		"first byte 0C": {salt: "\xd5\x00\x00\x00"},
		"comment":       {clear: "% currentfile eexec\n"},
		"string":        {clear: "/Notice (\\(currentfile eexec (eexec) eexec ) def\n"},
		"procedure":     {clear: "/start {currentfile {eexec} eexec } def\n"},
	} {
		f.glyphs = []string{".notdef", "0 0 hsbw endchar", "A", "0 700 hsbw " + psBar(100)}
		p, err := leerType1(f.bytes())
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if tr, _ := p.contorno(p.glifoNombre("A")); barLength(tr) != 100 {
			t.Errorf("%s: %s", what, psPoints(tr))
		}
	}
}

// The encoding of a Type 1 program can be a literal array, or ISOLatin1Encoding, and its codes, numbers in any base. A string
// before it that never closes does not take it away.
func TestType1Encoding(t *testing.T) {
	glyphs := []string{".notdef", "0 0 hsbw endchar"}
	for i, n := range []string{"A", "odd", "minus", "hyphen", "quoteleft", "dotlessi", "Aacute", "macron"} {
		glyphs = append(glyphs, n, "0 700 hsbw "+psBar(100*(i+1)))
	}
	for _, c := range []struct {
		clear, encoding string
		want            map[int]int
	}{
		{"", "256 array\n0 1 255 {1 index exch /.notdef put} for\ndup 8#101 /A put\ndup 16#4a /odd put\ndup 67 /A put\nreadonly def", map[int]int{'A': 100, 'J': 200, 'C': 100}},
		{"", "[" + strings.Repeat("/.notdef ", 65) + "/A/odd /.notdef\n/minus] def", map[int]int{'A': 100, 'B': 200, 'C': -1, 'D': 300}},
		{"", "ISOLatin1Encoding def", map[int]int{'A': 100, 45: 300, 96: 500, 144: 600, 0xAD: 400, 0xAF: 800, 0xC1: 700}},
		{"/FullName (Test (Regular) def\n/Weight (Medium) def\n", "256 array\ndup 90 /odd put\nreadonly def", map[int]int{'Z': 200, 'A': -1}},
	} {
		f := pdfFont(t, "/Subtype /Type1 /FontDescriptor 6 0 R", "FontFile", type1Font{clear: c.clear, encoding: c.encoding, glyphs: glyphs}.bytes())
		for code, want := range c.want {
			if x := barLength(f.glifoDe(code).tr); x != want {
				t.Errorf("%.20q: code %d is %d, want %d", c.encoding, code, x, want)
			}
		}
	}
}

// A Type 1 program gives its own names to the procedures that store what it defines.
func TestType1Subrs(t *testing.T) {
	for _, names := range [][2]string{{"NP", "ND"}, {"|", "|-"}, {"noaccess put", "noaccess def"}, {"P", "D"}, {"readonly put", "D"}} {
		p := readType1(t, type1Font{put: names[0], nd: names[1], subrs: []string{"return", "100 0 rlineto return", "-100 0 rlineto return"},
			glyphs: []string{".notdef", "0 0 hsbw endchar", "A", "0 700 hsbw 0 0 rmoveto 1 callsubr 2 callsubr endchar"}})
		if tr, _ := p.contorno(p.glifoNombre("A")); barLength(tr) != 100 {
			t.Errorf("%s: %s", names, psPoints(tr))
		}
	}
}

// The predefined charsets of a CFF, Expert (1) and ExpertSubset (2), whose last glyph is the last one of the font here.
func TestCFFPredefinedCharsets(t *testing.T) {
	for i, want := range []map[string]int{{"space": 1, "onesuperior": 111, "Ydieresissmall": 165}, {"space": 1, "onesuperior": 64, "commainferior": 86}} {
		f := cffFont{charset: i + 1, glyphs: slices.Repeat([]string{"space", "endchar"}, 1+[]int{165, 86}[i])}
		p, err := leerCFF(f.bytes())
		if err != nil {
			t.Fatal(err)
		}
		for name, g := range want {
			if p.glifoNombre(name) != g {
				t.Errorf("charset %d: %s is glyph %d, want %d", i+1, name, p.glifoNombre(name), g)
			}
		}
	}
}

// The Encoding of a CFF gives the code of each glyph, whatever its name is; its supplement goes by names.
func TestCFFEncodingOfGlyphs(t *testing.T) {
	for _, names := range [][3]string{{"A", "A", "A"}, {".notdef", ".notdef", ".notdef"}, {"B", "C", "A"}} {
		f := cffFont{encoding: "\x80\x03ABC" + "\x01Z\x00\x22", glyphs: []string{".notdef", psBar(50)}}
		supplement := 50
		for i, n := range names {
			f.glyphs = append(f.glyphs, n, psBar(100*(i+1)))
			if n == "A" && supplement == 50 {
				supplement = 100 * (i + 1)
			}
		}
		font := pdfFont(t, "/Subtype /Type1 /FontDescriptor 6 0 R", "FontFile3", f.bytes())
		for code, want := range map[int]int{'A': 100, 'B': 200, 'C': 300, 'Z': supplement} {
			if x := barLength(font.glifoDe(code).tr); x != want && (x != -1 || want != 50) {
				t.Errorf("%s: code %c is %d, want %d", names, code, x, want)
			}
		}
	}
}

// The arithmetic, storage and conditional operators of Type 2 charstrings: each program leaves the 100 of a line.
func TestType2Operators(t *testing.T) {
	const top = " exch drop exch drop" // of the three left
	for _, s := range []string{"60 40 add", "160 60 sub", "50 2 mul", "200 2 div", "-100 neg", "-100 abs", "100 7 drop", "50 dup add", "7 100 exch drop",
		"100 3 put 7 4 put 3 get", "20 1 5 and 80 mul add", "20 1 0 and 80 add add", "20 0 5 or 80 mul add", "20 0 0 or 80 add add", "20 0 not 80 mul add",
		"20 7 not 80 add add", "20 3 3 eq 80 mul add", "20 3 4 eq 80 add add", "100 200 1 2 ifelse", "100 200 2 2 ifelse", "200 100 2 1 ifelse",
		"100 200 random 1 ifelse", "200 100 random 0 ifelse", "100 200 1 index" + top, "100 7 -1 index sub add", "200 100 300 3 1 roll" + top,
		"100 200 300 3 -1 roll" + top, "200 100 300 3 -2 roll" + top, "200 100 300 3 4 roll" + top} {
		p, err := leerCFF(cffFont{glyphs: []string{".notdef", "endchar", "A", "0 0 rmoveto " + s + " 0 rlineto endchar"}}.bytes())
		if err != nil {
			t.Fatal(err)
		}
		if got := glyphPoints(p, "A"); got != "| 0,0 100,0" {
			t.Errorf("%s: %s", s, got)
		}
	}
}
