package render

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand"
	"slices"
	"sort"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// montarTT escribe una fuente con esas tablas, cada una con desfase bytes de más delante (sin alinear).
func montarTT(t tablasTT, desfase int) []byte {
	var n []string
	for k := range t {
		n = append(n, k)
	}
	sort.Strings(n)
	be := binary.BigEndian
	out := make([]byte, 12+16*len(n))
	be.PutUint32(out, 0x10000)
	be.PutUint16(out[4:], uint16(len(n)))
	for i, k := range n {
		out = append(out, make([]byte, desfase)...)
		copy(out[12+16*i:], k)
		be.PutUint32(out[12+16*i+8:], uint32(len(out)))
		be.PutUint32(out[12+16*i+12:], uint32(len(t[k])))
		out = append(out, t[k]...)
	}
	return out
}

// contornos da los de todos los glifos de una fuente.
func contornos(f *truetype) (out []*Trazado) {
	for g := range f.ng {
		out = append(out, f.contorno(g, 1, 1))
	}
	return out
}

// Una fuente recortada como en los PDF reales da los mismos contornos que entera, y son los de sfnt.
func TestTrueTypeRecortada(t *testing.T) {
	entera, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	base := func() tablasTT { return leerTablasTT(goregular.TTF) }
	f, _ := abrirTrueType(goregular.TTF, nil)
	quiero := contornos(f)
	var buf sfnt.Buffer
	for g, tr := range quiero {
		segs, err := entera.LoadGlyph(&buf, sfnt.GlyphIndex(g), fixed.Int26_6(entera.UnitsPerEm()), nil)
		if err != nil {
			t.Fatalf("glifo %d: %v", g, err)
		}
		var ops, sf []uint8
		k := 0
		for _, op := range tr.Ops {
			if op != opCerrar {
				ops = append(ops, op)
			}
		}
		for _, s := range segs {
			sf = append(sf, map[sfnt.SegmentOp]uint8{sfnt.SegmentOpMoveTo: opMover, sfnt.SegmentOpLineTo: opLinea, sfnt.SegmentOpQuadTo: opCurva}[s.Op])
			fin := s.Args[0]
			if s.Op == sfnt.SegmentOpQuadTo {
				fin, k = s.Args[1], k+4
			}
			// sfnt redondea a unidades los puntos que no están en la fuente.
			if k+1 >= len(tr.P) || math.Abs(tr.P[k]-float64(fin.X)) > 0.5 || math.Abs(tr.P[k+1]+float64(fin.Y)) > 0.5 {
				t.Fatalf("glifo %d: los puntos no son los de sfnt", g)
			}
			k += 2
		}
		if !bytes.Equal(ops, sf) || k != len(tr.P) {
			t.Fatalf("glifo %d: %v, sfnt %v", g, ops, sf)
		}
	}
	quitar := func(q ...string) tablasTT {
		x := base()
		for _, k := range q {
			delete(x, k)
		}
		return x
	}
	largas := base()
	for k, b := range largas {
		largas[k] = append(append([]byte(nil), b...), 0, 0)
	}
	for nombre, b := range map[string][]byte{
		"sin tablas opcionales": montarTT(quitar("cmap", "post", "name", "OS/2", "kern", "GPOS"), 0),
		"sin alinear":           montarTT(base(), 1),
		"con bytes de más":      montarTT(largas, 0),
		"sin anchos":            montarTT(quitar("hmtx", "hhea", "post"), 3),
	} {
		f, _ := abrirTrueType(b, nil)
		if f == nil {
			t.Errorf("%s: no se abre", nombre)
			continue
		}
		hay := contornos(f)
		if len(hay) != len(quiero) {
			t.Errorf("%s: %d glifos, quiero %d", nombre, len(hay), len(quiero))
			continue
		}
		for g := range hay {
			if !bytes.Equal(hay[g].Ops, quiero[g].Ops) || !slices.Equal(hay[g].P, quiero[g].P) {
				t.Errorf("%s: el glifo %d cambia", nombre, g)
				break
			}
		}
	}
	// Los cmap propios y los nombres dicen lo mismo que sfnt.
	for r := rune(1); r < 0x3000; r++ {
		g, _ := entera.GlyphIndex(&buf, r)
		if hay := f.cmaps.runa(r); hay != int(g) {
			t.Fatalf("U+%04X: %d, sfnt %d", r, hay, g)
		}
	}
	for g := range f.ng {
		n, err := entera.GlyphName(&buf, sfnt.GlyphIndex(g))
		if h, ok := f.nombres()[n]; err != nil || !ok || h > g {
			t.Fatalf("glifo %d, %q: %d, %v", g, n, h, err)
		}
	}
}

// Una fuente rota al azar no puede tumbar el lector.
func TestTrueTypeRota(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	base := montarTT(leerTablasTT(goregular.TTF), 1)
	for k := 0; k < 300; k++ {
		b := append([]byte(nil), base...)
		for j := 0; j < 1+r.Intn(20); j++ {
			b[r.Intn(1+r.Intn(len(b)))] = byte(r.Intn(256))
		}
		b = b[:len(b)-r.Intn(2)*r.Intn(len(b))]
		f, c := abrirTrueType(b, nil)
		if c != nil {
			for code := 0; code < 256; code++ {
				c.simbolo(code)
				c.runa(rune(code * 7))
				c.otra(rune(code * 7))
			}
		}
		if f == nil {
			continue
		}
		f.nombres()
		for g := range min(f.ng, 300) {
			f.contorno(g, 1, 1)
			f.avance(g)
		}
	}
}

// Glifos hechos de nueve veces el siguiente, en cadena: 9^n contornos. Y uno que se contiene a sí mismo.
func TestGlifoDesmedido(t *testing.T) {
	be := binary.BigEndian
	pieza := func(d []byte, hijo int, mas bool) []byte {
		fl := uint16(2)
		if mas {
			fl |= 0x20
		}
		return append(be.AppendUint16(be.AppendUint16(d, fl), uint16(hijo)), 0, 0)
	}
	fuente := func(niveles int, ultimo []byte) *truetype {
		var glyf []byte
		loca := be.AppendUint32(nil, 0)
		for k := 0; k <= niveles; k++ {
			g := ultimo
			if k < niveles {
				g = append([]byte{0xFF, 0xFF}, make([]byte, 8)...)
				for i := range 9 {
					g = pieza(g, k+1, i < 8)
				}
			}
			glyf = append(glyf, g...)
			loca = be.AppendUint32(loca, uint32(len(glyf)))
		}
		head := make([]byte, 54)
		head[51] = 1
		return &truetype{t: tablasTT{"glyf": glyf, "loca": loca, "head": head}, ng: niveles + 1, upem: 1}
	}
	caja := append([]byte{0, 1}, make([]byte, 8)...)
	caja = append(caja, 0, 3, 0, 0, 1, 1, 1, 1) // un contorno de cuatro puntos
	caja = append(caja, make([]byte, 16)...)
	propio := pieza(append([]byte{0xFF, 0xFF}, make([]byte, 8)...), 2, false)
	for _, c := range []struct {
		niveles int
		ultimo  []byte
		puntos  int
	}{{7, caja, 0}, {7, nil, 0}, {3, caja, 9 * 9 * 9}, {0, caja, 1}, {2, propio, 0}} {
		if n := len(fuente(c.niveles, c.ultimo).contorno(0, 1, 1).P) / 10; n != c.puntos { // cuatro puntos y el de cierre
			t.Errorf("%d niveles: %d contornos, quiero %d", c.niveles, n, c.puntos)
		}
	}
}
