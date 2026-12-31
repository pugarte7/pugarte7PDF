package jbig2

import (
	"encoding/binary"
	"math/rand"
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

// word gives 64 pixels of a row.
func word(im *Imagen, y, k int) uint64 { return binary.BigEndian.Uint64(im.Fila(y)[8*k:]) }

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
		if n := spent(func() { im, _ = Decodificar(c.data, nil, 0, 64) }); n > 20 {
			t.Errorf("%s: %d MB for %d bytes", c.name, n, len(c.data))
		}
		if im == nil || word(im, 30, 0) != 1<<(63-20) {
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
		if n := spent(func() { im, _ = Decodificar(c.data, nil, 0, 64) }); n > 20 {
			t.Errorf("%s: %d MB for %d bytes", c.name, n, len(c.data))
		}
		if im == nil || word(im, 30, 0) != c.want {
			t.Errorf("%s: wrong picture", c.name)
		}
	}
}

// A page of unknown height takes its rows as the stripes come, and does not copy the ones it has at each stripe.
func TestManyStripes(t *testing.T) {
	const w, stripes = 1 << 14, 10_000
	dot := nuevoMapa(3, 1)
	dot.llenar()
	for _, black := range []bool{false, true} {
		f := &fichero{}
		f.pagina(1, w+3, 0xFFFFFFFF, black, 1)
		for i := range stripes {
			if i%1000 == 7 { // it inverts three pixels of a row that is not there yet
				f.segmento(2, 38, nil, append(append(cabRegion(3, 1, w, i+2, opX), 1), codMMR(dot)...))
			}
			f.segmento(3, 50, nil, u32(nil, i))
		}
		var im *Imagen
		if n := spent(func() { im, _ = Decodificar(f.b, nil, 0, 0) }); n > 20 {
			t.Errorf("black %v: %d MB", black, n)
		}
		if im == nil || im.H != stripes {
			t.Fatalf("black %v: no page, or not whole", black)
		}
		for y := range im.H {
			want := uint64(0)
			if black {
				want = ^want
			}
			end := want & (7 << 61)
			if y%1000 == 9 {
				end ^= 7 << 61
			}
			if last := im.Paso/8 - 1; word(im, y, 0) != want || word(im, y, last-1) != want || word(im, y, last) != end {
				t.Fatalf("black %v: row %d is wrong", black, y)
			}
		}
	}
}

// A page costs what is painted on it, whatever size it says; and a small image does not need a region of any size.
func TestHugePage(t *testing.T) {
	const w, h = 1 << 15, 1 << 16
	dot := nuevoMapa(3, 1)
	dot.llenar()
	f := &fichero{}
	f.pagina(1, w, h, true, 0)
	f.segmento(2, 38, nil, append(append(cabRegion(3, 1, 0, 30, opX), 1), codMMR(dot)...))
	f.segmento(3, 38, nil, append(append(cabRegion(3, 1, w-64, h-1, opX), 1), codMMR(dot)...))
	f.segmento(4, 38, nil, append(cabRegion(w, h, 0, 0, opX), 1))
	var im *Imagen
	if n := spent(func() { im, _ = Decodificar(f.b, nil, 100, 100) }); n > 20 {
		t.Errorf("%d MB for %d bytes", n, len(f.b))
	}
	if im == nil || im.W != w || im.H != h {
		t.Fatal("no page")
	}
	for _, c := range []struct {
		y, k int
		want uint64
	}{{30, 0, 1<<61 - 1}, {30, 1, 1<<64 - 1}, {29, 0, 1<<64 - 1}, {100, 0, 1<<64 - 1}, {h - 1, w/64 - 1, 1<<61 - 1}, {h - 2, w/64 - 1, 1<<64 - 1}} {
		if got := word(im, c.y, c.k); got != c.want {
			t.Errorf("row %d, word %d: %x, want %x", c.y, c.k, got, c.want)
		}
	}
}

// A region that says that it is far taller than its page, for a damaged bit or because it is a lie, draws the rows of the page.
func TestTallRegion(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	m := dibujo(r, 150, 60)
	c := nuevoCod()
	c.generica(m, 0, false, plantillas[0].ats, make([]uint8, 1<<16), nil)
	for _, height := range []int{60, 1 << 17, 1 << 30} {
		for _, page := range []int{60, 0xFFFFFFFF} {
			f := &fichero{}
			f.pagina(1, 150, page, false, 60)
			f.segmento(2, 38, nil, append(conAT(append(cabRegion(150, height, 0, 0, opO), 0), plantillas[0].ats), c.fin()...))
			im, _ := Decodificar(f.b, nil, 150, 60)
			if im == nil || im.H != 60 {
				t.Fatalf("height %d, page %d: no page", height, page)
			}
			for y := range im.H {
				if word(im, y, 0) != m.fila(y)[0] {
					t.Fatalf("height %d, page %d: row %d is %x, want %x", height, page, y, word(im, y, 0), m.fila(y)[0])
				}
			}
		}
	}
}

