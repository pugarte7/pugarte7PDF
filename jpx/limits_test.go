package jpx

import (
	"encoding/binary"
	"runtime"
	"testing"
)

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
		var x, y runtime.MemStats
		runtime.ReadMemStats(&x)
		im, err := Abrir(b)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := im.Decodificar(0); err != nil {
			t.Error(err)
		}
		runtime.ReadMemStats(&y)
		if mb := (y.TotalAlloc - x.TotalAlloc) >> 20; mb > 32 {
			t.Errorf("%s: %d MB", name, mb)
		}
	}
}
