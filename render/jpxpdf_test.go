package render

import (
	"bytes"
	"fmt"
	"os"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// drawJPX draws an image of w x h samples with those entries in its dictionary, on a green page of side x side pixels.
func drawJPX(t *testing.T, w, h, side int, dict string, b []byte) []byte {
	t.Helper()
	return drawJPXWith(t, w, h, side, "0 1 0 rg 0 0 1000 1000 re f 1 0 0 rg", dict, b)
}

func drawJPXWith(t *testing.T, w, h, side int, before, dict string, b []byte) []byte {
	t.Helper()
	d, p := docOf(t, "/XObject << /I 5 0 R >>", [2]string{"", before + " 1000 0 0 1000 0 0 cm /I Do"},
		[2]string{fmt.Sprintf("/Subtype /Image /Filter /JPXDecode /Width %d /Height %d %s", w, h, dict), string(b)})
	return DibujarPagina(d, p, side, side, NuevasCaches())
}

func TestJPXDecodeEntryIsIgnored(t *testing.T) {
	b := leerPrueba(t, "lrcp.j2k")
	want := drawJPX(t, 83, 61, 83, "/ColorSpace /DeviceRGB", b)
	if !bytes.Equal(want, drawJPX(t, 83, 61, 83, "/ColorSpace /DeviceRGB /Decode [1 0 1 0 1 0]", b)) {
		t.Error("three components")
	}
	b = leerPrueba(t, "gris.j2k")
	const space = "/ColorSpace [/Indexed /DeviceGray 255 (%s)]"
	table := make([]byte, 256)
	for i := range table {
		table[i] = "0123456789abcdef"[i%16]
	}
	dict := fmt.Sprintf(space, table)
	if !bytes.Equal(drawJPX(t, 83, 61, 83, dict, b), drawJPX(t, 83, 61, 83, dict+" /Decode [255 0]", b)) {
		t.Error("indexed")
	}
}

// Indices have no mean: a reduced image takes the mean of their colours. stripes.j2k has two columns of 0 and two of 2.
func TestReducedJPXIndices(t *testing.T) {
	b := fixture(t, "stripes.j2k")
	boxed := jp2(b, caja("colr", 1, 0, 0, 0, 0, 0, 16), caja("pclr", 0, 3, 3, 7, 7, 7, 200, 0, 0, 0, 255, 0, 0, 0, 200),
		caja("cmap", 0, 0, 1, 0, 0, 0, 1, 1, 0, 0, 1, 2))
	for name, px := range map[string][]byte{
		"in the PDF": drawJPX(t, 64, 64, 8, "/ColorSpace [/Indexed /DeviceRGB 2 <c8000000ff000000c8>]", b),
		"in the JP2": drawJPX(t, 64, 64, 8, "", boxed),
	} {
		if v := [3]int{int(px[60]), int(px[61]), int(px[62])}; !pareceA(v, [3]int{100, 0, 100}) {
			t.Errorf("palette %s: %v", name, v)
		}
	}
}
