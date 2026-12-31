//go:build arm64 && (darwin || linux)

package render

// Long integer recurrences in 16-bit lanes.
//
// When a stretch of a PostScript function repeats many times over a state of two integers and everything is taken modulo
// one small number m, only remainders matter, and they fit in 16 bits: eight pixels per register instead of four. Two
// kinds are compiled here; the rest stays with the general compiler (psjit_arm64.go).
//
//   - m odd: any mix of sums and products in which the only variables multiplied by each other are multiples of the same
//     one. The state is followed as linear forms of the last two numbers squared, so what is not a square costs
//     nothing, and completing the square leaves one step per square, u = q² + c·v + k (the idea is GraimitoPDF's).
//   - m a power of two: rounds (a, b) -> (b, a ∘ (b·w + k)), where ∘ adds or xors and w is b or a constant. Carries never
//     go down, so nothing has to be reduced until the end.
//
// The conditions are checked on the program and on the ranges of its values, and the results are the interpreter's bits.

import (
	"math"
	"os"
	"runtime"
	"sync"
	"unsafe"
)

// GOPDF_NOCHAINS=1 leaves these stretches to the general compiler, to compare.
var noChains = os.Getenv("GOPDF_NOCHAINS") != ""

const (
	minChain   = 64 // repetitions that pay for compiling
	passSquare = 8  // steps per pass over the lanes, m odd
	passRound  = 4  // the same, m a power of two
	together   = 4  // groups of lanes that go at the same time, m odd
)

// residueChain is a compiled stretch. The kernels work on two arrays of lanes: a, the number to be squared or multiplied
// next, and b, the other one.
type residueChain struct {
	mod     int64
	pow2    bool
	steps   int
	code    *tramoJIT // only for its memory
	whole   uintptr   // a pass of several steps, and of one
	single  uintptr
	head    [8]int16
	params  []int16   // of the whole passes and then of the steps left over
	jumps   []uintptr // m a power of two: the code of each pass
	in, out [2][3]int64
}

// chainArgs is what the kernels get in R0.
type chainArgs struct {
	a, b   unsafe.Pointer
	groups uint64
	params unsafe.Pointer
	passes uint64
	jumps  unsafe.Pointer
	head   unsafe.Pointer
	room   unsafe.Pointer // for the constants of a pass, repeated in the eight lanes: loading them is free, copying them is not
}

// chainOf compiles the stretch, or gives nil. in are the ranges of its state on entering.
func (t *tramoPS) chainOf(in []rango) *residueChain {
	if noChains || t.reps < minChain || t.constante || len(in) != 2 || t.periodo[0].nIn != 2 {
		return nil
	}
	m, ok := t.onlyModulus(in)
	if !ok {
		return nil
	}
	c := &residueChain{mod: m, pow2: m&(m-1) == 0}
	if c.pow2 {
		ok = c.rounds(t)
	} else {
		ok = c.squares(t)
	}
	if !ok {
		return nil
	}
	return c
}

// withChains looks for the stretches that can be chains, all at once. in are the ranges of what the first one gets.
func withChains(all []tramoPS, in []rango) []tramoPS {
	parts := make([][]tramoPS, len(all))
	var wg sync.WaitGroup
	for i := range all {
		t := &all[i]
		if len(in) != t.periodo[0].nIn {
			in = make([]rango, t.periodo[0].nIn)
		}
		_, out := t.rangosTramo(in, nil)
		if t.reps > minChain {
			mine := in
			wg.Go(func() { parts[i] = t.chained(mine) })
		}
		in = out
	}
	wg.Wait()
	var out []tramoPS
	for i := range all {
		if parts[i] == nil {
			parts[i] = all[i : i+1]
		}
		out = append(out, parts[i]...)
	}
	return out
}

// chained gives the stretch as it is or, if it has to end at another point of its period to leave remainders, in three
// parts of which the second is a chain. Nil if there is none.
func (t *tramoPS) chained(in []rango) []tramoPS {
	if t.constante || len(t.vigilar) > 0 {
		return nil
	}
	if c := t.chainOf(in); c != nil {
		t.chain = c
		return []tramoPS{*t}
	}
	for s := 1; s < len(t.periodo) && len(t.contadores) == 0; s++ {
		parts := t.girar(s)
		_, mid := parts[0].rangosTramo(in, nil)
		if c := parts[1].chainOf(mid); c != nil {
			parts[1].chain = c
			return parts
		}
	}
	return nil
}

