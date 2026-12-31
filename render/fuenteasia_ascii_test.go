package render

import (
	"testing"

	"pugarte7pdf/pdf"
)

// Los anchos del ASCII de una fuente sin incrustar se buscan por los CID que tiene en todas las colecciones: del 1 al 95.
func TestAsciiSinFuenteAsiatica(t *testing.T) {
	for _, c := range [][2]string{{"UniJIS-UTF16-H", "Japan1"}, {"UniCNS-UTF16-H", "CNS1"}, {"UniGB-UTF16-H", "GB1"}, {"UniKS-UTF16-H", "Korea1"}} {
		f := type0(pdf.Name(c[0]), c[1], pdf.Dict{"W": pdf.Array{1, pdf.Array{250}, 34, pdf.Array{677}}})
		for r, w := range map[rune]float64{' ': 250, 'A': 677, '中': 1000} {
			cid, _ := f.cm.siguiente([]byte{byte(r >> 8), byte(r)})
			if g := f.ancho(cid); g != w {
				t.Errorf("%s, %q: ancho %v y debe ser %v", c[0], r, g, w)
			}
		}
	}
}
