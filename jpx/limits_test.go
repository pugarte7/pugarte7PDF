package jpx

import (
	"encoding/binary"
	"runtime"
	"testing"
)

// allocated: the MB that f asks for.
func allocated(f func()) int {
	var x, y runtime.MemStats
	runtime.ReadMemStats(&x)
	f()
	runtime.ReadMemStats(&y)
	return int((y.TotalAlloc - x.TotalAlloc) >> 20)
}

// single gives an image of w x h samples in one tile, with that style of coding and those packets.
func single(w, h, components int, cod, packets []byte) []byte {
	be := binary.BigEndian
	b := []byte{0xFF, 0x4F}
	seg := func(code byte, d []byte) { b = append(be.AppendUint16(append(b, 0xFF, code), uint16(2+len(d))), d...) }
	siz := []byte{0, 0}
	for _, v := range []int{w, h, 0, 0, w, h, 0, 0} {
		siz = be.AppendUint32(siz, uint32(v))
	}
	siz = be.AppendUint16(siz, uint16(components))
	for range components {
		siz = append(siz, 7, 1, 1)
	}
	seg(0x51, siz)
	seg(0x52, cod)
	qcd := []byte{0x40}
	for range 3*int(cod[5]) + 1 {
		qcd = append(qcd, 8<<3)
	}
	seg(0x5C, qcd)
	seg(0x90, append(be.AppendUint32([]byte{0, 0}, uint32(14+len(packets))), 0, 1))
	return append(append(append(b, 0xFF, 0x93), packets...), 0xFF, 0xD9)
}

// A header of a hundred bytes can declare anything: what it costs has to follow the data.
func TestMemoryFollowsTheData(t *testing.T) {
	empty := make([]byte, 64)
	for _, c := range []struct {
		name string
		b    []byte
	}{
		{"samples", single(3000, 3000, 3, []byte{0, 0, 0, 1, 0, 0, 4, 4, 0, 1}, empty)},
		{"samples with levels", single(3000, 3000, 1, []byte{0, 0, 0, 1, 0, 5, 4, 4, 0, 0}, empty)},
		{"blocks", single(4096, 3000, 1, []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 1}, empty)},
		{"precincts", single(500, 500, 1, []byte{1, 0, 0, 1, 0, 0, 4, 4, 0, 1, 0}, empty)},
	} {
		im, err := Abrir(c.b)
		if err != nil {
			t.Fatal(c.name, err)
		}
		var ps []Plano
		if mb := allocated(func() { ps, err = im.Decodificar(0) }); err != nil || mb > 16 {
			t.Errorf("%s: %v, %d MB", c.name, err, mb)
		}
		for _, p := range ps {
			if len(p.V) != p.W*p.H || p.V[0] != 128 {
				t.Errorf("%s: %d x %d, %d", c.name, p.W, p.H, p.V[0])
			}
		}
	}
}

// Undoing the wavelets takes as much as the image, however narrow it is.
func TestNarrowTransform(t *testing.T) {
	for _, w := range []int{1, 5, 40} {
		h := 1 << 20 / w
		all := func(n, _ int, f func(a, b int)) { f(0, n) }
		if mb := allocated(func() { inversa53(make([]int32, w*h), w, w, h, 0, 0, all) }); mb > 12 {
			t.Errorf("%d x %d: %d MB for 4", w, h, mb)
		}
		if mb := allocated(func() { inversa97(make([]float32, w*h), w, w, h, 0, 1, all) }); mb > 12 {
			t.Errorf("%d x %d: %d MB for 4", w, h, mb)
		}
	}
}

// A side of a hundred million is too long, if only for what is kept of each row: without some levels, it fits.
func TestLongSide(t *testing.T) {
	for _, b := range [][]byte{single(1, 1<<26, 1, []byte{0, 0, 0, 1, 0, 3, 4, 4, 0, 1}, nil), single(1<<26, 1, 1, []byte{0, 0, 0, 1, 0, 3, 4, 4, 0, 1}, nil)} {
		im, err := Abrir(b)
		if err != nil {
			t.Fatal(err)
		}
		if im.Cabe(0) || !im.Cabe(2) {
			t.Errorf("%d x %d fits: %v, and without two levels, %v", im.W, im.H, im.Cabe(0), im.Cabe(2))
		}
		if _, err := im.Decodificar(1); err == nil {
			t.Errorf("%d x %d: no error", im.W, im.H)
		}
	}
}

// tiled gives an image of side x side samples in tiles of one, all empty, with those markers in the header of each tile.
func tiled(side, components int, markers ...byte) []byte {
	be := binary.BigEndian
	b := []byte{0xFF, 0x4F}
	seg := func(code byte, d []byte) { b = append(be.AppendUint16(append(b, 0xFF, code), uint16(2+len(d))), d...) }
	siz := []byte{0, 0}
	for _, v := range []int{side, side, 0, 0, 1, 1, 0, 0} {
		siz = be.AppendUint32(siz, uint32(v))
	}
	siz = be.AppendUint16(siz, uint16(components))
	for range components {
		siz = append(siz, 7, 1, 1)
	}
	seg(0x51, siz)
	seg(0x52, []byte{0, 0, 0, 1, 0, 0, 4, 4, 0, 1})
	seg(0x5C, []byte{0x40, 8 << 3})
	for i := range side * side {
		d := be.AppendUint16(nil, uint16(i))
		d = append(be.AppendUint32(d, uint32(15+len(markers))), 0, 1)
		seg(0x90, d)
		b = append(append(b, markers...), 0xFF, 0x93, 0)
	}
	return append(b, 0xFF, 0xD9)
}

// What a tile costs before any data cannot depend on the components that the header says.
func TestTilesByComponents(t *testing.T) {
	defer func(n int) { maxBloques = n }(maxBloques)
	maxBloques = 1 << 14
	cod := []byte{0xFF, 0x52, 0, 12, 0, 0, 0, 1, 0, 0, 4, 4, 0, 1}
	for name, b := range map[string][]byte{"plain": tiled(30, 1000), "with their own parameters": tiled(30, 1000, cod...)} {
		mb := allocated(func() {
			im, err := Abrir(b)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := im.Decodificar(0); err != nil {
				t.Error(err)
			}
		})
		if mb > 32 {
			t.Errorf("%s: %d MB", name, mb)
		}
	}
}
