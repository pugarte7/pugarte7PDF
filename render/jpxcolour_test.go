package render

import (
	"bytes"
	"fmt"
	"testing"
)

func colr(method, precedence, approximation byte, data ...byte) []byte {
	return caja("colr", append([]byte{method, precedence, approximation}, data...)...)
}

func enumerated(space byte) []byte { return colr(1, 0, 0, 0, 0, 0, space) }

// photoAs draws foto.ppm, from a JP2 with those boxes, and the same samples in the colour space given. They have to be equal.
func photoAs(t *testing.T, name, space string, boxes [][]byte, more ...[2]string) {
	t.Helper()
	const size = "/Width 83 /Height 61 /BitsPerComponent 8 "
	photo := leerPrueba(t, "foto.ppm")
	for _, side := range []int{83, 30} {
		got := drawOver(t, side, [2]string{size + "/Filter /JPXDecode", string(jp2(leerPrueba(t, "lrcp.j2k"), boxes...))})
		want := drawOver(t, side, [2]string{size + space, string(photo[len(photo)-3*83*61:])}, more...)
		if n := far(got, want); n > 1 {
			t.Errorf("%s at %d: %d levels away", name, side, n)
		}
	}
}

func TestJPXProfile(t *testing.T) {
	icc := perfilRGB(1)
	for _, method := range []byte{2, 3} {
		photoAs(t, fmt.Sprint("method ", method), "/ColorSpace [/ICCBased 6 0 R]", [][]byte{colr(method, 0, 0, icc...)}, [2]string{"/N 3", string(icc)})
	}
	photoAs(t, "one that is not understood", "/ColorSpace /DeviceRGB", [][]byte{colr(2, 0, 0, bytes.Repeat([]byte{7}, 200)...)})
}

// The boxes of the header come in any order.
func TestJPXPaletteAfterItsMap(t *testing.T) {
	table := []byte{1, 0, 3, 7, 7, 7}
	for i := range 256 {
		table = append(table, byte(i), byte(255-i), 7)
	}
	colours, palette, channels := enumerated(16), caja("pclr", table...), caja("cmap", 0, 0, 1, 0, 0, 0, 1, 1, 0, 0, 1, 2)
	draw := func(boxes ...[]byte) []byte {
		return drawOver(t, 83, [2]string{"/Width 83 /Height 61 /Filter /JPXDecode", string(jp2(leerPrueba(t, "gris.j2k"), boxes...))})
	}
	want := draw(colours, palette, channels)
	if !bytes.Equal(draw(channels, palette, colours), want) {
		t.Error("the palette after its map is another")
	}
}
