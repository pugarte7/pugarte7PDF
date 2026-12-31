package render

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// turnedImages gives the resources and the objects of a page with n different images of 600 x 600 samples, one over another and
// turned by half a degree.
func turnedImages(n int, space string, bits int) (string, [][2]string) {
	const side = 600
	var resources, contents strings.Builder
	objs := [][2]string{{"", ""}}
	for i := range n {
		fmt.Fprintf(&resources, " /I%d %d 0 R", i, 5+i)
		fmt.Fprintf(&contents, "q 990 9 -9 990 5 5 cm /I%d Do Q\n", i)
		objs = append(objs, [2]string{
			fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent %d /Filter /FlateDecode", side, side, space, bits),
			deflated([]byte(strings.Repeat(string(rune('A'+i)), side*bits/8*side)))})
	}
	objs[0][1] = contents.String()
	return "/XObject <<" + resources.String() + " >>", objs
}

// A turned image is painted from its samples as they are, an octet each, with no copy of sixteen octets for each one.
func TestTurnedImageMemory(t *testing.T) {
	const n = 10
	resources, objs := turnedImages(n, "/DeviceGray", 8)
	d, p := docOf(t, resources, objs...)
	defer d.Cerrar()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	DibujarPagina(d, p, 400, 400, NuevasCaches())
	runtime.ReadMemStats(&b)
	if used := int(b.TotalAlloc-a.TotalAlloc) >> 20; used > 40 {
		t.Errorf("%d MB for %d images of 0.36 MB", used, n)
	}
}

// The copies that turned images do need count for the limit of a page.
func TestTurnedImagesLetGo(t *testing.T) {
	defer func(n int) { maxBytesPagina = n }(maxBytesPagina)
	maxBytesPagina = 16 << 20
	resources, objs := turnedImages(12, "/DeviceGray", 1)
	d, p := docOf(t, resources, objs...)
	defer d.Cerrar()
	c := NuevasCaches()
	DibujarPagina(d, p, 400, 400, c)
	kept := 0
	for _, img := range c.imagenes {
		if kept += 4 * cap(img.px); img.bits != nil {
			kept += 4*cap(img.bits.px) + len(img.bits.datos)
		}
	}
	if kept > maxBytesPagina+maxBytesPagina/4 {
		t.Errorf("%d MB kept, with a limit of %d", kept>>20, maxBytesPagina>>20)
	}
}

// What is read ahead of the painting fits in that limit: more would be let go before its turn.
func TestReadAheadFits(t *testing.T) {
	defer func(n int) { maxBytesPagina = n }(maxBytesPagina)
	maxBytesPagina = 2 << 20
	resources, objs := turnedImages(12, "/DeviceGray", 8)
	d, p := docOf(t, resources, objs...)
	defer d.Cerrar()
	a := &adelanto{d: d, c: NuevasCaches(), pagina: IRect{0, 0, 400, 400}, vistas: map[imgClave]bool{}, fuentes: map[any]bool{}}
	a.mirar([]byte(objs[0][1]), p.Recursos, Matriz{.4, 0, 0, .4, 0, 0}, 0)
	if len(a.l) == 0 || len(a.l) > 5 {
		t.Errorf("%d images of 0.36 MB read ahead, with a limit of 2 MB", len(a.l))
	}
}
