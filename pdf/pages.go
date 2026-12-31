package pdf

import (
	"errors"
	"fmt"
	"math"
	"os"
	"time"
)

type arbol struct {
	raiz  Dict
	total int
}

// Pagina es una página con sus atributos heredados ya resueltos.
type Pagina struct {
	Dict     Dict
	Ref      Ref
	MediaBox [4]float64
	CropBox  [4]float64
	Rotate   int
	Recursos Dict
	UserUnit float64
}

// NumPaginas lee /Count de la raíz del árbol de páginas. Si no puede ser, las cuenta.
func (d *Doc) NumPaginas() int {
	raiz := d.Dic(d.Catalogo()["Pages"])
	if raiz == nil {
		if raiz = d.recuperarPaginas(); raiz == nil {
			return 0
		}
	}
	if n, creible := d.cuenta(raiz, d.Arr(raiz["Kids"])); creible {
		return n
	}
	_, quedan, _ := d.buscarPagina(math.MaxInt, true)
	return math.MaxInt - quedan
}

// cuenta lee /Count de un nodo con esos hijos, y dice si puede ser verdad.
func (d *Doc) cuenta(nodo Dict, kids Array) (int, bool) {
	n, ok := Int(d.Resolver(nodo["Count"]))
	return n, ok && n >= len(kids)
}

// recuperarPaginas: el catálogo no lleva a ningún árbol de páginas. Se rehace la xref buscando los objetos por el
// fichero; si ni así, el árbol se hace con las páginas sueltas que haya. Devuelve su raíz, o nil.
func (d *Doc) recuperarPaginas() Dict {
	xref, trailer := d.xref, d.Trailer
	d.vaciar()
	if d.reconstruir() != nil {
		d.xref, d.Trailer = xref, trailer
	}
	if r := d.Dic(d.Catalogo()["Pages"]); r != nil {
		return r
	}
	kids := Array{}
	for n := range d.xref {
		if d.xref[n].tipo == 0 {
			continue
		}
		if p, ok := d.Obj(n).(Dict); ok && p["Type"] == Name("Page") {
			kids = append(kids, Ref{N: n})
		}
	}
	if len(kids) == 0 {
		if d.Catalogo() == nil {
			return nil
		}
		kids = Array{Dict{"Type": Name("Page")}} // un documento sin páginas legibles: una en blanco
	}
	r := Dict{"Type": Name("Pages"), "Kids": kids, "Count": len(kids)}
	d.Trailer = Dict{"Root": Dict{"Type": Name("Catalog"), "Pages": r}}
	return r
}

func (d *Doc) rect(o any) ([4]float64, bool) {
	a := d.Nums(o)
	if len(a) < 4 {
		return [4]float64{}, false
	}
	r := [4]float64{a[0], a[1], a[2], a[3]}
	if r[0] > r[2] {
		r[0], r[2] = r[2], r[0]
	}
	if r[1] > r[3] {
		r[1], r[3] = r[3], r[1]
	}
	return r, true
}

// herencia acumula los atributos heredables al bajar por el árbol de páginas.
type herencia struct {
	mb, cb       [4]float64
	hayMB, hayCB bool
	rot          int
	recursos     Dict
}

func (h *herencia) tomar(d *Doc, x Dict) {
	if r, ok := d.rect(x["MediaBox"]); ok {
		h.mb, h.hayMB = r, true
	}
	if r, ok := d.rect(x["CropBox"]); ok {
		h.cb, h.hayCB = r, true
	}
	if v, ok := Int(d.Resolver(x["Rotate"])); ok {
		h.rot = v
	}
	if r := d.Dic(x["Resources"]); r != nil {
		h.recursos = r
	}
}

func (h *herencia) pagina(d *Doc, nodo Dict, ref Ref) *Pagina {
	mb, cb, rot := h.mb, h.cb, h.rot
	if !h.hayMB {
		mb = [4]float64{0, 0, 612, 792}
	}
	if !h.hayCB {
		cb = mb
	} else {
		// CropBox recortado a MediaBox.
		cb[0], cb[1] = max(cb[0], mb[0]), max(cb[1], mb[1])
		cb[2], cb[3] = min(cb[2], mb[2]), min(cb[3], mb[3])
		if cb[2] <= cb[0] || cb[3] <= cb[1] {
			cb = mb
		}
	}
	rot = ((rot % 360) + 360) % 360
	rot = rot / 90 * 90
	uu := 1.0
	if v, ok := d.Num(nodo["UserUnit"]); ok && v > 0 {
		uu = v
	}
	return &Pagina{Dict: nodo, Ref: ref, MediaBox: mb, CropBox: cb, Rotate: rot, Recursos: h.recursos, UserUnit: uu}
}

// armarPagina construye la página a partir de los nodos del camino que traen atributos y la hoja.
func (d *Doc) armarPagina(conAtributos []int, hoja int) *Pagina {
	var h herencia
	for _, n := range conAtributos {
		if x, ok := d.Obj(n).(Dict); ok {
			h.tomar(d, x)
		}
	}
	nodo, _ := d.Obj(hoja).(Dict)
	return h.pagina(d, nodo, Ref{N: hoja})
}

