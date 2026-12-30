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

// A /Mask that is not an image mask is no stencil: it weighs like a soft mask.
func TestMaskThatIsNoStencil(t *testing.T) {
	red, white := [3]int{220, 30, 30}, [3]int{255, 255, 255}
	for _, c := range []struct {
		dict string
		bits int
		want [2][3]int
	}{
		{"/ImageMask true", 1, [2][3]int{red, white}},
		{"/ColorSpace /DeviceGray /BitsPerComponent 1", 1, [2][3]int{white, red}},
		{"/ColorSpace /DeviceGray /BitsPerComponent 8 /Decode [0 .5]", 8, [2][3]int{white, {238, 143, 143}}},
	} {
		for _, side := range []int{100, 200, 800} {
			if got := maskedRed(t, side, "/Mask", [2]string{c.dict, halves(c.bits)}); !pareceA(got[0], c.want[0]) || !pareceA(got[1], c.want[1]) {
				t.Errorf("%s on %d pixels: %v, want %v", c.dict, side, got, c.want)
			}
		}
	}
}

// The mix with the matte colour is undone on the values of the image's own colour space, before their conversion (11.6.5.3).
func TestMatteBeforeConversion(t *testing.T) {
	for _, c := range []struct {
		name, space   string
		colour, matte []int
	}{
		{"CMYK", "/DeviceCMYK", []int{51, 102, 204, 26}, []int{0, 0, 0, 0}},
		{"CMYK on cyan", "/DeviceCMYK", []int{51, 102, 204, 26}, []int{255, 0, 0, 51}},
		{"Separation", "[/Separation /Spot /DeviceRGB 9 0 R]", []int{128}, []int{0}},
		{"ICC", "[/ICCBased 10 0 R]", []int{51, 102, 204}, []int{0, 0, 0}},
		{"CalRGB", "[/CalRGB << /WhitePoint [.95 1 1.09] /Gamma [3 3 3] >>]", []int{51, 102, 204}, []int{255, 255, 255}},
		{"RGB", "/DeviceRGB", []int{51, 102, 204}, []int{255, 0, 0}},
		{"Gray", "/DeviceGray", []int{51}, []int{255}},
	} {
		for _, side := range []int{40, 400} { // enlarged and reduced
			var plain, mixed, opacity, matte strings.Builder
			for x := range side {
				a := 128 + 64*(x%2)
				opacity.WriteByte(byte(a))
				for k, v := range c.colour {
					plain.WriteByte(byte(v))
					mixed.WriteByte(byte((c.matte[k]*(255-a) + v*a + 127) / 255))
				}
			}
			for _, m := range c.matte {
				fmt.Fprintf(&matte, " %.3f", float64(m)/255)
			}
			dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8 /ColorSpace ", side, side)
			_, at := drawOf(t, 200, "/XObject << /A 5 0 R /B 6 0 R >>",
				[2]string{"", "q 500 0 0 1000 0 0 cm /A Do Q 500 0 0 1000 500 0 cm /B Do"},
				[2]string{dict + c.space + " /SMask 7 0 R", strings.Repeat(mixed.String(), side)},
				[2]string{dict + c.space + " /SMask 8 0 R", strings.Repeat(plain.String(), side)},
				[2]string{dict + "/DeviceGray /Matte [" + matte.String() + "]", strings.Repeat(opacity.String(), side)},
				[2]string{dict + "/DeviceGray", strings.Repeat(opacity.String(), side)},
				[2]string{"<< /FunctionType 2 /Domain [0 1] /C0 [1 1 1] /C1 [.8 0 0] /N 3 >>", ""},
				[2]string{"/N 3", string(perfilRGB(3))})
			if got, want := at(250, 500), at(750, 500); !pareceA(got, want) {
				t.Errorf("%s of %d samples a side: %v, and without a matte %v", c.name, side, got, want)
			}
		}
	}
}