// onlyModulus gives the one divisor of the stretch, once it is sure that all its values are integers a float64 holds,
// that no remainder is taken of a negative one and that both numbers of the state end every repetition in [0, m).
func (t *tramoPS) onlyModulus(in []rango) (int64, bool) {
	np, m := len(t.periodo), rango{}
	for j, p := range t.periodo {
		for _, i := range p.instr {
			if i.op == psMod {
				if i.b >= 0 {
					return 0, false
				}
				r := t.rangoParametro(j, int(-i.b-1))
				if !r.ok || r.lo != r.hi || m.ok && r != m {
					return 0, false
				}
				m = r
			}
		}
	}
	if !m.ok || !m.ent || m.lo < 2 || m.lo > 1<<15 {
		return 0, false
	}
	S, _ := t.rangosTramo(in, nil)
	natural := func(r rango) bool { return r.ok && r.ent && r.lo >= 0 && r.hi < 1<<52 }
	for j, p := range t.periodo {
		if len(S) != p.nIn {
			return 0, false
		}
		R := make([]rango, p.nReg)
		copy(R, S)
		opnd := func(o int32) rango {
			if o >= 0 {
				return R[o]
			}
			return t.rangoParametro(j, int(-o-1))
		}
		for _, i := range p.instr {
			b, c := leeOperandos(i.op)
			var rb, rc rango
			ra := opnd(i.a)
			if b {
				rb = opnd(i.b)
			}
			if c {
				rc = opnd(i.c)
			}
			r := rangoOperacion(i.op, i.tp, ra, rb, rc)
			if !r.ok || !r.ent || r.lo <= -1<<52 || r.hi >= 1<<52 {
				return 0, false
			}
			switch i.op {
			case psMod:
				if !natural(ra) {
					return 0, false
				}
			case psAnd, psOr, psXor:
				if !natural(ra) || !natural(rb) {
					return 0, false
				}
			}
			R[i.d] = r
		}
		S = make([]rango, len(p.salidas))
		for k, s := range p.salidas {
			S[k] = R[s]
		}
		if j == np-1 {
			for _, r := range S {
				if !natural(r) || r.hi >= m.lo {
					return 0, false
				}
			}
		}
	}
	return int64(m.lo), len(S) == 2
}

// ---------------------------------------------------------------- m odd

// linear is s·q² + q·q' + v·v' + k modulo m, where q' is the number squared last and v' the one before it.
type linear struct {
	s, q, v, k uint32
	lost       bool // it depended on a number that is no longer kept
}

type square struct{ c, k uint32 }

type squareTrace struct {
	m, half uint32
	inv     []uint32
	steps   []square
	in      [2][3]uint32
	begun   bool
	shiftV  uint32 // what the register of v' holds on top of it
	live    []linear
}

func (z *squareTrace) mul(a, b uint32) uint32 { return a * b % z.m }
func (z *squareTrace) neg(a uint32) uint32    { return (z.m - a) % z.m }

func (z *squareTrace) scale(f linear, c uint32) linear {
	return linear{s: z.mul(f.s, c), q: z.mul(f.q, c), v: z.mul(f.v, c), k: z.mul(f.k, c), lost: f.lost}
}

func (z *squareTrace) add(f, g linear) linear {
	return linear{s: (f.s + g.s) % z.m, q: (f.q + g.q) % z.m, v: (f.v + g.v) % z.m, k: (f.k + g.k) % z.m, lost: f.lost || g.lost}
}

// product multiplies f by g if one of them is a constant or g = r·f + d.
func (z *squareTrace) product(f, g linear) (linear, bool) {
	if f.s|f.q|f.v == 0 {
		f, g = g, f
	}
	if g.s|g.q|g.v == 0 {
		return z.scale(f, g.k), true
	}
	r := uint32(0)
	for _, c := range [3][2]uint32{{f.s, g.s}, {f.q, g.q}, {f.v, g.v}} {
		if c[0] != 0 {
			r = z.mul(c[1], z.inv[c[0]])
			break
		}
	}
	d := z.add(g, z.scale(f, z.neg(r)))
	if d.s|d.q|d.v != 0 {
		return linear{}, false
	}
	f, sq, ok := z.square(f)
	return z.add(z.scale(sq, r), z.scale(f, d.k)), ok
}

