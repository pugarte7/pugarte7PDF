package render

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"slices"
	"testing"
)

// testJPEG writes the JPEGs that the encoder of Go cannot: any sampling, scans, restarts and markers. A block is given by its
// first coefficients, in zigzag order. All quantization tables are 8 throughout, so a lone first one is the grey less 128.
type testJPEG struct {
	w, h  int
	comps []testComp
	every int // restart interval
	b     []byte
}

type testComp struct {
	id, h, v, tq byte
	block        func(x, y int) []int
}

// flat blocks, each of the level that f says.
func flat(f func(x, y int) int) func(x, y int) []int {
	return func(x, y int) []int { return []int{f(x, y) - 128} }
}

func newTestJPEG(w, h int, comps ...testComp) *testJPEG {
	return &testJPEG{w: w, h: h, comps: comps, b: []byte{0xFF, 0xD8}}
}

func (j *testJPEG) seg(code byte, data ...byte) *testJPEG {
	j.b = append(j.b, 0xFF, code)
	j.b = append(binary.BigEndian.AppendUint16(j.b, uint16(len(data)+2)), data...)
	return j
}

func (j *testJPEG) adobe(transform byte) *testJPEG {
	return j.seg(0xEE, append([]byte("Adobe\x00\x64\x00\x00\x00\x00"), transform)...)
}

func (j *testJPEG) quant(id, q byte) *testJPEG {
	return j.seg(0xDB, append([]byte{id}, slices.Repeat([]byte{q}, 64)...)...)
}

// The codes have a fixed length, 4 bits for DC and 8 for AC, and are the index of the symbol.
var testAC = func() []byte {
	s := []byte{0x00, 0xF0}
	for r := range 16 {
		for n := 1; n <= 10; n++ {
			s = append(s, byte(r<<4|n))
		}
	}
	for n := 1; n < 15; n++ {
		s = append(s, byte(n<<4))
	}
	return s
}()

func (j *testJPEG) huffman() *testJPEG {
	d := make([]byte, 17)
	d[4] = 12
	for i := range byte(12) {
		d = append(d, i)
	}
	j.seg(0xC4, d...)
	d = make([]byte, 17)
	d[0], d[8] = 0x10, byte(len(testAC))
	return j.seg(0xC4, append(d, testAC...)...)
}

func (j *testJPEG) frame(kind byte) *testJPEG {
	d := []byte{8, byte(j.h >> 8), byte(j.h), byte(j.w >> 8), byte(j.w), byte(len(j.comps))}
	for _, c := range j.comps {
		d = append(d, c.id, c.h<<4|c.v, c.tq)
	}
	return j.seg(kind, d...)
}

type testBits struct {
	b   []byte
	cur byte
	n   int
}

func (w *testBits) put(v, n int) {
	for n--; n >= 0; n-- {
		w.cur = w.cur<<1 | byte(v>>n&1)
		if w.n++; w.n == 8 {
			if w.b = append(w.b, w.cur); w.cur == 0xFF {
				w.b = append(w.b, 0)
			}
			w.cur, w.n = 0, 0
		}
	}
}

func (w *testBits) flush() {
	for w.n > 0 {
		w.put(1, 1)
	}
}

// value puts a symbol made of high and the size of v, and then v.
func (w *testBits) value(table []byte, high, v int) {
	size := bits.Len(uint(max(v, -v)))
	if table == nil {
		w.put(size, 4)
	} else {
		w.put(slices.Index(table, byte(high<<4|size)), 8)
	}
	if v < 0 {
		v += 1<<size - 1
	}
	w.put(v, size)
}

// scan writes the coefficients z0 to z1 of some components (all, if none is given). It does not refine those of AC.
func (j *testJPEG) scan(z0, z1, ah, al int, which ...int) *testJPEG {
	if which == nil {
		for i := range j.comps {
			which = append(which, i)
		}
	}
	d := []byte{byte(len(which))}
	maxH, maxV := 1, 1
	for _, c := range j.comps {
		maxH, maxV = max(maxH, int(c.h)), max(maxV, int(c.v))
	}
	for _, i := range which {
		d = append(d, j.comps[i].id, 0)
	}
	if j.every > 0 {
		j.seg(0xDD, byte(j.every>>8), byte(j.every))
	}
	j.seg(0xDA, append(d, byte(z0), byte(z1), byte(ah<<4|al))...)
	up := func(a, b int) int { return (a + b - 1) / b }
	across, down := up(j.w, 8*maxH), up(j.h, 8*maxV)
	if c := j.comps[which[0]]; len(which) == 1 {
		across, down = up(up(j.w*int(c.h), maxH), 8), up(up(j.h*int(c.v), maxV), 8)
	}
	w, before, done := &testBits{}, [4]int{}, 0
	endRun := func() {
		if done > 0 {
			n := bits.Len(uint(done)) - 1
			w.put(slices.Index(testAC, byte(n<<4)), 8)
			w.put(done-1<<n, n)
			done = 0
		}
	}
	for u := range across * down {
		if j.every > 0 && u > 0 && u%j.every == 0 {
			endRun()
			w.flush()
			w.b = append(w.b, 0xFF, 0xD0+byte(u/j.every-1)&7)
			before = [4]int{}
		}
		for _, i := range which {
			h, v := int(j.comps[i].h), int(j.comps[i].v)
			if len(which) == 1 {
				h, v = 1, 1
			}
			for k := range h * v {
				c := append(j.comps[i].block(u%across*h+k%h, u/across*v+k/h), make([]int, 64)...)
				if z0 == 0 && ah > 0 {
					w.put(c[0]>>al&1, 1)
				} else if z0 == 0 {
					w.value(nil, 0, c[0]>>al-before[i])
					before[i] = c[0] >> al
				}
				run := 0
				for z := max(z0, 1); z <= z1; z++ {
					x := c[z] / (1 << al)
					if x == 0 {
						run++
						continue
					}
					endRun()
					for ; run > 15; run -= 16 {
						w.put(1, 8)
					}
					w.value(testAC, run, x)
					run = 0
				}
				if run > 0 && z0 > 0 {
					done++
				} else if run > 0 {
					w.put(0, 8)
				}
			}
		}
	}
	endRun()
	w.flush()
	j.b = append(j.b, w.b...)
	return j
}

func (j *testJPEG) end() []byte { return append(j.b, 0xFF, 0xD9) }

// drawJPEG draws the image of w x h samples with those entries in its dictionary, a pixel each, and gives the pixels.
func drawJPEG(t *testing.T, w, h int, dict string, b []byte) func(x, y int) [3]int {
	t.Helper()
	d, p := docOf(t, "/XObject << /I 5 0 R >>", [2]string{"", "1000 0 0 1000 0 0 cm /I Do"},
		[2]string{fmt.Sprintf("/Subtype /Image /Filter /DCTDecode /BitsPerComponent 8 /Width %d /Height %d %s", w, h, dict), string(b)})
	px := DibujarPagina(d, p, w, h, NuevasCaches())
	return func(x, y int) [3]int {
		i := 3 * (y*w + x)
		return [3]int{int(px[i]), int(px[i+1]), int(px[i+2])}
	}
}
