package render

import "testing"

// A picture beyond the limits is stored at 1/2, 1/4 or 1/8: every sample is the mean of those it stands for.
func TestHugeJPEGIsStoredSmaller(t *testing.T) {
	defer func(a, b, c int) { muestrasJPEG, maxMuestrasJPEG, maxCoefsJPEG = a, b, c }(muestrasJPEG, maxMuestrasJPEG, maxCoefsJPEG)
	block := func(k int) func(x, y int) []int {
		return func(x, y int) []int {
			if (x+y)%4 == 0 {
				return []int{x*k + y - 20}
			}
			return []int{x*k + y - 20, 9, -7, x % 5, y % 3}
		}
	}
	const w, h, samples = 125, 120, 128 * 128 * 3 / 2
	start := func() *testJPEG {
		return newTestJPEG(w, h, testComp{1, 2, 2, 0, block(1)}, testComp{2, 1, 1, 0, block(2)}, testComp{3, 1, 1, 0, block(3)}).quant(0, 8).huffman()
	}
	files := map[string][]byte{
		"sequential":  start().frame(0xC0).scan(0, 63, 0, 0).end(),
		"one by one":  start().frame(0xC0).scan(0, 63, 0, 0, 0).scan(0, 63, 0, 0, 1).scan(0, 63, 0, 0, 2).end(),
		"progressive": start().frame(0xC2).scan(0, 0, 0, 0).scan(1, 63, 0, 0, 0).scan(1, 63, 0, 0, 1).scan(1, 63, 0, 0, 2).end(),
	}
	for name, b := range files {
		muestrasJPEG, maxMuestrasJPEG, maxCoefsJPEG = 1<<27, 1<<30, 1<<28
		whole, err := leerJPEG(b, w, h, rejilla{})
		if err != nil {
			t.Fatal(name, err)
		}
		for _, c := range []struct{ limit, coefs, side int }{{samples / 4, samples, 2}, {samples / 16, samples, 4}, {samples / 64, samples, 8}, {samples, samples - 1, 8}} {
			if name != "progressive" && c.coefs < samples {
				continue
			}
			muestrasJPEG, maxMuestrasJPEG, maxCoefsJPEG = c.limit, c.limit, c.coefs
			small, err := leerJPEG(b, w, h, rejilla{})
			if err != nil || small.w != (w+c.side-1)/c.side || small.h != (h+c.side-1)/c.side {
				t.Fatalf("%s: %v, %d x %d", name, err, small.w, small.h)
			}
			for i := range 3 {
				lines := (h + 1) / 2
				if i == 0 {
					lines = h
				}
				for y := range lines / c.side {
					for x, v := range small.deComp(i, y)[:lines/c.side] {
						sum := 0
						for dy := range c.side {
							for _, v := range whole.deComp(i, y*c.side+dy)[x*c.side:][:c.side] {
								sum += int(v)
							}
						}
						if d := int(v) - sum/(c.side*c.side); d < -1 || d > 1 {
							t.Fatalf("%s at 1/%d: component %d, %d,%d is off by %d", name, c.side, i, x, y, d)
						}
					}
				}
			}
		}
	}
}

// The limits follow what is drawn too: a picture that comes out small does not need all its samples, nor the grid that was made
// for the wrong size in the PDF.
func TestJPEGSizeFollowsTheDrawing(t *testing.T) {
	defer func(a int) { muestrasJPEG = a }(muestrasJPEG)
	muestrasJPEG = 1 << 12
	b := newTestJPEG(256, 256, testComp{1, 1, 1, 0, flat(levels)}).quant(0, 8).huffman().frame(0xC0).scan(0, 63, 0, 0).end()
	for _, c := range []struct {
		w, h, side int
		g          rejilla
	}{
		{256, 256, 256, rejilla{rx: 1, ry: 1}},
		{256, 256, 128, rejilla{rx: 4, ry: 4}},
		{256, 256, 64, rejilla{nx: 30, ny: 30, bx: 1. / 30, by: 1. / 30}},
		{16, 16, 64, rejilla{rx: 1, ry: 1}},
	} {
		if m, err := leerJPEG(b, c.w, c.h, c.g); err != nil || m.w != c.side || m.h != c.side {
			t.Errorf("%+v: %v, %d x %d", c, err, m.w, m.h)
		}
	}
}
