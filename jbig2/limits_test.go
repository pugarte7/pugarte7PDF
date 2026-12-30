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

// The other things a dictionary asks for grow with what it really holds.
func TestDictionaryLimits(t *testing.T) {
	// Each symbol is made of two others, with Huffman codes.
	const n = 3000
	dot := nuevoMapa(1, 1)
	dot.llenar()
	pair := nuevoMapa(2, 1)
	pair.llenar()
	size := largoCod(n + 1)
	ids := make([]linea, n+1)
	for i := range ids {
		ids[i] = linea{largo: size, base: i}
	}
	e := nuevoEmisor(true, size)
	e.tabs = map[string]*tabla{"dh": normas[4], "dw": normas[2], "ex": normas[1], "ai": normas[1], "fs": normas[6], "ds": normas[8], "dt": normas[11]}
	e.ids = nuevaTabla(ids)
	symbols := make([]nuevoSim, n)
	for i := range symbols {
		symbols[i] = nuevoSim{m: pair, junta: []puesto{{}, {x: 1}}}
	}
	e.diccionario(&diccionario{huff: true, agrega: true, entrada: []*mapa{dot}}, symbols, todosSi(n+1), false)
	joined := &fichero{}
	joined.pagina(1, 64, 64, false, 0)
	joined.dictionary(2, nil, 0, 1)
	joined.segmento(3, 0, []int{2}, append(u32(u32(conAT(u16(nil, 3), []at{{-1, -1}, {-1, -1}}), n+1), n), e.datos()...))
	e = nuevoEmisor(false, size)
	e.texto(&texto{simbolos: slices.Repeat([]*mapa{pair}, n+1), esquina: 1}, []puesto{{id: n, x: 20, y: 30}})
	joined.segmento(4, 6, []int{3}, append(u32(u16(cabRegion(64, 64, 0, 0, opO), 1<<4), 1), e.datos()...))

	// Millions of new symbols that never come.
	declared := &fichero{}
	declared.pagina(1, 64, 64, true, 0)
	for i := range 100 {
		declared.segmento(2+i, 0, nil, append(u32(u32(conAT(conAT(u16(nil, 2), plantillas[0].ats), []at{{-1, -1}, {-1, -1}}), 1<<22), 1<<22), 0xFF, 0xAC))
	}
	// Contexts to go on with, of dictionaries that have not used them.
	kept := &fichero{}
	kept.pagina(1, 64, 64, true, 0)
	for i := range 1000 {
		kept.segmento(2+i, 0, nil, append(u32(u32(conAT(u16(nil, 1<<9), plantillas[0].ats), 0), 0), 0xFF, 0xAC))
	}
	for _, c := range []struct {
		name string
		data []byte
		want uint64
	}{{"joined", joined.b, 3 << (63 - 21)}, {"declared", declared.b, ^uint64(0)}, {"kept", kept.b, ^uint64(0)}} {
		var im *Imagen
		if n := spent(func() { im, _ = Decodificar(c.data, nil, 64) }); n > 20 {
			t.Errorf("%s: %d MB for %d bytes", c.name, n, len(c.data))
		}
		if im == nil || im.B[30] != c.want {
			t.Errorf("%s: wrong picture", c.name)
		}
	}
}
