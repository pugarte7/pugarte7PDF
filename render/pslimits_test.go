package render

import (
	"fmt"
	"runtime/debug"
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
	if n := len(ejecutarPS(prog, nil)); n > maxPilaPS {
		t.Errorf("%d numbers", n)
	}
}

// Blocks inside blocks and long bodies must not take the stack of the program, which cannot recover from that.
func TestPSDepth(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(16 << 20))
	dom := []float64{0, 1000}
	// A table written as nested conditions, for both evaluators.
	src := strings.Repeat("dup 0 le {pop 7} {1 sub ", 500) + "pop 9" + strings.Repeat("} ifelse ", 500)
	for in, want := range map[float64]float64{3: 7, 300: 7, 499: 7, 501: 9} {
		f := CompilarPS([]byte("{"+src+"}"), dom, dom)
		prog, _ := analizarPS([]byte("{" + src + "}"))
		for _, f := range []Funcion{f, &interpretePS{prog: prog, dom: dom, rng: dom, nOut: 1}} {
			out := []float64{0}
			if f.Eval([]float64{in}, out); out[0] != want {
				t.Errorf("%T of %v: %v, want %v", f, in, out[0], want)
			}
		}
	}
	const n = 200000
	CompilarPS([]byte("{"+strings.Repeat("true {", n)+strings.Repeat("} if ", n)+"}"), dom, dom)
	f := CompilarPS([]byte("{dup 0 gt {"+strings.Repeat("0.5 mul 2 add ", n)+"} if}"), dom, dom)
	out := []float64{0}
	if f.Eval([]float64{900}, out); out[0] != 4 {
		t.Errorf("long body: %v, want 4", out[0])
	}
}

// A long body takes no more memory than the numbers it holds at once.
func TestPSBuffers(t *testing.T) {
	dom := []float64{0, 1000}
	f := CompilarPS([]byte("{dup 0 gt {"+strings.Repeat("0.5 mul 2 add ", 2000)+"} if}"), dom, dom).(*funcionPS)
	const n = 64
	l := f.lote(n)
	l.S = append(l.S, l.pedir())
	for i := range l.S[0] {
		l.S[0][i] = 900
	}
	s := &f.tramos[0]
	s.periodo[0].ejecutar(l, s.params[0], n)
	if len(f.tramos) != 1 || len(l.S) != 1 || l.S[0][n-1] != 4 {
		t.Fatalf("%d stretches, %v", len(f.tramos), l.S)
	}
	if k := len(l.libres); k > 8 {
		t.Errorf("%d buffers", k)
	}
}
