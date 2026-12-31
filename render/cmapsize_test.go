package render

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// asked gives the memory that a function asks for, in MB.
func asked(f func()) int {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return int((b.TotalAlloc - a.TotalAlloc) >> 20)
}

// The maps of a font, a few hundred bytes each, that inflate to 32 MB: what a font can use of them is at the beginning.
func TestInflatedFontMaps(t *testing.T) {
	const fonts, size = 12, 32 << 20
	twice := "/Filter [/FlateDecode /FlateDecode] "
	for _, c := range []struct{ name, data, fill, font, descendant string }{
		{"CMap", "1 begincodespacerange <0000> <FFFF> endcodespacerange 1 begincidrange <0000> <FFFF> 1 endcidrange", " ", "/Encoding %d 0 R", ""},
		{"ToUnicode", "1 beginbfrange <0000> <FFFF> <0020> endbfrange", " ", "/Encoding /Identity-H /ToUnicode %d 0 R", ""},
		{"CIDToGIDMap", strings.Repeat("\x00\x24", 100), "\x00", "/Encoding /Identity-H", "/CIDToGIDMap %d 0 R"},
	} {
		draw := func(fill int) []byte {
			data := deflated([]byte(deflated([]byte(c.data + strings.Repeat(c.fill, fill)))))
			var list, text strings.Builder
			objs := [][2]string{{"", ""}}
			for i := range fonts {
				n := len(objs) + 4
				at := func(s string) string { return strings.Replace(s, "%d", fmt.Sprint(n+1), 1) }
				fmt.Fprintf(&list, "/F%d %d 0 R ", i, n)
				fmt.Fprintf(&text, "BT /F%d 80 Tf %d 500 Td <0021> Tj ET ", i, 80*i)
				objs = append(objs, [2]string{"<< /Type /Font /Subtype /Type0 /BaseFont /X " + at(c.font) + " /DescendantFonts [<< /Type /Font " +
					"/Subtype /CIDFontType2 /BaseFont /X /DW 700 " + at(c.descendant) + " >>] >>"}, [2]string{fmt.Sprintf("/N %d %s", i, twice), data})
			}
			objs[0][1] = text.String()
			d, p := docOf(t, "/Font << "+list.String()+">>", objs...)
			return DibujarPagina(d, p, 100, 100, NuevasCaches())
		}
		want := draw(0)
		var got []byte
		if mb := asked(func() { got = draw(size) }); mb > 200 {
			t.Errorf("%s: asked for %d MB", c.name, mb)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: drawn otherwise", c.name)
		}
	}
}

// The most usual range of all begins at the character 0, that no code shows.
func TestToUnicodeFromZero(t *testing.T) {
	draw := func(sections string) []byte {
		d, p := docOf(t, "/Font << /F 5 0 R >>", [2]string{"", "BT /F 300 Tf 50 400 Td <004100420061> Tj ET"},
			[2]string{"<< /Type /Font /Subtype /Type0 /BaseFont /Nonesuch /Encoding /Identity-H /ToUnicode 6 0 R " +
				"/DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Nonesuch /DW 700 >>] >>"},
			[2]string{"/Type /CMap", sections})
		return DibujarPagina(d, p, 100, 100, NuevasCaches())
	}
	want := draw("3 beginbfchar <0041> <0041> <0042> <0042> <0061> <0061> endbfchar")
	for _, s := range []string{"1 beginbfrange <0000> <FFFF> <0000> endbfrange", "1 beginbfrange <0000> <00FF> <0000> endbfrange",
		"2 beginbfrange <0000> <0000> <> <0001> <00FF> <0001> endbfrange", "1 beginbfrange <0040> <0061> [<> <0041> <0042>] <0061> <0061> <0061> endbfrange"} {
		if !bytes.Equal(draw(s), want) {
			t.Errorf("%s: other letters", s)
		}
	}
}

// Fonts that share a big CMap read it once, and a map with every code takes no more memory than its text.
func TestManyFontMaps(t *testing.T) {
	var big strings.Builder
	big.WriteString("1 begincodespacerange <0000> <FFFF> endcodespacerange 65536 begincidchar\n")
	for i := range 65536 {
		fmt.Fprintf(&big, "<%04X> %d\n", i, i*7919&0xFFFF)
	}
	shared := &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte(big.String())}
	d := &pdf.Doc{}
	for _, c := range []struct {
		name string
		font func() pdf.Dict
	}{
		{"shared CMap", func() pdf.Dict { return pdf.Dict{"Encoding": shared} }},
		{"ToUnicode", func() pdf.Dict {
			return pdf.Dict{"Encoding": pdf.Name("Identity-H"), "ToUnicode": &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("1 beginbfrange <0000> <FFFF> <0020> endbfrange")}}
		}},
	} {
		if mb := asked(func() {
			for range 40 {
				f := c.font()
				f["Subtype"], f["DescendantFonts"] = pdf.Name("Type0"), pdf.Array{pdf.Dict{"Subtype": pdf.Name("CIDFontType2")}}
				leerFuente(d, f)
			}
		}); mb > 30 {
			t.Errorf("%s: 40 fonts ask for %d MB", c.name, mb)
		}
	}
}

// Strings that are of no section, or too many for an entry, are not kept.
func TestLooseStrings(t *testing.T) {
	loose := strings.Repeat("<0>", 1<<20)
	for _, c := range []struct {
		name string
		read func()
	}{
		{"CMap", func() { (&cmap{}).leer([]byte(loose)) }},
		{"CMap range", func() { (&cmap{}).leer([]byte("1 begincidrange " + loose + " 7")) }},
		{"ToUnicode", func() { leerTextoAUnicode([]byte(loose), identidades()[0]) }},
	} {
		if mb := asked(c.read); mb > 30 {
			t.Errorf("%s: %d MB for a text of %d", c.name, mb, len(loose)>>20)
		}
	}
}
