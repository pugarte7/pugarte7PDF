package render

import (
	"bytes"
	"encoding/binary"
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

// A JPX has no colour space for tints: they are stored as grey, where 0 is black, and it is /Decode that turns them over. Real files
// need it, and every reader does it.
func TestJPXDecodeOfTints(t *testing.T) {
	b := leerPrueba(t, "gris.j2k")
	const space = "/ColorSpace [%s /DeviceCMYK << /FunctionType 2 /Domain [0 1] /C0 [%s] /C1 [%s] /N 1 >>] %s"
	for _, name := range []string{"/Separation /Spot", "/DeviceN [/Spot]"} {
		for _, side := range []int{83, 20} {
			got := drawJPX(t, 83, 61, side, fmt.Sprintf(space, name, "0 0 0 0", ".8 .2 0 0", "/Decode [1 0]"), b)
			want := drawJPX(t, 83, 61, side, fmt.Sprintf(space, name, ".8 .2 0 0", "0 0 0 0", ""), b)
			if n := far(got, want); n > 1 {
				t.Errorf("%s at %d: %d", name, side, n)
			}
		}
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

// How much an image is reduced depends on the samples it has, which can be fewer than its size says: here one every 2 x 2.
func TestReducedJPXOfFewerSamples(t *testing.T) {
	b := leerPrueba(t, "gris.j2k")
	half := bytes.Clone(b)
	for _, i := range []int{8, 12, 24, 28} { // image and tile
		binary.BigEndian.PutUint32(half[i:], 2*binary.BigEndian.Uint32(half[i:]))
	}
	half[43], half[44] = 2, 2
	for _, side := range []int{20, 41} {
		want, got := drawJPX(t, 83, 61, side, "/ColorSpace /DeviceGray", b), drawJPX(t, 166, 122, side, "/ColorSpace /DeviceGray", half)
		if n := far(want, got); n > 1 {
			t.Errorf("at %d: %d", side, n)
		}
	}
}

// One channel of one bit is as good for a stencil as the same bits in any other filter (7.4.9), and there /Decode counts.
// bits.j2k: x/5 + y/7 is a multiple of 3, or x > 40.
func TestJPXStencil(t *testing.T) {
	const w, h = 52, 40
	b := fixture(t, "bits.j2k")
	bits := make([]byte, h*7)
	for y := range h {
		for x := range w {
			if (x/5+y/7)%3 == 0 || x > 40 {
				bits[7*y+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	const size = " /Subtype /Image /Width 52 /Height 40 /BitsPerComponent 1 /ImageMask true"
	for _, decode := range []string{"", " /Decode [1 0]"} {
		for _, side := range []int{120, 52, 20} {
			for name, content := range map[string]string{
				"alone":   "1 0 0 rg 1000 0 0 1000 0 0 cm /M Do",
				"as mask": "1000 0 0 1000 0 0 cm /I Do",
				"turned":  "1 0 0 rg 500 400 -400 500 450 50 cm /M Do",
			} {
				draw := func(filter, data string) []byte {
					d, p := docOf(t, "/XObject << /I 5 0 R /M 6 0 R >>", [2]string{"", content},
						[2]string{"/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /Mask 6 0 R", "\x40"},
						[2]string{filter + size + decode, data})
					return DibujarPagina(d, p, side, side, NuevasCaches())
				}
				if !bytes.Equal(draw("/Filter /JPXDecode", string(b)), draw("", string(bits))) {
					t.Errorf("%s%s at %d", name, decode, side)
				}
			}
		}
	}
}

// far: the greatest difference between two drawings.
func far(a, b []byte) (n int) {
	for i, v := range a {
		n = max(n, int(v)-int(b[i]), int(b[i])-int(v))
	}
	return
}

// drawOver draws an image that fills the page, with the objects that come behind it, over green.
func drawOver(t *testing.T, side int, image [2]string, more ...[2]string) []byte {
	t.Helper()
	d, p := docOf(t, "/XObject << /I 5 0 R >>", append([][2]string{{"", "0 1 0 rg 0 0 1000 1000 re f 1000 0 0 1000 0 0 cm /I Do"},
		{"/Subtype /Image " + image[0], image[1]}}, more...)...)
	return DibujarPagina(d, p, side, side, NuevasCaches())
}

// The colours of a colour key are those of the data, with all their bits, and none has a mean (8.9.6.4).
func TestJPXColourKey(t *testing.T) {
	var grey []byte
	for y := range 48 {
		for x := range 64 { // as grey16.j2k
			grey = binary.BigEndian.AppendUint16(grey, uint16(1000*x+7*y))
		}
	}
	photo := leerPrueba(t, "foto.ppm")
	for _, c := range []struct {
		name, dict string
		data       []byte
	}{
		{"grey16.j2k", "/Width 64 /Height 48 /BitsPerComponent 16 /ColorSpace /DeviceGray /Mask [20000 40000]", grey},
		{"../../jpx/testdata/lrcp.j2k", "/Width 83 /Height 61 /BitsPerComponent 8 /ColorSpace /DeviceRGB /Mask [90 255 0 255 0 140]", photo[len(photo)-3*83*61:]},
	} {
		for _, side := range []int{200, 64, 14} {
			got := drawOver(t, side, [2]string{c.dict + " /Filter /JPXDecode", string(fixture(t, c.name))})
			if n := far(got, drawOver(t, side, [2]string{c.dict, string(c.data)})); n > 1 {
				t.Errorf("%s at %d: %d levels away", c.name, side, n)
			}
		}
	}
}

// What is under the transparent parts of an image does not show when it is reduced, wherever its opacity comes from.
// rgba.j2k has stripes of 32 columns, one transparent black and the next one opaque red.
func TestReducedJPXOpacity(t *testing.T) {
	var colour, opacity []byte
	for i := range 192 * 192 {
		v := byte(0)
		if (i%192+5)/32%2 == 1 {
			v = 255
		}
		colour, opacity = append(colour, v, 0, 0), append(opacity, v)
	}
	boxed := jp2(fixture(t, "rgba.j2k"), caja("colr", 1, 0, 0, 0, 0, 0, 16),
		caja("cdef", 0, 4, 0, 0, 0, 0, 0, 1, 0, 1, 0, 0, 0, 2, 0, 2, 0, 0, 0, 3, 0, 3, 0, 1, 0, 0))
	const dict = "/Width 192 /Height 192 /BitsPerComponent 8 "
	for _, side := range []int{170, 30, 10} {
		want := drawOver(t, side, [2]string{dict + "/ColorSpace /DeviceRGB /SMask 6 0 R", string(colour)},
			[2]string{"/Subtype /Image /ColorSpace /DeviceGray " + dict, string(opacity)})
		got := drawOver(t, side, [2]string{dict + "/SMaskInData 1 /Filter /JPXDecode", string(boxed)})
		if n := far(got, want); n > 1 {
			t.Errorf("at %d: %d levels away", side, n)
		}
	}
}

// The first change of progression in a tile replaces those of the whole image, it does not come after them. In poc.j2k the packets go
// by component, which only the tile says.
func TestJPXProgressionOfATile(t *testing.T) {
	px := drawOver(t, 32, [2]string{"/Width 32 /Height 32 /Filter /JPXDecode /ColorSpace /DeviceRGB", string(fixture(t, "poc.j2k"))})
	for y := range 32 {
		for x := range 32 {
			if got, want := [3]int(testInts(px[3*(32*y+x):][:3])), [3]int{8 * x, 8 * y, x * y / 4}; !pareceA(got, want) {
				t.Fatalf("%d,%d is %v, not %v", x, y, got, want)
			}
		}
	}
}
