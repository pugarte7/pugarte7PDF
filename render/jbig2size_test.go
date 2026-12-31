package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// jbig2Page is a black JBIG2 page of w by h pixels, and nothing else.
func jbig2Page(w, h int) string {
	b := []byte{0, 0, 0, 0, 48, 0, 1, 0, 0, 0, 19}
	b = binary.BigEndian.AppendUint32(b, uint32(w))
	b = binary.BigEndian.AppendUint32(b, uint32(h))
	return string(append(b, 0, 0, 0, 0, 0, 0, 0, 0, 4, 0, 0))
}

func drawJBIG2(t *testing.T, content, dict, data string, more ...[2]string) []byte {
	t.Helper()
	objs := append([][2]string{{"", content}, {"/Type /XObject /Subtype /Image " + dict, data}}, more...)
	d, p := docOf(t, "/XObject << /I 5 0 R >>", objs...)
	return DibujarPagina(d, p, 200, 200, NuevasCaches())
}

// What the JBIG2 page does not cover of its image is white, by every way of drawing it.
func TestJBIG2SmallerThanImage(t *testing.T) {
	defer func(a, b, c int) { minFilasBits, minVentana, minVentanaBits = a, b, c }(minFilasBits, minVentana, minVentanaBits)
	const w, h, black = 600, 500, 270
	stride := (w + 7) / 8
	for _, page := range [][2]int{{black, 230}, {w, 230}, {black, h}, {900, 230}, {w, h}} {
		raw := bytes.Repeat([]byte{0xFF}, stride*h)
		for y := range min(page[1], h) {
			for x := range min(page[0], w) {
				raw[y*stride+x/8] &^= 0x80 >> (x % 8)
			}
		}
		for _, cm := range []string{
			"1000 0 0 1000 0 0", "730 0 0 -610 80 900", "600 300 -300 600 350 50",
			// several times in a page, in part or whole
			"q 12000 0 0 10000 -4900 -4900 cm /I Do Q q 500 0 0 400 30 500 cm /I Do Q q 3000 0 0 2500 -900 -2300 cm /I Do Q 400 0 0 300 500 550",
		} {
			for _, dict := range []string{
				"/ColorSpace /DeviceGray", "/ColorSpace /DeviceGray /Decode [1 0]", "/ImageMask true", "/ColorSpace /DeviceGray /Mask [1 1]",
				"/ColorSpace /DeviceGray /SMask 6 0 R",
			} {
				for _, rows := range []int{1, 1 << 30} {
					for _, window := range []int{1000, 1 << 30} {
						minFilasBits, minVentana, minVentanaBits = rows, window, window
						draw := func(filter, data string) []byte {
							return drawJBIG2(t, "0.2 0.7 0.9 rg 0 0 1000 1000 re f 0.8 0.1 0.3 rg "+cm+" cm /I Do",
								fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 1 %s %s", w, h, dict, filter), data,
								[2]string{"/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceGray /BitsPerComponent 8", "\x40\xff\xff\x80"})
						}
						if !bytes.Equal(draw("", string(raw)), draw("/Filter /JBIG2Decode", jbig2Page(page[0], page[1]))) {
							t.Errorf("page %v, %s, %s, rows from %d, windows from %d: not as the same raw image", page, cm, dict, rows, window)
						}
					}
				}
			}
		}
	}
}

// /Width and /Height cost nothing to write: the image takes what its page does.
func TestJBIG2HugeImage(t *testing.T) {
	const side = 1 << 15
	size := fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 1 /Filter /JBIG2Decode ", side, side)
	for _, c := range []struct{ name, dict string }{
		{"image", "/ColorSpace /DeviceGray"},
		{"mask", "/ImageMask true"},
		{"three components", "/ColorSpace /DeviceRGB"},
		{"soft mask", "/ColorSpace /DeviceGray /SMask 6 0 R"},
	} {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		px := drawJBIG2(t, "0 1 0 rg 0 0 1000 1000 re f 0 g 1000 0 0 1000 0 0 cm /I Do", size+c.dict, jbig2Page(side/2, side/4),
			[2]string{"/Type /XObject /Subtype /Image /Width 2 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8", "\xff\xfe"})
		runtime.ReadMemStats(&b)
		if n := (b.TotalAlloc - a.TotalAlloc) >> 20; n > 60 {
			t.Errorf("%s: %d MB for a page of %d", c.name, n, side/2*(side/4)/8>>20)
		}
		out := byte(255)
		if strings.Contains(c.dict, "ImageMask") {
			out = 0 // the background is green
		}
		if in := px[3*(200*25+50)]; in != 0 {
			t.Errorf("%s: %d inside the page, want 0", c.name, in)
		}
		if v := px[3*(200*25+150)] | 1; v != out|1 { // the soft mask lets a little through
			t.Errorf("%s: %d beside the page, want %d", c.name, v, out)
		}
		if v := px[3*(200*150+50)]; v != out {
			t.Errorf("%s: %d below the page, want %d", c.name, v, out)
		}
	}
}