// square gives f², and f again because the numbers it is written over may change.
func (z *squareTrace) square(f linear) (self, sq linear, ok bool) {
	switch {
	case !z.begun:
		z.begin(f)
		f = linear{q: 1}
	case f.s != 0:
		a := f.s
		if !z.step(f) {
			return f, f, false
		}
		f = linear{q: a}
	case f.v != 0:
		return f, f, false
	}
	return f, linear{s: z.mul(f.q, f.q), q: z.mul(2, z.mul(f.q, f.k)), k: z.mul(f.k, f.k)}, true
}

// begin makes f, the first number squared, the first q'. Until then the forms are over the two inputs.
func (z *squareTrace) begin(f linear) {
	z.begun = true
	z.in[0] = [3]uint32{f.q, f.v, f.k}
	if f.v == 0 {
		z.in[1] = [3]uint32{0, 1, 0}
		i := z.inv[f.q]
		z.rewrite(func(g linear) linear {
			c := z.mul(g.q, i)
			return linear{q: c, v: g.v, k: (g.k + z.neg(z.mul(c, f.k))) % z.m}
		})
		return
	}
	z.in[1] = [3]uint32{1, 0, 0}
	i := z.inv[f.v]
	z.rewrite(func(g linear) linear {
		c := z.mul(g.v, i)
		return linear{q: c, v: (g.q + z.neg(z.mul(c, f.q))) % z.m, k: (g.k + z.neg(z.mul(c, f.k))) % z.m}
	})
}

// step keeps f/s = q'² + b·q' + c·v' + k as the new q', and the old one as v'. The square is completed by having the
// register of q' hold q' + b/2, which only takes changing the constant of the step that wrote it.
func (z *squareTrace) step(f linear) bool {
	i := z.inv[f.s]
	if i == 0 {
		return false
	}
	f = z.scale(f, i)
	h := z.mul(f.q, z.half)
	last := &z.in[0][2]
	if n := len(z.steps); n > 0 {
		last = &z.steps[n-1].k
	}
	*last = (*last + h) % z.m
	z.steps = append(z.steps, square{f.v, (f.k + z.neg(z.mul(h, h)) + z.neg(z.mul(f.v, z.shiftV))) % z.m})
	z.shiftV = h
	z.rewrite(func(g linear) linear {
		return linear{
			q:    g.s,
			v:    (g.q + z.neg(z.mul(g.s, f.q))) % z.m,
			k:    (g.k + z.neg(z.mul(g.s, f.k))) % z.m,
			lost: g.lost || g.v != z.mul(g.s, f.v),
		}
	})
	return true
}

func (z *squareTrace) rewrite(to func(linear) linear) {
	for i := range z.live {
		z.live[i] = to(z.live[i])
	}
}

