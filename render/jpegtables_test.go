package render

import "testing"

// A component keeps the quantization table of its first scan (T.81 B.2.4.1: a table holds until it is defined again).
func TestJPEGTableRedefinedBetweenScans(t *testing.T) {
	even := func(x, y int) int { return levels(x, y) &^ 1 }
	half := func(x, y int) int { return 128 + (even(x, y)-128)/2 } // for a table of 16, not 8
	comp := func(id byte, f func(x, y int) int) testComp { return testComp{id, 1, 1, 0, flat(f)} }
	start := func() *testJPEG {
		return newTestJPEG(64, 64, comp('R', even), comp('G', half), comp('B', half)).quant(0, 8).huffman()
	}
	for name, j := range map[string]*testJPEG{
		"sequential":  start().frame(0xC0).scan(0, 63, 0, 0, 0).quant(0, 16).scan(0, 63, 0, 0, 1, 2).quant(0, 1),
		"progressive": start().frame(0xC2).scan(0, 0, 0, 1, 0).quant(0, 16).scan(0, 0, 0, 0, 1, 2).quant(0, 1).scan(0, 0, 1, 0, 0),
	} {
		checkLevels(t, name, drawJPEG(t, 64, 64, "/ColorSpace /DeviceRGB", j.end()), 0, 8, even)
	}
}
