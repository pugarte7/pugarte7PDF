package render

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// longProgram writes a program of n steps, long enough to be read and compiled in pieces, and says how many inputs it has.
func longProgram(r *rand.Rand, kind, n int) (string, int) {
	if kind < 5 {
		return programaMezcla(r, kind, n), 2
	}
	var b strings.Builder
	if kind == 7 { // one number climbs and then goes down until it is negative: a mask is no longer a remainder
		b.WriteString("{ cvi exch cvi exch\n")
		for i := range n {
			fmt.Fprintf(&b, "dup %s 3 -1 roll add %d add 251 mod exch %d add ", variante(r, "255 and", "127 and"), r.Intn(200), []int{3, -2}[min(4*i/n, 1)])
		}
		b.WriteString("}")
		return b.String(), 2
	}
	// Two numbers and a boolean, which kind 6 leaves at the bottom of the stack for a while.
	b.WriteString("{ 50 gt 3 1 roll cvi exch cvi exch 3 -1 roll not\n")
	below := false
	for i := range n {
		if to := kind == 6 && i/5000%2 == 1; to != below {
			b.WriteString(map[bool]string{true: "3 1 roll ", false: "3 -1 roll "}[to])
			below = to
		}
		if below {
			b.WriteString("3 -1 roll ")
		}
		fmt.Fprintf(&b, "2 index 2 index %d mul %d add %d mod ", r.Intn(1000), r.Intn(1000), 2+r.Intn(1000))
		fmt.Fprintf(&b, "2 copy %s 4 -1 roll %s ", variante(r, "gt", "lt", "ne"), variante(r, "xor", "and", "or not"))
		b.WriteString("5 3 roll pop pop 3 1 roll exch 3 -1 roll ")
		b.WriteString(map[bool]string{true: "3 1 roll 1 add ", false: "not "}[below])
	}
	b.WriteString("pop }")
	return b.String(), 3
}

// What is read and compiled in pieces has to be what comes out from beginning to end.
func TestLongProgramsInPieces(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for _, kind := range []int{0, 2, 3, 4, 5, 6} {
		src, inputs := longProgram(r, kind, 12000)
		flat := analizarLlano([]byte(src))
		prog, ok := analizarPS([]byte("%\n" + src[:len(src)-1] + "% }\n}")) // comments are only read in order
		if !ok || flat == nil {
			t.Fatalf("kind %d: read %v, in pieces %v", kind, ok, flat != nil)
		}
		if !slices.EqualFunc(prog, flat, func(a, b psItem) bool {
			return a.op == b.op && a.entero == b.entero && math.Float64bits(a.num) == math.Float64bits(b.num) && len(a.bloque)+len(b.bloque) == 0
		}) {
			t.Fatalf("kind %d: reading in pieces gives another program", kind)
		}

		types := make([]uint8, inputs)
		one, all := map[uint64]*plantillaPS{}, map[uint64]*plantillaPS{}
		want, wantTypes, _, wantOK := instanciar(prog, types, one, false)
		got, gotTypes, gotOK := instanciarTrozos(prog, types, all)
		if !wantOK {
			t.Fatalf("kind %d does not compile: line %d", kind, razonFalloPS.Load())
		}
		if !gotOK || !slices.Equal(gotTypes, wantTypes) || len(got) != len(want) {
			t.Fatalf("kind %d: %v, %d steps and types %v; in order %d, %v", kind, gotOK, len(got), gotTypes, len(want), wantTypes)
		}
		if kind != 6 && len(all) > 200 || len(want) < 10000 {
			t.Errorf("kind %d: %d steps of %d kinds", kind, len(want), len(all))
		}
		names := func(m map[uint64]*plantillaPS) map[*plantillaPS]uint64 {
			n := map[*plantillaPS]uint64{}
			for h, p := range m {
				n[p] = h
			}
			return n
		}
		nameWant, nameGot := names(one), names(all)
		for i := range want {
			h, ok := nameGot[got[i].p]
			if !ok || h != nameWant[want[i].p] || !slices.EqualFunc(got[i].params, want[i].params, func(a, b float64) bool {
				return math.Float64bits(a) == math.Float64bits(b)
			}) {
				t.Fatalf("kind %d: step %d of %d is another one", kind, i, len(want))
			}
		}
	}
}

// Masks become remainders where the ranges say so, and those are followed in pieces too.
func TestLongProgramsMasks(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for _, kind := range []int{3, 4, 7} {
		src, inputs := longProgram(r, kind, 3000)
		prog, _ := analizarPS([]byte(src))
		inst, _, _, ok := instanciar(prog, make([]uint8, inputs), map[uint64]*plantillaPS{}, false)
		if !ok {
			t.Fatalf("kind %d does not compile: line %d", kind, razonFalloPS.Load())
		}
		dom := []float64{0, 90, 0, 90}
		want := mascarasARestos(inst, dom, 1)
		changed := 0
		for i := range want {
			if want[i].p != inst[i].p {
				changed++
			}
		}
		if (changed == 0) != (kind == 4) || changed == len(inst) { // in kind 4 any number may be negative
			t.Errorf("kind %d: %d of %d steps change", kind, changed, len(inst))
		}
		for _, n := range []int{2, 7, 48} {
			got := mascarasARestos(inst, dom, n)
			for i := range want {
				if !slices.Equal(got[i].p.instr, want[i].p.instr) || !slices.Equal(got[i].params, want[i].params) {
					t.Fatalf("kind %d in %d pieces: step %d is not as in order", kind, n, i)
				}
			}
		}
	}
}

func TestLongProgramsEvaluate(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	for _, kind := range []int{0, 3, 4, 5, 6, 7} {
		src, inputs := longProgram(r, kind, 12000)
		prog, _ := analizarPS([]byte(src))
		dom, rng := []float64{0, 90, 0, 90, 0, 90}[:2*inputs], []float64{-1e9, 1e9, -1e9, 1e9}
		f := compilarPS(prog, dom, rng)
		if f == nil {
			t.Fatalf("kind %d does not compile: line %d", kind, razonFalloPS.Load())
		}
		const n = 40
		ins := make([][]float64, inputs)
		for k := range ins {
			ins[k] = make([]float64, n)
			for i := range n {
				ins[k][i] = 90 * r.Float64()
			}
		}
		outs := [][]float64{make([]float64, n), make([]float64, n)}
		f.(*funcionPS).EvalLote(ins, outs, n)
		ip := &interpretePS{prog: prog, dom: dom, rng: rng, nOut: 2}
		for i := range n {
			var o [2]float64
			var in []float64
			for k := range ins {
				in = append(in, ins[k][i])
			}
			ip.Eval(in, o[:])
			if o[0] != outs[0][i] || o[1] != outs[1][i] {
				t.Fatalf("kind %d at %v: %v %v, not %v", kind, in, outs[0][i], outs[1][i], o)
			}
		}
	}
}
