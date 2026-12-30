package render

import (
	"fmt"
	"strings"
	"testing"
)

const maskSide = 400

// maskedRed draws a red image of maskSide samples a side, with key pointing to mask, on side pixels, and gives the colours of
// its left and right halves.
func maskedRed(t *testing.T, side int, key string, mask [2]string, more ...[2]string) [2][3]int {
	t.Helper()
	dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d ", maskSide, maskSide)
	objs := [][2]string{
		{"", "1000 0 0 1000 0 0 cm /I Do"},
		{dict + "/ColorSpace /DeviceRGB /BitsPerComponent 8 " + key + " 6 0 R", strings.Repeat("\xdc\x1e\x1e", maskSide*maskSide)},
		{dict + mask[0], mask[1]},
	}
	_, at := drawOf(t, side, "/XObject << /I 5 0 R >>", append(objs, more...)...)
	return [2][3]int{at(250, 500), at(750, 500)}
}

// halves gives the samples of a mask of bits bits: zeros on its left half and ones on the right.
func halves(bits int) string {
	n := maskSide * bits / 8 / 2
	return strings.Repeat(strings.Repeat("\x00", n)+strings.Repeat("\xff", n), maskSide)
}

// A mask is read like any other image, whatever its /Decode and its colour space, also to weigh the samples of a reduced image.
func TestReducedImageMaskDecode(t *testing.T) {
	opaque, half := [3]int{220, 30, 30}, [3]int{238, 143, 143}
	tint := [2]string{"<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [.5] /N 1 >>", ""}
	for _, c := range []struct {
		dict string
		bits int
		want [2][3]int
	}{
		{"/ColorSpace /DeviceGray /Decode [.5 1]", 8, [2][3]int{half, opaque}},
		{"/ColorSpace /DeviceGray /Decode [1 .5]", 8, [2][3]int{opaque, half}},
		{"/ColorSpace /DeviceGray /Decode [.5 1]", 1, [2][3]int{half, opaque}},
		{"/ColorSpace /DeviceGray /Decode [.5 1]", 16, [2][3]int{half, opaque}},
		{"/ColorSpace [/Indexed /DeviceGray 1 <80ff>]", 1, [2][3]int{half, opaque}},
		{"/ColorSpace [/Separation /Spot /DeviceGray 7 0 R]", 8, [2][3]int{opaque, half}},
	} {
		for _, side := range []int{100, 200} {
			got := maskedRed(t, side, "/SMask", [2]string{fmt.Sprintf("%s /BitsPerComponent %d", c.dict, c.bits), halves(c.bits)}, tint)
			if !pareceA(got[0], c.want[0]) || !pareceA(got[1], c.want[1]) {
				t.Errorf("%s with %d bits on %d pixels: %v, want %v", c.dict, c.bits, side, got, c.want)
			}
		}
	}
}
