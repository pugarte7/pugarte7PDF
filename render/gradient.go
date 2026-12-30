package render

import (
	"math"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// gradientTable holds the colours of a function along the axis of a gradient. A step is a quarter to a half of a pixel and every entry is the mean of
// what is around it, so that stops much finer than a pixel blend instead of beating against the grid; between entries the colour is interpolated.
type gradientTable struct {
	f      Funcion
	space  EspacioColor
	t0, t1 float64
	steps  int           // over the whole axis: only the tiles that are asked for are worked out
	ends   [2][3]float32 // the colours beyond the ends
	made   *atomic.Int64

	mu    sync.Mutex // held to work out a tile
	tiles sync.Map   // of []float32, by number
	many  int        // tiles in it
}

const (
	gradientTileBits = 10
	gradientTile     = 1 << gradientTileBits // steps
	// maxGradientTiles: how many are kept, of all the gradients together (12 KB each).
	maxGradientTiles = 2 << 10
	maxGradientSteps = 1 << 40
)

type gradientKey struct {
	f      Funcion
	space  EspacioColor
	t0, t1 float64
	steps  int
}

// gradient gives the table of f between t0 and t1 for an axis of that many pixels. It is kept: a drawing may use the same gradient in thousands of
// places.
func (c *Caches) gradient(f Funcion, space EspacioColor, t0, t1, pixels float64) *gradientTable {
	steps := 1
	for float64(steps) < 2*pixels && steps < maxGradientSteps {
		steps *= 2
	}
	k := gradientKey{f, space, t0, t1, steps}
	keep := reflect.TypeOf(f).Comparable() && reflect.TypeOf(space).Comparable() && t0 == t0 && t1 == t1
	if keep {
		c.mu.Lock()
		g := c.degradados[k]
		c.mu.Unlock()
		if g != nil {
			return g
		}
	}
	g := &gradientTable{f: f, space: space, t0: t0, t1: t1, steps: steps, made: &c.trozosDegradado}
	g.add([]gradientSample{{0, t0, 1}, {1, t1, 1}}, func(i int) []float32 { return g.ends[i][:] })
	if keep {
		c.mu.Lock()
		if len(c.degradados) >= maxGradientTiles || c.trozosDegradado.Load() >= maxGradientTiles {
			clear(c.degradados)
			c.trozosDegradado.Store(0)
		}
		c.degradados[k] = g
		c.mu.Unlock()
	}
	return g
}

// paint writes the colours at those places of the axis, in steps from its start. NaN is nowhere.
func (g *gradientTable) paint(places []float64, out []float32) {
	last := float64(g.steps)
	current, tile := -1, []float32(nil)
	for i, z := range places {
		o := out[4*i : 4*i+4 : 4*i+4]
		if z > 0 && z < last {
			k := int(z)
			if n := k >> gradientTileBits; n != current {
				current, tile = n, g.tile(n)
			}
			f := float32(z - float64(k))
			p := tile[3*(k&(gradientTile-1)):][:6]
			o[0], o[1], o[2], o[3] = p[0]+f*(p[3]-p[0]), p[1]+f*(p[4]-p[1]), p[2]+f*(p[5]-p[2]), 1
			continue
		}
		if z != z {
			o[3] = 0
			continue
		}
		e := &g.ends[0]
		if z > 0 {
			e = &g.ends[1]
		}
		o[0], o[1], o[2], o[3] = e[0], e[1], e[2], 1
	}
}

// tile gives the entries of gradientTile steps from the nth on, and the one after.
func (g *gradientTable) tile(n int) []float32 {
	if t, ok := g.tiles.Load(n); ok {
		return t.([]float32)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if t, ok := g.tiles.Load(n); ok {
		return t.([]float32)
	}
	if g.many++; g.many > maxGradientTiles/8 {
		g.tiles.Clear()
		g.many = 1
	}
	t := g.work(n * gradientTile)
	g.tiles.Store(n, t)
	g.made.Add(1)
	return t
}

// gradientSample is the colour of the function at t, which counts for that much in an entry.
type gradientSample struct {
	entry  int
	t      float64
	weight float32
}

func (g *gradientTable) work(first int) []float32 {
	count := min(g.steps-first, gradientTile) + 1
	out := make([]float32, 3*count)
	entry := func(i int) []float32 { return out[3*i : 3*i+3] }
	around := func(i int) (a, b float64) {
		return max(float64(first+i)-0.5, 0), min(float64(first+i)+0.5, float64(g.steps))
	}
	samples := make([]gradientSample, 0, count)
	start, _ := around(0)
	_, end := around(count - 1)
	if cuts, known := g.cuts(start, end); known {
		// The function is a straight line, or nearly, between cuts: its mean there is its middle.
		for i := range count {
			a, b := around(i)
			n := 0
			for n < len(cuts) && cuts[n] <= b {
				n++
			}
			if n == 0 {
				samples = append(samples, gradientSample{i, g.at(float64(first + i)), 1})
				continue
			}
			whole := float32(b - a)
			for _, c := range append(cuts[:n:n], b) {
				if c > a {
					samples = append(samples, gradientSample{i, g.at((a + c) / 2), float32(c-a) / whole})
					a = c
				}
			}
			cuts = cuts[n:]
		}
		g.add(samples, entry)
		return out
	}
	// It may change anywhere: a look every few steps, and another between each two in case it goes at their pace. Where they make no straight line,
	// more. A program may be of several megabytes.
	stride := min(4, count-1)
	looks := (count - 1) / stride
	between := make([]float32, 3*looks)
	turn := func(i int) float64 { x := float64(first+i) * (math.Sqrt(5) - 1) / 2; return x - math.Floor(x) }
	for k := range looks + 1 {
		samples = append(samples, gradientSample{k * stride, g.at(float64(first + k*stride)), 1})
	}
	for k := range looks {
		samples = append(samples, gradientSample{count + k, g.at(float64(first) + float64(stride)*(float64(k)+turn(k))), 1})
	}
	g.add(samples, func(i int) []float32 {
		if i < count {
			return entry(i)
		}
		return between[3*(i-count) : 3*(i-count)+3]
	})
	rough := make([]bool, count)
	for k := range looks {
		p, q, m, f := entry(k*stride), entry((k+1)*stride), between[3*k:3*k+3], float32(turn(k))
		for c := range 3 {
			bend, jump := absF(m[c]-p[c]-f*(q[c]-p[c])), absF(q[c]-p[c])
			if bend > 0.5/255 || jump > 0.25 {
				near := 0
				if max(bend, jump) > 0.25 {
					near = 6 // stripes: some looks fall on the same colour
				}
				for i := max(k-near, 0) * stride; i <= min(k+1+near, looks)*stride; i++ {
					rough[i] = true
				}
			}
			for i := 1; i < stride; i++ {
				entry(k*stride + i)[c] = p[c] + (q[c]-p[c])*float32(i)/float32(stride)
			}
		}
	}
	const n = 8
	samples = samples[:0]
	for i, r := range rough {
		if r {
			a, b := around(i)
			for k := range n {
				samples = append(samples, gradientSample{i, g.at(a + (b-a)*(float64(k)+turn(i))/n), 1.0 / n})
			}
			clear(entry(i))
		}
	}
	g.add(samples, entry)
	return out
}

// at gives the value of the function's variable at a place of the axis.
func (g *gradientTable) at(z float64) float64 {
	if z >= float64(g.steps) {
		return g.t1
	}
	return g.t0 + (g.t1-g.t0)*z/float64(g.steps)
}

// cuts gives the places from a to b where the function may jump or turn, in order, if that is known.
func (g *gradientTable) cuts(a, b float64) ([]float64, bool) {
	if g.t0 == g.t1 {
		return nil, true
	}
	p, q := g.at(a), g.at(b)
	places, known := quiebres(g.f, min(p, q), max(p, q), nil)
	for i, t := range places {
		places[i] = (t - g.t0) / (g.t1 - g.t0) * float64(g.steps)
	}
	slices.Sort(places)
	return places, known
}

// add works out the samples and adds each to its entry.
func (g *gradientTable) add(samples []gradientSample, entry func(i int) []float32) {
	n, outputs := g.space.N(), g.f.NumSalidas()
	values := evalMany(g.f, samples)
	out := make([]float64, max(8, n, outputs))
	var in [1]float64
	for i, s := range samples {
		if values != nil {
			clear(out)
			copy(out, values[i*outputs:(i+1)*outputs])
		} else {
			in[0] = s.t
			g.f.Eval(in[:], out[:max(n, outputs)])
		}
		r, gr, b := g.space.RGB(out[:n])
		e := entry(s.entry)
		e[0] += s.weight * r
		e[1] += s.weight * gr
		e[2] += s.weight * b
	}
}

// evalMany evaluates a program at all the samples, in lots and among several threads, for it may be of several megabytes. nil with other functions.
func evalMany(f Funcion, samples []gradientSample) []float64 {
	ps, ok := f.(*funcionPS)
	if !ok || ps.nIn != 1 || ps.nOut == 0 {
		return nil
	}
	values := make([]float64, len(samples)*ps.nOut)
	eval := func(a, b int) {
		in := make([]float64, b-a)
		for i := range in {
			in[i] = samples[a+i].t
		}
		outs := make([][]float64, ps.nOut)
		for k := range outs {
			outs[k] = make([]float64, b-a)
		}
		ps.EvalLote([][]float64{in}, outs, b-a)
		for k, o := range outs {
			for i, v := range o {
				values[(a+i)*ps.nOut+k] = v
			}
		}
	}
	const lot = 32
	start := time.Now()
	eval(0, min(lot, len(samples)))
	threads := 1
	if time.Since(start) > 100*time.Microsecond {
		threads = runtime.GOMAXPROCS(0)
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	rest := func() {
		for k := int(next.Add(lot)); k < len(samples); k = int(next.Add(lot)) {
			eval(k, min(k+lot, len(samples)))
		}
	}
	for range threads - 1 {
		wg.Go(rest)
	}
	rest()
	wg.Wait()
	return values
}
