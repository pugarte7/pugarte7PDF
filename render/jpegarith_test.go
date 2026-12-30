package render

import (
	"os"
	"testing"
)

// The files are the same coefficients with other codes, one with restarts and the other in several scans.
func TestArithmeticJPEG(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const w, h = 64, 48
	draw := func(b []byte) func(x, y int) [3]int { return drawJPEG(t, w, h, "/ColorSpace /DeviceRGB", b) }
	want := draw(read("huffman.jpg"))
	check := func(name string, b []byte, rows int) {
		t.Helper()
		got := draw(b)
		for i := range w * rows {
			if x, y := i%w, i/w; got(x, y) != want(x, y) {
				t.Errorf("%s: %d,%d is %v, not %v", name, x, y, got(x, y), want(x, y))
				return
			}
		}
	}
	for _, name := range []string{"arithmetic.jpg", "arithmetic-progressive.jpg"} {
		check(name, read(name), h)
	}
	b := read("arithmetic.jpg")
	check("cut", b[:len(b)*2/3], 16)
}