// squares follows the program through all its repetitions.
func (c *residueChain) squares(t *tramoPS) bool {
	scale, quotient := squareScale(int(c.mod))
	if scale == 0 {
		return false
	}
	m := uint32(c.mod)
	z := &squareTrace{m: m, half: (m + 1) / 2, inv: inverses(m)}
	state := [2]linear{{q: 1}, {v: 1}}
	regs := make([]linear, 0, 16)
	for r := 0; r < t.reps*len(t.periodo); r++ {
		p, params := t.periodo[r%len(t.periodo)], t.params[r]
		regs = append(regs[:0], state[:]...)
		opnd := func(o int32) linear {
			if o >= 0 {
				return regs[o]
			}
			k := int64(params[-o-1]) % c.mod
			return linear{k: uint32((k + c.mod) % c.mod)}
		}
		for _, i := range p.instr {
			var f linear
			ok := true
			z.live = regs
			switch i.op {
			case opDifundir, psCvi, psCvr, psTruncate, psFloor, psCeiling, psRound, psMod:
				f = opnd(i.a)
			case psAdd:
				f = z.add(opnd(i.a), opnd(i.b))
			case psSub:
				f = z.add(opnd(i.a), z.scale(opnd(i.b), m-1))
			case psMul:
				a, b := opnd(i.a), opnd(i.b)
				if f, ok = z.product(a, b); a.lost || b.lost {
					return false
				}
			case opSel:
				if i.a >= 0 {
					return false
				}
				f = opnd(i.c)
				if params[-i.a-1] != 0 {
					f = opnd(i.b)
				}
			default:
				return false
			}
			if !ok || f.lost || int(i.d) != len(regs) {
				return false
			}
			regs = append(regs, f)
		}
		if len(p.salidas) != 2 {
			return false
		}
		state = [2]linear{regs[p.salidas[0]], regs[p.salidas[1]]}
	}
	z.live = state[:]
	for k := range state {
		if state[k].s != 0 && !z.step(state[k]) {
			return false
		}
	}
	for k, f := range state {
		if f.lost || f.s != 0 {
			return false
		}
		c.out[k] = [3]int64{int64(f.q), int64(f.v), int64((f.k + z.neg(z.mul(f.v, z.shiftV))) % m)}
	}
	if !z.begun {
		z.in = [2][3]uint32{{1, 0, 0}, {0, 1, 0}}
	}
	for k, f := range z.in {
		c.in[k] = [3]int64{int64(f[0]), int64(f[1]), int64(f[2])}
	}

	c.steps = len(z.steps)
	c.head = [8]int16{int16(m), int16(quotient), int16(scale)}
	center := func(v uint32) int {
		if v > m/2 {
			return int(v) - int(m)
		}
		return int(v)
	}
	rest := c.steps % passSquare
	for from := 0; from < c.steps; {
		n := passSquare
		if from >= c.steps-rest {
			n = 1
		}
		row := make([]int16, 4*n)
		for i, s := range z.steps[from : from+n] {
			a, k := center(s.c), center(s.k)
			row[i], row[n+i] = int16(a), int16(a*scale)
			row[2*n+i], row[3*n+i] = int16(k), int16(math.Round(float64(k*scale*scale)/(1<<15)))
		}
		c.params = append(c.params, row...)
		from += n
	}
	return c.load(emitSquares)
}

// inverses gives the inverse of every number modulo m, 0 for those without one.
func inverses(m uint32) []uint32 {
	inv := make([]uint32, m)
	for a := uint32(1); a < m; a++ {
		if inv[a] != 0 {
			continue
		}
		r0, r1, s0, s1 := int64(m), int64(a), int64(0), int64(1)
		for r1 != 0 {
			q := r0 / r1
			r0, r1, s0, s1 = r1, r0-q*r1, s1, s0-q*s1
		}
		if r0 == 1 {
			i := uint32((s0%int64(m) + int64(m)) % int64(m))
			inv[a], inv[i] = i, a
		}
	}
	return inv
}

// squareScale gives the factor s and the quotient with which u = q² + c·v + k is reduced in 16 bits. The low halves of
// the products are exact modulo 2^16. The number of times m goes into u comes from the high halves of the same products with q, v and
// c multiplied by s, h = u·s²/2^15 within 1.5, times 2^30/(s²·m) rounded. What is left stays within bound, which has to
// hold for the numbers of the next step too and leave room for h. s is 0 if there is none.
func squareScale(m int) (s, quotient int) {
	best := math.Inf(1)
	for f := 1; f <= 64; f++ {
		q := math.Round((1 << 30) / float64(f*f*m))
		if q > math.MaxInt16 || q < 1 {
			continue
		}
		off := math.Abs(float64(f*f)*q/(1<<30) - 1/float64(m))
		half := float64(m) / 2
		bound := half
		for range 100 {
			most := bound*bound + half*bound + half
			next := math.Ceil(float64(m)*(0.5+1.5*q/(1<<15)+most*off)) + 1
			if next <= bound {
				if float64(f)*bound < math.MaxInt16 && most*float64(f*f)/(1<<15)+2 < math.MaxInt16 && bound < best {
					best, s, quotient = bound, f, int(q)
				}
				break
			}
			if bound = next; bound > math.MaxInt16 {
				break
			}
		}
	}
	return s, quotient
}

