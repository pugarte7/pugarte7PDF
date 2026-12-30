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

// The spaces that a JPX names by number, on the two entries of a palette. Red is 1 in bits.j2k.
func TestJPXEnumeratedSpaces(t *testing.T) {
	r, g, b := esCMYK{}.RGB([]float64{0, 1, 1, 0})
	inks := [3]int{int(255*r + 0.5), int(255*g + 0.5), int(255*b + 0.5)}
	red, black, white := [3]int{255, 0, 0}, [3]int{}, [3]int{255, 255, 255}
	for _, c := range []struct {
		space     byte
		name      string
		zero, one []byte
		want      [2][3]int
	}{
		{0, "bilevel", nil, nil, [2][3]int{white, black}},
		{15, "bilevel(2)", nil, nil, [2][3]int{black, white}},
		{1, "YCbCr(1)", []byte{235, 128, 128}, []byte{63, 102, 240}, [2][3]int{white, red}},
		{3, "YCbCr(2)", []byte{255, 128, 128}, []byte{76, 85, 255}, [2][3]int{white, red}},
		{4, "YCbCr(3)", []byte{235, 128, 128}, []byte{81, 90, 240}, [2][3]int{white, red}},
		{18, "sYCC", []byte{0, 128, 128}, []byte{76, 85, 255}, [2][3]int{black, red}},
		{11, "CMY", []byte{0, 0, 0}, []byte{0, 255, 255}, [2][3]int{white, red}},
		{12, "CMYK", []byte{0, 0, 0, 0}, []byte{0, 255, 255, 0}, [2][3]int{white, inks}},
		{13, "YCCK", []byte{255, 128, 128, 0}, []byte{76, 85, 255, 0}, [2][3]int{white, inks}},
		{14, "CIELab", []byte{255, 128, 96}, []byte{0, 128, 96}, [2][3]int{white, black}},
		{16, "sRGB", []byte{255, 255, 255}, []byte{255, 0, 0}, [2][3]int{white, red}},
	} {
		boxes := [][]byte{enumerated(c.space)}
		if n := byte(len(c.zero)); n > 0 {
			var channels []byte
			for i := range n {
				channels = append(channels, 0, 0, 1, i)
			}
			boxes = append(boxes, caja("pclr", append(append([]byte{0, 2, n, 7, 7, 7, 7}[:3+n], c.zero...), c.one...)...), caja("cmap", channels...))
		}
		px := drawOver(t, 52, [2]string{"/Width 52 /Height 40 /Filter /JPXDecode", string(jp2(fixture(t, "bits.j2k"), boxes...))})
		for i, x := range []int{7, 45} {
			if got := [3]int(testInts(px[3*x:][:3])); !pareceA(got, c.want[i]) {
				t.Errorf("%s: %d is %v, not %v", c.name, i, got, c.want[i])
			}
		}
	}
	const lab = "/ColorSpace [/Lab << /WhitePoint [0.9642 1 0.8249] /Range [%g %g %g %g] >>]"
	photoAs(t, "CIELab", fmt.Sprintf(lab, -128*170/255., 127*170/255., -96*200/255., 159*200/255.), [][]byte{enumerated(14)})
	photoAs(t, "CIELab with ranges", fmt.Sprintf(lab, -100*120/255., 155*120/255., -50*60/255., 205*60/255.), [][]byte{colr(1, 0, 0,
		0, 0, 0, 14, 0, 0, 0, 100, 0, 0, 0, 0, 0, 0, 0, 120, 0, 0, 0, 100, 0, 0, 0, 60, 0, 0, 0, 50, 0, 'D', '5', '0')})
}

// Of several spaces the one of highest precedence counts, and then the best approximation, 1; 0 is that nobody says (7.4.9).
func TestJPXColourPrecedence(t *testing.T) {
	of := func(space, precedence, approximation byte) []byte {
		return colr(1, precedence, approximation, 0, 0, 0, space)
	}
	const ycc, rgb = 18, 16
	for name, boxes := range map[string][][]byte{
		"precedence":             {of(ycc, 0, 1), of(rgb, 5, 2)},
		"negative precedence":    {of(ycc, 0xFF, 1), of(rgb, 0, 1)},
		"approximation":          {of(ycc, 0, 3), of(rgb, 0, 1)},
		"approximation not said": {of(ycc, 0, 0), of(rgb, 0, 2)},
		"all alike":              {of(rgb, 0, 0), of(ycc, 0, 0)},
		"unknown profile":        {of(ycc, 0, 1), colr(2, 9, 1, bytes.Repeat([]byte{7}, 200)...), of(rgb, 5, 1)},
	} {
		photoAs(t, name, "/ColorSpace /DeviceRGB", boxes)
	}
}
