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
		{"more q than are kept", deep(40_000)},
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