// ---------------------------------------------------------------- m a power of two

// round is b ∘ (a·w + k): the new a, the old one becoming b.
type round struct {
	c, k        uint16
	square, xor bool
}

// term is what a register of the program holds, modulo 2^16: input i plus k, or a·w + k, or the round of both.
type term struct {
	kind  uint8
	input int8
	round
}

const (
	termConst   = iota // k
	termInput          // the input plus k
	termProduct        // input·w + k
	termRound          // the other input ∘ (input·w + k)
)

func (c *residueChain) rounds(t *tramoPS) bool {
	first := int8(-1) // the input that is multiplied: it stays in the state, in the other's place
	list := make([]round, 0, t.reps)
	regs := make([]term, 0, 16)
	for r := range t.reps {
		state := [2]term{{kind: termInput, input: 0}, {kind: termInput, input: 1}}
		for j, p := range t.periodo {
			params := t.params[r*len(t.periodo)+j]
			regs = append(regs[:0], state[:]...)
			opnd := func(o int32) term {
				if o >= 0 {
					return regs[o]
				}
				return term{round: round{k: uint16(int64(params[-o-1]))}}
			}
			for _, i := range p.instr {
				var f term
				ok := true
				switch i.op {
				case opDifundir, psCvi, psCvr, psTruncate, psFloor, psCeiling, psRound, psMod:
					f = opnd(i.a)
				case psAdd, psXor:
					f, ok = combine(opnd(i.a), opnd(i.b), i.op == psXor)
				case psMul:
					f, ok = multiply(opnd(i.a), opnd(i.b))
				case opSel:
					if i.a >= 0 {
						return false
					}
					f = opnd(i.c)
					if params[-i.a-1] != 0 {
						f = opnd(i.b)
					}
				default:
					return false
				}
				if !ok || int(i.d) != len(regs) {
					return false
				}
				regs = append(regs, f)
			}
			if len(p.salidas) != 2 {
				return false
			}
			state = [2]term{regs[p.salidas[0]], regs[p.salidas[1]]}
		}
		// One of the two has to be the round, in the place of the input it multiplies, and the other that input as it was.
		n := int8(0)
		if state[1].kind == termRound {
			n = 1
		}
		if s, o := state[n], state[1-n]; s.kind != termRound || s.input != n || o.kind != termInput || o.input != n || o.k != 0 || first >= 0 && first != n {
			return false
		}
		first = n
		list = append(list, state[n].round)
	}
	c.steps = len(list)
	c.in = [2][3]int64{{int64(1 - first), int64(first), 0}, {int64(first), int64(1 - first), 0}}
	c.out = c.in

	kinds := map[uint32]uintptr{}
	kindOf := func(rs []round) uint32 {
		k := uint32(len(rs))
		for _, r := range rs {
			k <<= 2
			if r.square {
				k |= 1
			}
			if r.xor {
				k |= 2
			}
		}
		return k
	}
	var order []uint32
	for from := 0; from < c.steps; {
		n := passRound
		if c.steps-from < n {
			n = 1
		}
		var row [8]int16
		for i, r := range list[from : from+n] {
			row[i], row[4+i] = int16(r.c), int16(r.k)
		}
		c.params = append(c.params, row[:]...)
		k := kindOf(list[from : from+n])
		if _, ok := kinds[k]; !ok {
			kinds[k] = 0
			order = append(order, k)
		}
		c.jumps = append(c.jumps, uintptr(k))
		from += n
	}
	if !c.load(func(a *ensamblador) (whole, single int) { return emitRounds(a, order, kinds) }) {
		return false
	}
	for i, k := range c.jumps {
		c.jumps[i] = c.code.codigo + kinds[uint32(k)]
	}
	return true
}

func multiply(f, g term) (term, bool) {
	if f.kind == termConst {
		f, g = g, f
	}
	switch {
	case f.kind == termConst:
		return term{round: round{k: f.k * g.k}}, true
	case f.kind != termInput || f.k != 0:
		return term{}, false
	case g.kind == termConst:
		return term{kind: termProduct, input: f.input, round: round{c: g.k}}, true
	}
	return term{kind: termProduct, input: f.input, round: round{square: true}}, g == f
}

