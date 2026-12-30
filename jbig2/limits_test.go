package jbig2

import (
	"runtime"
	"slices"
	"testing"
)

// spent runs f and tells how many MB it has asked for in all.
func spent(f func()) int {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return int((b.TotalAlloc - a.TotalAlloc) >> 20)
}

// dictionary writes a dictionary that exports the symbols it cites, and n more, each a dot.
func (f *fichero) dictionary(num int, refs []int, cited, n int) {
	dot := nuevoMapa(1, 1)
	dot.llenar()
	d := &diccionario{ats: plantillas[0].ats, entrada: make([]*mapa, cited)}
	e := nuevoEmisor(false, 1)
	e.diccionario(d, slices.Repeat([]nuevoSim{{m: dot}}, n), todosSi(cited+n), false)
	f.segmento(num, 0, refs, append(u32(u32(conAT(u16(nil, 0), d.ats), cited+n), n), e.datos()...))
}

// A few bytes can cite the same symbols many times over, and a dictionary can cite another that does: the list is paid for
// before it is made.
func TestCitedSymbols(t *testing.T) {
	f := &fichero{}
	f.pagina(1, 64, 64, false, 0)
	f.dictionary(2, nil, 0, 1000)
	f.dictionary(3, slices.Repeat([]int{2}, 100), 100_000, 0)
	e := nuevoEmisor(false, 17)
	e.texto(&texto{simbolos: slices.Repeat([]*mapa{nuevoMapa(1, 1)}, 100_000), esquina: 1}, []puesto{{id: 99_999, x: 20, y: 30}})
	f.segmento(4, 6, []int{3}, append(u32(u16(cabRegion(64, 64, 0, 0, opO), 1<<4), 1), e.datos()...))
	small := len(f.b)
	f.dictionary(5, slices.Repeat([]int{3}, 100), 10_000_000, 0)
	dictionaries := f.b
	f.b = slices.Clone(f.b[:small])
	f.segmento(5, 6, slices.Repeat([]int{3}, 100), u32(u16(cabRegion(64, 64, 0, 0, opO), 1<<4), 0))
	for _, c := range []struct {
		name string
		data []byte
	}{{"dictionaries", dictionaries}, {"text region", f.b}} {
		var im *Imagen
		if n := spent(func() { im, _ = Decodificar(c.data, nil, 64) }); n > 20 {
			t.Errorf("%s: %d MB for %d bytes", c.name, n, len(c.data))
		}
		if im == nil || im.B[30] != 1<<(63-20) {
			t.Errorf("%s: the text before is not drawn", c.name)
		}
	}
}
