package render

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"gopdf/pdf"
)

// Caches compartidas durante el dibujo de una página (y entre páginas del mismo documento).
type Caches struct {
	mu         sync.Mutex
	contenidos map[*pdf.Stream]*contenidoDec
	funciones  map[any]Funcion
	espacios   map[any]EspacioColor
	// SeDevuelve dice que quien llama a DibujarPagina le devuelve cada imagen con DevolverSalida cuando acaba con ella:
	// la memoria sirve para la página siguiente, y no tiene que ser del montón de Go.
	SeDevuelve bool
	salida     []byte // la devuelta, si no se está usando
	partida    bool   // las salidas son de memoriaPartida

	inherited inheritedResources

	fuentes    map[any]*Tipo
	imagenes   map[imgClave]*imagenDec
	teselas    map[teselaClave]*tesela
	gruposRem  map[grupoRemClave]*Lienzo
	copias     map[grupoRemClave]*copiaPuntos // ver grupoPorPuntos
	enCopias   int                            // puntos de las de esta página
	leidas     map[grupoRemClave]float64      // y cuántas veces se va a leer cada grupo
	mallas     map[mallaClave]*Lienzo
	degradados map[claveDegradado]*tablaDegradado

	// Lo que se está haciendo ahora, por su clave; el canal se cierra al acabar (ver unaVez).
	haciendo map[any]chan struct{}

	estadoCapas *estadoCapas

	// De la página que se está dibujando.
	pagina  *pdf.Pagina
	muUsos  sync.RWMutex
	usosDe  map[claveUso]*nodoUso // ver usos
	listas  sync.Map              // ver modoFusion y guiones
	muVeces sync.Mutex
	veces   *repeticiones // ver vecesRaiz

	pag    uint32    // páginas empezadas (ver nuevaPagina)
	inicio time.Time // de la última (ver gastar)
	vez    uint32    // usos de las entradas (ver marcar)
	nuevos int       // octetos guardados desde que se miró si sobraban (ver guardado)
}

// usada: la última página que usó una entrada, y en qué orden (con Caches.mu cogido).
type usada struct{ pag, vez uint32 }

// marcar apunta que una entrada se usa ahora (con c.mu cogido).
func (c *Caches) marcar(u *usada) {
	c.vez++
	u.pag, u.vez = c.pag, c.vez
}

// contenidoDec: el contenido descomprimido de un formulario, un patrón o un glifo. Con f, uno enorme que se va
// descomprimiendo.
type contenidoDec struct {
	usada
	b []byte
	f *pdf.Flujo
}

// todo da el contenido entero: si aún se está descomprimiendo, espera.
func (v *contenidoDec) todo() []byte {
	if v.f != nil {
		return v.f.Todo()
	}
	return v.b
}

func (v *contenidoDec) octetos() int {
	if v.f != nil {
		return v.f.Estimado()
	}
	return len(v.b)
}

// ejecutarContenido ejecuta v entero o, si se está descomprimiendo, según llega.
func (it *Interprete) ejecutarContenido(v *contenidoDec) {
	if v.f != nil {
		it.EjecutarFlujo(v.f)
	} else {
		it.Ejecutar(v.b)
	}
}

// maxBytesCaches: lo que pueden guardar las cachés de una página para otra. Sin tope, un documento con una foto por
// página las retendría todas hasta cerrarlo. Lo que comparten las páginas (fondos, logotipos) se usa en todas y no se va;
// con más sitio, en 300 documentos enteros, no se gana tiempo y se gasta un tercio más de memoria.
var maxBytesCaches = 32 << 20

// Una imagen que no se pudo leer y una malla sin nada que pintar se guardan como nil: no ocupan y no se sueltan.
func (l *Lienzo) uso() usada {
	if l == nil {
		return usada{}
	}
	return l.usada
}

func (l *Lienzo) octetos() int {
	if l == nil {
		return 0
	}
	return 4 * cap(l.P)
}

func (i *imagenDec) uso() usada {
	if i == nil {
		return usada{}
	}
	return i.usada
}

func (i *imagenDec) octetos() int {
	if i == nil {
		return 0
	}
	n := 4 * cap(i.px)
	if i.bits != nil {
		n += (len(i.bits.datos) + i.bits.ocupa) / 4
		if o := i.bits.oct; o != nil {
			n += o.n * i.w * i.h
		}
	}
	return n
}

func (t *tesela) uso() usada       { return t.usada }
func (v *contenidoDec) uso() usada { return v.usada }

// guardable: lo que se suelta de las cachés cuando ocupan demasiado.
type guardable interface {
	uso() usada
	octetos() int
}

// cadaEntrada llama a ver con lo que hay guardado en las cachés que se pueden aligerar y cómo quitarlo.
func (c *Caches) cadaEntrada(ver func(v guardable, quitar func())) {
	entradas(c.contenidos, ver)
	entradas(c.imagenes, ver)
	entradas(c.teselas, ver)
	entradas(c.gruposRem, ver)
	entradas(c.copias, ver)
	entradas(c.mallas, ver)
}