func combine(f, g term, xor bool) (term, bool) {
	if f.kind > g.kind {
		f, g = g, f
	}
	switch {
	case f.kind == termConst && xor:
		return term{round: round{k: f.k ^ g.k}}, g.kind == termConst
	case f.kind == termConst:
		g.k += f.k
		return g, !g.xor
	case f.kind != termInput || g.kind != termProduct || f.input == g.input || xor && f.k != 0:
		return term{}, false
	}
	g.kind, g.xor = termRound, xor
	g.k += f.k
	return g, true
}

// ---------------------------------------------------------------- running

func (c *residueChain) load(emit func(*ensamblador) (whole, single int)) bool {
	a := &ensamblador{pool: map[[2]uint64]int{}}
	whole, single := emit(a)
	if !a.cerrar() {
		return false
	}
	c.code = &tramoJIT{instr: a.c}
	if cargarJIT([]*tramoJIT{c.code}) != nil {
		return false
	}
	c.whole, c.single = c.code.codigo+uintptr(4*whole), c.code.codigo+uintptr(4*single)
	return true
}

// run takes the n lanes of l.S through the stretch.
func (c *residueChain) run(l *lotePS, n int) bool {
	groups := (n + 8*together - 1) / (8 * together) * together
	if len(l.S) != 2 || 8*groups > 4*l.L {
		return false
	}
	bufA, bufB := l.pedir(), l.pedir()
	a := unsafe.Slice((*int16)(unsafe.Pointer(&bufA[0])), 8*groups)
	b := unsafe.Slice((*int16)(unsafe.Pointer(&bufB[0])), 8*groups)
	x, y := l.S[0][:n], l.S[1][:n]
	reduce := func(f [3]int64, x, y float64) int64 { return (f[0]*int64(x) + f[1]*int64(y) + f[2]) % c.mod }
	center := func(v int64) int16 {
		if v < 0 { // only the state it starts from can be negative
			v += c.mod
		}
		if 2*v > c.mod && !c.pow2 {
			v -= c.mod
		}
		return int16(v)
	}
	for i := range x {
		a[i], b[i] = center(reduce(c.in[0], x[i], y[i])), center(reduce(c.in[1], x[i], y[i]))
	}
	clear(a[n:])
	clear(b[n:])

	size, stride := passSquare, 4*passSquare
	if c.pow2 {
		size, stride = passRound, 8
	}
	passes := c.steps / size
	args := chainArgs{a: unsafe.Pointer(&a[0]), b: unsafe.Pointer(&b[0]), groups: uint64(groups),
		head: unsafe.Pointer(&c.head), room: unsafe.Pointer(&l.tmp[0][:32][0])}
	if passes > 0 {
		args.params, args.passes = unsafe.Pointer(&c.params[0]), uint64(passes)
		if c.pow2 {
			args.jumps = unsafe.Pointer(&c.jumps[0])
		}
		llamar(c.whole, unsafe.Pointer(&args))
	}
	for i := range c.steps % size {
		at := passes * stride
		if c.pow2 {
			args.params, args.jumps = unsafe.Pointer(&c.params[at+8*i]), unsafe.Pointer(&c.jumps[passes+i])
		} else {
			args.params = unsafe.Pointer(&c.params[at+4*i])
		}
		args.passes = 1
		llamar(c.single, unsafe.Pointer(&args))
		a, b = b, a
		args.a, args.b = args.b, args.a
	}
	runtime.KeepAlive(c)

	for i := range x {
		if c.pow2 {
			v := [2]int64{int64(a[i]) & (c.mod - 1), int64(b[i]) & (c.mod - 1)}
			x[i] = float64(c.out[0][0]*v[0] + c.out[0][1]*v[1])
			y[i] = float64(c.out[1][0]*v[0] + c.out[1][1]*v[1])
			continue
		}
		p, q := int64(a[i])+c.mod*8, int64(b[i])+c.mod*8
		x[i] = float64((c.out[0][0]*p + c.out[0][1]*q + c.out[0][2]) % c.mod)
		y[i] = float64((c.out[1][0]*p + c.out[1][1]*q + c.out[1][2]) % c.mod)
	}
	l.soltar(bufA)
	l.soltar(bufB)
	return true
}

