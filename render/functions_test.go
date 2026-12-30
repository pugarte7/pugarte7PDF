package render

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gopdf/pdf"
)

// What is written in the resources without a reference is read once, and so is a function however many others name it.
func TestReadOnce(t *testing.T) {
	d, p := docOf(t, "/ColorSpace << /A [/Separation /T /DeviceRGB 5 0 R] /B [/Indexed [/DeviceN [/T] /DeviceRGB 5 0 R] 1 <00FF>] >> "+
		"/Shading << /S << /ShadingType 2 /ColorSpace [/DeviceN [/T /U] /DeviceRGB << /FunctionType 2 /N 1 /Domain [0 1] /C0 [1 1 1] >>] "+
		"/Coords [0 0 1 0] /Function << /FunctionType 3 /Domain [0 1] /Bounds [.5] /Encode [0 1 0 1] /Functions [5 0 R 6 0 R] >> >> >>",
		[2]string{"", "0 g"},
		[2]string{"/FunctionType 0 /Domain [0 1] /Range [0 1 0 1 0 1] /Size [2] /BitsPerSample 8", "abcdef"},
		[2]string{"<< /FunctionType 3 /Domain [0 1] /Bounds [.1 .2 .3] /Encode [0 1 0 1 0 1 0 1] /Functions [5 0 R 5 0 R 5 0 R 5 0 R] >>", ""})
	c := NuevasCaches()
	for _, n := range []pdf.Name{"A", "B"} {
		if e := c.espacio(d, n, p.Recursos); e != c.espacio(d, n, p.Recursos) {
			t.Errorf("space %s is read again at every use", n)
		}
	}
	sh := d.Dic(d.Dic(p.Recursos["Shading"])["S"])
	f, ok := c.funcion(d, sh["Function"]).(*funcCosida)
	if !ok {
		t.Fatal("the function is not read")
	}
	if c.funcion(d, sh["Function"]) != Funcion(f) {
		t.Error("the function of the shading is read again at every use")
	}
	sampled := c.funcion(d, pdf.Ref{N: 5})
	if tint := c.espacio(d, pdf.Name("A"), p.Recursos).(*esSeparacion).f; f.fs[0] != sampled || tint != sampled {
		t.Error("a function is read again for each one that names it")
	}
	for _, g := range f.fs[1].(*funcCosida).fs {
		if g != sampled {
			t.Fatal("a function is read as many times as it is named")
		}
	}
	it := &Interprete{doc: d, c: c, recursos: p.Recursos}
	if a, b := it.leerSombreado(sh), it.leerSombreado(sh); a.Esp != b.Esp || a.F != b.F {
		t.Error("the shading makes another table of colours at every use")
	}
}

// Functions inside others: the limits do not depend on what was read before, and one inside itself is not valid.
func TestNestedFunctions(t *testing.T) {
	const chain = 20
	objs := [][2]string{{"", "0 g"}, {"<< /FunctionType 2 /Domain [0 1] /N 1 >>", ""}}
	for i := range chain { // 6 to 25: each one holds the one before
		objs = append(objs, [2]string{fmt.Sprintf("<< /FunctionType 3 /Domain [0 1] /Bounds [] /Encode [0 1] /Functions [%d 0 R] >>", 5+i), ""})
	}
	wide := strings.Repeat("5 0 R ", 200)
	objs = append(objs,
		[2]string{"<< /FunctionType 3 /Domain [0 1] /Bounds [.5] /Encode [0 1 0 1] /Functions [5 0 R 27 0 R] >>", ""}, // 26
		[2]string{"[5 0 R 26 0 R]", ""},                          // 27
		[2]string{"[" + wide + "]", ""},                          // 28: 201 in all
		[2]string{"[" + strings.Repeat("28 0 R ", 81) + "]", ""}, // 29: 16282
		[2]string{"[" + strings.Repeat("28 0 R ", 82) + "]", ""}) // 30: 16483
	d, _ := docOf(t, "", objs...)
	const levels = 16 // besides the innermost
	for _, order := range [][]int{{5 + levels, 6 + levels, 5 + chain}, {5 + chain, 6 + levels, 5 + levels}} {
		c := NuevasCaches()
		for range 2 {
			for _, n := range order {
				if ok := c.funcion(d, pdf.Ref{N: n}) != nil; ok != (n <= 5+levels) {
					t.Errorf("%d levels: valid %v, reading %v", n-4, ok, order)
				}
			}
		}
	}
	for n, want := range map[int]bool{26: false, 27: false, 28: true, 29: true, 30: false} {
		c := NuevasCaches()
		if ok := c.funcion(d, pdf.Ref{N: n}) != nil; ok != want {
			t.Errorf("function %d: valid %v", n, ok)
		}
	}
}

// A sampled function takes the memory of its data, not that of its /Size, and what is missing counts as 0.
func TestSampledFunctionMemory(t *testing.T) {
	st := &pdf.Stream{Raw: []byte{255, 51, 0, 102}, Dict: pdf.Dict{"BitsPerSample": 8, "Size": pdf.Array{1 << 22}}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f := leerMuestreada(&pdf.Doc{}, st, []float64{0, 1<<22 - 1}, []float64{0, 1})
	runtime.ReadMemStats(&after)
	if f == nil {
		t.Fatal("not read")
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
		t.Errorf("%d bytes reserved for 4 of data", n)
	}
	for x, want := range map[float64]float64{0: 1, 1: .2, .5: .6, 3: .4, 4: 0, 1 << 21: 0} {
		var out [1]float64
		if f.Eval([]float64{x}, out[:]); math.Abs(out[0]-want) > 1e-9 {
			t.Errorf("at %v: %v instead of %v", x, out[0], want)
		}
	}
}

// Samples of every size, also when the data end in the middle of one; other sizes do not exist (table 39).
func TestBitsPerSample(t *testing.T) {
	data := make([]byte, 64)
	rand.New(rand.NewSource(1)).Read(data)
	for bits := range 40 {
		st := &pdf.Stream{Raw: data[:61], Dict: pdf.Dict{"BitsPerSample": bits, "Size": pdf.Array{7, 3}}}
		f := leerMuestreada(&pdf.Doc{}, st, []float64{0, 6, 0, 2}, []float64{0, 1, 0, 1})
		if valid := slices.Contains([]int{1, 2, 4, 8, 12, 16, 24, 32}, bits); (f != nil) != valid {
			t.Fatalf("%d bits: valid %v", bits, f != nil)
		}
		if f == nil {
			continue
		}
		for i := range 42 {
			v := 0.0
			for b := i * bits; b < (i+1)*bits; b++ {
				v *= 2
				if b < 61*8 {
					v += float64(data[b/8] >> (7 - b%8) & 1)
				}
			}
			var out [2]float64
			f.Eval([]float64{float64(i / 2 % 7), float64(i / 14)}, out[:])
			if want := v / (math.Pow(2, float64(bits)) - 1); math.Abs(out[i%2]-want) > 1e-12 {
				t.Errorf("%d bits, sample %d: %v instead of %v", bits, i, out[i%2], want)
			}
		}
	}
	for _, bits := range []int{-8, 64, 1 << 31, math.MaxInt} {
		if leerMuestreada(&pdf.Doc{}, &pdf.Stream{Raw: data, Dict: pdf.Dict{"BitsPerSample": bits, "Size": pdf.Array{2}}}, []float64{0, 1}, []float64{0, 1}) != nil {
			t.Errorf("%d bits: valid", bits)
		}
	}
}
