package render

import (
	"runtime"
	"strings"
	"sync"
	"testing"

	"pugarte7pdf/pdf"
)

// The fonts that bring the same stream read it once, all at the same time too, and none changes it for the others.
func TestSharedProgram(t *testing.T) {
	cff := cffFont{cid: true, glyphs: []string{"0", psBar(10), "5", psBar(50), "7", psBar(70)}}
	descriptor := "/FontDescriptor << /Type /FontDescriptor /Flags 4 /FontFile3 9 0 R >>"
	composite := func(subtype, more string) [2]string {
		return [2]string{"<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /DescendantFonts [<< /Subtype /" + subtype + " " + descriptor + " " + more + " >>] >>", ""}
	}
	simple := [2]string{"<< /Type /Font /Subtype /Type1 " + descriptor + " >>", ""}
	d, _ := docOf(t, "", [2]string{"", " "}, composite("CIDFontType0", ""), composite("CIDFontType2", "/CIDToGIDMap 10 0 R"), composite("CIDFontType0", ""), simple,
		[2]string{"/Subtype /CIDFontType0C", string(cff.bytes())}, [2]string{"", "\x00\x00\x00\x02\x00\x01"})
	fonts := make([]*Tipo, 4)
	var wg sync.WaitGroup
	for i := range fonts {
		wg.Go(func() { fonts[i] = leerFuente(d, d.Dic(pdf.Ref{N: 5 + i})) })
	}
	wg.Wait()
	for i, f := range fonts {
		if f.prog == nil || &f.prog.cs[0] != &fonts[0].prog.cs[0] {
			t.Errorf("font %d has read the program again", i)
		}
	}
	for code, want := range map[[2]int]int{{0, 5}: 50, {0, 7}: 70, {1, 1}: 70, {1, 2}: 50, {2, 5}: 50, {2, 7}: 70} {
		if got := barLength(fonts[code[0]].glifoDe(code[1]).tr); got != want {
			t.Errorf("font %d, code %d: a bar of %d, not %d", code[0], code[1], got, want)
		}
	}
	runtime.KeepAlive(d)
}

// What comes after the end of a program, compressed a thousand times, is not kept.
func TestProgramWithPadding(t *testing.T) {
	for file, program := range map[string][]byte{
		"FontFile":  type1Font{glyphs: []string{".notdef", "0 700 hsbw endchar", "A", "0 700 hsbw " + psRect(0, 0, 50, 0, 650, 700) + "closepath endchar"}}.bytes(),
		"FontFile3": cffFont{glyphs: []string{".notdef", "endchar", "A", psBar(50)}}.bytes(),
	} {
		padded := string(program) + strings.Repeat("\x00", 6<<20)
		d, _ := docOf(t, "", [2]string{"", " "}, [2]string{"<< /Type /Font /Subtype /Type1 /FontDescriptor << /" + file + " 6 0 R >> >>", ""},
			[2]string{"/Filter /FlateDecode", deflated([]byte(padded))})
		f := leerFuente(d, d.Dic(pdf.Ref{N: 5}))
		if f.prog == nil {
			t.Errorf("%s: not read", file)
		} else if f.prog.ocupa > 5<<20 || f.glifoDe('A').tr.Vacio() {
			t.Errorf("%s: %d bytes kept, A empty: %v", file, f.prog.ocupa, f.glifoDe('A').tr.Vacio())
		}
		d.Cerrar()
	}
}

// The names that are not in the resources all get the same font, made once.
func TestMissingFonts(t *testing.T) {
	d, _ := docOf(t, "", [2]string{"", " "})
	c := NuevasCaches()
	f := c.fuente(d, nil)
	if c.fuente(d, nil) != f || c.fuente(d, 7) != f {
		t.Error("made again")
	}
	if f.glifoDe('A').tr.Vacio() {
		t.Error("draws nothing")
	}
}
