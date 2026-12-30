package render

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"gopdf/pdf"
)

// Contenido opcional (ISO 32000-1, 8.11). Lo marcado con /OC —en un BDC del contenido o en la entrada /OC
// de un XObject— solo se pinta si su grupo (OCG) o su diccionario de pertenencia (OCMD) está visible según
// la configuración por defecto del documento (/OCProperties /D).

// estadoCapas: el estado de los grupos que no tienen el de base.
type estadoCapas struct {
	baseApagada bool
	estados     map[pdf.Ref]bool // si se ven
	vistos      sync.Map         // pdf.Ref -> bool: visibilidad ya decidida
	pasos       atomic.Int64     // nodos mirados en total
}

func leerEstadoCapas(d *pdf.Doc) *estadoCapas {
	e := &estadoCapas{estados: map[pdf.Ref]bool{}}
	cat := d.Catalogo()
	if cat == nil {
		return e
	}
	def := d.Dic(d.Dic(cat["OCProperties"])["D"])
	if def == nil {
		return e
	}
	e.baseApagada = d.Nombre(def["BaseState"]) == "OFF"
	lista := "OFF"
	if e.baseApagada {
		lista = "ON"
	}
	for _, o := range d.Arr(def[pdf.Name(lista)]) {
		if r, ok := o.(pdf.Ref); ok {
			e.estados[r] = e.baseApagada
		}
	}
	// Al abrir el documento para verlo, los grupos de /AS cambian al estado que recomienda su /Usage (8.11.4.5). De las
	// categorías solo se sabe mirar View: el aumento, el idioma y quién lee no son de la página.
	pedidos := map[pdf.Ref]bool{}
	for _, o := range d.Arr(def["AS"]) {
		u := d.Dic(o)
		if d.Nombre(u["Event"]) != "View" || !diceNombre(d, u["Category"], "View") {
			continue
		}
		for _, g := range d.Arr(u["OCGs"]) {
			r, ok := g.(pdf.Ref)
			if !ok {
				continue
			}
			pide := d.Nombre(d.Dic(d.Dic(d.Dic(g)["Usage"])["View"])["ViewState"])
			if antes, hay := pedidos[r]; pide == "ON" || pide == "OFF" {
				pedidos[r] = pide == "ON" && (antes || !hay)
			}
		}
	}
	maps.Copy(e.estados, pedidos)
	return e
}

// diceNombre: o es el nombre n o una lista que lo tiene.
func diceNombre(d *pdf.Doc, o any, n pdf.Name) bool {
	if l, ok := d.Resolver(o).(pdf.Array); ok {
		return slices.ContainsFunc(l, func(x any) bool { return d.Nombre(x) == n })
	}
	return d.Nombre(o) == n
}

// capas devuelve el estado de las capas del documento (se lee una vez).
func (c *Caches) capas(d *pdf.Doc) *estadoCapas {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.estadoCapas == nil {
		c.estadoCapas = leerEstadoCapas(d)
	}
	return c.estadoCapas
}

// paraVer: el OCG g cuenta al ver el documento. La configuración es para eso (View), y un grupo que solo sirve para otra
// cosa no tiene efecto (8.11.2.3).
func paraVer(d *pdf.Doc, g pdf.Dict) bool {
	in := d.Resolver(g["Intent"])
	return in == nil || diceNombre(d, in, "View") || diceNombre(d, in, "All")
}

// grupoVisible: estado de un OCG por su referencia.
func (e *estadoCapas) grupoVisible(r pdf.Ref) bool {
	if v, ok := e.estados[r]; ok {
		return v
	}
	return !e.baseApagada
}

// visibleOC dice si se ve el contenido con /OC o (una referencia o un diccionario, OCG u OCMD). Lo que no
// se entiende se ve.
func (it *Interprete) visibleOC(o any) bool {
	r, esRef := o.(pdf.Ref)
	e := it.c.capas(it.doc)
	if esRef {
		if v, ok := e.vistos.Load(r); ok {
			return v.(bool)
		}
	}
	quedan := maxPasosOC
	if e.pasos.Load() > 64*maxPasosOC {
		quedan = 32
	}
	v := it.visibleOCProf(o, 0, &quedan) || quedan <= 0
	e.pasos.Add(int64(maxPasosOC - quedan))
	if esRef {
		e.vistos.Store(r, v)
	}
	return v
}

// maxPasosOC: cuántos nodos se miran para decidir una visibilidad. Una expresión que se contiene a sí misma varias
// veces crece sin fin aunque la profundidad esté acotada; pasado el tope no se entiende, y se ve.
const maxPasosOC = 1 << 16

