package render

import (
	"fmt"
	"strings"
	"testing"
)

// One image takes other colours under resources with another default colour space (8.6.5.6), in any order of use.
func TestImageUnderOtherDefaults(t *testing.T) {
	const (
		image  = "/Type /XObject /Subtype /Image /Width 2 /Height 2 /BitsPerComponent 8 /ColorSpace "
		form   = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Matrix "
		inside = "1000 0 0 1000 0 0 cm /I Do"
		// The channels of a colour, moved one place.
		moved = "/ColorSpace << /DefaultRGB [/DeviceN [/X /Y /Z] /DeviceRGB 10 0 R] /Own [/DeviceN [/X /Y /Z] /DeviceRGB 10 0 R] >>"
	)
	red, green, blue := [3]int{255, 0, 0}, [3]int{0, 255, 0}, [3]int{0, 0, 255}
	for _, c := range []struct {
		space, other string // the image's space, and the resources of the second form
		want         [2][3]int
	}{
		{"/DeviceRGB", "", [2][3]int{green, red}},
		{"/Own", "/ColorSpace << /Own /DeviceRGB >>", [2][3]int{blue, red}}, // its alternate space is the default one too
	} {
		for _, first := range []string{"/A Do /B Do", "/B Do /A Do"} {
			_, at := drawOf(t, 100, "/XObject << /A 5 0 R /B 6 0 R >>",
				[2]string{"", first},
				[2]string{form + "[.5 0 0 1 0 0] /Resources << /XObject << /I 7 0 R >> " + moved + " >>", inside},
				[2]string{form + "[.5 0 0 1 500 0] /Resources << /XObject << /I 7 0 R >> " + c.other + " >>", inside},
				[2]string{image + c.space, "\xff\x00\x00\xff\x00\x00\xff\x00\x00\xff\x00\x00"},
				[2]string{"null", ""},
				[2]string{"null", ""},
				[2]string{"/FunctionType 4 /Domain [0 1 0 1 0 1] /Range [0 1 0 1 0 1]", "{ 3 1 roll }"})
			if got := [2][3]int{at(250, 500), at(750, 500)}; got != c.want {
				t.Errorf("%s, %s: %v, want %v", c.space, first, got, c.want)
			}
		}
	}
}

// The samples of a soft mask are its values: no default space converts them.
func TestDefaultGrayLeavesMasks(t *testing.T) {
	const space = " /ColorSpace << /DefaultGray [/CalGray << /WhitePoint [.95 1 1.09] /Gamma 4 >>] >>"
	for _, mw := range []int{10, 400} { // the image, of 20 samples a side, has its weights only from a finer mask
		for _, side := range []int{10, 100, 800} {
			dict := "/Type /XObject /Subtype /Image /BitsPerComponent 8 /Width %d /Height %d "
			_, at := drawOf(t, side, "/XObject << /I 5 0 R /G 7 0 R >>"+space,
				[2]string{"", "500 0 0 1000 0 0 cm /I Do 1 0 0 1 1 0 cm /G Do"},
				[2]string{fmt.Sprintf(dict, 20, 20) + "/ColorSpace /DeviceRGB /SMask 6 0 R", strings.Repeat("\xff\x00\x00", 400)},
				[2]string{fmt.Sprintf(dict, mw, mw) + "/ColorSpace /DeviceGray", strings.Repeat("\x80", mw*mw)},
				[2]string{fmt.Sprintf(dict, 20, 20) + "/ColorSpace /DeviceGray", strings.Repeat("\x80", 400)})
			if got := at(250, 500); !pareceA(got, [3]int{255, 127, 127}) {
				t.Errorf("mask of %d on %d pixels: %v", mw, side, got)
			}
			if got := at(750, 500); !pareceA(got, [3]int{71, 71, 71}) {
				t.Errorf("gray image on %d pixels: %v", side, got)
			}
		}
	}
}
