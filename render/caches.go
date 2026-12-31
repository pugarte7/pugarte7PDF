package render

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"gopdf/pdf"
)

// Caches compartidas durante el dibujo de una página (y entre páginas del mismo documento).
type Caches struct {
	mu         sync.Mutex
	contenidos map[*pdf.Stream]*contenidoDec
	funciones  map[any]*funcionLeida
	espacios   map[claveEspacio]EspacioColor
	// SeDevuelve dice que quien llama a DibujarPagina le devuelve cada imagen con DevolverSalida cuando acaba con ella:
	// la memoria sirve para la página siguiente, y no tiene que ser del montón de Go.
	SeDevuelve bool
	salida     []byte // la devuelta, si no se está usando
	partida    bool   // las salidas son de memoriaPartida

	inherited inheritedResources

	fuentes    map[any]*Tipo
	imagenes   map[imgClave]*imagenDec
	leidas     map[leidaClave]*imagenLeida
	vistas     map[*pdf.Stream]bool // las imágenes que se han leído alguna vez (ver leer)
	teselas    map[teselaClave]*tesela
	gruposRem  map[grupoRemClave]*Lienzo
	cells      map[cellKey]*cellShapes        // ver patternPoints
	copias     map[grupoRemClave]*copiaPuntos // ver grupoPorPuntos
	enCopias   int                            // puntos de las de esta página
	seLeeran   map[grupoRemClave]float64      // y cuántas veces se va a leer cada grupo
	mallas     map[mallaClave]*Lienzo
	degradados map[gradientKey]*gradientTable
	transfers  map[any]*transferFunction
	// Trozos hechos de las tablas de degradados.
	trozosDegradado atomic.Int64

	// Lo que se está haciendo ahora, por su clave; el canal se cierra al acabar (ver unaVez).
	haciendo map[any]chan struct{}

	leyendo lecturas

	estadoCapas *estadoCapas

	// De la página que se está dibujando.
	pagina  *pdf.Pagina
	muUsos  sync.RWMutex
	usosDe  map[claveUso]*nodoUso // ver usos
	listas  sync.Map              // ver modoFusion y guiones
	muVeces sync.Mutex
	veces   *repeticiones // ver vecesRaiz

	muInflado sync.Mutex
	inflado   atomic.Int64 // lo gastado de maxInflado en esta página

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
		n += len(i.bits.datos) + i.bits.ocupa
		if o := i.bits.oct; o != nil {
			n += o.n * i.w * i.h
		}
		n += int(i.bits.mas.Load())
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
	entradas(c.leidas, ver)
	entradas(c.teselas, ver)
	entradas(c.cells, ver)
	entradas(c.gruposRem, ver)
	entradas(c.copias, ver)
	entradas(c.mallas, ver)
	for k, v := range c.funciones {
		ver(v, func() {
			delete(c.funciones, k)
			if v.datos > 0 {
				c.olvidarFuncion()
			}
		})
	}
}

// olvidarFuncion quita lo que puede llevar dentro una función que se suelta y cuesta poco volver a hacer.
func (c *Caches) olvidarFuncion() {
	clear(c.espacios)
	clear(c.degradados)
	maps.DeleteFunc(c.funciones, func(_ any, v *funcionLeida) bool { return v.niveles > 1 })
}

func entradas[K comparable, V guardable](m map[K]V, ver func(v guardable, quitar func())) {
	for k, v := range m {
		ver(v, func() { delete(m, k) })
	}
}

// maxBytesPagina: lo que se guarda de lo dibujado en una sola página. Miles de grupos, de patrones o de tamaños de una
// imagen, cada uno distinto, no caben en ningún ordenador; y al que se vuelva a usar mucho después se le vuelve a hacer.
var maxBytesPagina = 512 << 20

// guardado cuenta v, que se acaba de guardar (con c.mu cogido).
func (c *Caches) guardado(v any) {
	if g, ok := v.(guardable); ok {
		c.contar(g.octetos())
	}
}

// crecido cuenta n octetos más de algo que ya estaba guardado.
func (c *Caches) crecido(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.contar(n)
}