// A page shorter than its regions shows the same rows as one where they fit.
func TestShortPage(t *testing.T) {
	for _, c := range casos() {
		h := binary.BigEndian.Uint32(c.pagina[15:])
		if h == 0xFFFFFFFF || c.nombre >= "ref-4" && c.nombre <= "ref-7" { // these refine what the page has
			continue
		}
		data := slices.Clone(c.pagina)
		binary.BigEndian.PutUint32(data[15:], h/2)
		im, _ := Decodificar(data, c.globales, 0, 0)
		if im == nil || im.H != int(h/2) {
			t.Fatalf("%s: no page", c.nombre)
		}
		for y := range im.H {
			for k, want := range c.quiero.fila(y) {
				if word(im, y, k) != want {
					t.Fatalf("%s: row %d of %d is wrong", c.nombre, y, im.H)
				}
			}
		}
	}
}

// The bitmaps that an image has at once are bounded by its own size: a few bytes can ask for far larger ones, or for many.
func TestLiveBitmaps(t *testing.T) {
	const w, h = 4960, 7016 // an A4 at 600 dpi
	dot := nuevoMapa(3, 1)
	dot.llenar()
	for _, c := range []struct {
		name string
		add  func(f *fichero)
	}{
		{"wide region", func(f *fichero) { f.segmento(2, 38, nil, append(cabRegion(1<<20, 3400, 0, 0, opO), 1, 0xFF)) }},
		{"intermediate regions", func(f *fichero) {
			for i := range 90 {
				f.segmento(2+i, 36, nil, append(cabRegion(w, h, 0, 0, opO), 1, 0xFF))
			}
		}},
		{"patterns", func(f *fichero) { f.segmento(2, 16, nil, append(u32([]byte{1, 1, 60}, 800_000), 0xFF)) }},
		{"wide page", func(f *fichero) {
			for i := range 60 {
				f.segmento(2, 38, nil, append(append(cabRegion(3, 1, 0, 64*i+80, opO), 1), codMMR(dot)...))
			}
		}},
	} {
		f := &fichero{}
		width := w
		if c.name == "wide page" {
			width = 1 << 20
		}
		f.pagina(1, width, h, false, 0)
		f.segmento(1, 38, nil, append(append(cabRegion(3, 1, 0, 30, opO), 1), codMMR(dot)...))
		c.add(f)
		var im *Imagen
		if n := spent(func() { im, _ = Decodificar(f.b, nil, w, h) }); n > 80 {
			t.Errorf("%s: %d MB for %d bytes", c.name, n, len(f.b))
		}
		if im == nil || word(im, 30, 0) != 7<<61 {
			t.Errorf("%s: the dot is not drawn", c.name)
		}
	}
}

// The page by bands is as a bitmap of one piece.
func TestPageBands(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	for range 40 {
		w, h := 1+r.Intn(300), 1+r.Intn(400)
		whole := nuevoMapa(w, h)
		p := &page{w: w, h: h, blank: nuevoMapa(w, 1)}
		if r.Intn(2) == 0 {
			whole.llenar()
			p.blank.llenar()
		}
		for range r.Intn(4) {
			m := dibujo(r, 1+r.Intn(200), 1+r.Intn(150))
			at := region{x: r.Intn(w+200) - 100, y: r.Intn(h+200) - 100, op: operador(r.Intn(5))}
			whole.componer(m, at.x, at.y, at.op)
			p.paint(&deco{tope: maxGasto, topeMapas: maxGasto}, m, at)
		}
		x, y, cw, ch := r.Intn(w+100)-90, r.Intn(h+100)-90, 1+r.Intn(300), 1+r.Intn(300)
		piece := p.cut(x, y, cw, ch)
		for i := range cw * ch {
			if piece.punto(i%cw, i/cw) != whole.punto(x+i%cw, y+i/cw) {
				t.Fatalf("%d x %d page, pixel %d, %d of the cut at %d, %d: wrong", w, h, i%cw, i/cw, x, y)
			}
		}
		im := p.image()
		for y := range h {
			for k := range whole.paso {
				if word(im, y, k) != whole.fila(y)[k] {
					t.Fatalf("%d x %d page: row %d is wrong", w, h, y)
				}
			}
		}
	}
}

// The largest sheets, scanned at 600 dpi, are within what an image can ask for; and a smaller one that is refined, too.
func TestLargestSheets(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
	}{{"A0", 19866, 28087}, {"ARCH E", 21600, 28800}, {"A4", 4960, 7016}, {"letter at 300 dpi", 2550, 3300}} {
		q := &deco{}
		q.tope, q.topeMapas = topes(c.w, c.h, 1000)
		if err := protegido(func() {
			q.cabe(c.w, c.h) // the page
			q.cabe(c.w, c.h) // and its only region
			q.gastarGenerica(c.w, c.h, 0, plantillas[0].ats)
			if c.w < 10000 {
				q.cabe(c.w, c.h)
				q.gastarRefinar(c.w, c.h)
			}
		}); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
