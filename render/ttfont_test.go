package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"pugarte7pdf/pdf"
)

// fontObjects are the dictionary, the descriptor and the program of an embedded TrueType font whose dictionary is object n.
func fontObjects(n int, flags int, extra string, program []byte) [][2]string {
	return [][2]string{
		{fmt.Sprintf("<< /Type /Font /Subtype /TrueType /BaseFont /Test /FontDescriptor %d 0 R %s >>", n+1, extra), ""},
		{fmt.Sprintf("<< /Type /FontDescriptor /FontName /Test /Flags %d /FontFile2 %d 0 R >>", flags, n+2), ""},
		{fmt.Sprintf("/Filter /FlateDecode /Length1 %d", len(program)), deflated(program)},
	}
}

func liveHeap() int {
	runtime.GC()
	runtime.GC() // what a pool holds outlives the first one
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int(m.HeapAlloc)
}

// A font stream can go on with hundreds of megabytes of zeros after its last table.
func TestFontKeepsOnlyItsTables(t *testing.T) {
	const n = 3
	program := append(slices.Clone(goregular.TTF), make([]byte, 24<<20)...)
	objs := [][2]string{{"", " "}}
	for i := range n {
		objs = append(objs, fontObjects(5+3*i, 32, "/Encoding /WinAnsiEncoding", program)...)
	}
	d, _ := docOf(t, "", objs...)
	c := NuevasCaches()
	before := liveHeap()
	for i := range n {
		if f := c.fuente(d, pdf.Ref{N: 5 + 3*i}); f.sf == nil || f.susti {
			t.Fatal("the embedded font is not used")
		}
	}
	if used := liveHeap() - before; used > 4<<20 {
		t.Errorf("%d fonts of %d KB keep %d KB", n, len(goregular.TTF)>>10, used>>10)
	}
	runtime.KeepAlive(c)
}

// The fonts of a document count for the limit of the caches, and one that was let go is read again when it is needed.
func TestFontsLetGo(t *testing.T) {
	old := maxBytesPagina
	defer func() { maxBytesPagina = old }()
	const n = 20
	var fonts, text strings.Builder
	objs := [][2]string{{}}
	for i := range n {
		fmt.Fprintf(&fonts, "/F%d %d 0 R ", i, 5+3*i)
		objs = append(objs, fontObjects(5+3*i, 32, "/Encoding /WinAnsiEncoding", goregular.TTF)...)
	}
	for k := range 2 * n {
		fmt.Fprintf(&text, "BT /F%d 90 Tf %d %d Td (g%d) Tj ET\n", k%n, 200*(k%5), 20+110*(k/5), k%7)
	}
	objs[0][1] = text.String()
	draw := func(limit int) ([]byte, int) {
		maxBytesPagina = limit
		d, p := docOf(t, "/Font << "+fonts.String()+">>", objs...)
		c := NuevasCaches()
		b := DibujarPagina(d, p, 300, 300, c)
		return b, len(c.fuentes)
	}
	want, all := draw(1 << 30)
	got, kept := draw(4 * len(goregular.TTF))
	if all != n || kept > n/2 {
		t.Errorf("%d fonts kept without a limit and %d with one of four fonts", all, kept)
	}
	if !bytes.Equal(want, got) {
		t.Error("the page changes when fonts are let go")
	}
}

// be16 are those numbers as big-endian words.
func be16(v ...int) (b []byte) {
	for _, x := range v {
		b = binary.BigEndian.AppendUint16(b, uint16(x))
	}
	return b
}

// bar is the glyph of an upright bar, 700 high, from k*100 to k*100+100; extra are points more on its last corner.
func bar(k, extra int) []byte {
	x, h, n := 100*k, 700, 3+extra
	return slices.Concat(be16(1, x, 0, x+100, h, n, 0), bytes.Repeat([]byte{1}, n+1), be16(x, 0, 100), make([]byte, 2*extra+2), be16(0, h, 0, -h), make([]byte, 2*extra))
}

// glyphPiece is one piece of a composite glyph: its flags, its glyph and what follows.
func glyphPiece(flags, glyph int, rest ...int) []byte {
	return be16(append([]int{flags, glyph}, rest...)...)
}

func compositeGlyph(parts ...[]byte) []byte {
	g := be16(-1, 0, 0, 0, 0)
	for i, p := range parts {
		p = slices.Clone(p)
		if i+1 < len(parts) {
			p[1] |= 0x20
		}
		g = append(g, p...)
	}
	return g
}