// ---------------------------------------------------------------- code

// Eight lanes of 16 bits; the ones that end in E take one lane of the last register, which has to be V0 to V15.
const (
	hADD       = 0x4E608400
	hMUL       = 0x4E609C00
	hMLA       = 0x4E609400
	hSQRDMLAH  = 0x6E408400
	hMULE      = 0x4F408000
	hMLAE      = 0x6F400000
	hMLSE      = 0x6F404000
	hSQRDMULHE = 0x4F40D000
	hSQRDMLAHE = 0x6F40D000
)

func (a *ensamblador) lane(enc uint32, d, n, m, i int) {
	a.v3(enc|uint32(i&1)<<20|uint32(i>>1&1)<<21|uint32(i>>2)<<11, d, n, m)
}

func (a *ensamblador) dupH(d, n, i int) {
	a.w(0x4E000400 | uint32(i<<2|2)<<16 | uint32(n)<<5 | uint32(d))
}

// ldpQ and stpQ move two registers and step the pointer over them.
func (a *ensamblador) ldpQ(t, u, n int) {
	a.w(0xACC00000 | 2<<15 | uint32(u)<<10 | uint32(n)<<5 | uint32(t))
}
func (a *ensamblador) stpQ(t, u, n int) {
	a.w(0xAC800000 | 2<<15 | uint32(u)<<10 | uint32(n)<<5 | uint32(t))
}
func (a *ensamblador) ldrQNext(t, n int) { a.w(0x3CC00400 | 16<<12 | uint32(n)<<5 | uint32(t)) }
func (a *ensamblador) strQNext(t, n int) { a.w(0x3C800400 | 16<<12 | uint32(n)<<5 | uint32(t)) }

const (
	condEQ = 0
	condNE = 1
)

// emitSquares writes the passes of 8 steps and of 1.
//
// V15 has m, the quotient and the scale; V14 the c of each step and V13 the same scaled. In X10 are the k of each step and
// what they add to the high halves.
func emitSquares(a *ensamblador) (whole, single int) {
	pass := func(n int) int {
		at := len(a.c)
		for i := range 5 {
			a.ldrX(1+i, 0, 8*i) // a, b, groups, params, passes
		}
		a.ldrX(9, 0, 48)
		a.ldrX(10, 0, 56)
		a.ldrQ(15, 9, 0)
		next := a.nueva()
		a.fijar(next)
		if n == passSquare {
			a.ldpQ(14, 13, 4)
			a.ldpQ(11, 12, 4)
			for i := range n {
				a.dupH(6, 11, i)
				a.strQ(6, 10, 16*i)
				a.dupH(6, 12, i)
				a.strQ(6, 10, 16*(n+i))
			}
		} else {
			a.w(0xFC400400 | 8<<12 | 4<<5 | 14) // ldr d14, [x4], #8
			a.dupH(13, 14, 1)
			a.dupH(6, 14, 2)
			a.strQ(6, 10, 0)
			a.dupH(6, 14, 3)
			a.strQ(6, 10, 16)
		}
		a.movX(6, 1)
		a.movX(7, 2)
		a.movX(8, 3)
		loop := a.nueva()
		a.fijar(loop)
		// Several groups of lanes take turns, so that hardly any instruction waits for the one before it.
		type group struct{ q, v, t, h, qs, vs int }
		var gs [together]group
		for g := range gs {
			for i, r := range []*int{&gs[g].q, &gs[g].v, &gs[g].t, &gs[g].h, &gs[g].qs, &gs[g].vs} {
				*r = (16 + 6*g + i) % 32 // V16 to V31 and V0 to V7
			}
		}
		each := func(f func(g *group, at int)) {
			for g := range gs {
				f(&gs[g], 16*g)
			}
		}
		each(func(g *group, at int) { a.ldrQ(g.q, 6, at) })
		each(func(g *group, at int) { a.ldrQ(g.v, 7, at) })
		each(func(g *group, _ int) { a.lane(hMULE, g.vs, g.v, 15, 2) })
		for i := range n {
			each(func(g *group, _ int) { a.lane(hMULE, g.qs, g.q, 15, 2) })
			each(func(g *group, _ int) { a.ldrQ(g.t, 10, 16*i) })
			each(func(g *group, _ int) { a.ldrQ(g.h, 10, 16*(n+i)) })
			each(func(g *group, _ int) { a.lane(hMLAE, g.t, g.v, 14, i) })
			each(func(g *group, _ int) { a.lane(hSQRDMLAHE, g.h, g.vs, 13, i) })
			each(func(g *group, _ int) { a.v3(hMLA, g.t, g.q, g.q) })
			each(func(g *group, _ int) { a.v3(hSQRDMLAH, g.h, g.qs, g.qs) })
			each(func(g *group, _ int) { a.lane(hSQRDMULHE, g.h, g.h, 15, 1) })
			each(func(g *group, _ int) { a.lane(hMLSE, g.t, g.h, 15, 0) })
			each(func(g *group, _ int) { g.q, g.v, g.t, g.qs, g.vs = g.t, g.q, g.v, g.vs, g.qs })
		}
		each(func(g *group, at int) {
			// After an even number of steps each one is back in its place; after one, the new q is where v was.
			if n%2 != 0 {
				g.q, g.v = g.v, g.q
			}
			a.strQ(g.q, 6, at)
			a.strQ(g.v, 7, at)
		})
		a.addI(6, 6, 16*together)
		a.addI(7, 7, 16*together)
		a.subsI(8, 8, together)
		a.bc(condNE, loop)
		a.subsI(5, 5, 1)
		a.bc(condNE, next)
		a.movImm(0, 0)
		a.w(0xD65F03C0)
		return at
	}
	return pass(passSquare), pass(1)
}

