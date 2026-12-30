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

// Two components are two inks (7.4.8 allows one to four), whatever /ColorTransform says.
func TestJPEGOfTwoComponents(t *testing.T) {
	const w, h = 64, 32
	b := newTestJPEG(w, h, testComp{1, 2, 1, 0, flat(levels)}, testComp{2, 1, 1, 0, flat(func(x, y int) int { return 200 - 20*x - y })}).
		quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0).end()
	image := "/Subtype /Image /Filter /DCTDecode /BitsPerComponent 8 /Width 64 /Height 32 /DecodeParms << /ColorTransform 1 >> /ColorSpace "
	for _, c := range []struct {
		space string
		want  func(a, b int) [3]int
	}{
		{"[/DeviceN [/A /B] /DeviceRGB 6 0 R]", func(a, b int) [3]int { return [3]int{b, a, 51} }},
		{"/DeviceGray", func(a, b int) [3]int { return [3]int{a, a, a} }},
	} {
		d, p := docOf(t, "/XObject << /I 5 0 R >>", [2]string{"", "1000 0 0 1000 0 0 cm /I Do"},
			[2]string{image + c.space, string(b)},
			[2]string{"/FunctionType 4 /Domain [0 1 0 1] /Range [0 1 0 1 0 1]", "{ exch 0.2 }"})
		px := DibujarPagina(d, p, w, h, NuevasCaches())
		for _, at := range [][2]int{{4, 4}, {60, 4}, {20, 28}} {
			x, y := at[0], at[1]
			got, want := [3]int(testInts(px[3*(y*w+x):][:3])), c.want(levels(x/8, y/8), 200-20*(x/16)-y/8)
			if !pareceA(got, want) {
				t.Errorf("%s: %v is %v, not %v", c.space, at, got, want)
			}
		}
	}
}

func testInts(b []byte) (v []int) {
	for _, b := range b {
		v = append(v, int(b))
	}
	return
}
