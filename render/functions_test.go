package render

import (
	"fmt"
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
