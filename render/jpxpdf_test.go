package render

import (
	"bytes"
	"fmt"
	"testing"
)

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
