package render

import (
	"fmt"
	"strings"
	"testing"
)

// An image may have any number of samples on a side; only all of them together have a limit.
func TestImageWithLongSide(t *testing.T) {
	const n = 1200000
	red, white := [3]int{255, 0, 0}, [3]int{255, 255, 255}
	bits := strings.Repeat("\x00", n/16) + strings.Repeat("\xff", n/16)
	column := strings.Repeat("\x00", n/2) + strings.Repeat("\xff", n/2) // a sample in each octet
	for _, c := range []struct {
		name, dict, data string
		w, h             int
	}{
		{"1 bit row", "/ColorSpace [/Indexed /DeviceRGB 1 <ff0000ffffff>] /BitsPerComponent 1", bits, n, 1},
		{"1 bit column", "/ColorSpace [/Indexed /DeviceRGB 1 <ff0000ffffff>] /BitsPerComponent 1", column, 1, n},
		{"8 bit row", "/ColorSpace /DeviceRGB /BitsPerComponent 8", strings.Repeat("\xff\x00\x00", n/2) + strings.Repeat("\xff\xff\xff", n/2), n, 1},
		{"stencil", "/ImageMask true", bits, n, 1},
		{"soft mask", "/ColorSpace /DeviceRGB /BitsPerComponent 8 /SMask 6 0 R", "\xff\x00\x00", 1, 1},
	} {
		dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Filter /FlateDecode /Width %d /Height %d %s", c.w, c.h, c.dict)
		_, at := drawOf(t, 100, "/XObject << /I 5 0 R >>",
			[2]string{"", "1 0 0 rg 1000 0 0 1000 0 0 cm /I Do"},
			[2]string{dict, deflated([]byte(c.data))},
			[2]string{fmt.Sprintf("/Type /XObject /Subtype /Image /Filter /FlateDecode /Width %d /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 1 /Decode [1 0]", n), deflated([]byte(bits))})
		first, last := at(250, 500), at(750, 500)
		if c.h > 1 {
			first, last = at(500, 750), at(500, 250)
		}
		if !pareceA(first, red) || !pareceA(last, white) {
			t.Errorf("%s: %v and %v", c.name, first, last)
		}
	}
	_, at := drawOf(t, 100, "", [2]string{"", fmt.Sprintf("1 0 0 rg 1000 0 0 1000 0 0 cm BI /W %d /H 1 /IM true ID %s EI", n, bits)})
	if first, last := at(250, 500), at(750, 500); !pareceA(first, red) || !pareceA(last, white) {
		t.Errorf("inline: %v and %v", first, last)
	}
}