// Pagina devuelve la página n (desde 1): la hoja n del árbol, en orden.
func (d *Doc) Pagina(n int) (*Pagina, error) {
	if n < 1 {
		return nil, errors.New("número de página inválido")
	}
	t0 := time.Now()
	if n > 2000 {
		d.PrecargarObjStms()
	}
	t1 := time.Now()
	p, ok := d.paginaRapida(n)
	if os.Getenv("GOPDF_TIEMPOS") != "" {
		fmt.Fprintln(os.Stderr, "precarga", t1.Sub(t0), "recorrido", time.Since(t1))
	}
	if ok && p.Dict != nil {
		return p, nil
	}
	if d.Dic(d.Catalogo()["Pages"]) == nil {
		return nil, errors.New("sin árbol de páginas")
	}
	if p = d.recorrerPagina(n); p == nil && !d.rehecha {
		p = d.paginaPerdida(n)
	}
	if p == nil {
		return nil, fmt.Errorf("página %d no encontrada", n)
	}
	return p, nil
}

func (d *Doc) recorrerPagina(n int) *Pagina {
	p, _, saltos := d.buscarPagina(n-1, true)
	if p == nil && saltos {
		p, _, _ = d.buscarPagina(n-1, false)
	}
	return p
}

// paginaPerdida busca la página n con la tabla rehecha, por si la que hay no lleva a ella. Si ni así, la deja como estaba.
func (d *Doc) paginaPerdida(n int) *Pagina {
	d.enCurso.Wait() // que nadie esté leyendo la tabla
	xref, trailer, nodos := d.xref, d.Trailer, d.nodos
	d.nodos = nil
	d.vaciar()
	if d.reconstruir() == nil {
		if p := d.recorrerPagina(n); p != nil {
			return p
		}
	}
	d.xref, d.Trailer, d.nodos = xref, trailer, nodos
	d.vaciar()
	return nil
}

// paso es un nodo del camino hasta una página: los hijos que le quedan y lo que estos heredan.
type paso struct {
	n     int // número de objeto; 0 si está escrito en su padre
	kids  Array
	h     herencia
	antes int // páginas que faltaban por pasar al llegar a él
}

// buscarPagina da la hoja del árbol que tiene k delante; si no hay tantas, nil y las que faltan. Los /Count pueden mentir:
// solo se usan, con contar, para pasar de largo un nodo sin mirar dentro. Sin recursión: hay árboles de un millón de niveles.
func (d *Doc) buscarPagina(k int, contar bool) (p *Pagina, quedan int, saltos bool) {
	camino := []paso{{kids: Array{d.Catalogo()["Pages"]}}}
	dentro := map[int]bool{} // los nodos del camino, para no dar vueltas
	hojas := map[int]int{}   // las de los nodos ya recorridos, que pueden salir otra vez
	for len(camino) > 0 {
		a := &camino[len(camino)-1]
		if len(a.kids) == 0 {
			if a.n > 0 {
				delete(dentro, a.n)
				hojas[a.n] = a.antes - k
			}
			camino = camino[:len(camino)-1]
			continue
		}
		kid := a.kids[0]
		a.kids = a.kids[1:]
		ref, _ := kid.(Ref)
		nodo := d.Dic(kid)
		if nodo == nil {
			nodo = d.Dic(d.Obj(ref.N)) // una página, aunque se pida con otra generación
		}
		if nodo == nil {
			continue
		}
		h := a.h
		kids, tipo := d.Arr(nodo["Kids"]), d.Nombre(nodo["Type"])
		// Con /Type y /Kids que no casan, es una página si tiene contenido.
		if kids == nil && tipo != "Pages" || nodo["Contents"] != nil && (kids == nil || tipo == "Page") {
			if k == 0 {
				h.tomar(d, nodo)
				return h.pagina(d, nodo, ref), 0, saltos
			}
			k--
			continue
		}
		if dentro[ref.N] {
			continue
		}
		if n, visto := hojas[ref.N]; visto && n <= k {
			k -= n
			continue
		}
		if n, creible := d.cuenta(nodo, kids); contar && creible && n > 0 && n <= k {
			k -= n
			saltos = true
			continue
		}
		h.tomar(d, nodo)
		camino = append(camino, paso{ref.N, kids, h, k})
		if ref.N > 0 {
			dentro[ref.N] = true
		}
	}
	return nil, k, saltos
}

// Contenido devuelve los bytes de /Contents ya descomprimidos y unidos (con un blanco entre trozos).
func (d *Doc) Contenido(p *Pagina) ([]byte, error) {
	switch c := d.Resolver(p.Dict["Contents"]).(type) {
	case *Stream:
		return d.Contents(c, math.MaxInt)
	case Array:
		// Se juntan con una sola copia (y ninguna si solo hay uno): con contenidos de cientos de MB, crecer
		// a base de append los copia varias veces.
		// El mismo stream puede estar muchas veces: se guarda una.
		var partes [][]byte
		vistos := map[*Stream][]byte{}
		total := 0
		for _, x := range c {
			s := d.Str(x)
			if s == nil {
				continue
			}
			b, ok := vistos[s]
			if !ok {
				var err error
				if b, err = d.Contents(s, math.MaxInt); err != nil {
					continue
				}
				vistos[s] = b
			}
			partes = append(partes, b)
			total += len(b) + 1
		}
		if len(partes) == 1 {
			return partes[0], nil
		}
		out := make([]byte, 0, total)
		for _, b := range partes {
			out = append(out, b...)
			out = append(out, ' ') // y no un fin de línea, que acabaría un comentario
		}
		return out, nil
	}
	return nil, nil
}
