package render

import "testing"

// The two cropped pieces are opaque. Even where their clips meet inside a pixel, none of
// the paper behind the picture can show. A new background may be drawn under each strip.
func TestCroppedImagePieces(t *testing.T) {
	const res = "/XObject << /Red 5 0 R /Blue 6 0 R >> /ExtGState << /Half << /ca .5 >> >>"
	const img = "/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8"
	const first = "q 100 503 800 397 re W n 800 0 0 401 100 499 cm /Red Do Q "
	const last = "q 100 100 800 403 re W n 800 0 0 407 100 100 cm /Blue Do Q "
	const other = "q 0 100 60 800 re W n 60 0 0 800 0 100 cm /Red Do Q "
	const backing = "1 g 0 0 1000 503 re f "
	const mark = "0 1 0 rg 300 480 400 40 re f "
	for _, tc := range []struct {
		name, middle, end string
		want              [3]int
	}{
		{"neighbours", "", last, [3]int{179, 0, 77}},
		{"separate strips", other + backing + other, last, [3]int{179, 0, 77}},
		{"mark across the joint", mark, last, [3]int{0, 179, 77}},
		{"transparent paint", other + "/Half gs ", last, [3]int{217, 65, 103}},
		{"gap between clips", other, "q 100 100 800 399 re W n 800 0 0 407 100 100 cm /Blue Do Q", [3]int{255, 77, 77}},
	} {
		for _, rotate := range []string{"", "0 1 -1 0 1000 0 cm "} {
			at := drawnAt(t, 100, res, rotate+first+tc.middle+tc.end, [2]string{img, "\xff\x00\x00"}, [2]string{img, "\x00\x00\xff"})
			x, y := 555., 505.
			if rotate != "" {
				x, y = 1000-y, x
			}
			if got := at(x, y); !near(got, tc.want, 2) {
				t.Errorf("%s (%s) at joint: %v, want %v", tc.name, rotate, got, tc.want)
			}
		}
	}
}
