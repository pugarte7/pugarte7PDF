//go:build arm64 && (darwin || linux)

package render

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// chainProgram writes n rounds modulo m over two integers, as programs do: the number on top is squared or multiplied, a
// constant is added and the result goes to the other one.
func chainProgram(r *rand.Rand, m, n int, xor bool) string {
	var b strings.Builder
	b.WriteString("{ cvi exch cvi exch\n")
	for range n {
		w := "dup"
		if r.Intn(2) == 0 {
			w = fmt.Sprint(r.Intn(m))
		}
		into := "add"
		if xor && r.Intn(2) == 0 {
			into = "xor"
		}
		fmt.Fprintf(&b, "dup %s mul %d add 3 -1 roll %s %d mod\n", w, r.Intn(m), into, m)
	}
	b.WriteString("}")
	return b.String()
}

func chains(f *funcionPS) (n int) {
	for _, t := range f.tramos {
		if t.chain != nil {
			n++
		}
	}
	return n
}

func TestResidueChains(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	low := 0 // of the second number, the one that is squared first
	points := func(m, n int) [][]float64 {
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := range n {
			ins[0][i], ins[1][i] = float64(r.Intn(m)), float64(r.Intn(m))
		}
		ins[0][0], ins[1][0], ins[0][n-1], ins[1][n-1] = 0, float64(low), float64(m-1), float64(m-1)
		for i := 1; i < n-1 && low < 0; i += 2 {
			ins[1][i] = -ins[1][i]
		}
		return ins
	}
	check := func(name, src string, m, want int) {
		t.Helper()
		dom := []float64{0, float64(m - 1), float64(low), float64(m - 1)}
		fi, fj := compilarAmbos(t, src, dom, []float64{0, float64(m - 1), 0, float64(m - 1)})
		if fi == nil {
			t.Fatalf("%s: does not compile", name)
		}
		if got := chains(fj); got != want {
			t.Errorf("%s: %d chains, not %d", name, got, want)
		}
		for _, n := range []int{1, 7, 8, 9, 992} {
			if compararLote(t, name, fi, fj, points(m, n)) > 0 {
				return
			}
		}
	}
	for _, m := range []int{3877, 4093, 2039, 1021, 4096, 256, 2, 1 << 15} {
		for _, n := range []int{300, 301, 303, 1007} {
			check(fmt.Sprintf("mod %d, %d rounds", m, n), chainProgram(r, m, n, m&(m-1) == 0), m, 1)
		}
	}
	for _, m := range []int{2635, 4093, 4096} { // the first square may be of a negative number
		low = 1 - m
		var b strings.Builder
		b.WriteString("{ cvi exch cvi exch\n")
		for range 300 {
			fmt.Fprintf(&b, "dup dup mul %d add 3 -1 roll add %d mod\n", m*m+r.Intn(m), m)
		}
		check(fmt.Sprintf("mod %d from negatives", m), b.String()+"}", m, 1)
	}
	low = 0
	// A number without an inverse, too large for 16 bits, or not only remainders.
	check("mod 4095", chainProgram(r, 4095, 500, false), 4095, 0)
	check("mod 8191", chainProgram(r, 8191, 500, false), 8191, 0)
	check("xor and odd", chainProgram(r, 3877, 500, true), 3877, 0)
}
