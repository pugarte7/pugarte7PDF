package render

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"

	"pugarte7pdf/pdf"
)

// embeddedCMap reads an embedded CMap with those sections.
func embeddedCMap(sections string, more pdf.Dict) *cmap {
	d := pdf.Dict{"Type": pdf.Name("CMap")}
	for k, v := range more {
		d[k] = v
	}
	return leerCMap(&pdf.Doc{}, &pdf.Stream{Dict: d, Raw: []byte(sections)}, 0)
}

// cids splits a string, in hexadecimal, into the CIDs of its codes.
func cids(c *cmap, text string) (got []int) {
	s, _ := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	for len(s) > 0 {
		cid, n := c.siguiente(s)
		got = append(got, cid)
		s = s[n:]
	}
	return got
}

// A code outside the codespace takes as many bytes as the codes of the range that it looks most like (9.7.6.3).
func TestPartialCodespace(t *testing.T) {
	const (
		one  = "<00> <7F> "
		two  = "<8140> <9FFC> "
		four = "<81308130> <FE39FE39> "
	)
	for _, c := range []struct {
		name, ranges, text string
		want               []int
	}{
		{"second byte", one + two, "41 8120 42 43", []int{1, 0, 2, 3}},
		{"first byte", one + two, "41 FF 42 43", []int{1, 0, 2, 3}},
		{"fourth byte", one + four, "41 8130 81 20 42", []int{1, 0, 2}},
		{"third byte", one + four, "41 8130 20 41 42", []int{1, 0, 2}},
		{"the longest match", one + two + four, "8130 2041 42", []int{0, 2}},
		{"the shortest codes of two", four + two + one, "8120 41", []int{0, 1}},
		{"no first byte, no one-byte codes", two + four, "4142 8141", []int{0, 9}},
		{"cut", one + two, "41 81", []int{1, 0}},
		{"cut, longer", one + four, "41 8130", []int{1, 0}},
		{"in order", "<8140> <9FFC> <00> <7F> ", "41 9FFC 7F", []int{1, 0, 0}},
	} {
		m := embeddedCMap("9 begincodespacerange "+c.ranges+"endcodespacerange 2 begincidrange <41> <5A> 1 <8141> <8142> 9 endcidrange", nil)
		if got := cids(m, c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: CIDs %v, want %v", c.name, got, c.want)
		}
	}
}

// Each letter does not look at every range.
func TestManyCodeRanges(t *testing.T) {
	const ranges, letters = 40000, 60000
	var b strings.Builder
	b.WriteString("1 begincodespacerange ")
	for i := range ranges {
		fmt.Fprintf(&b, "<%08X> <%08X>", 0x01000000+4*i, 0x01000001+4*i)
	}
	b.WriteString("<00000000> <000000FF> endcodespacerange 1 begincidrange <00000000> <000000FF> 0 endcidrange")
	c := embeddedCMap(b.String(), nil)
	text := strings.Repeat("\x00\x00\x00\x24", letters)
	start, sum := time.Now(), 0
	for i := 0; i < len(text); i += 4 {
		cid, _ := c.siguiente([]byte(text[i : i+4]))
		sum += cid
	}
	if d := time.Since(start); d > time.Second/2 || sum != 0x24*letters {
		t.Errorf("%d letters with %d ranges: %v, sum %d", letters, ranges, d, sum)
	}
}

// drawCodes draws a string, in hexadecimal, with an embedded TrueType font, that CMap and that CIDToGIDMap.
func drawCodes(t *testing.T, cmap, gids, text string) []byte {
	t.Helper()
	to := "/Identity"
	if gids != "" {
		to = "9 0 R"
	}
	d, p := docOf(t, "/Font << /F 5 0 R >>", [2]string{"", "BT /F 300 Tf 50 400 Td <" + text + "> Tj ET"},
		[2]string{"<< /Type /Font /Subtype /Type0 /BaseFont /X /Encoding 6 0 R /DescendantFonts [7 0 R] >>"},
		[2]string{"/Type /CMap /CMapName /P", cmap},
		[2]string{"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /X /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> " +
			"/DW 700 /FontDescriptor << /Type /FontDescriptor /FontName /X /Flags 4 /FontFile2 8 0 R >> /CIDToGIDMap " + to + " >>"},
		[2]string{fmt.Sprintf("/Length1 %d", len(goregular.TTF)), string(goregular.TTF)},
		[2]string{"/Type /Z", gids + "\x00"})
	return DibujarPagina(d, p, 100, 100, NuevasCaches())
}

