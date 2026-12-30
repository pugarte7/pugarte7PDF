package render

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"
)

// Levels of the blocks of the tests: all different from their neighbours and from the grey of what is missing.
func levels(x, y int) int { return 20 + (x*37+y*11)%90 }

// checkLevels: the block rows [from, to) of an 8 x 8 blocks picture have the grey of f.
func checkLevels(t *testing.T, name string, px func(x, y int) [3]int, from, to int, f func(x, y int) int) {
	t.Helper()
	for y := from; y < to; y++ {
		for x := range 8 {
			if v, want := px(8*x+4, 8*y+4), f(x, y); !pareceA(v, [3]int{want, want, want}) {
				t.Errorf("%s: block %d,%d is %v, not %d", name, x, y, v, want)
				return
			}
		}
	}
}

func grey128(x, y int) int { return 128 }

func TestCutJPEG(t *testing.T) {
	grey := func(every int) *testJPEG {
		j := newTestJPEG(64, 64, testComp{1, 1, 1, 0, flat(levels)})
		j.every = every
		return j.quant(0, 8).huffman()
	}
	cut := func(j *testJPEG, from int) []byte { return j.b[:from+(len(j.b)-from)*6/10] }
	for _, every := range []int{0, 5} {
		j := grey(every)
		from := len(j.frame(0xC0).b)
		px := drawJPEG(t, 64, 64, "/ColorSpace /DeviceGray", cut(j.scan(0, 63, 0, 0), from))
		checkLevels(t, "sequential", px, 0, 4, levels)
		checkLevels(t, "rest of the sequential", px, 5, 8, grey128)

		// A progressive one has it all from the first scan.
		j = grey(every).frame(0xC2).scan(0, 0, 0, 0)
		from = len(j.b)
		px = drawJPEG(t, 64, 64, "/ColorSpace /DeviceGray", cut(j.scan(1, 63, 0, 0), from))
		checkLevels(t, "progressive", px, 0, 8, levels)
	}
	// With the components one after another, what is missing is grey too: the colours of the first one.
	comp := func(id byte) testComp { return testComp{id, 1, 1, 0, flat(levels)} }
	j := newTestJPEG(64, 64, comp(1), comp(2), comp(3)).quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0, 0)
	px := drawJPEG(t, 64, 64, "/ColorSpace /DeviceRGB", j.b)
	checkLevels(t, "only luminance", px, 0, 8, levels)
}

// The fallback decoder lost the colour transform, and refused four components without the marker of Adobe.
func TestDamagedJPEGColours(t *testing.T) {
	of := func(v ...int) (cs []testComp) {
		for i, v := range v {
			cs = append(cs, testComp{byte(i + 1), 1, 1, 0, flat(func(x, y int) int { return v })})
		}
		return
	}
	junk := []byte("\x12\x34\x00\x55\xff\x41\x00")
	for _, c := range []struct {
		name, dict string
		adobe      int
		v          []int
	}{
		{"RGB", "/ColorSpace /DeviceRGB /DecodeParms << /ColorTransform 0 >>", -1, []int{200, 60, 90}},
		{"RGB of Adobe", "/ColorSpace /DeviceRGB", 0, []int{200, 60, 90}},
		{"CMYK", "/ColorSpace /DeviceCMYK", -1, []int{55, 195, 165, 0}},
		{"CMYK of Adobe", "/ColorSpace /DeviceCMYK", 0, []int{55, 195, 165, 0}},
	} {
		start := func() *testJPEG {
			j := newTestJPEG(64, 64, of(c.v...)...)
			if c.adobe >= 0 {
				j.seg(0xED, make([]byte, 5000)...).adobe(byte(c.adobe))
			}
			return j.quant(0, 8).huffman()
		}
		want := drawJPEG(t, 64, 64, c.dict, start().frame(0xC0).scan(0, 63, 0, 0).end())(30, 30)
		if len(c.v) == 3 && !pareceA(want, [3]int{200, 60, 90}) {
			t.Errorf("%s: %v", c.name, want)
		}
		whole := start().frame(0xC0).scan(0, 63, 0, 0).b
		j := start().frame(0xC0)
		j.b = append(j.b, junk...)
		for name, b := range map[string][]byte{"without end": whole, "cut": whole[:len(whole)-60], "with junk": j.scan(0, 63, 0, 0).end()} {
			if v := drawJPEG(t, 64, 64, c.dict, b)(30, 10); v != want {
				t.Errorf("%s %s: %v, not %v", c.name, name, v, want)
			}
		}
	}
}

