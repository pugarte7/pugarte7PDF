package render

import "testing"

// solid gives the components of an image of one colour, 32 x 32, with those ids.
func solid(ids string, v ...int) (cs []testComp) {
	for i, v := range v {
		cs = append(cs, testComp{ids[i], 1, 1, 0, flat(func(x, y int) int { return v })})
	}
	return
}

// Table 13: the marker of Adobe says whether the colours are transformed; without it, /ColorTransform; and without either, they
// are if there are three.
func TestJPEGColorTransform(t *testing.T) {
	const jfif, none = -2, -1
	draw := func(ids, dict string, v []int, markers ...int) [3]int {
		j := newTestJPEG(32, 32, solid(ids, v...)...)
		for _, m := range markers {
			if m == jfif {
				j.seg(0xE0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")...)
			} else if m != none {
				j.adobe(byte(m))
			}
		}
		space := "/ColorSpace /DeviceRGB "
		if len(v) == 4 {
			space = "/ColorSpace /DeviceCMYK "
		}
		return drawJPEG(t, 32, 32, space+dict, j.quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0).end())(9, 9)
	}
	rgb, ycck := []int{120, 90, 160}, []int{120, 90, 160, 40}
	const ct0, ct1 = "/DecodeParms << /ColorTransform 0 >>", "/DecodeParms << /ColorTransform 1 >>"
	asRGB, asYCC := [3]int{120, 90, 160}, [3]int{165, 110, 53} // R = Y + 1.402 (Cr - 128)...
	asCMYK, asYCCK := draw("1234", "", ycck, 0), draw("1234", "", ycck, 2)
	if asCMYK == asYCCK {
		t.Fatal("the transform of four components does nothing")
	}
	for _, c := range []struct {
		ids, dict string
		v         []int
		markers   []int
		want      [3]int
	}{
		{"123", "", rgb, nil, asYCC},
		{"123", ct0, rgb, nil, asRGB},
		{"123", ct0, rgb, []int{jfif}, asRGB},
		{"RGB", "", rgb, nil, asRGB},
		{"RGB", ct1, rgb, nil, asYCC},
		{"123", "", rgb, []int{0}, asRGB},
		{"123", ct1, rgb, []int{0}, asRGB},
		{"123", ct0, rgb, []int{1}, asYCC},
		{"123", "", rgb, []int{jfif, 0}, asRGB},
		{"123", "", rgb, []int{0, jfif}, asRGB},
		{"1234", "", ycck, nil, asCMYK},
		{"1234", ct1, ycck, nil, asYCCK},
		{"1234", ct1, ycck, []int{0}, asCMYK},
		{"1234", ct0, ycck, []int{2}, asYCCK},
	} {
		if v := draw(c.ids, c.dict, c.v, c.markers...); !pareceA(v, c.want) {
			t.Errorf("ids %s, %q, markers %d: %v, not %v", c.ids, c.dict, c.markers, v, c.want)
		}
	}
}
