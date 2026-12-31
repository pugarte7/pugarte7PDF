package render

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"strings"
	"testing"
)

// tint gives a type 4 function of n inputs and three or four outputs.
func tint(n, outputs int, program string) [2]string {
	return [2]string{fmt.Sprintf("/FunctionType 4 /Domain [%s] /Range [%s]", strings.Repeat("0 1 ", n), strings.Repeat("0 1 ", outputs)), program}
}

// The colours of an image are converted many at a time, without memory for each one.
func TestTintImageAllocations(t *testing.T) {
	const side = 300
	for _, c := range []struct {
		n, bits int
		program string
	}{
		{1, 16, "{ dup dup }"}, {2, 8, "{ dup }"}, {4, 8, "{ pop }"}, {3, 16, "{ add 2 div dup }"}, {9, 8, "{ pop pop pop pop pop pop }"},
	} {
		data := make([]byte, side*side*c.n*c.bits/8)
		rand.New(rand.NewSource(1)).Read(data)
		d, p := docOf(t, "/XObject << /I 5 0 R >>",
			[2]string{"", "1000 0 0 1000 0 0 cm /I Do"},
			[2]string{fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent %d /ColorSpace [/DeviceN [%s] /DeviceRGB 6 0 R]",
				side, side, c.bits, strings.Repeat("/Ink ", c.n)), string(data)},
			tint(c.n, 3, c.program))
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		DibujarPagina(d, p, 100, 100, NuevasCaches())
		runtime.ReadMemStats(&b)
		if n := b.Mallocs - a.Mallocs; n > side*side/4 {
			t.Errorf("%d inks of %d bits: %d allocations for %d samples", c.n, c.bits, n, side*side)
		}
		d.Cerrar()
	}
}

// oneByOne hides that a colour space converts many colours at a time.
type oneByOne struct{ EspacioColor }

// Converted together or one by one, the samples give the same picture.
func TestSampleColoursTogether(t *testing.T) {
	const w, h, ow, oh = 700, 40, 50, 9
	r := rand.New(rand.NewSource(3))
	for _, c := range []struct {
		n, bits int
		program string
	}{
		{1, 8, "{ dup .5 mul exch 1 exch sub 0 0 }"},
		{2, 8, "{ 2 copy add 2 div 0 }"},
		{2, 4, "{ 2 copy add 2 div 0 }"},
		{3, 8, "{ 2 copy lt { exch } if 0 }"},
		{4, 16, "{ 3 1 roll }"},
		{9, 8, "{ pop pop pop pop pop }"},
	} {
		d, p := docOf(t, "/Tint 5 0 R", [2]string{"", "n"}, tint(c.n, 4, c.program))
		space := &esSeparacion{n: c.n, alt: esCMYK{}, f: NuevasCaches().funcion(d, p.Recursos["Tint"])}
		step := w * c.n * c.bits / 8
		data := make([]byte, step*h)
		r.Read(data)
		for i := len(data) / 2; i < len(data); i++ {
			data[i] &= 0xC0 // few colours, many times each
		}
		weights := &pesosMascara{w: w, h: h, a: make([]byte, w*h)}
		r.Read(weights.a)
		for _, extra := range []string{"", "weights", "matte", "key"} {
			reduce := func(space EspacioColor) []float32 {
				img := &imagenDec{w: ow, h: oh, px: make([]float32, 4*ow*oh)}
				img.cx, _ = cortesExactos(w, ow, .001, .998/ow)
				img.cy, _ = cortesExactos(h, oh, .001, .998/oh)
				m := &muestrasImagen{n: c.n, bpc: c.bits, esp: space, dmin: make([]float64, c.n), maxv: float64(int(1)<<c.bits - 1), w: w, h: h}
				for range c.n {
					m.dmax = append(m.dmax, 1)
				}
				switch extra {
				case "key":
					for range c.n {
						m.claves = append(m.claves, 0, 1<<(c.bits-1))
					}
				case "matte":
					m.mate = append([]float64{.3}, make([]float64, c.n-1)...)
					fallthrough
				case "weights":
					m.pesos = weights
				}
				m.reducir(img, &filasImagen{n: c.n, paso: step, nueva: func() func(int, []byte) {
					return func(y int, dst []byte) { copy(dst, data[y*step:]) }
				}}, h)
				return img.px
			}
			together, single := reduce(space), reduce(oneByOne{space})
			for i, v := range single {
				if math.Abs(float64(v-together[i])) > 1e-6 {
					t.Fatalf("%d inks of %d bits, %s: %v and %v in place %d", c.n, c.bits, extra, v, together[i], i)
				}
			}
		}
		d.Cerrar()
	}
}
