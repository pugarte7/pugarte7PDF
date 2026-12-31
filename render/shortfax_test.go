package render

import (
	"fmt"
	"testing"
)

// The rows that a fax image lacks are as paper: no paint in a mask, and else the lightest colour. Not what /Decode makes of a white
// pixel, which can be ink.
func TestShortFax(t *testing.T) {
	blue, red, black, white := [3]int{0, 0, 255}, [3]int{255, 0, 0}, [3]int{}, [3]int{255, 255, 255}
	for _, c := range []struct {
		dic         string
		blackIs1    bool
		top, bottom [3]int
	}{
		{"/ColorSpace /DeviceGray", false, black, white},
		{"/ColorSpace /DeviceGray /Decode [1 0]", false, white, white},
		{"/ColorSpace /DeviceGray /Decode [1 0]", true, black, white},
		{"/ImageMask true", false, red, blue},
		{"/ImageMask true /Decode [1 0]", false, blue, blue},
		{"/ImageMask true", true, blue, blue},
		{"/ImageMask true /Decode [1 0]", true, red, blue},
	} {
		// Three black rows of eight.
		image := fmt.Sprintf("<< /Subtype /Image /Width 8 /Height 8 /BitsPerComponent 1 %s /Filter [/ASCIIHexDecode /CCITTFaxDecode] "+
			"/DecodeParms [null << /K -1 /Columns 8 /BlackIs1 %v >>] /Length 6 >>\nstream\n26A2F8\nendstream", c.dic, c.blackIs1)
		for y, want := range map[int][3]int{90: c.top, 20: c.bottom} {
			if got := puntoDe(t, 50, y, "/XObject << /I 7 0 R >>", "0 0 1 rg 0 0 100 100 re f 1 0 0 rg 100 0 0 100 0 0 cm /I Do", image); !pareceA(got, want) {
				t.Errorf("%s, BlackIs1 %v, y %d: %v, not %v", c.dic, c.blackIs1, y, got, want)
			}
		}
	}
}
