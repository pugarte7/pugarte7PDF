package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// Font programs written by hand, to test their readers.

var type1Ops = map[string]string{"hstem": "\x01", "vstem": "\x03", "vmoveto": "\x04", "rlineto": "\x05", "hlineto": "\x06", "vlineto": "\x07",
	"rrcurveto": "\x08", "closepath": "\x09", "callsubr": "\x0a", "return": "\x0b", "hsbw": "\x0d", "endchar": "\x0e", "rmoveto": "\x15",
	"hmoveto": "\x16", "seac": "\x0c\x06", "sbw": "\x0c\x07", "div": "\x0c\x0c", "callothersubr": "\x0c\x10", "pop": "\x0c\x11",
	"setcurrentpoint": "\x0c\x21"}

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

// type1Font is a Type 1 program to be.
type type1Font struct {
	clear    string // what comes before /Encoding
	encoding string // the entry, up to its def; StandardEncoding if empty
	subrs    []string
	put      string   // what the font calls its noaccess put; NP if empty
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
	put := or(f.put, "NP")
	var p strings.Builder
	fmt.Fprintf(&p, "%sdup /Private 8 dict dup begin\n/RD {string currentfile exch readstring pop} executeonly def\n/ND {noaccess def} executeonly def\n"+
		"/%s {noaccess put} executeonly def\n/lenIV 4 def\n", or(f.salt, "\x80\x00\x00\x00"), put)
	entry := func(s string) string {
		b := cipher("\x00\x00\x00\x00"+string(psCharstring(type1Ops, s)), 4330)
		return fmt.Sprintf("%d RD %s", len(b), b)
	}
	if f.subrs != nil {
		fmt.Fprintf(&p, "/Subrs %d array\n", len(f.subrs))
		for i, s := range f.subrs {
			fmt.Fprintf(&p, "dup %d %s %s\n", i, entry(s), put)
		}
		p.WriteString("ND\n")
	}
	fmt.Fprintf(&p, "2 index /CharStrings %d dict dup begin\n", len(f.glyphs)/2)
	for i := 0; i < len(f.glyphs); i += 2 {
		fmt.Fprintf(&p, "/%s %s ND\n", f.glyphs[i], entry(f.glyphs[i+1]))
	}
	p.WriteString("end\nend\nreadonly put\nnoaccess put\ndup /FontName get exch definefont pop\nmark currentfile closefile\n")
	return []byte("%!PS-AdobeFont-1.0: Test 001.000\n" + f.clear + "11 dict begin\n/FontName /Test def\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/Encoding " +
		or(f.encoding, "StandardEncoding def") + "\ncurrentdict end\ncurrentfile eexec\n" + cipher(p.String(), 55665) +
		"\n" + strings.Repeat(strings.Repeat("0", 64)+"\n", 8) + "cleartomark\n")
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
			s = append(s, fmt.Sprintf("%g,%g", math.Round(tr.P[k]*1000), math.Round(tr.P[k+1]*1000)))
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