// Where a code has no CID, or the font has no glyph for it, the notdef mappings of the CMap say which one to show (9.7.6.3).
func TestNotdefMappings(t *testing.T) {
	const cid = "1 begincodespacerange <00> <FF> endcodespacerange 1 begincidrange <41> <5A> 1 endcidrange "
	const notdef = "2 beginnotdefrange <00> <40> 7 <10> <1F> 9 endnotdefrange 2 beginnotdefchar <21> 5 <42> 6 endnotdefchar "
	parent := &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte(cid + notdef)}
	for _, c := range []struct {
		name     string
		sections string
		more     pdf.Dict
		text     string
		want     []int
	}{
		{"none", cid, nil, "41 21 5B", []int{1, 0, 0}},
		{"range and char", cid + notdef, nil, "00 40 10 1F 20 21 22 41 42 5B", []int{7, 7, 9, 9, 7, 5, 7, 1, 2, 0}},
		{"before the CIDs", notdef + cid, nil, "20 21 41", []int{7, 5, 1}},
		{"of another CMap", "1 begincidchar <22> 30 endcidchar 1 beginnotdefchar <23> 31 endnotdefchar", pdf.Dict{"UseCMap": parent},
			"20 21 22 23 41", []int{7, 5, 30, 31, 1}},
	} {
		if got := cids(embeddedCMap(c.sections, c.more), c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: CIDs %v, want %v", c.name, got, c.want)
		}
	}
	if got := cids(predefinedCMap("90ms-RKSJ-H"), "0A 20 41"); !slices.Equal(got, []int{231, 231, 264}) {
		t.Errorf("90ms-RKSJ-H: CIDs %v", got)
	}

	// The glyphs 36 and 37 of the font are two letters, and it has less than a thousand.
	direct := func(gid int) []byte {
		return drawCodes(t, fmt.Sprintf("1 begincodespacerange <00> <FF> endcodespacerange 1 begincidchar <41> %d endcidchar", gid), "", "4141")
	}
	const few = "1 begincodespacerange <00> <FF> endcodespacerange 2 begincidchar <41> 36 <42> 60000 endcidchar "
	for _, c := range []struct {
		name, cmap, gids, text string
		gid                    int
	}{
		{"no CID", few + "1 beginnotdefrange <20> <50> 37 endnotdefrange", "", "4344", 37},
		{"no glyph", few + "1 beginnotdefrange <20> <50> 37 endnotdefrange", "", "4242", 37},
		{"no glyph for the substitute", few + "1 beginnotdefrange <20> <50> 50000 endnotdefrange", "", "4243", 0},
		{"no glyph in CIDToGIDMap", few + "1 beginnotdefrange <20> <50> 2 endnotdefrange", "\x00\x00\x00\x00\x00\x25", "4241", 37},
		{"has a glyph", few + "1 beginnotdefrange <20> <50> 37 endnotdefrange", "", "4141", 36},
	} {
		if !slices.Equal(drawCodes(t, c.cmap, c.gids, c.text), direct(c.gid)) {
			t.Errorf("%s: not glyph %d", c.name, c.gid)
		}
	}
}

