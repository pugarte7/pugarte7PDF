package render

import (
	"strings"
	"testing"
)

// What the content does with states and operands has to be the same read in one go or in pieces.
func TestStatesAndOperands(t *testing.T) {
	oldU, oldMin, oldMax := umbralLexPar, trozoMin, trozoMax
	umbralLexPar, trozoMin, trozoMax = 1<<20, 3000, 3000
	defer func() { umbralLexPar, trozoMin, trozoMax = oldU, oldMin, oldMax }()
	const square = " 0 0 100 100 re f\n"
	deep := func(n int) string {
		return strings.Repeat("q 0 1 0 rg\n", n) + "1 0 0 rg\n" + strings.Repeat("Q\n", n-1) + square
	}
	for _, c := range []struct{ name, content string }{
		{"4,500 q", deep(4500)},
		{"40,000 q", deep(40_000)},
		{"300,000 q in a row", "0 1 0 rg" + strings.Repeat(" q", 300_000) + " 1 0 0 rg Q" + square},
		{"300,000 q in a row, closed", "0 1 0 rg" + strings.Repeat(" q", 300_000) + " 1 0 0 rg" + strings.Repeat(" Q", 300_000) + square},
		{"100,000 q with other colours", "1 0 0 rg" + strings.Repeat(" q 0 0 1 rg q 0 1 0 rg", 50_000) + " q 1 0 0 rg Q" + square},
		{"q in a row and clips", "0 1 0 rg q q 0 0 9 9 re W n q q 1 0 0 rg 3 3 3 3 re W n Q Q Q Q" + square},
		{"extra Q", "0 1 0 rg Q" + square},
		{"extra Q after a pair", "0 1 0 rg q 1 0 0 rg Q Q Q" + square},
		{"70 numbers", strings.Repeat("1 ", 70) + "0 1 0 rg" + square},
		{"70 strings", strings.Repeat("(a) ", 70) + "0 1 0 rg" + square},
		{"numbers and strings", strings.Repeat("1 (a) ", 70) + "0 1 0 rg" + square},
	} {
		for _, pieces := range []bool{false, true} {
			content := c.content
			if pieces {
				content = strings.Repeat("0 0 m\n", umbralLexPar/6+1) + "n\n" + content
			}
			d, _ := docOf(t, "", [2]string{"", content})
			if got := drawn(t, d, 100, 100)(5, 95); got != green {
				t.Errorf("%s (in pieces: %v): %v", c.name, pieces, got)
			}
		}
	}
}

// The colours that a shape-only glyph or cell sets do not count, however long its content is.
func TestFixedColourInPieces(t *testing.T) {
	oldU, oldMin, oldMax := umbralLexPar, trozoMin, trozoMax
	umbralLexPar, trozoMin, trozoMax = 1<<16, 3000, 3000
	defer func() { umbralLexPar, trozoMin, trozoMax = oldU, oldMin, oldMax }()
	filler := strings.Repeat("0 0 m\n", 1<<14) + "n\n"
	for _, op := range []string{"1 0 0 rg", "0.5 g", "0 1 1 0 k", "/DeviceRGB cs 1 0 0 sc", "/DeviceRGB cs 1 0 0 scn"} {
		for _, f := range []string{"", filler} {
			d, _ := docOf(t, "/Font << /F 5 0 R >> /Pattern << /P 7 0 R >> /ColorSpace << /C [/Pattern /DeviceRGB] >>",
				[2]string{"", "BT /F 500 Tf 0 1 0 rg 0 0 Td (a) Tj ET /C cs 0 0 1 /P scn 500 0 500 1000 re f"},
				[2]string{"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1000 1000] /FontMatrix [.001 0 0 .001 0 0] /FirstChar 97 /LastChar 97 /Widths [1000]" +
					" /CharProcs << /a 6 0 R >> /Encoding << /Type /Encoding /Differences [97 /a] >> /Resources << >> >>", ""},
				[2]string{"", "1000 0 0 0 1000 1000 d1\n" + f + op + " 0 0 1000 1000 re f"},
				[2]string{"/Type /Pattern /PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 90 90] /XStep 90 /YStep 90 /Resources << >>", f + op + " 0 0 90 90 re f"})
			at := drawn(t, d, 100, 100)
			if g, c := at(25, 75), at(75, 50); g != green || c != [3]int{0, 0, 255} {
				t.Errorf("%s, %d bytes more: glyph %v, cell %v", op, len(f), g, c)
			}
		}
	}
}

// A segment needs a current point: without one it draws nothing, and does not go on from the path before.
func TestNoCurrentPoint(t *testing.T) {
	for _, content := range []string{
		"0 0 l 1000 0 l 1000 1000 l f",
		"0 1000 1000 1000 1000 0 c 0 0 l f",
		"0 1000 1000 0 y f",
		"0 0 m n 1000 0 l 1000 1000 l f",
		"0 0 9 9 re f 0 1000 1000 0 v f",
		"50 w 0 0 l 1000 1000 l S",
	} {
		d, _ := docOf(t, "", [2]string{"", "1 0 0 rg " + content})
		if at := drawn(t, d, 100, 100); at(50, 50) != white || at(70, 60) != white {
			t.Errorf("%s: %v and %v", content, at(50, 50), at(70, 60))
		}
	}
}

// W and W* belong between a path and the operator that ends it (8.5.4): with no path they clip nothing. One without area clips everything.
func TestClipWithoutPath(t *testing.T) {
	for _, c := range []struct {
		clip string
		in   float32 // at 50,50
		out  float32 // at 5,5
	}{
		{"W n", 1, 1}, {"W* n", 1, 1}, {"W f", 1, 1}, {"1 1 2 2 re n W n", 1, 1}, {"10 10 l W n", 1, 1}, {"20 20 60 re W n", 1, 1},
		{"20 20 60 60 re W n W n", 1, 0}, {"W 20 20 60 60 re n", 1, 0},
		{"50 50 m W n", 0, 0}, {"50 50 0 0 re W n", 0, 0}, {"0 0 m 99 99 l W n", 0, 0},
	} {
		l := pintar30([]byte(c.clip+" 0 0 100 100 re f"), nil)
		if in, out := alfa30(l, 50, 50), alfa30(l, 5, 5); in != c.in || out != c.out {
			t.Errorf("%s: %.0f and %.0f, want %.0f and %.0f", c.clip, in, out, c.in, c.out)
		}
	}
}
