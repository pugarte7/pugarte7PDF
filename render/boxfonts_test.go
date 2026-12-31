package render

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// Small embedded fonts whose glyphs are rectangles, to test how a code finds its glyph.

// boxGlyph is a glyph of rectangles {x0, y0, x1, y1}, in thousandths, 1000 wide.
type boxGlyph struct {
	name  string
	boxes [][4]int
}

func boxInt(v int) []byte {
	switch {
	case v >= -107 && v <= 107:
		return []byte{byte(v + 139)}
	case v >= 108 && v <= 1131:
		v -= 108
		return []byte{byte(247 + v>>8), byte(v)}
	}
	v = -v - 108
	return []byte{byte(251 + v>>8), byte(v)}
}

// boxCharstring moves, draws and closes each rectangle; the operators are the same in Type 1 and Type 2, but for the closepath.
func boxCharstring(g boxGlyph, type1 bool) (s []byte) {
	put := func(op byte, v ...int) {
		for _, x := range v {
			s = append(s, boxInt(x)...)
		}
		s = append(s, op)
	}
	x, y := 0, 0
	for _, b := range g.boxes {
		put(21, b[0]-x, b[1]-y)
		put(5, b[2]-b[0], 0)
		put(5, 0, b[3]-b[1])
		put(5, b[0]-b[2], 0)
		if type1 {
			s = append(s, 9)
		}
		x, y = b[0], b[3]
	}
	return append(s, 14)
}

// boxType1 is a Type 1 program with this built-in encoding.
func boxType1(enc map[int]string, glyphs ...boxGlyph) string {
	cipher := func(d []byte, r uint16) string {
		out := make([]byte, len(d))
		for i, c := range d {
			out[i] = c ^ byte(r>>8)
			r = (uint16(out[i])+r)*52845 + 22719
		}
		return string(out)
	}
	var clear, priv strings.Builder
	clear.WriteString("%!PS-AdobeFont-1.0: Box\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/Encoding 256 array\n")
	for c, n := range enc {
		fmt.Fprintf(&clear, "dup %d /%s put\n", c, n)
	}
	clear.WriteString("readonly def\ncurrentfile eexec\n")
	fmt.Fprintf(&priv, "\x80\x00\x00\x00dup /Private 8 dict dup begin\n/lenIV 4 def\n2 index /CharStrings %d dict dup begin\n", len(glyphs))
	for _, g := range glyphs {
		cs := cipher(append([]byte{0, 0, 0, 0, 139, 250, 124, 13}, boxCharstring(g, true)...), 4330) // 0 1000 hsbw
		fmt.Fprintf(&priv, "/%s %d RD %s ND\n", g.name, len(cs), cs)
	}
	priv.WriteString("end\nend\nreadonly put\n")
	return clear.String() + cipher([]byte(priv.String()), 55665) + "\ncleartomark\n"
}

// boxCFF is a bare CFF with StandardEncoding.
func boxCFF(glyphs ...boxGlyph) string {
	index := func(items ...[]byte) []byte {
		if len(items) == 0 {
			return []byte{0, 0}
		}
		out := []byte{byte(len(items) >> 8), byte(len(items)), 2}
		at := 1
		var data []byte
		for _, it := range append(items, nil) {
			out = append(out, byte(at>>8), byte(at))
			at += len(it)
			data = append(data, it...)
		}
		return append(out, data...)
	}
	long := func(v int) []byte { return []byte{29, 0, 0, byte(v >> 8), byte(v)} }
	var names, css [][]byte
	charset := []byte{0}
	for i, g := range glyphs {
		css = append(css, boxCharstring(g, false))
		if i > 0 {
			sid := 390 + len(names) + 1 // the 391 standard strings, then these
			charset = append(charset, byte(sid>>8), byte(sid))
			names = append(names, []byte(g.name))
		}
	}
	// defaultWidthX 1000
	private := append(append([]byte{}, boxInt(1000)...), 20)
	build := func(chars, set, priv int) []byte {
		top := append(append(long(set), 15), append(long(chars), 17)...)
		top = append(append(append(top, long(len(private))...), long(priv)...), 18)
		out := append([]byte{1, 0, 4, 2}, index([]byte("Box"))...)
		out = append(out, index(top)...)
		return append(append(out, index(names...)...), index()...)
	}
	n := len(build(0, 0, 0))
	set := n
	chars := set + len(charset)
	all := index(css...)
	out := append(build(chars, set, chars+len(all)), charset...)
	return string(append(append(out, all...), private...))
}

// boxCmap is a subtable of a cmap: platform, encoding and the glyph of each code.
type boxCmap struct {
	platform, encoding int
	codes              map[int]int
}