// Letters too small to show their shapes advance like the others: here, as the notdef mapping of codes whose glyph is missing.
func TestNotdefWidthOfTinyText(t *testing.T) {
	const cmap = "1 begincodespacerange <00> <FF> endcodespacerange 2 begincidchar <41> 60000 <42> 1 endcidchar 1 beginnotdefrange <00> <FF> 2 endnotdefrange"
	for _, size := range []int{1, 4} {
		d, p := docOf(t, "/Font << /F 5 0 R >>",
			[2]string{"", fmt.Sprintf("BT /F %d Tf 0 100 Td <%s> Tj /F 100 Tf <42> Tj ET", size, strings.Repeat("41", 200/size))},
			[2]string{"<< /Type /Font /Subtype /Type0 /BaseFont /X /Encoding 6 0 R /DescendantFonts [7 0 R] >>"},
			[2]string{"/Type /CMap /CMapName /P", cmap},
			[2]string{"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /X /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> " +
				"/DW 500 /W [2 [2000]] /FontDescriptor << /Type /FontDescriptor /FontName /X /Flags 4 /FontFile2 8 0 R >> >>"},
			[2]string{"/Filter /FlateDecode", deflated(montarTT(bars(3), 0))})
		b := DibujarPagina(d, p, 1000, 1000, NuevasCaches())
		if at := 3 * ((999-130)*1000 + 415); b[at] > 128 {
			t.Errorf("size %d: the letter after them is not in its place", size)
		}
	}
}

// The file says which CMap it goes on from, and some writers do not repeat it in the dictionary, as 9.7.5.4 asks.
func TestUseCMapInFile(t *testing.T) {
	const own = " usecmap 1 begincidchar <0041> 9 endcidchar"
	for _, c := range []struct {
		name, sections string
		more           pdf.Dict
		text           string
		want           []int
	}{
		{"Identity-H", "/Identity-H" + own, nil, "0041 0042", []int{9, 0x42}},
		{"90ms-RKSJ-H", "/90ms-RKSJ-H usecmap 1 begincidchar <42> 9 endcidchar", nil, "41 42 8140", []int{264, 9, 633}},
		{"the dictionary says another", "/90ms-RKSJ-H" + own, pdf.Dict{"UseCMap": pdf.Name("Identity-H")}, "0041 0042", []int{9, 0x42}},
		{"unknown", "/Other-H" + own, nil, "0041 0042", []int{9, 0}},
	} {
		if got := cids(embeddedCMap(c.sections, c.more), c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: CIDs %v, want %v", c.name, got, c.want)
		}
	}
}

// The writing mode is the one that the CMap itself says, 0 if it says none, whatever the one that it uses has (table 120).
func TestWModeNotInherited(t *testing.T) {
	const cid = "1 begincidchar <0041> 9 endcidchar"
	vertical := &pdf.Stream{Dict: pdf.Dict{"WMode": 1}, Raw: []byte("1 begincodespacerange <0000> <FFFF> endcodespacerange 1 begincidchar <0042> 7 endcidchar")}
	for _, c := range []struct {
		name, sections string
		more           pdf.Dict
		want           bool
	}{
		{"Identity-V", cid, pdf.Dict{"UseCMap": pdf.Name("Identity-V")}, false},
		{"UniJIS-UTF16-V", cid, pdf.Dict{"UseCMap": pdf.Name("UniJIS-UTF16-V")}, false},
		{"a stream", cid, pdf.Dict{"UseCMap": vertical}, false},
		{"Identity-V, 1 in the dictionary", cid, pdf.Dict{"UseCMap": pdf.Name("Identity-V"), "WMode": 1}, true},
		{"Identity-H, 1 in the file", "/WMode 1 def " + cid, pdf.Dict{"UseCMap": pdf.Name("Identity-H")}, true},
		{"none, 1 in the dictionary", cid, pdf.Dict{"WMode": 1}, true},
	} {
		m := embeddedCMap(c.sections, c.more)
		if m.vertical != c.want {
			t.Errorf("%s: vertical is %v", c.name, m.vertical)
		}
		if got := cids(m, "0041"); got[0] != 9 {
			t.Errorf("%s: CIDs %v", c.name, got)
		}
	}
}
