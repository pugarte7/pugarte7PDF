package render

import (
	"bytes"
	"testing"

	"pugarte7pdf/pdf"
)

// Once the page is already split among workers, its first band publishes the spans
// of the stream the others can skip. A second parallel parse used to bypass that
// index altogether for large streams, allocating a token list in every band.
func TestLongStreamSharesBandIndex(t *testing.T) {
	if sinSaltos || sinLexPar {
		t.Skip("parallel reading or band skipping disabled")
	}
	b := bytes.Repeat([]byte("q 3 2 7 6 re f Q\n"), umbralLexPar/16+1)
	b = append(b, "0 0 1 rg 4 22 5 4 re f\n"...)
	control := new(controlBandas)
	draw := func(y int) *Lienzo {
		l := NuevoLienzo(IRect{0, y, 16, y + 16})
		it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, pdf.Dict{}, NuevasCaches(), IRect{0, 0, 16, 32})
		it.enBandas = control
		it.Ejecutar(b)
		l.vaciarCola()
		return l
	}
	top := draw(0)
	if len(control.saltos.m) != 1 {
		t.Fatalf("first band left %d indices, want one", len(control.saltos.m))
	}
	bottom := draw(16)
	if len(control.saltos.m) != 1 || top.P[(4*16+5)*4+3] != 1 || bottom.P[(7*16+5)*4+2] != 1 || bottom.P[(4*16+5)*4+3] != 0 {
		t.Fatal("bands did not reuse the index or skipped visible marks")
	}
}