// boxTrueType is a TrueType font, with names in post if named.
func boxTrueType(named bool, cmaps []boxCmap, glyphs ...boxGlyph) string {
	be := binary.BigEndian
	u16 := func(b []byte, v ...int) []byte {
		for _, x := range v {
			b = be.AppendUint16(b, uint16(x))
		}
		return b
	}
	var glyf, hmtx, idx, names []byte
	loca := be.AppendUint32(nil, 0)
	for i, g := range glyphs {
		if len(g.boxes) > 0 {
			x0, y0, x1, y1 := g.boxes[0][0], g.boxes[0][1], g.boxes[0][2], g.boxes[0][3]
			var ends, xs, ys, flags []byte
			px, py := 0, 0
			for k, b := range g.boxes {
				x0, y0, x1, y1 = min(x0, b[0]), min(y0, b[1]), max(x1, b[2]), max(y1, b[3])
				ends = u16(ends, 4*k+3)
				for _, p := range [][2]int{{b[0], b[1]}, {b[0], b[3]}, {b[2], b[3]}, {b[2], b[1]}} {
					xs, ys, flags = u16(xs, p[0]-px), u16(ys, p[1]-py), append(flags, 1)
					px, py = p[0], p[1]
				}
			}
			d := append(u16(u16(nil, len(g.boxes), x0, y0, x1, y1), 0)[:10], ends...)
			d = append(append(append(u16(d, 0), flags...), xs...), ys...)
			glyf = append(glyf, d...)
			glyf = append(glyf, make([]byte, -len(glyf)&3)...)
			hmtx = u16(hmtx, 1000, x0)
		} else {
			hmtx = u16(hmtx, 1000, 0)
		}
		loca = be.AppendUint32(loca, uint32(len(glyf)))
		idx = u16(idx, 258+i)
		names = append(append(names, byte(len(g.name))), g.name...)
	}
	cmap := u16(nil, 0, len(cmaps))
	var subs []byte
	for _, c := range cmaps {
		cmap = be.AppendUint32(u16(cmap, c.platform, c.encoding), uint32(4+8*len(cmaps)+len(subs)))
		var codes []int
		for k := range c.codes {
			codes = append(codes, k)
		}
		sort.Ints(codes)
		n := len(codes) + 1
		var end, start, delta []byte
		for _, k := range codes {
			end, start, delta = u16(end, k), u16(start, k), u16(delta, c.codes[k]-k)
		}
		s := u16(nil, 4, 16+8*n, 0, 2*n, 0, 0, 0)
		s = append(u16(append(s, end...), 0xFFFF, 0), u16(start, 0xFFFF)...)
		subs = append(append(append(subs, s...), u16(delta, 1)...), make([]byte, 2*n)...)
	}
	head := make([]byte, 54)
	be.PutUint32(head, 0x10000)
	be.PutUint32(head[12:], 0x5F0F3CF5)
	be.PutUint16(head[18:], 1000)
	be.PutUint16(head[50:], 1)
	hhea := make([]byte, 36)
	be.PutUint32(hhea, 0x10000)
	be.PutUint16(hhea[34:], uint16(len(glyphs)))
	maxp := make([]byte, 32)
	be.PutUint32(maxp, 0x10000)
	be.PutUint16(maxp[4:], uint16(len(glyphs)))
	post := make([]byte, 32)
	be.PutUint32(post, 0x30000)
	if named {
		be.PutUint32(post, 0x20000)
		post = append(append(u16(post, len(glyphs)), idx...), names...)
	}
	return string(montarTT(tablasTT{"glyf": glyf, "loca": loca, "head": head, "hhea": hhea, "hmtx": hmtx, "maxp": maxp,
		"cmap": append(cmap, subs...), "post": post}, 0))
}

// boxFont is a font dictionary to be: its subtype, the key of its program, the rest of its entries and of its descriptor. All
// widths are 1000 if the entries have no /Widths.
type boxFont struct {
	subtype, key, entries, descriptor, program string
}

// boxDoc is a page of 1000 x 1000 that shows content with those fonts, F1, F2...: objects 5, 6 and 7, 8, 9 and 10, and so on.
func boxDoc(t *testing.T, content string, fonts ...boxFont) (*pdf.Doc, *pdf.Pagina) {
	t.Helper()
	objs := [][2]string{{"", content}}
	res := "/Font <<"
	for i, f := range fonts {
		n := 5 + 3*i
		res += fmt.Sprintf(" /F%d %d 0 R", i+1, n)
		sub := ""
		if f.key == "FontFile3" {
			sub = "/Subtype /Type1C"
		}
		if !strings.Contains(f.entries, "/Widths") {
			f.entries += " /FirstChar 0 /LastChar 255 /Widths [" + strings.Repeat("1000 ", 256) + "]"
		}
		objs = append(objs,
			[2]string{fmt.Sprintf("<< /Type /Font /Subtype /%s /BaseFont /Box /FontDescriptor %d 0 R %s >>", f.subtype, n+1, f.entries)},
			[2]string{fmt.Sprintf("<< /Type /FontDescriptor /FontName /Box /%s %d 0 R %s >>", f.key, n+2, f.descriptor)},
			[2]string{sub, f.program})
	}
	return docOf(t, res+" >>", objs...)
}

// boxPage draws a page of 1000 x 1000 points at 100 x 100 pixels and gives the colour of a point of it, in points.
func boxPage(t *testing.T, d *pdf.Doc, p *pdf.Pagina) func(x, y int) [3]int {
	t.Helper()
	b := DibujarPagina(d, p, 100, 100, NuevasCaches())
	return func(x, y int) [3]int {
		i := 3 * ((999-y)/10*100 + x/10)
		return [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}
	}
}
