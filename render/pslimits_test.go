package render

import (
	"fmt"
	"strings"
	"testing"
)

// Whatever fills it, the stack of a function has a limit.
func TestPSStackLimit(t *testing.T) {
	src := "{" + strings.Repeat("0 ", 600)
	for n := 600 << 10; n >= 600; n /= 2 {
		src += fmt.Sprint(n, " ")
	}
	prog, _ := analizarPS([]byte(src + strings.Repeat("copy ", 11) + "}"))
	if n := len(ejecutarPS(prog, nil, 0)); n > maxPilaPS {
		t.Errorf("%d numbers", n)
	}
}