func entradas[K comparable, V guardable](m map[K]V, ver func(v guardable, quitar func())) {
	for k, v := range m {
		ver(v, func() { delete(m, k) })
	}
}

// maxBytesPagina: lo que se guarda de lo dibujado en una sola página. Miles de grupos, de patrones o de tamaños de una
// imagen, cada uno distinto, no caben en ningún ordenador; y al que se vuelva a usar mucho después se le vuelve a hacer.
var maxBytesPagina = 512 << 20

// guardado cuenta v, que se acaba de guardar. Si las cachés pasan de maxBytesPagina suelta lo que hace más que no se usa,
// hasta dejarlas en la mitad (con c.mu cogido). Quien lo esté usando lo sigue teniendo.
func (c *Caches) guardado(v any) {
	g, ok := v.(guardable)
	if !ok {
		return
	}
	if c.nuevos += g.octetos(); c.nuevos < maxBytesPagina/4 {
		return
	}
	c.nuevos = 0
	type entrada struct {
		vez     uint32
		octetos int
		quitar  func()
	}
	var todas []entrada
	total := 0
	c.cadaEntrada(func(v guardable, quitar func()) {
		if g, ok := v.(*copiaPuntos); ok && g.pag == c.pag {
			return // tienen su propio tope: volver a hacerlas en cada trozo de la página no acabaría nunca
		}
		if n := v.octetos(); n > 0 {
			todas = append(todas, entrada{v.uso().vez, n, quitar})
			total += n
		}
	})
	if total <= maxBytesPagina {
		return
	}
	slices.SortFunc(todas, func(a, b entrada) int { return cmp.Compare(a.vez, b.vez) })
	for _, e := range todas {
		if total <= maxBytesPagina/2 {
			break
		}
		e.quitar()
		total -= e.octetos
	}
}

// nuevaPagina se llama al empezar a dibujar una página: si las cachés pasan de maxBytesCaches suelta lo que hace más
// páginas que no se usa. Lo de la página anterior se queda siempre: es lo que hace falta al volver a dibujarla (zoom).
func (c *Caches) nuevaPagina() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enCopias, c.leidas = 0, nil
	c.inicio = time.Now()
	c.pagina, c.usosDe, c.veces = nil, nil, nil
	c.listas.Clear()
	peso := map[uint32]int{}
	total := 0
	c.cadaEntrada(func(v guardable, _ func()) {
		if n := v.octetos(); n > 0 {
			peso[v.uso().pag] += n
			total += n
		}
	})
	if total > maxBytesCaches {
		for _, pag := range slices.Sorted(maps.Keys(peso)) {
			if total <= maxBytesCaches || pag == c.pag {
				break
			}
			c.cadaEntrada(func(v guardable, quitar func()) {
				if v.uso().pag == pag {
					quitar()
				}
			})
			total -= peso[pag]
		}
	}
	c.pag++
}

func NuevasCaches() *Caches {
	return &Caches{
		contenidos: map[*pdf.Stream]*contenidoDec{},
		funciones:  map[any]Funcion{},
		espacios:   map[any]EspacioColor{},
		fuentes:    map[any]*Tipo{},
		imagenes:   map[imgClave]*imagenDec{},
		teselas:    map[teselaClave]*tesela{},
		gruposRem:  map[grupoRemClave]*Lienzo{},
		copias:     map[grupoRemClave]*copiaPuntos{},
		mallas:     map[mallaClave]*Lienzo{},
		degradados: map[claveDegradado]*tablaDegradado{},
	}
}

// unaVez devuelve m[k] y, si no está, lo hace y lo guarda. Si otro hilo (otra banda) lo está haciendo, espera a que
// acabe: si no, una foto que cruza varias bandas se decodificaría en todos los hilos a la vez. hacer no puede acabar
// pidiendo la misma clave. usar se llama siempre con c.mu cogido.
func unaVez[K comparable, V any](c *Caches, m map[K]V, k K, hacer func() V, usar func(V)) V {
	c.mu.Lock()
	for {
		if v, ok := m[k]; ok {
			usar(v)
			c.mu.Unlock()
			return v
		}
		fin := c.haciendo[k]
		if fin == nil {
			break
		}
		c.mu.Unlock()
		<-fin
		c.mu.Lock()
	}
	fin := make(chan struct{})
	if c.haciendo == nil {
		c.haciendo = map[any]chan struct{}{}
	}
	c.haciendo[k] = fin
	c.mu.Unlock()
	var v V
	hecho := false
	defer func() {
		c.mu.Lock()
		if hecho { // si no, hacer ha fallado: que lo intente quien esperaba
			usar(v)
			m[k] = v
			c.guardado(v)
		}
		delete(c.haciendo, k)
		c.mu.Unlock()
		close(fin)
	}()
	v = hacer()
	hecho = true
	return v
}

// contenido devuelve los bytes descomprimidos de un stream de contenido (formularios, patrones).
// maxContenidoForm: lo que se guarda, como mucho, del contenido de un formulario, un patrón o un glifo.
const maxContenidoForm = 2 << 30

