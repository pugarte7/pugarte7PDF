package render

import (
	"bytes"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// Contenidos con descuidos que hay que dibujar como si estuvieran bien.
func TestDescuidosContenido(t *testing.T) {
	const ccitt = "q 200 0 0 200 100 100 cm BI /IM true /W 28 /H 36 /BPC 1 /D [0 1] /F /CCF /DP << /K -1 /Columns 28 >> ID " +
		">\xa1d\xd4Y\xb7\xff\xff\xff\xff3| \xf8O\xa3\xdf\xa0\x83}/o\xaf\xff\xff\xff\xff\xff\xff\xff\xff\xfai\xc1\x06\x100\x01\x00\x10"
	dibujar := func(c string) []byte {
		d, err := pdf.Abrir(pdfInterPar(t, []byte(c)))
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, 400, 400, NuevasCaches())
	}
	vacia := dibujar("")
	for _, c := range []struct{ nombre, mal, bien string }{
		{"texto sin BT", "/F1 90 Tf 100 700 Td [(A)-50(B)] TJ", "BT /F1 90 Tf 100 700 Td [(A)-50(B)] TJ ET"},
		{"texto sin BT en un formulario ya movido", "q 1 0 0 1 50 0 cm /F1 90 Tf 100 700 Td (AB) Tj Q", "q 1 0 0 1 50 0 cm BT /F1 90 Tf 100 700 Td (AB) Tj ET Q"},
		{"Tc dentro de la lista", "BT /F1 90 Tf 50 500 Td [(uno) 0.0 Tc\n-250.0 (dos) 0 Tw 30 (tres) ] TJ ET", "BT /F1 90 Tf 50 500 Td [(uno) -250.0 (dos) 30 (tres)] TJ ET"},
		{"una palabra en la lista", "BT /F1 90 Tf 50 500 Td [(uno)nan -250(dos)foo (tres)] TJ ET", "BT /F1 90 Tf 50 500 Td [(uno)-250(dos)(tres)] TJ ET"},
		{"un número con exponente en la lista", "BT /F1 90 Tf 50 500 Td [(uno)1e-05(dos)] TJ ET", "BT /F1 90 Tf 50 500 Td [(uno)0(dos)] TJ ET"},
		{"matrices con exponentes", "6.123e-17 1 -1 6.123e-17 150 0 cm 1 1E-05 -1e-5 1.0e+0 0 -1.5e2 cm 200 0 0 2.0e2 0 0 cm 0 0 1 1 re f", "0 1 -1 0 150 0 cm 1 0 0 1 0 -150 cm 200 0 0 200 0 0 cm 0 0 1 1 re f"},
		{"un paréntesis de más en la lista", "BT /F1 90 Tf 50 500 Td [(uno))(dos) % ]\n> (tres)] TJ ET", "BT /F1 90 Tf 50 500 Td [(uno)(dos)(tres)] TJ ET"},
		{"un operador en la lista", "BT /F1 90 Tf 50 500 Td [(uno) Tj (dos)] TJ ET", "BT /F1 90 Tf 50 500 Td [(uno)(dos)] TJ ET"},
		{"EI pegado a los datos", ccitt + "EI\nQ 1 0 0 rg 0 0 50 50 re f", ccitt + "\nEI\nQ 1 0 0 rg 0 0 50 50 re f"},
	} {
		a, b := dibujar(c.mal), dibujar(c.bien)
		if bytes.Equal(b, vacia) {
			t.Errorf("%s: la de comparar sale en blanco", c.nombre)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s: no sale igual que sin el descuido", c.nombre)
		}
	}
}

// Una lista sin cerrar no se traga el resto del contenido.
func TestListaSinCerrar(t *testing.T) {
	for _, c := range []string{"[(a) 1 Tc 2 (b) Tj| ET", "[(a) (b) TJ| (c]) Tj [(d)] TJ", "[(a) [(b) TJ| [(c)] TJ"} {
		c, resto, _ := strings.Cut(c, "|")
		o, j := pdf.ObjetoDirecto([]byte(c+resto), 0)
		if a, _ := o.(pdf.Array); o != nil && len(a) != 3 || j > len(c) {
			t.Errorf("%s: %v, sigue en %d", c, o, j)
		}
	}
}

// En WinAnsiEncoding, los códigos sin usar por encima de 040 son viñetas.
func TestVinetasWinAnsi(t *testing.T) {
	d := &pdf.Doc{}
	n, dichos := codificacionDe(d, pdf.Dict{"Subtype": pdf.Name("TrueType"), "Encoding": pdf.Name("WinAnsiEncoding")})
	for _, c := range []int{127, 129, 141, 143, 144, 149, 157} {
		if n[c] != "bullet" || !dichos[c] {
			t.Errorf("%d: %q", c, n[c])
		}
	}
	if n[9] != "" || n['A'] != "A" {
		t.Errorf("9: %q, A: %q", n[9], n['A'])
	}
}