// fontOf joins glyphs in a font of 1000 units per em, with every advance of 500 and no cmap.
func fontOf(glyphs ...[]byte) tablasTT {
	head, hhea, maxp := make([]byte, 54), make([]byte, 36), make([]byte, 32)
	copy(head[18:], be16(1000))
	head[51] = 1
	copy(hhea[34:], be16(len(glyphs)))
	copy(maxp, be16(1, 0, len(glyphs)))
	t := tablasTT{"head": head, "hhea": hhea, "maxp": maxp, "loca": be16(0, 0)}
	for _, g := range glyphs {
		margin := 0
		if len(g) > 4 {
			margin = int(binary.BigEndian.Uint16(g[2:]))
		}
		t["hmtx"] = append(t["hmtx"], be16(500, margin)...)
		t["glyf"] = append(t["glyf"], g...)
		t["loca"] = append(t["loca"], be16(len(t["glyf"])>>16, len(t["glyf"]))...)
	}
	return t
}

// bars is a font whose glyph k is the bar k.
func bars(n int) tablasTT {
	var g [][]byte
	for k := range n {
		g = append(g, bar(k, 0))
	}
	return fontOf(g...)
}

func (t tablasTT) with(name string, table []byte) tablasTT {
	r := tablasTT{}
	for k, v := range t {
		r[k] = v
	}
	if r[name] = table; table == nil {
		delete(r, name)
	}
	return r
}

type subtable struct {
	platform, encoding int
	b                  []byte
}

func cmapTable(subs ...subtable) []byte {
	b, at := be16(0, len(subs)), 4+8*len(subs)
	for _, s := range subs {
		b = append(b, be16(s.platform, s.encoding, 0, at)...)
		at += len(s.b)
	}
	for _, s := range subs {
		b = append(b, s.b...)
	}
	return b
}

// format0 and format4 are subtables that give those glyphs to consecutive codes, or to the codes of the map.
func format0(m map[int]int) []byte {
	b := append(be16(0, 262, 0), make([]byte, 256)...)
	for c, g := range m {
		b[6+c] = byte(g)
	}
	return b
}

func format4(m map[int]int) []byte {
	var codes []int
	for c := range m {
		codes = append(codes, c)
	}
	slices.Sort(codes)
	var deltas []int
	for _, c := range codes {
		deltas = append(deltas, m[c]-c)
	}
	n := len(codes) + 1
	return slices.Concat(be16(4, 16+8*n, 0, 2*n, 0, 0, 0), be16(codes...), be16(0xFFFF, 0), be16(codes...), be16(0xFFFF), be16(deltas...), be16(1), make([]byte, 2*n))
}

// post2 is a post table of version 2: names are the ones of the first glyphs, numbers of the Macintosh list or strings.
func post2(names ...any) []byte {
	b, own := append(be16(2, 0), make([]byte, 28)...), []byte{}
	b = append(b, be16(len(names))...)
	k := 258
	for _, n := range names {
		if s, ok := n.(string); ok {
			own = append(append(own, byte(len(s))), s...)
			b = append(b, be16(k)...)
			k++
		} else {
			b = append(b, be16(n.(int))...)
		}
	}
	return append(b, own...)
}

// barsDrawn tells what the font shows for each of the texts: the numbers of the bars there are, or -.
func barsDrawn(t *testing.T, program tablasTT, flags int, extra string, texts ...string) string {
	t.Helper()
	return barsWith(t, fontObjects(5, flags, extra, montarTT(program, 0)), texts...)
}

// barsWith is barsDrawn for the font that object 5 is, the first of those objects.
func barsWith(t *testing.T, font [][2]string, texts ...string) string {
	t.Helper()
	var c strings.Builder
	for i, s := range texts {
		fmt.Fprintf(&c, "BT /F 100 Tf 0 %d Td <%x> Tj ET\n", 900-80*i, s)
	}
	d, p := docOf(t, "/Font << /F 5 0 R >>", append([][2]string{{"", c.String()}}, font...)...)
	b := DibujarPagina(d, p, 1000, 1000, NuevasCaches())
	var out []string
	for i := range texts {
		var there []string
		for k := range 100 {
			if b[3*((999-(925-80*i))*1000+10*k+3)] < 128 {
				there = append(there, fmt.Sprint(k))
			}
		}
		out = append(out, strings.Join(append(there, "-")[:max(1, len(there))], "+"))
	}
	return strings.Join(out, " ")
}