// contar suma n octetos nuevos. Si las cachés pasan de maxBytesPagina suelta lo que hace más que no se usa, hasta dejarlas
// en la mitad (con c.mu cogido). Quien lo esté usando lo sigue teniendo.
func (c *Caches) contar(n int) {
	if c.nuevos += n; c.nuevos < maxBytesPagina/4 {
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
	ver := func(v guardable, quitar func()) {
		if g, ok := v.(*copiaPuntos); ok && g.pag == c.pag {
			return // tienen su propio tope: volver a hacerlas en cada trozo de la página no acabaría nunca
		}
		if n := v.octetos(); n > 0 {
			todas = append(todas, entrada{v.uso().vez, n, quitar})
			total += n
		}
	}
	c.cadaEntrada(ver)
	entradas(c.fuentes, ver) // de una página a otra se quedan: ocupan poco y volver a leerlas se nota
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
	c.inflado.Store(0)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enCopias, c.seLeeran = 0, nil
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

// maxInflado: lo que se lee en cada página de los streams que se comprimen más de vecesInflado veces, además de eso y de
// sobraInflado. Ninguno de verdad llega ahí, y con un tope para cada uno cien bombas de 1 KB cuestan cien veces lo que una.
var maxInflado = 256 << 20

const (
	vecesInflado = 100
	sobraInflado = 64 << 10
)

// inflar da los datos de s, hasta tope octetos, a quien los lee enteros: una malla, un perfil, una función.
func (c *Caches) inflar(d *pdf.Doc, s *pdf.Stream, tope int) ([]byte, error) {
	suyo := min(tope, sobraInflado+vecesInflado*len(s.Raw))
	b, err := pdf.DecodificarHasta(s, d, suyo)
	if err != nil || len(b) < suyo || suyo == tope {
		return b, err
	}
	c.muInflado.Lock() // las que se pasan, de una en una: cada una puede ocupar cien megas
	defer c.muInflado.Unlock()
	if queda := maxInflado - int(c.inflado.Load()); queda > 0 {
		b, err = pdf.DecodificarHasta(s, d, min(tope, suyo+queda))
		c.inflado.Add(int64(max(0, len(b)-suyo)))
	}
	return b, err
}

func NuevasCaches() *Caches {
	return &Caches{
		contenidos: map[*pdf.Stream]*contenidoDec{},
		funciones:  map[any]*funcionLeida{},
		espacios:   map[claveEspacio]EspacioColor{},
		fuentes:    map[any]*Tipo{},
		imagenes:   map[imgClave]*imagenDec{},
		leidas:     map[leidaClave]*imagenLeida{},
		vistas:     map[*pdf.Stream]bool{},
		teselas:    map[teselaClave]*tesela{},
		cells:      map[cellKey]*cellShapes{},
		gruposRem:  map[grupoRemClave]*Lienzo{},
		copias:     map[grupoRemClave]*copiaPuntos{},
		mallas:     map[mallaClave]*Lienzo{},
		degradados: map[gradientKey]*gradientTable{},
		transfers:  map[any]*transferFunction{},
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

// claveObj identifica un objeto para las cachés. Los diccionarios y los arrays escritos dentro de otro objeto no tienen
// referencia, pero el documento guarda lo que lee: cada vez que se miran son los mismos.
func claveObj(o any) (any, bool) {
	switch v := o.(type) {
	case pdf.Ref:
		return v, true
	case pdf.Name:
		return v, true
	case *pdf.Stream:
		return v, true
	case pdf.Dict:
		return idObjeto{reflect.ValueOf(v).UnsafePointer(), len(v)}, v != nil
	case pdf.Array:
		return idObjeto{unsafe.Pointer(unsafe.SliceData(v)), len(v)}, len(v) > 0
	}
	return nil, false
}

// idObjeto: dónde está un diccionario o un array ya leído, y de paso lo retiene: mientras sea una clave, en ese sitio no habrá otro.
type idObjeto struct {
	p unsafe.Pointer
	n int
}

// funcion lee una función (diccionario, stream o array de funciones); nil si no vale.
func (c *Caches) funcion(d *pdf.Doc, o any) Funcion {
	l := lectorFuncion{c: c, d: d}
	return l.leer(o).f
}

// claveEspacio: un espacio de color escrito como array, y lo que los recursos ponen en lugar de los de dispositivo.
type claveEspacio struct {
	o          any
	porOmision [len(porOmision)]any
}

// maxEspacios: los que se recuerdan. Los de las imágenes en línea son nuevos cada vez.
const maxEspacios = 1024

// hayEspacio dice si n es el nombre de un espacio de color, de los que valen solos o de los recursos.
func (c *Caches) hayEspacio(d *pdf.Doc, n pdf.Name, recursos pdf.Dict) bool {
	switch n {
	case "DeviceGray", "DeviceRGB", "DeviceCMYK", "Pattern", "G", "RGB", "CMYK", "CalGray", "CalRGB":
		return true
	}
	return d.Resolver(d.Dic(recursos["ColorSpace"])[n]) != nil
}

// espacio lee un espacio de color, con los recursos del contenido que lo usa.
func (c *Caches) espacio(d *pdf.Doc, o any, recursos pdf.Dict) EspacioColor {
	l := lectorEspacio{c: c, d: d, recursos: d.Dic(recursos["ColorSpace"])}
	o = d.Resolver(o)
	if n, ok := o.(pdf.Name); ok {
		if x, ok := l.nombrado(n); ok {
			o = d.Resolver(x)
		}
	}
	a, ok := o.(pdf.Array)
	if !ok || len(a) == 0 {
		return l.leer(o, 0)
	}
	var k claveEspacio
	k.o, _ = claveObj(a)
	for i, n := range porOmision {
		if x, ok := l.recursos[n]; ok {
			k.porOmision[i], _ = claveObj(x)
		}
	}
	c.mu.Lock()
	e := c.espacios[k]
	c.mu.Unlock()
	if e != nil {
		return e
	}
	e = l.leer(a, 0)
	if l.nombres {
		return e // depende de más cosas
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if otro := c.espacios[k]; otro != nil {
		return otro // lo ha leído a la vez otro hilo: que todos usen el mismo
	}
	if len(c.espacios) >= maxEspacios {
		clear(c.espacios)
	}
	c.espacios[k] = e
	return e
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
