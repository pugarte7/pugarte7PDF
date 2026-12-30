package render

import "testing"

// Every component has its own sampling, of 1 to 4 each way, and any of them may be the finest.
func TestJPEGSampling(t *testing.T) {
	const w, h = 100, 60
	const colours = "/ColorSpace /DeviceRGB /DecodeParms << /ColorTransform 0 >>"
	for _, f := range [][]byte{
		{0x31, 0x11, 0x11}, {0x13, 0x11, 0x11}, {0x33, 0x11, 0x11}, {0x32, 0x21, 0x12}, {0x43, 0x22, 0x31},
		{0x22, 0x11, 0x21}, {0x11, 0x22, 0x11}, {0x41, 0x11, 0x21}, {0x44, 0x11, 0x11}, {0x21, 0x21, 0x21},
	} {
		var cs []testComp
		var maxH, maxV int
		for i, f := range f {
			maxH, maxV = max(maxH, int(f>>4)), max(maxV, int(f&15))
			cs = append(cs, testComp{byte(i + 1), f >> 4, f & 15, 0, flat(func(x, y int) int { return levels(x+i, y) })})
		}
		px := drawJPEG(t, w, h, colours, newTestJPEG(w, h, cs...).quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0).end())
		for y := 2; y < h; y += 5 {
			for x := 2; x < w; x += 5 {
				var want [3]int
				for i, f := range f {
					want[i] = levels(x*int(f>>4)/maxH/8+i, y*int(f&15)/maxV/8)
				}
				if v := px(x, y); !pareceA(v, want) {
					t.Errorf("%x: %d,%d is %v, not %v", f, x, y, v, want)
					x, y = w, h
				}
			}
		}
	}
}

// Black may be as coarse as the other inks, or finer than all.
func TestJPEGBlackSampling(t *testing.T) {
	const w, h = 64, 64
	draw := func(kh, kv byte, k int, of int) func(x, y int) [3]int {
		each := func(i, by int) func(x, y int) []int {
			return flat(func(x, y int) int { return levels(x/by+i, y/by) })
		}
		var cs []testComp
		if of == 1 {
			for i := range 3 {
				cs = append(cs, testComp{byte(i + 1), 1, 1, 0, each(i, []int{1, 2, 2}[i])})
			}
		} else {
			cs = []testComp{{1, 2, 2, 0, each(0, 1)}, {2, 1, 1, 0, each(1, 1)}, {3, 1, 1, 0, each(2, 1)}}
		}
		cs = append(cs, testComp{4, kh, kv, 0, each(3, k)})
		return drawJPEG(t, w, h, "/ColorSpace /DeviceCMYK", newTestJPEG(w, h, cs...).adobe(2).quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0).end())
	}
	got, want := draw(1, 1, 1, 2), draw(1, 1, 2, 1)
	for y := 4; y < h; y += 8 {
		for x := 4; x < w; x += 8 {
			if got(x, y) != want(x, y) {
				t.Fatalf("%d,%d is %v, not %v", x, y, got(x, y), want(x, y))
			}
		}
	}
}