// Fonts that golang.org/x/image/font/sfnt refuses, or reads in another way.
func TestTrueTypeReader(t *testing.T) {
	const winAnsi, xy = "/Encoding /WinAnsiEncoding", 3 // ARGS_ARE_WORDS and ARGS_ARE_XY_VALUES
	abc := cmapTable(subtable{3, 1, format4(map[int]int{'A': 1, 'B': 2, 'C': 3})})
	plain := bars(5).with("cmap", abc)
	names := plain.with("post", post2(0, 36, 37, 38)) // .notdef A B C
	big := bars(5).with("cmap", abc)
	copy(big["head"][18:], be16(16000))
	big["glyf"], big["hmtx"] = nil, nil
	for k := range 5 {
		x := 1600 * k
		big["glyf"] = append(big["glyf"], slices.Concat(be16(1, x, 0, x+1600, 11200, 3, 0), []byte{1, 1, 1, 1}, be16(x, 0, 1600, 0, 0, 11200, 0, -11200))...)
		big["hmtx"] = append(big["hmtx"], be16(8000, x)...)
	}
	var many [][]byte
	for range 100 {
		many = append(many, glyphPiece(xy, 1, 200, 0))
	}
	nested := [][]byte{bar(0, 0), bar(1, 0)}
	for k := range 9 {
		nested = append(nested, compositeGlyph(glyphPiece(xy, k+1, 0, 0)))
	}
	minusTwo := compositeGlyph(glyphPiece(xy, 1, 0, 0), glyphPiece(xy, 2, 100, 0))
	minusTwo[1] = 0xFE
	var lots [][]byte
	lotsNames := []any{0}
	for k := range 5000 {
		lots = append(lots, bar(k%4500/4499, 0))
		lotsNames = append(lotsNames, fmt.Sprint("n", k+1))
	}
	n := len(bar(0, 0))
	short := func(t tablasTT, offsets ...int) tablasTT {
		head := slices.Clone(t["head"])
		head[51] = 0
		for i := range offsets {
			offsets[i] /= 2
		}
		return t.with("head", head).with("loca", be16(offsets...))
	}
	swapped := slices.Concat(bar(0, 0), bar(3, 0), bar(2, 0), bar(1, 0))
	broken := format4(map[int]int{'A': 1, 'B': 2, 'C': 3})
	broken[6] = 0x80 // segCountX2
	for _, c := range []struct {
		name  string
		font  tablasTT
		extra string
		text  []string
		want  string
	}{
		{"plain", plain, winAnsi, []string{"A", "B", "C", "AB"}, "1 2 3 1+7"},
		{"16000 units per em", big, winAnsi, []string{"A", "B", "C", "AB"}, "1 2 3 1+7"},
		{"idDelta with idRangeOffset", plain.with("cmap", cmapTable(subtable{3, 1, be16(4, 38, 0, 4, 0, 0, 0, 'C', 0xFFFF, 0, 'A', 0xFFFF, 1, 1, 4, 0, 2, 1, 3)})), winAnsi, []string{"A", "B", "C"}, "3 2 4"},
		{"only (1,0), format 6", plain.with("cmap", cmapTable(subtable{1, 0, append(be16(6, 10+2*0x80, 0, 0x80, 0x80), append(make([]byte, 2*0xE), append(be16(2), append(make([]byte, 2*(0x69-0xF)), append(be16(3), make([]byte, 2*0x16)...)...)...)...)...)})), winAnsi, []string{"\xE9"}, "2"},
		{"no subtables, names in post", names.with("cmap", be16(0, 0)), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"only (3,2), names in post", names.with("cmap", cmapTable(subtable{3, 2, format4(map[int]int{0x8260: 1})})), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"broken (3,1), names in post", names.with("cmap", cmapTable(subtable{3, 1, broken})), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"glyph after the last one", plain.with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{'A': 1, 'B': 40})})), winAnsi, []string{"A", "B"}, "1 0"},
		{"part placed by points", fontOf(bar(0, 0), compositeGlyph(glyphPiece(xy, 2, 0, 0), glyphPiece(1, 4, 3, 0)), bar(1, 0), bar(3, 0), bar(4, 0)).with("cmap", abc), winAnsi, []string{"A"}, "1+2"},
		{"scaled offset", fontOf(bar(0, 0), compositeGlyph(glyphPiece(xy|8|0x800, 2, 200, 0, 1<<13)), bar(4, 0)).with("cmap", abc), winAnsi, []string{"A"}, "3"},
		{"100 parts", fontOf(bar(0, 0), bar(1, 0), compositeGlyph(many...)).with("cmap", abc), winAnsi, []string{"B"}, "3"},
		{"9 levels", fontOf(nested...).with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{'A': 10})})), winAnsi, []string{"A"}, "1"},
		{"glyph of 70 KB", fontOf(bar(0, 0), bar(1, 14000), bar(2, 0)).with("cmap", abc), winAnsi, []string{"A", "B"}, "1 2"},
		{"-2 contours", fontOf(bar(0, 0), bar(1, 0), bar(2, 0), minusTwo).with("cmap", abc), winAnsi, []string{"C"}, "1+3"},
		{"(3,0) before (3,1)", plain.with("cmap", cmapTable(subtable{3, 0, format4(map[int]int{'A': 4})}, subtable{3, 1, format4(map[int]int{'A': 1})})), winAnsi, []string{"A"}, "1"},
		{"(0,3) before (3,1)", plain.with("cmap", cmapTable(subtable{0, 3, format4(map[int]int{'A': 4})}, subtable{3, 1, format4(map[int]int{'A': 1})})), winAnsi, []string{"A"}, "1"},
		{"name of glyph 4500", fontOf(lots...).with("post", post2(lotsNames...)).with("cmap", cmapTable(subtable{1, 0, format0(map[int]int{'B': 1})})), "/Encoding << /Differences [65 /n4499] >>", []string{"A", "B"}, "1 0"},
		{"post with fewer glyphs", bars(8).with("post", post2(0, "foo", "bar", "baz")).with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{0x410: 1})})), "/Encoding << /Differences [65 /foo /bar /baz] >>", []string{"A", "B", "C"}, "1 2 3"},
		{"post with fewer glyphs, no cmap", bars(8).with("post", post2(0, 36, 37, 38)), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"short loca too long", short(bars(4).with("cmap", abc), 0, n, 2*n, 3*n, 4*n, 4*n, 4*n, 4*n, 4*n, 4*n, 4*n), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"short loca, bad entry", short(bars(4).with("cmap", abc), 99998, n, 2*n, 3*n, 4*n), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"short loca, out of order", short(bars(4).with("cmap", abc).with("glyf", swapped), 0, 3*n, 2*n, n, 4*n), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
		{"long loca, out of order", bars(4).with("cmap", abc).with("glyf", swapped).with("loca", be16(0, 0, 0, 3*n, 0, 2*n, 0, n, 0, 4*n)), winAnsi, []string{"A", "B", "C"}, "1 2 3"},
	} {
		if got := barsDrawn(t, c.font, 32, c.extra, c.text...); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// ISO 32000-1, 9.6.6.4: the code itself goes to the cmap when the font is symbolic or has no Encoding.
func TestGlyphsByCode(t *testing.T) {
	mac := subtable{1, 0, format0(map[int]int{'A': 1, 'B': 2, 'C': 3, '\'': 9, 0x8E: 7, 0xE9: 5})}
	unicode := subtable{3, 1, format4(map[int]int{'A': 1, 'B': 2, 'C': 3, '\'': 9, 0x8E: 2, 0xE9: 8, 0x17D: 6, 0x2019: 4})}
	symbols := subtable{3, 0, format4(map[int]int{0xF041: 4, 0xF042: 5, 0xF08E: 6, 0xF0E9: 7})}
	const winAnsi, differences = "/Encoding /WinAnsiEncoding", "/Encoding << /BaseEncoding /WinAnsiEncoding /Differences [65 /B /C /A] >>"
	for _, c := range []struct {
		name  string
		cmaps []subtable
		flags int
		extra string
		text  []string
		want  string
	}{
		{"no Encoding, nonsymbolic", []subtable{mac, unicode}, 32, "", []string{"A", "\x8E", "\xE9", "'"}, "1 7 5 9"},
		{"no Encoding, no flags", []subtable{mac, unicode}, 0, "", []string{"A", "\x8E", "\xE9", "'"}, "1 7 5 9"},
		{"no Encoding, symbolic", []subtable{mac, unicode}, 4, "", []string{"A", "\x8E", "\xE9", "'"}, "1 7 5 9"},
		{"no Encoding, (3,0)", []subtable{mac, symbols}, 32, "", []string{"A", "\x8E", "\xE9"}, "4 6 7"},
		{"no Encoding, only (3,1)", []subtable{unicode}, 0, "", []string{"A", "\x8E", "\xE9", "'"}, "1 2 8 9"},
		{"no Encoding, (1,0) with F000 added", []subtable{{1, 0, format4(map[int]int{0xF041: 4, 0xF08E: 6})}}, 4, "", []string{"A", "\x8E"}, "4 6"},
		{"symbolic with Differences, (1,0)", []subtable{mac}, 4, differences, []string{"A", "B", "C"}, "1 2 3"},
		{"symbolic with Differences, (1,0) and (3,1)", []subtable{mac, unicode}, 4, differences, []string{"A", "B", "C"}, "1 2 3"},
		{"symbolic with Differences, (1,0) and (3,0)", []subtable{mac, symbols}, 4, differences, []string{"A", "B"}, "4 5"},
		{"symbolic with WinAnsi, (1,0)", []subtable{mac}, 4, winAnsi, []string{"A", "\xE9"}, "1 5"},
		// The two entries say different things; mature readers take the encoding when there is a Unicode subtable to use it with.
		{"symbolic with WinAnsi, (1,0) and (3,1)", []subtable{mac, unicode}, 4, winAnsi, []string{"\x8E", "\xE9"}, "6 8"},
		{"both flags, Differences", []subtable{{3, 0, format4(map[int]int{'A': 1, 0xC7: 2})}}, 36, "/Encoding << /Differences [65 /Ccedilla] >>", []string{"A"}, "2"},
		{"nonsymbolic with Differences", []subtable{mac, unicode}, 32, differences, []string{"A", "B", "C"}, "2 3 1"},
	} {
		if got := barsDrawn(t, bars(10).with("cmap", cmapTable(c.cmaps...)), c.flags, c.extra, c.text...); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// ISO 32000-1, 9.6.6.4 and table 114: only two encodings count when they are named for a symbolic font, and what /Encoding does
// not say is for the encoding of the font itself, which with a lone (3,0) subtable is that one and not the names of its glyphs.
func TestBuiltInEncoding(t *testing.T) {
	mac := subtable{1, 0, format0(map[int]int{'A': 1, 'B': 2, '\'': 3})}
	unicode := subtable{3, 1, format4(map[int]int{'A': 1, 'B': 2, '\'': 4, 0x2019: 5})}
	both := bars(10).with("cmap", cmapTable(mac, unicode))
	symbols := bars(10).with("cmap", cmapTable(subtable{3, 0, format4(map[int]int{0xF041: 6, 0xF042: 7})})).with("post", post2(0, 36, 37)) // .notdef A B
	for _, c := range []struct {
		name  string
		font  tablasTT
		flags int
		extra string
		text  []string
		want  string
	}{
		{"symbolic with StandardEncoding", both, 4, "/Encoding /StandardEncoding", []string{"A", "'"}, "1 3"},
		{"symbolic with WinAnsiEncoding", both, 4, "/Encoding /WinAnsiEncoding", []string{"A", "'"}, "1 4"},
		{"no flags, no BaseEncoding", both, 0, "/Encoding << /Differences [65 /B] >>", []string{"A", "B", "'"}, "2 2 3"},
		{"nonsymbolic, no BaseEncoding", both, 32, "/Encoding << /Differences [65 /B] >>", []string{"A", "B", "'"}, "2 2 5"},
		{"only (3,0)", symbols, 32, "/Encoding /WinAnsiEncoding", []string{"A", "B"}, "6 7"},
		{"only (3,0), Differences", symbols, 32, "/Encoding << /BaseEncoding /WinAnsiEncoding /Differences [65 /B] >>", []string{"A", "B"}, "2 7"},
	} {
		if got := barsDrawn(t, c.font, c.flags, c.extra, c.text...); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// systemFont makes that font the only one of the system during the test.
func systemFont(t *testing.T, name string, font tablasTT) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.ttf")
	if err := os.WriteFile(path, montarTT(font, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &fuentesSis
	s.mu.Lock()
	old := s.ficheros
	s.ficheros = func() map[string]string { return map[string]string{name: path} }
	s.mu.Unlock()
	t.Cleanup(func() {
		s.mu.Lock()
		s.ficheros = old
		s.mu.Unlock()
	})
}

// A symbol font of the system stands in for the one of the same name that is not embedded: it only knows codes.
func TestSystemSymbolFont(t *testing.T) {
	systemFont(t, "testsymbols", bars(10).with("cmap", cmapTable(subtable{1, 0, format0(map[int]int{'A': 1, 0x9F: 2, 0xFC: 3})}, subtable{3, 0, format4(map[int]int{0xF041: 1, 0xF09F: 2, 0xF0FC: 3})})))
	for _, c := range []struct {
		name  string
		flags int
		extra string
	}{{"TestSymbols", 4, ""}, {"TestSymbols", 4, "/Encoding /WinAnsiEncoding"}, {"TestSymbols", 32, "/Encoding /WinAnsiEncoding"}, {"TestSymbols-Regular", 4, ""}} {
		dict := fmt.Sprintf("<< /Type /Font /Subtype /TrueType /BaseFont /%s /FontDescriptor << /Type /FontDescriptor /FontName /%[1]s /Flags %d >> %s >>", c.name, c.flags, c.extra)
		if got := barsWith(t, [][2]string{{dict, ""}}, "A", "\xFC"); got != "1 3" {
			t.Errorf("%s, flags %d %s: %s, want 1 3", c.name, c.flags, c.extra, got)
		}
	}
}

// The CIDs of a font that is not embedded and has no known collection are the glyphs of the font of the system of that name.
func TestSystemFontByGlyph(t *testing.T) {
	systemFont(t, "testsans", bars(10).with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{1: 7, 2: 8, 'A': 9})})))
	for _, kind := range []string{"CIDFontType0", "CIDFontType2"} {
		dict := "<< /Type /Font /Subtype /Type0 /BaseFont /TestSans /Encoding /Identity-H /DescendantFonts [<< /Type /Font /Subtype /" + kind + " /BaseFont /TestSans /DW 500 " +
			"/CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor << /Type /FontDescriptor /FontName /TestSans /Flags 4 >> >>] >>"
		if got := barsWith(t, [][2]string{{dict, ""}}, "\x00\x01", "\x00\x02"); got != "1 2" {
			t.Errorf("%s: %s, want 1 2", kind, got)
		}
	}
}

// Without /Widths, a font of the system that does not measure what Helvetica or Times do is set with its own advances, and what
// it lacks leaves a space.
func TestSystemFontWidths(t *testing.T) {
	systemFont(t, "testsans", bars(10).with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{'A': 1, 'B': 2})})))
	if got := barsWith(t, [][2]string{{"<< /Type /Font /Subtype /TrueType /BaseFont /TestSans /Encoding /WinAnsiEncoding >>", ""}}, "A", "AB", "ACB"); got != "1 1+7 1+12" {
		t.Errorf("%s, want 1 1+7 1+12", got)
	}
}

