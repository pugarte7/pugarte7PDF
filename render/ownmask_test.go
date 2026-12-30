package render

import (
	"bytes"
	"fmt"
	"testing"
)

// drawOf draws the page that docOf makes, of 1000 x 1000, on side x side pixels, and gives the colour at a point of the page.
func drawOf(t *testing.T, side int, resources string, objs ...[2]string) ([]byte, func(x, y int) [3]int) {
	t.Helper()
	d, p := docOf(t, resources, objs...)
	defer d.Cerrar()
	b := DibujarPagina(d, p, side, side, NuevasCaches())
	return b, func(x, y int) [3]int {
		i := 3 * ((side-1-y*side/1000)*side + x*side/1000)
		return [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}
	}
}

// The mask that an image brings replaces the soft mask of the graphics state, it does not multiply it (11.6.4.3).
func TestImageMaskReplacesStateMask(t *testing.T) {
	const img = "/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 "
	photo := jp2(leerPrueba(t, "lrcp.j2k"), caja("cdef", 0, 2, 0, 0, 0, 0, 0, 1, 0, 2, 0, 1, 0, 0))
	objs := [][2]string{
		{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>", ".5 g 0 0 1000 1000 re f"},
		{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /CS /DeviceGray >>", "0 g 0 0 1000 1000 re f"},
		{fmt.Sprintf(img, 1, 1, "DeviceGray"), "\xff"},
		{fmt.Sprintf(img, 1, 1, "DeviceGray"), "\x80"},
		{"/Type /XObject /Subtype /Image /ImageMask true /Width 1 /Height 1", "\x00"},
		{fmt.Sprintf(img, 1, 1, "DeviceRGB") + "/SMask 7 0 R", "\xff\x00\x00"},
		{fmt.Sprintf(img, 1, 1, "DeviceRGB") + "/SMask 8 0 R", "\xff\x00\x00"},
		{fmt.Sprintf(img, 1, 1, "DeviceRGB") + "/Mask 9 0 R", "\xff\x00\x00"},
		{fmt.Sprintf(img, 83, 61, "DeviceGray") + "/Filter /JPXDecode /SMaskInData 1", string(photo)},
		{fmt.Sprintf(img, 1, 1, "DeviceRGB"), "\xff\x00\x00"},
	}
	draw := func(state, image, turn string) []byte {
		page := [2]string{"", state + " gs 500 0 0 500 250 250 cm " + turn + image + " Do"}
		b, _ := drawOf(t, 100, "/ExtGState << /No << >> /Half << /SMask << /S /Luminosity /G 5 0 R >> >> /Zero << /SMask << /S /Luminosity /G 6 0 R >> >> >> "+
			"/XObject << /Opaque 10 0 R /Soft 11 0 R /Stencil 12 0 R /Inside 13 0 R /Plain 14 0 R >>", append([][2]string{page}, objs...)...)
		return b
	}
	for _, turn := range []string{"", ".8 .6 -.6 .8 0 0 cm "} {
		for _, image := range []string{"/Opaque", "/Soft", "/Stencil", "/Inside"} {
			alone := draw("/No", image, turn)
			for _, state := range []string{"/Half", "/Zero"} {
				if !bytes.Equal(draw(state, image, turn), alone) {
					t.Errorf("%s under %s, turned %q: the mask of the state counts", image, state, turn)
				}
			}
		}
		if bytes.Equal(draw("/Half", "/Plain", turn), draw("/No", "/Plain", turn)) {
			t.Error("the mask of the state does nothing to an image without one of its own")
		}
	}
}