func (it *Interprete) visibleOCProf(o any, prof int, quedan *int) bool {
	if *quedan--; prof > 32 || *quedan <= 0 {
		return true
	}
	d := it.doc
	e := it.c.capas(d)
	dic := d.Dic(o)
	if dic == nil {
		return true
	}
	switch d.Nombre(dic["Type"]) {
	case "OCG":
		if r, ok := o.(pdf.Ref); ok {
			return !paraVer(d, dic) || e.grupoVisible(r)
		}
		return true
	case "OCMD":
		if ve := d.Arr(dic["VE"]); len(ve) > 0 {
			return it.expresionOC(ve, prof+1, quedan)
		}
		var grupos []any
		switch g := dic["OCGs"].(type) {
		case pdf.Ref:
			if a, ok := d.Resolver(g).(pdf.Array); ok {
				grupos = a
			} else {
				grupos = []any{g}
			}
		case pdf.Array:
			grupos = g
		}
		algunoOn, algunoOff := false, false
		for _, g := range grupos {
			if x := d.Dic(g); x == nil || !paraVer(d, x) {
				continue // los nulos y los borrados no cuentan (tabla 99)
			}
			if it.visibleOCProf(g, prof+1, quedan) {
				algunoOn = true
			} else {
				algunoOff = true
			}
		}
		if !algunoOn && !algunoOff {
			return true
		}
		switch d.Nombre(dic["P"]) {
		case "AllOn":
			return !algunoOff
		case "AnyOff":
			return algunoOff
		case "AllOff":
			return !algunoOn
		default: // AnyOn
			return algunoOn
		}
	}
	return true
}

// expresionOC evalúa una expresión de visibilidad (/VE): [/And ...], [/Or ...], [/Not x], con OCG como hojas.
func (it *Interprete) expresionOC(ve pdf.Array, prof int, quedan *int) bool {
	if *quedan--; prof > 32 || *quedan <= 0 || len(ve) == 0 {
		return true
	}
	d := it.doc
	val := func(o any) bool {
		if a, ok := d.Resolver(o).(pdf.Array); ok {
			return it.expresionOC(a, prof+1, quedan)
		}
		return it.visibleOCProf(o, prof+1, quedan)
	}
	args := ve[1:]
	switch d.Nombre(ve[0]) {
	case "Not":
		if len(args) == 0 {
			return true
		}
		return !val(args[0])
	case "And":
		for _, a := range args {
			if !val(a) {
				return false
			}
		}
		return true
	case "Or":
		for _, a := range args {
			if val(a) {
				return true
			}
		}
		return len(args) == 0
	}
	return true
}

// marcaContenido trata BMC, BDC y EMC: lleva la cuenta de las secciones /OC ocultas abiertas.
func (it *Interprete) marcaContenido(op string, ops []operando) {
	switch op {
	case "BMC":
		it.marcas = append(it.marcas, false)
	case "BDC":
		oculta := false
		if n := len(ops); n >= 2 && ops[n-2].t == tNombre && string(ops[n-2].s) == "OC" {
			switch p := ops[n-1]; p.t {
			case tNombre:
				// Sin resolver: los OCG se identifican por su referencia.
				oculta = !it.visibleOC(it.doc.Dic(it.recursos["Properties"])[pdf.Name(p.s)])
			case tObj:
				oculta = !it.visibleOC(p.o)
			}
		}
		it.marcas = append(it.marcas, oculta)
		if oculta {
			it.oculto++
		}
	case "EMC":
		if n := len(it.marcas); n > 0 {
			if it.marcas[n-1] {
				it.oculto--
			}
			it.marcas = it.marcas[:n-1]
		}
	}
}

// operadorOculto trata un operador dentro de contenido oculto: lo que pinta no pinta (pero los trazados se
// cierran, el recorte se aplica y el texto avanza). Devuelve si ya lo ha tratado.
func (it *Interprete) operadorOculto(op []byte, ops []operando) bool {
	switch string(op) {
	case "f", "F", "f*", "S", "s", "B", "B*", "b", "b*":
		it.finTrazado()
		return true
	case "sh", "Do":
		return true
	case "Tj", "TJ", "'", "\"":
		ts := &it.gs.Texto
		modo := ts.Tr
		if modo >= 4 {
			ts.Tr = 7
		} else {
			ts.Tr = 3
		}
		it.operadorTexto(string(op), ops)
		ts.Tr = modo
		return true
	}
	return false
}