// The letter that a code of a symbolic font gives is the one that says its width: 0xE9 is an e acute, not the Oslash of StandardEncoding.
func TestSymbolicSubstituteWidths(t *testing.T) {
	d, _ := docOf(t, "", [2]string{"", " "}, [2]string{"<< /Type /Font /Subtype /TrueType /BaseFont /Nobody /FontDescriptor << /Type /FontDescriptor /Flags 4 >> >>", ""})
	f := leerFuente(d, d.Dic(pdf.Ref{N: 5}))
	if e, acute := f.ancho('e'), f.ancho(0xE9); e != 556 || acute != e {
		t.Errorf("e measures %v and e acute %v, not 556", e, acute)
	}
}

func TestStyleByName(t *testing.T) {
	for name, want := range map[string]string{"DejaVuSansMono": "courier", "MonotypeCorsiva": "arial", "AAAAAA+MonotypeCorsiva": "arial", "CourierNewPSMT": "courier"} {
		if got := estiloDe(name, 32).familia; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// A directory that gives loca fewer bytes than it has does not take the last glyphs away, unless another table is there.
func TestShortLoca(t *testing.T) {
	program := montarTT(bars(4).with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{'A': 1, 'B': 2, 'C': 3})})).with("prep", []byte{0, 0, 0, 0}), 0)
	entry := func(b []byte, name string) []byte { return b[bytes.Index(b, []byte(name)):][:16] }
	for _, less := range []int{0, 1, 4, 8} {
		b := slices.Clone(program)
		size := entry(b, "loca")[12:]
		binary.BigEndian.PutUint32(size, binary.BigEndian.Uint32(size)-uint32(less))
		if got := barsWith(t, fontObjects(5, 32, "/Encoding /WinAnsiEncoding", b), "A", "B", "C"); got != "1 2 3" {
			t.Errorf("%d bytes less: %s, want 1 2 3", less, got)
		}
	}
	b := slices.Clone(program)
	at := binary.BigEndian.Uint32(entry(b, "loca")[8:])
	binary.BigEndian.PutUint32(entry(b, "loca")[12:], 12)
	binary.BigEndian.PutUint32(entry(b, "prep")[8:], at+12)
	if got := barsWith(t, fontObjects(5, 32, "/Encoding /WinAnsiEncoding", b), "A", "B", "C"); got != "1 - -" {
		t.Errorf("another table in the middle: %s, want 1 - -", got)
	}
}

