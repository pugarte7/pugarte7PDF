package render

import (
	"strings"
	"testing"
)

// The edges of an image alone are soft, but the copies of one that touch leave no line between them.
func TestCopiesOfImageTouch(t *testing.T) {
	img := [2]string{"/Type /XObject /Subtype /Image /Width 500 /Height 500 /ColorSpace /DeviceGray /BitsPerComponent 8", strings.Repeat("\x40", 500*500)}
	inForm := [2]string{"/Type /XObject /Subtype /Form /BBox [-1 -1 2 2] /Resources << /XObject << /I 5 0 R >> >>", "/I Do"}
	copies := func(name string) string {
		return strings.ReplaceAll("q 300.7 0 0 300.7 100.3 100.3 cm /X Do 1 0 0 1 1 0 cm /X Do 1 0 0 1 -1 1 cm /X Do 1 0 0 1 1 0 cm /X Do Q", "/X", name)
	}
	for _, c := range []struct {
		name, content string
		soft          bool
	}{
		{"alone", "q 601.4 0 0 601.4 100.3 100.3 cm /I Do Q", true},
		{"copies", copies("/I"), false},
		{"copies of a form", copies("/F"), false},
	} {
		b, _ := drawOf(t, 610, "/XObject << /I 5 0 R /F 6 0 R >>", [2]string{"", c.content}, img, inForm)
		at := func(y int) byte { return b[3*(y*610+100)] }
		// From 182.0 to 548.8: whole pixels, but the first and the last.
		for y := 183; y < 548; y++ {
			if at(y) != 0x40 {
				t.Errorf("%s: %d at row %d, and all is 64", c.name, at(y), y)
				break
			}
		}
		if got := at(548) != 0x40; got != c.soft {
			t.Errorf("%s: %d at its edge", c.name, at(548))
		}
	}
}