func TestJPEGRestartNumbers(t *testing.T) {
	j := newTestJPEG(64, 64, testComp{1, 1, 1, 0, flat(levels)})
	j.every = 8 // a row of blocks
	b := j.quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0).end()
	mark := func(n byte) []byte { return []byte{0xFF, 0xD0 + n} }
	draw := func(b []byte) func(x, y int) [3]int { return drawJPEG(t, 64, 64, "/ColorSpace /DeviceGray", b) }

	px := draw(bytes.Replace(b, mark(1), mark(6), 1))
	checkLevels(t, "another number", px, 0, 8, levels)

	px = draw(bytes.Replace(b, mark(2), nil, 1))
	checkLevels(t, "one missing", px, 0, 3, levels)
	checkLevels(t, "interval after the missing one", px, 3, 4, grey128)
	checkLevels(t, "after it", px, 4, 8, levels)

	all := bytes.Clone(b)
	for n := range byte(7) {
		all = bytes.Replace(all, mark(n), mark(0), 1)
	}
	px = draw(all)
	checkLevels(t, "all alike", px, 0, 2, levels)
}

// drawJPEGSmall is drawJPEG on a page of side x side pixels.
func drawJPEGSmall(t *testing.T, w, h, side int, dict string, b []byte) []byte {
	t.Helper()
	d, p := docOf(t, "/XObject << /I 5 0 R >>", [2]string{"", "1000 0 0 1000 0 0 cm /I Do"},
		[2]string{fmt.Sprintf("/Subtype /Image /Filter /DCTDecode /BitsPerComponent 8 /Width %d /Height %d %s", w, h, dict), string(b)})
	return DibujarPagina(d, p, side, side, NuevasCaches())
}

// The size in the header costs nothing: a file with one byte of data takes the memory of its first blocks.
func TestJPEGWithoutDataTakesNoMemory(t *testing.T) {
	var cs []testComp
	for i := range byte(4) {
		cs = append(cs, testComp{i + 1, 1, 1, 0, nil})
	}
	for kind, scan := range map[byte][]byte{0xC0: {4, 1, 0, 2, 0, 3, 0, 4, 0, 0, 63, 0}, 0xC2: {4, 1, 0, 2, 0, 3, 0, 4, 0, 0, 0, 0}} {
		j := newTestJPEG(4000, 4000, cs...).quant(0, 8).huffman().frame(kind).seg(0xDA, scan...)
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		px := drawJPEGSmall(t, 4000, 4000, 40, "/ColorSpace /DeviceCMYK", append(j.b, 0x55))
		runtime.ReadMemStats(&b)
		if mb := (b.TotalAlloc - a.TotalAlloc) >> 20; mb > 16 {
			t.Errorf("%x: %d MB", kind, mb)
		}
		if v := int(px[3*(20*40+20)]); v < 50 || v > 200 {
			t.Errorf("%x: %d, not a grey", kind, v)
		}
	}
}

// A frame of no lines gets them from the segment behind its first scan (T.81 B.2.5) or, without one, from the PDF.
func TestJPEGHeightAfterTheScan(t *testing.T) {
	for _, every := range []int{0, 3} {
		for _, kind := range []byte{0xC0, 0xC2} {
			for _, segment := range []bool{true, false} {
				j := newTestJPEG(64, 0, testComp{1, 1, 1, 0, flat(levels)}).quant(0, 8).huffman().frame(kind)
				j.h, j.every = 64, every
				last := 63
				if kind == 0xC2 {
					last = 0
				}
				height := 64
				if j.scan(0, last, 0, 0); segment {
					j.seg(0xDC, 0, 64)
					height = 32 // the file knows better
				}
				d, p := docOf(t, "/XObject << /I 5 0 R >>", [2]string{"", "1000 0 0 1000 0 0 cm /I Do"}, [2]string{
					fmt.Sprintf("/Subtype /Image /Filter /DCTDecode /BitsPerComponent 8 /ColorSpace /DeviceGray /Width 64 /Height %d", height), string(j.end())})
				b := DibujarPagina(d, p, 64, 64, NuevasCaches())
				checkLevels(t, fmt.Sprintf("kind %x, restarts %d, segment %v", kind, every, segment), func(x, y int) [3]int {
					return [3]int(testInts(b[3*(64*y+x):][:3]))
				}, 0, 8, levels)
			}
		}
	}
}