// OpenType allows 16 to 16384 units per em. A font that says otherwise is damaged: its letters could cover the page.
func TestUnitsPerEm(t *testing.T) {
	for units, want := range map[int]bool{0: false, 1: false, 15: false, 16: true, 16384: true, 16385: false, 40000: false} {
		font := bars(2)
		copy(font["head"][18:], be16(units))
		if f, _ := abrirTrueType(montarTT(font, 0), nil); (f != nil) != want {
			t.Errorf("%d units per em: used is %v", units, f != nil)
		}
	}
}

func TestCmapFormats(t *testing.T) {
	groups := be16(0, 2, 0, 'A', 0, 'B', 0, 1, 0, 'C', 0, 'C', 0, 3) // two groups: first code, last code, first glyph
	same := be16(0, 2, 0, 'A', 0, 'B', 0, 2, 0, 'C', 0, 'C', 0, 1)
	keys := make([]byte, 512)
	keys[2*0x81+1] = 8 // 81 is the high byte of two-byte codes, and uses the second range
	for _, c := range []struct {
		name string
		b    []byte
		want string
	}{
		// Ranges of low bytes: first code, how many, idDelta and distance to the glyphs.
		{"2", slices.Concat(be16(2, 0, 0), keys, be16('A', 3, 0, 10, 'A', 1, 0, 8), be16(1, 2, 3, 4)), "1 2 3 0"},
		{"4, out of order", be16(4, 40, 0, 6, 0, 0, 0, 'C', 'B', 0xFFFF, 0, 'C', 'A', 0xFFFF, 3-'C', 1-'A', 1, 0, 0, 0), "1 2 3 0"},
		{"8", slices.Concat(be16(8, 0, 0, 0, 0, 0), make([]byte, 8192), groups), "1 2 3 0"},
		{"10", be16(10, 0, 0, 0, 0, 0, 0, 'A', 0, 3, 1, 2, 3), "1 2 3 0"},
		{"13", slices.Concat(be16(13, 0, 0, 0, 0, 0), same), "2 2 1 0"},
	} {
		if got := barsDrawn(t, bars(5).with("cmap", cmapTable(subtable{3, 1, c.b})), 32, "/Encoding /WinAnsiEncoding", "A", "B", "C", "D"); got != c.want {
			t.Errorf("format %s: %s, want %s", c.name, got, c.want)
		}
	}
	two := slices.Concat(be16(2, 0, 0), keys, be16('A', 3, 0, 10, 'A', 1, 0, 8), be16(1, 2, 3, 4))
	if a, b := buscarCmap(two, 0x8141), buscarCmap(two, 0x4141); a != 4 || b != 0 {
		t.Errorf("format 2: 8141 gives %d, want 4; 4141 gives %d, want 0", a, b)
	}
}

