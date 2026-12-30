package render

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"gopdf/pdf"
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
