package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"strings"
	"testing"
)

// repeatSide: samples on each side of the images of these tests.
const repeatSide = 1000

// repeatKinds gives the dictionary entries and the data of images of several kinds. Object 6 is a soft mask.
func repeatKinds() map[string][2]string {
	const n = repeatSide
	photo := image.NewRGBA(image.Rect(0, 0, n, n))
	var rgb, gray, bits, cmyk bytes.Buffer
	for y := range n {
		for x := range n {
			r, g, b := byte(x/4), byte(y/4), byte((x^y)/4)
			photo.Set(x, y, color.RGBA{r, g, b, 255})
			rgb.Write([]byte{r, g, b})
			gray.WriteByte(r)
			cmyk.Write([]byte{r, g, b, 9})
			if x%8 == 0 {
				bits.WriteByte(b)
			}
		}
	}
	var dct bytes.Buffer
	jpeg.Encode(&dct, photo, nil)
	const flate = "/Filter /FlateDecode /BitsPerComponent 8 /ColorSpace "
	return map[string][2]string{
		"RGB":     {flate + "/DeviceRGB", deflated(rgb.Bytes())},
		"masked":  {flate + "/DeviceRGB /SMask 6 0 R", deflated(rgb.Bytes())},
		"gray":    {flate + "/DeviceGray /SMask 6 0 R /Decode [1 0]", deflated(gray.Bytes())},
		"CMYK":    {flate + "/DeviceCMYK", deflated(cmyk.Bytes())},
		"palette": {flate + "[/Indexed /DeviceRGB 1 <ff0000ffff00>]", deflated(gray.Bytes())},
		"1 bit":   {"/Filter /FlateDecode /BitsPerComponent 1 /ColorSpace /DeviceGray", deflated(bits.Bytes())},
		"stencil": {"/Filter /ASCIIHexDecode /ImageMask true", fmt.Sprintf("%x>", bits.Bytes())},
		"cut":     {"/BitsPerComponent 8 /ColorSpace /DeviceRGB", rgb.String()[:2*n*n]},
		"JPEG":    {"/Filter /DCTDecode /BitsPerComponent 8 /ColorSpace /DeviceRGB", dct.String()},
	}
}

func repeatObjects(contents string, kind [2]string) [][2]string {
	dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d ", repeatSide, repeatSide)
	mask := strings.Repeat(strings.Repeat("\x40\xc0", repeatSide/4)+strings.Repeat("\xff\x00", repeatSide/4), repeatSide)
	return [][2]string{
		{"", contents},
		{dict + kind[0], kind[1]},
		{dict + "/Filter /FlateDecode /BitsPerComponent 8 /ColorSpace /DeviceGray", deflated([]byte(mask))},
	}
}

// An image drawn in many places is read twice at most: then its samples are kept, and each place only reduces them.
func TestRepeatedImageMemory(t *testing.T) {
	kinds := repeatKinds()
	for _, kind := range []string{"RGB", "masked"} {
		var contents strings.Builder
		for i := range 20 {
			fmt.Fprintf(&contents, "q 200 0 0 200 %.2f %.2f cm /I Do Q\n", 10+40.13*float64(i), 10+40.29*float64(i))
		}
		d, p := docOf(t, "/XObject << /I 5 0 R >>", repeatObjects(contents.String(), kinds[kind])...)
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		DibujarPagina(d, p, 1000, 1000, NuevasCaches())
		runtime.ReadMemStats(&b)
		if used := int(b.TotalAlloc-a.TotalAlloc) >> 20; used > 90 {
			t.Errorf("%s: %d MB", kind, used)
		}
		d.Cerrar()
	}
}

// The kept samples give the same picture as reading them again.
func TestRepeatedImageLooksTheSame(t *testing.T) {
	const last = "q 401.3 0 0 390.2 520.4 515.7 cm /I Do Q"
	for name, kind := range repeatKinds() {
		for _, others := range []string{"300 0 0 310 10.2 15.6 cm", "200 210 -210 200 240 20 cm"} {
			objs := repeatObjects("q "+others+" /I Do Q q 1 0 0 1 3 3 cm "+others+" /I Do Q "+last, kind)
			many, _ := drawOf(t, 600, "/XObject << /I 5 0 R >>", objs...)
			objs[0][1] = last
			alone, _ := drawOf(t, 600, "/XObject << /I 5 0 R >>", objs...)
			for y := 60; y < 280; y++ { // inside the last copy: the border of one drawn once is soft
				if a, b := 3*(y*600+316), 3*(y*600+548); !bytes.Equal(many[a:b], alone[a:b]) {
					t.Errorf("%s: another picture on row %d after %q", name, y, others)
					break
				}
			}
		}
	}
}