// A glyph is moved to the left side bearing hmtx gives for it; when the list ends before, it is 0.
func TestMissingSideBearing(t *testing.T) {
	f := bars(5).with("cmap", cmapTable(subtable{3, 1, format4(map[int]int{'A': 1, 'B': 2, 'C': 3})}))
	hhea := slices.Clone(f["hhea"])
	hhea[35] = 1 // one long metric: the others share its advance
	for _, c := range []struct {
		name string
		font tablasTT
		want string
	}{
		{"no list", f.with("hhea", hhea).with("hmtx", be16(500, 0)), "0 0 0"},
		{"list of two", f.with("hhea", hhea).with("hmtx", be16(500, 0, 100, 400)), "1 4 0"},
		{"no hmtx", f.with("hmtx", nil), "1 2 3"},
		{"cut hmtx", f.with("hmtx", f["hmtx"][:6]), "1 2 3"},
	} {
		if got := barsDrawn(t, c.font, 32, "/Encoding /WinAnsiEncoding", "A", "B", "C"); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// The glyphs that run their programs share the control values, and what one of them writes there is not for the others.
func TestControlValuesShared(t *testing.T) {
	const n = 64
	// Function 0 takes a point to the height of value 0, which is 500. Every glyph takes its two upper points and clears the value.
	fpgm := append([]byte{0xB0, 0, 0x2C, 0x00, 0xB0, 0, 0x3E, 0x2D}, bytes.Repeat([]byte{0x18}, minMontadora)...)
	f := fuenteTT(fpgm, nil, []byte{0xB3, 3, 0, 2, 0, 0x2B, 0x2B, 0x30, 0xB1, 0, 0, 0x44}, n)
	f["cvt "] = append([]byte{1, 0xF4}, make([]byte, 2<<20)...)
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	h := f.montar(nil)
	runtime.ReadMemStats(&b)
	if h == nil {
		t.Fatal("its programs are not run")
	}
	if used := b.TotalAlloc - a.TotalAlloc; used > 32<<20 {
		t.Errorf("%d glyphs and %d KB of control values take %d MB", n, len(f["cvt "])>>10, used>>20)
	}
	for g := range n {
		z, _, err := puntosTT(h.datosGlifo(g), 1)
		if err != nil || z.act[2].y != 64*500 {
			t.Fatalf("glyph %d: %v %v", g, z.act, err)
		}
	}
}

// A small file can have many letters of tens of thousands of points: the outlines a font keeps count for the limit of the caches.
func TestGlyphOutlinesLetGo(t *testing.T) {
	old := maxBytesPagina
	defer func() { maxBytesPagina = old }()
	const n = 64
	glyphs := [][]byte{bar(0, 0), bar(0, 1000)}
	for k := range n {
		parts := make([][]byte, 20)
		for i := range parts {
			parts[i] = glyphPiece(3, 1, 100*(k%10), 0)
		}
		glyphs = append(glyphs, compositeGlyph(parts...))
	}
	codes, text := map[int]int{}, strings.Builder{}
	for k := range n {
		codes[' '+k] = 2 + k
		fmt.Fprintf(&text, "BT /F 90 Tf %d %d Td <%02x> Tj ET\n", 100*(k%8), 10+120*(k/8), ' '+k)
	}
	program := montarTT(fontOf(glyphs...).with("cmap", cmapTable(subtable{1, 0, format0(codes)})), 0)
	objs := append([][2]string{{"", text.String()}}, fontObjects(5, 4, "", program)...)
	draw := func(limit int) ([]byte, int) {
		maxBytesPagina = limit
		d, p := docOf(t, "/Font << /F 5 0 R >>", objs...)
		c := NuevasCaches()
		before := liveHeap()
		b := DibujarPagina(d, p, 200, 200, c)
		kept := liveHeap() - before
		runtime.KeepAlive(c)
		return b, kept
	}
	want, all := draw(1 << 30)
	got, kept := draw(4 << 20)
	if all < 16<<20 || kept > 6<<20 {
		t.Errorf("a font keeps %d KB of outlines without a limit and %d KB with one of 4 MB", all>>10, kept>>10)
	}
	if !bytes.Equal(want, got) {
		t.Error("the page changes when outlines are let go")
	}
}

// ISO 32000-1, 9.7.6.3: a CID without a glyph shows the one of CID 0.
func TestMissingCID(t *testing.T) {
	font := func(toGID string, more ...[2]string) [][2]string {
		return append([][2]string{
			{"<< /Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /Identity-H /DescendantFonts [6 0 R] >>", ""},
			{"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Test /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 7 0 R /DW 500 /CIDToGIDMap " + toGID + " >>", ""},
			{"<< /Type /FontDescriptor /FontName /Test /Flags 4 /FontFile2 8 0 R >>", ""},
			{"/Filter /FlateDecode", deflated(montarTT(bars(4), 0))},
		}, more...)
	}
	codes := []string{"\x00\x01", "\x00\x03", "\x00\x04", "\xFF\xFF", "\x00\x02"}
	if got := barsWith(t, font("/Identity"), codes...); got != "1 3 0 0 2" {
		t.Errorf("Identity: %s, want 1 3 0 0 2", got)
	}
	if got := barsWith(t, font("9 0 R", [2]string{"", string(be16(3, 2, 1, 9))}), codes...); got != "2 3 3 3 1" {
		t.Errorf("a map: %s, want 2 3 3 3 1", got)
	}
}

// The glyphs of a font that assembles them can all be the same bytes, and those that fail are kept as they come.
func TestAssembledGlyphsBounded(t *testing.T) {
	const n = 1000
	f := fuenteTT(bytes.Repeat([]byte{0x18}, minMontadora), nil, append([]byte{0x4F}, make([]byte, 16<<10)...), 1)
	one := len(f["glyf"])
	copy(f["maxp"][4:], be16(2*n))
	f["loca"] = nil
	for range n {
		f["loca"] = append(f["loca"], be16(0, 0, 0, one)...)
	}
	f["loca"] = append(f["loca"], be16(0, one)...)
	if h := f.montar(nil); len(h["glyf"]) > 4*one {
		t.Errorf("%d KB of glyphs become %d KB", one>>10, len(h["glyf"])>>10)
	}
}