func (c *Caches) contenido(d *pdf.Doc, s *pdf.Stream) []byte { return c.contenidoVivo(d, s).todo() }

// contenidoVivo es contenido sin esperar a que acaben de descomprimirse los enormes.
func (c *Caches) contenidoVivo(d *pdf.Doc, s *pdf.Stream) *contenidoDec {
	return unaVez(c, c.contenidos, s, func() *contenidoDec {
		if !sinFlujo {
			f, solo := d.FlujoDe(s)
			if f != nil {
				return &contenidoDec{f: f}
			}
			s = solo
		}
		b, _ := d.Contents(s, maxContenidoForm)
		return &contenidoDec{b: b}
	}, func(v *contenidoDec) { c.marcar(&v.usada) })
}

// clave para objetos PDF: la referencia si la hay, si no el propio valor (punteros y mapas son comparables
// solo como puntero, así que para diccionarios directos no se cachea).
func claveObj(o any) (any, bool) {
	switch v := o.(type) {
	case pdf.Ref:
		return v, true
	case pdf.Name:
		return v, true
	case *pdf.Stream:
		return v, true
	}
	return nil, false
}

func (c *Caches) funcion(d *pdf.Doc, o any) Funcion {
	k, ok := claveObj(o)
	if ok {
		c.mu.Lock()
		f, hay := c.funciones[k]
		c.mu.Unlock()
		if hay {
			return f
		}
	}
	f := LeerFuncion(d, o)
	if ok {
		c.mu.Lock()
		c.funciones[k] = f
		c.mu.Unlock()
	}
	return f
}

// sustituto da el espacio que los recursos ponen en lugar del de dispositivo e, o el mismo si no ponen ninguno que valga.
func (c *Caches) sustituto(d *pdf.Doc, nombre pdf.Name, e EspacioColor, recursos pdf.Dict) EspacioColor {
	if recursos == nil {
		return e
	}
	o, ok := d.Dic(recursos["ColorSpace"])[nombre]
	if !ok {
		return e
	}
	if s := c.espacio(d, o, nil); s.N() == e.N() {
		return s
	}
	return e
}

func (c *Caches) espacio(d *pdf.Doc, o any, recursos pdf.Dict) EspacioColor {
	// Los nombres dependen de los recursos: solo se cachean los de dispositivo y las referencias.
	switch v := o.(type) {
	case pdf.Name:
		// G, RGB y CMYK solo son abreviaturas en las imágenes en línea: si los recursos tienen un espacio que se llame así, es ese.
		if v == "G" || v == "RGB" || v == "CMYK" {
			if x, ok := d.Dic(recursos["ColorSpace"])[v]; ok {
				return c.espacio(d, x, nil)
			}
		}
		switch v {
		case "DeviceGray", "G":
			return c.sustituto(d, "DefaultGray", esGray{}, recursos)
		case "DeviceRGB", "RGB":
			return c.sustituto(d, "DefaultRGB", esRGB{}, recursos)
		case "DeviceCMYK", "CMYK":
			return c.sustituto(d, "DefaultCMYK", esCMYK{}, recursos)
		case "Pattern":
			return esPatron{}
		}
		if recursos != nil {
			if cs := d.Dic(recursos["ColorSpace"]); cs != nil {
				if x, ok := cs[v]; ok {
					return c.espacio(d, x, nil)
				}
			}
		}
		return LeerEspacio(d, o, recursos)
	case pdf.Ref:
		c.mu.Lock()
		e, hay := c.espacios[v]
		c.mu.Unlock()
		if hay {
			return e
		}
		e = LeerEspacio(d, o, recursos)
		c.mu.Lock()
		c.espacios[v] = e
		c.mu.Unlock()
		return e
	}
	return LeerEspacio(d, o, recursos)
}

const minSalidaPartida = 4 << 20 // octetos

// tomarSalida da n octetos para la imagen de una página. Quien los pide los escribe todos.
func (c *Caches) tomarSalida(n int) []byte {
	if !c.SeDevuelve {
		return make([]byte, n)
	}
	b := c.salida
	c.salida = nil
	if cap(b) >= n {
		return b[:n]
	}
	if c.partida {
		soltarPartida(b)
	}
	c.partida = false
	if n >= minSalidaPartida {
		if b = memoriaPartida(n); b != nil {
			c.partida = true
			return b
		}
	}
	return make([]byte, n)
}

// DevolverSalida devuelve la imagen que dio DibujarPagina, que ya no se puede usar. Solo con SeDevuelve.
func (c *Caches) DevolverSalida(b []byte) {
	if c.SeDevuelve && c.salida == nil {
		c.salida = b
	}
}

// Soltar devuelve al sistema la memoria que no es del montón de Go. Las cachés no se pueden usar después.
func (c *Caches) Soltar() {
	if c.partida {
		soltarPartida(c.salida)
	}
	c.salida, c.partida = nil, false
}