// emitRounds writes one loop over the lanes for every kind of pass there is: which of its rounds multiply by themselves,
// and which add. kinds gets where each one starts.
func emitRounds(a *ensamblador, order []uint32, kinds map[uint32]uintptr) (whole, single int) {
	next, end := a.nueva(), a.nueva()
	for i := range 6 {
		a.ldrX(1+i, 0, 8*i) // a, b, groups, params, passes, jumps
	}
	a.ldrX(11, 0, 56)
	a.fijar(next)
	a.cbz(5, end)
	a.subI(5, 5, 1)
	a.ldrQNext(0, 4)
	a.w(0xF8400400 | 8<<12 | 6<<5 | 9) // ldr x9, [x6], #8
	a.movX(7, 1)
	a.movX(8, 2)
	a.movX(10, 3)
	for i := range passRound {
		a.dupH(16+i, 0, 4+i)
		a.strQ(16+i, 11, 16*i)
	}
	a.w(0xD61F0000 | 9<<5) // br x9
	a.fijar(end)
	a.movImm(0, 0)
	a.w(0xD65F03C0)
	for _, k := range order {
		n := 1
		if k >= 1<<(2*passRound) {
			n = passRound
		}
		for len(a.c)%4 != 0 {
			a.w(0xD503201F) // nop
		}
		kinds[k] = uintptr(4 * len(a.c))
		loop := a.nueva()
		a.fijar(loop)
		x, y, t := 1, 2, 3
		a.ldrQ(x, 7, 0)
		a.ldrQ(y, 8, 0)
		for i := range n {
			how := k >> (2 * (n - 1 - i))
			into := y
			if how&2 != 0 {
				into = t
				a.ldrQ(t, 11, 16*i)
			}
			if how&1 != 0 {
				a.v3(hMLA, into, x, x)
			} else {
				a.lane(hMLAE, into, x, 0, i)
			}
			if how&2 != 0 {
				a.v3(vEOR, y, y, t)
			} else {
				a.v3(hADD, y, y, 16+i)
			}
			x, y = y, x
		}
		if n%2 != 0 {
			x, y = y, x
		}
		a.strQNext(x, 7)
		a.strQNext(y, 8)
		a.subsI(10, 10, 1)
		a.bc(condNE, loop)
		a.b(next)
	}
	return 0, 0
}
