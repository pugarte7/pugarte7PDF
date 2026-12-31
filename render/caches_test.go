package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"pugarte7pdf/pdf"
)

// Las cachés no crecen sin tope al pasar páginas, y conservan lo de la página anterior.
func TestCachesConTope(t *testing.T) {
	antes := maxBytesCaches
	defer func() { maxBytesCaches = antes }()
	maxBytesCaches = 1 << 20
	c := NuevasCaches()
	var ultima, fija imgClave
	fija = imgClave{s: &pdf.Stream{}}
	c.nuevaPagina()
	c.imagenes[fija] = &imagenDec{usada: usada{pag: c.pag}, px: make([]float32, 1<<10)}
	c.imagenes[imgClave{s: &pdf.Stream{}}] = nil // una que no se pudo leer
	for range 100 {
		c.nuevaPagina()
		if c.imagenes[fija] == nil {
			t.Fatal("se soltó una imagen que se usa en todas las páginas")
		}
		c.imagenes[fija].pag = c.pag
		ultima = imgClave{s: &pdf.Stream{}}
		c.imagenes[ultima] = &imagenDec{usada: usada{pag: c.pag}, px: make([]float32, 1<<17)} // 512 KB
	}
	c.nuevaPagina()
	if c.imagenes[ultima] == nil {
		t.Error("se soltó una imagen de la página anterior")
	}
	n := 0
	for _, v := range c.imagenes {
		if v != nil {
			n += 4 * cap(v.px)
		}
	}
	if n > maxBytesCaches+1<<19 {
		t.Errorf("quedan %d bytes con un tope de %d", n, maxBytesCaches)
	}
}

// Una sola página tampoco las hace crecer sin tope: se suelta lo que hace más que no se usa, y se vuelve a hacer si hace falta.
func TestCachesDeUnaPagina(t *testing.T) {
	antes := maxBytesPagina
	defer func() { maxBytesPagina = antes }()
	maxBytesPagina = 8 << 20
	c := NuevasCaches()
	hacer := func(n int) func() *Lienzo {
		return func() *Lienzo { return &Lienzo{P: make([]float32, n)} }
	}
	usar := func(l *Lienzo) { c.marcar(&l.usada) }
	fija := unaVez(c, c.gruposRem, grupoRemClave{escala: -1}, hacer(1<<18), usar) // 1 MB
	for i := range 100 {
		unaVez(c, c.gruposRem, grupoRemClave{escala: i}, hacer(1<<18), usar)
		if unaVez(c, c.gruposRem, grupoRemClave{escala: -1}, hacer(1), usar) != fija {
			t.Fatalf("con %d copias se ha soltado la que se usa siempre", i)
		}
		n := 0
		for _, v := range c.gruposRem {
			n += v.octetos()
		}
		if n > maxBytesPagina+maxBytesPagina/4 {
			t.Fatalf("%d octetos guardados, con un tope de %d", n, maxBytesPagina)
		}
	}
	if c.gruposRem[grupoRemClave{escala: 99}] == nil {
		t.Error("se ha soltado la última")
	}
}

// Lo que se ha soltado se vuelve a dibujar igual, y la memoria no crece con el número de grupos.
func TestGruposSoltados(t *testing.T) {
	antes, antesSitio := maxBytesPagina, maxEnSitio
	defer func() { maxBytesPagina, maxEnSitio = antes, antesSitio }()
	maxEnSitio = 0 // todos los que llevan otro dentro, de una copia
	const n = 40
	var cont, recursos strings.Builder
	objs := [][2]string{{"", ""}}
	recursos.WriteString("/XObject <<")
	for i := range n {
		fmt.Fprintf(&recursos, " /F%d %d 0 R", i, 5+i)
		objs = append(objs, [2]string{fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 9 9] /Group << /S /Transparency /I true >> /Resources << /XObject << /N %d 0 R >> >>", 5+n),
			fmt.Sprintf("%.2f .4 0 rg 1 1 7 %d re f /N Do", float64(i)/n, 1+i%7)})
	}
	objs = append(objs, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 9 9] /Group << /S /Transparency /I true >>", "0 0 1 rg 3 3 2 2 re f"})
	recursos.WriteString(" >>")
	for vuelta := range 2 {
		for i := range n {
			fmt.Fprintf(&cont, "q 1 0 0 1 %d %d cm /F%d Do Q\n", 10*(i%10), 10*(i/10)+50*vuelta, i)
		}
	}
	objs[0][1] = cont.String()
	dibujar := func(tope int) ([]byte, int) {
		maxBytesPagina = tope
		d, p := docOf(t, recursos.String(), objs...)
		c := NuevasCaches()
		b := DibujarPagina(d, p, 200, 200, c)
		total := 0
		c.cadaEntrada(func(v guardable, _ func()) { total += v.octetos() })
		return b, total
	}
	bien, todo := dibujar(1 << 30)
	if todo < n*4*256*256 {
		t.Errorf("solo %d octetos de copias", todo)
	}
	b, resto := dibujar(todo / 8)
	if !bytes.Equal(bien, b) {
		t.Error("con las copias soltadas sale otro dibujo")
	}
	if resto > todo/4 {
		t.Errorf("quedan %d octetos de %d con un tope de %d", resto, todo, todo/8)
	}
}
