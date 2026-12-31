package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
)

// Entrada de la tabla xref. tipo 1: off es la posición en el fichero e idx la generación; tipo 2: off es el número del
// object stream e idx el índice dentro de él.
type entrada struct {
	off  int64
	idx  int32
	tipo uint8
}

type objStm struct {
	datos []byte
	offs  []int32 // posición de cada objeto dentro de datos
	nums  []int32
	err   error
	once  sync.Once
}

// Doc es un documento abierto. Es seguro usarlo desde varias goroutines.
type Doc struct {
	Datos   []byte
	Trailer Dict
	xref    []entrada

	mu    sync.Mutex
	cache map[int]any
	// Los que se piden a menudo, para leerlos sin cerrojo: un «gs» en cada trazo, con una banda por hilo, son miles por
	// segundo desde todos los hilos.
	repetidos [256]atomic.Pointer[objRepetido]
	stms      map[int]*objStm
	enStms    int // lo que ocupan, descomprimidos
	mapeo     bool
	enCurso   sync.WaitGroup // hilos que siguen leyendo Datos por su cuenta (ver flujoDe)
	cif       *cifrado       // nil si no está cifrado
	filas     int            // entradas leídas de los streams de la tabla (ver maxFilas)
	reusados  bool           // la tabla tiene objetos en uso con generación (ver anticuada)
	sinTabla  bool           // una de sus secciones no se pudo leer (ver completar)
	sinOculta bool           // y es la de un /XRefStm
	rehecha   bool           // ya se ha intentado hacer otra con lo que hay en el fichero
	scanOnce  sync.Once
	scan      *scan        // ver scanned
	mirados   atomic.Int64 // octetos leídos por leerDirecto (ver topeMirados)

	// PasosFuentes: los que llevan dados los programas de sus fuentes. Los cuenta quien los ejecuta.
	PasosFuentes atomic.Int64
	paginas      *arbol
	Aparte       sync.Map     // lo que quiera guardar por objeto quien dibuja
	grandes      atomic.Int64 // cosas leídas en objetos enormes (ver maxElems)

	// Tras PrecargarObjStms: object streams por número de objeto.
	precarga sync.Once
	stmDir   []*objStm
	nodos    []nodoIdx // índice de nodos del árbol de páginas, por número de objeto (tras la precarga)
}

// Abrir mapea el fichero en memoria y lee su tabla xref.
func Abrir(ruta string) (doc *Doc, err error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	n := st.Size()
	if n == 0 {
		return nil, errors.New("fichero vacío")
	}
	datos, err := syscall.Mmap(int(f.Fd()), 0, int(n), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return abrir(&Doc{Datos: datos, cache: map[int]any{}, stms: map[int]*objStm{}, mapeo: true})
}

// AbrirDatos abre un PDF que ya está en memoria. Los datos no deben cambiar mientras se use.
func AbrirDatos(datos []byte) (*Doc, error) {
	if len(datos) == 0 {
		return nil, errors.New("fichero vacío")
	}
	return abrir(&Doc{Datos: datos, cache: map[int]any{}, stms: map[int]*objStm{}})
}

func abrir(d *Doc) (doc *Doc, err error) {
	defer func() {
		if doc == nil {
			d.Cerrar() // no se pudo abrir (o reventó): quien llama no tiene cómo soltar el mapa
		}
	}()
	if err := d.leerXref(); err != nil || d.Trailer["Root"] == nil {
		if err2 := d.reconstruir(); err2 != nil {
			if err == nil {
				err = err2
			}
			return nil, fmt.Errorf("xref: %v", err)
		}
	} else if d.incompleta() {
		d.completar()
	}
	if d.Trailer["Encrypt"] != nil {
		if err := d.prepararCifrado(); err != nil {
			return nil, err
		}
		if d.cif != nil {
			// Lo leído hasta ahora no se había descifrado.
			d.olvidar()
			d.stms = map[int]*objStm{}
		}
	}
	return d, nil
}

// Cerrar libera el mapa del fichero. Espera antes a lo que se esté descomprimiendo aún (si una página se deja a medias,
// su contenido sigue llegando): leer el mapa ya liberado tumbaría el proceso.
func (d *Doc) Cerrar() {
	d.enCurso.Wait()
	if d.mapeo {
		syscall.Munmap(d.Datos)
		d.mapeo = false
	}
}

// EnSegundoPlano hace f en otro hilo mientras se sigue con lo demás; Cerrar espera a que acabe. Si f falla, no pasa nada: es
// trabajo adelantado, y quien lo necesite lo hará.
func (d *Doc) EnSegundoPlano(f func()) {
	d.enCurso.Add(1)
	go func() {
		defer d.enCurso.Done()
		defer func() { _ = recover() }()
		f()
	}()
}

func (d *Doc) ponerEntrada(num int, e entrada) {
	if num < 0 || num > maxObject {
		return
	}
	if num >= len(d.xref) {
		n := len(d.xref)*2 + 16
		if n <= num {
			n = num + 16
		}
		nx := make([]entrada, n)
		copy(nx, d.xref)
		d.xref = nx
	}
	if d.xref[num].tipo == 0 {
		d.xref[num] = e
	}
}

// enUso apunta en la tabla dónde está el objeto num, y su generación.
func (d *Doc) enUso(num int, off, gen int64) {
	d.xref[num] = entrada{off: off, idx: int32(max(0, min(gen, 1<<16))), tipo: 1}
	d.reusados = d.reusados || gen > 0
}

func (d *Doc) leerXref() (err error) {
	defer func() {
		if r := recover(); r != nil { // algo mal que no se ha previsto: se rehace como las demás rotas
			err = fmt.Errorf("%v", r)
		}
	}()
	b := d.Datos
	ini := len(b) - 2048
	if ini < 0 {
		ini = 0
	}
	k := bytes.LastIndex(b[ini:], []byte("startxref"))
	if k < 0 {
		return errors.New("sin startxref")
	}
	off, _, ok := LeerNumero(b, SaltarBlancos(b, ini+k+9))
	o, ok2 := off.(int)
	if !ok || !ok2 {
		return errors.New("startxref inválido")
	}
	vistos := map[int]bool{}
	pos := o
	for {
		if vistos[pos] {
			d.sinTabla = true
			break
		}
		vistos[pos] = true
		tr, err := d.seccion(pos)
		if err != nil {
			if d.Trailer == nil {
				return err
			}
			d.sinTabla = true
			break
		}
		if d.Trailer == nil {
			d.Trailer = tr
		}
		if xs, ok := Int(tr["XRefStm"]); ok {
			if _, err := d.seccion(xs); err != nil {
				d.sinTabla, d.sinOculta = true, true
			}
		}
		prev, ok := Int(tr["Prev"])
		if r, mal := tr["Prev"].(Ref); mal { // «/Prev 1234 0 R»: el número es la posición
			prev, ok = r.N, true
		}
		if !ok {
			break
		}
		pos = prev
	}
	return nil
}

// seccion lee la sección de la tabla que empieza en pos, clásica o en un stream, y devuelve su trailer.
func (d *Doc) seccion(pos int) (Dict, error) {
	if pos <= 0 || pos >= len(d.Datos) {
		return nil, errors.New("sección de la xref fuera del fichero")
	}
	i := SaltarBlancos(d.Datos, pos)
	if bytes.HasPrefix(d.Datos[i:], []byte("xref")) {
		return d.xrefClasica(i + 4)
	}
	return d.xrefStream(i)
}

// incompleta dice si pueden faltar objetos en la tabla: alguna sección no se pudo leer, o el catálogo no está donde dice,
// y hay números de los que no dice nada.
func (d *Doc) incompleta() bool {
	if !d.sinTabla {
		r, ok := d.Trailer["Root"].(Ref)
		if !ok || d.enSuSitio(r.N) {
			return false
		}
	}
	if d.sinOculta {
		return true
	}
	size, ok := Int(d.Trailer["Size"])
	for n := 1; n < size; n++ {
		if n >= len(d.xref) || d.xref[n].tipo == 0 {
			return true
		}
	}
	return !ok
}

// enSuSitio dice si en el sitio que la tabla da al objeto n está él (o el object stream en que va).
func (d *Doc) enSuSitio(n int) bool {
	if n <= 0 || n >= len(d.xref) {
		return false
	}
	if e := d.xref[n]; e.tipo == 2 {
		n = int(e.off)
		if n <= 0 || n >= len(d.xref) {
			return false
		}
	}
	num, _, _, ok := d.cabeceraObj(int(d.xref[n].off))
	return ok && num == n
}

// completar añade a la tabla los objetos que hay en el fichero y ella no tiene. En una híbrida, los que solo están en su
// /XRefStm figuran como libres (7.5.8.4): sin él, los libres se buscan también.
func (d *Doc) completar() {
	suyas := d.xref
	if d.sinOculta {
		for n := range suyas {
			if suyas[n].tipo == 3 {
				suyas[n].tipo = 0
			}
		}
	}
	d.xref = slices.Clone(d.scanned().objs)
	d.xref = append(d.xref, make([]entrada, max(0, len(suyas)-len(d.xref)))...)
	for n, e := range suyas {
		if e.tipo != 0 {
			d.xref[n] = e
		}
	}
	d.recuperarComprimidos(d.Trailer, suyas)
}

func (d *Doc) xrefClasica(i int) (Dict, error) {
	b := d.Datos
	for {
		i = SaltarBlancos(b, i)
		if i >= len(b) {
			return nil, errors.New("xref truncada")
		}
		if bytes.HasPrefix(b[i:], []byte("trailer")) {
			p := &parser{b: b, i: i + 7}
			o, err := p.objeto(0)
			if err != nil {
				return nil, err
			}
			tr, ok := o.(Dict)
			if !ok {
				return nil, errors.New("trailer inválido")
			}
			return tr, nil
		}
		a, j, ok := LeerNumero(b, i)
		if !ok {
			return nil, errors.New("subsección xref inválida")
		}
		c, j2, ok2 := LeerNumero(b, SaltarBlancos(b, j))
		primero, okA := a.(int)
		cuenta, okC := c.(int)
		if !ok2 || !okA || !okC || cuenta < 0 || primero < 0 || primero > 1<<31-cuenta {
			return nil, errors.New("subsección xref inválida")
		}
		i = j2
		if cuenta > 0 {
			d.ponerEntrada(primero+cuenta-1, entrada{}) // reserva
		}
		for k := 0; k < cuenta; k++ {
			i = SaltarBlancos(b, i)
			// "oooooooooo ggggg n" (lo leemos con tolerancia por si no mide 20 bytes)
			ov, j, ok := LeerNumero(b, i)
			if !ok {
				return nil, errors.New("entrada xref inválida")
			}
			g, j, _ := LeerNumero(b, SaltarBlancos(b, j))
			j = SaltarBlancos(b, j)
			if j >= len(b) {
				return nil, errors.New("xref truncada")
			}
			tipo := b[j]
			i = j + 1
			ofs, _ := Int(ov)
			if k == 0 && primero == 1 && ofs == 0 && tipo == 'f' {
				primero = 0 // la lista empieza por el objeto 0 aunque diga que por el 1
			}
			num := primero + k
			if num == 0 {
				continue
			}
			if tipo == 'n' && num < len(d.xref) && d.xref[num].tipo == 0 {
				gen, _ := Int(g)
				d.enUso(num, int64(ofs), int64(gen))
			} else if tipo == 'f' && num < len(d.xref) && d.xref[num].tipo == 0 {
				d.xref[num].tipo = 3 // libre: bloquea entradas más antiguas
			}
		}
	}
}

// maxFilas: las entradas que se leen de los streams de la tabla, si no hay más que octetos en el fichero. Unos KB pueden dar
// miles de millones; sin las que falten, los objetos se buscan (ver completar).
var maxFilas = 4 << 20

func (d *Doc) xrefStream(i int) (Dict, error) {
	b := d.Datos
	// "n g obj"
	_, j, ok := LeerNumero(b, SaltarBlancos(b, i))
	if !ok {
		return nil, errors.New("xref stream: sin número")
	}
	_, j, ok = LeerNumero(b, SaltarBlancos(b, j))
	if !ok {
		return nil, errors.New("xref stream: sin generación")
	}
	j = SaltarBlancos(b, j)
	if !bytes.HasPrefix(b[j:], []byte("obj")) {
		return nil, errors.New("xref stream: sin obj")
	}
	p := &parser{b: b, i: j + 3, doc: nil}
	o, err := p.objeto(0)
	if err != nil {
		return nil, err
	}
	s, ok := o.(*Stream)
	if !ok {
		return nil, errors.New("xref stream: no es un stream")
	}
	w, ok := s.Dict["W"].(Array)
	if !ok || len(w) < 3 {
		return nil, errors.New("xref stream: /W inválido")
	}
	var ws [3]int
	total := 0
	for k := 0; k < 3; k++ {
		ws[k], _ = Int(w[k])
		if ws[k] < 0 || ws[k] > 8 {
			return nil, errors.New("xref stream: /W inválido")
		}
		total += ws[k]
	}
	if total == 0 {
		return nil, errors.New("xref stream: /W vacío")
	}
	size, _ := Int(s.Dict["Size"])
	indice := []int{0, size}
	if ix, ok := s.Dict["Index"].(Array); ok && len(ix) >= 2 {
		indice = indice[:0]
		for _, v := range ix {
			n, _ := Int(v)
			indice = append(indice, n)
		}
	}
	// Solo se descomprime hasta la última entrada que puede ser de un objeto, y sin pasar de maxFilas con las de antes.
	filas, utiles := 0, 0
	for k := 0; k+1 < len(indice); k += 2 {
		primero, cuenta := indice[k], max(0, min(indice[k+1], 1<<32))
		if primero <= maxObject && primero+cuenta > 1 {
			utiles = filas + min(cuenta, maxObject+1-primero)
		}
		filas += cuenta
	}
	quedan := max(maxFilas, len(b)) - d.filas
	datos, err := DecodificarHasta(s, nil, min(max(1, min(utiles, quedan+1)*total), s.Tope()))
	if err != nil {
		return nil, err
	}
	if d.filas += len(datos) / total; len(datos)/total > quedan {
		return nil, errors.New("xref stream: demasiadas entradas")
	}
	campo := func(p []byte) int64 {
		var v int64
		for _, c := range p {
			v = v<<8 | int64(c)
		}
		return v
	}
	pos := 0
	for k := 0; k+1 < len(indice); k += 2 {
		primero, cuenta := indice[k], min(indice[k+1], (len(datos)-pos)/total)
		if cuenta > 0 {
			d.ponerEntrada(min(primero+cuenta-1, maxObject), entrada{}) // reserva
		}
		for n := 0; n < cuenta; n++ {
			fila := datos[pos : pos+total]
			pos += total
			tipo := int64(1)
			if ws[0] > 0 {
				tipo = campo(fila[:ws[0]])
			}
			f1 := campo(fila[ws[0] : ws[0]+ws[1]])
			f2 := campo(fila[ws[0]+ws[1]:])
			num := primero + n
			if num <= 0 || num >= len(d.xref) || d.xref[num].tipo != 0 {
				continue
			}
			switch tipo {
			case 1:
				d.enUso(num, f1, f2)
			case 2:
				d.xref[num] = entrada{off: f1, idx: int32(f2), tipo: 2}
			default: // libre, o de los que aún no existen, que son null (7.5.8.3)
				d.xref[num].tipo = 3
			}
		}
	}
	return s.Dict, nil
}

// reconstruir hace la tabla con lo que hay en el fichero cuando la suya está rota.
func (d *Doc) reconstruir() error {
	d.rehecha = true
	s := d.scanned()
	d.xref = slices.Clone(s.objs)
	d.Trailer = nil
	var tr Dict
	// Vale el último trailer con catálogo. Cada uno se lee como mucho hasta el siguiente: si no, miles de ellos sin
	// cerrar se leerían enteros hasta el final del fichero.
	fin := len(d.Datos)
	for k := len(s.trailers) - 1; k >= 0 && tr == nil; k-- {
		p := &parser{b: d.Datos[:fin], i: s.trailers[k]}
		if o, err := p.objeto(0); err == nil {
			if t, ok := o.(Dict); ok && t["Root"] != nil {
				tr = t
			}
		}
		fin = s.trailers[k]
	}
	tr = d.recuperarComprimidos(tr, nil)
	if tr == nil {
		// Busca un catálogo a mano.
		for n := range d.xref {
			if d.xref[n].tipo == 0 {
				continue
			}
			if dd, ok := d.Obj(n).(Dict); ok && dd["Type"] == Name("Catalog") {
				tr = Dict{"Root": Ref{n, 0}}
				break
			}
		}
	}
	if tr == nil {
		return errors.New("no se encuentra el catálogo")
	}
	d.Trailer = tr
	d.mirados.Store(0) // lo gastado en rehacer la tabla no cuenta para la página
	return nil
}

// recuperarComprimidos completa la xref rehecha con lo que hay dentro de los object streams, y si no hay trailer (tr) lo
// saca del diccionario del último xref stream. De un objeto que esté en varios sitios vale el que va más tarde en el
// fichero, que es como se actualiza un PDF; lo que ya decía la tabla (suyas) no se cambia.
func (d *Doc) recuperarComprimidos(tr Dict, suyas []entrada) Dict {
	var stms []int
	var posTr int64 = -1
	conTrailer := tr != nil
	for n, e := range d.scanned().objs {
		switch {
		case e.tipo != 1:
		case e.idx == scanObjStm:
			stms = append(stms, n)
		case e.idx == scanXRef && !conTrailer && e.off > posTr:
			if s, ok := d.Obj(n).(*Stream); ok && s.Dict["Root"] != nil {
				tr, posTr = s.Dict, e.off
			}
		}
	}
	if len(stms) == 0 {
		return tr
	}
	if tr != nil && tr["Encrypt"] != nil && d.cif == nil {
		// Los object streams van cifrados. Si falta la contraseña ya lo dirá quien abre el documento.
		d.Trailer = tr
		if d.prepararCifrado() != nil {
			return tr
		}
		d.mu.Lock()
		d.olvidar()
		d.stms = map[int]*objStm{}
		d.mu.Unlock()
	}
	sort.Slice(stms, func(i, j int) bool { return d.xref[stms[i]].off < d.xref[stms[j]].off })
	esStm := make(map[int]bool, len(stms))
	for _, n := range stms {
		esStm[n] = true
	}
	for _, n := range stms {
		st, off := d.objStream(n), d.xref[n].off
		if st.err != nil {
			continue
		}
		for k, m := range st.nums {
			m := int(m)
			if m <= 0 || esStm[m] {
				continue // un object stream no puede ir dentro de otro
			}
			if m < len(suyas) && suyas[m].tipo != 0 {
				continue
			}
			d.xref = growTable(d.xref, m)
			if e := d.xref[m]; e.tipo != 1 || e.off < off {
				d.xref[m] = entrada{off: int64(n), idx: int32(k), tipo: 2}
			}
		}
	}
	d.mu.Lock()
	d.olvidar() // lo leído hasta ahora podía ser una versión anterior
	d.mu.Unlock()
	return tr
}

// NumObjetos es el tamaño de la tabla xref.
func (d *Doc) NumObjetos() int { return len(d.xref) }

// objRepetido es un objeto que ya se ha pedido más de una vez.
type objRepetido struct {
	n int
	o any
}

// olvidar vacía la caché de objetos. Se llama con d.mu cogido.
func (d *Doc) olvidar() {
	d.cache = map[int]any{}
	for i := range d.repetidos {
		d.repetidos[i].Store(nil)
	}
}

// vaciar olvida todo lo leído, para seguir con otra tabla.
func (d *Doc) vaciar() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.olvidar()
	d.stms, d.enStms = map[int]*objStm{}, 0
}

// Obj devuelve el objeto indirecto número n (nil si no existe).
func (d *Doc) Obj(n int) any {
	if n <= 0 || n >= len(d.xref) {
		return nil
	}
	hueco := &d.repetidos[n%len(d.repetidos)]
	if r := hueco.Load(); r != nil && r.n == n {
		return r.o
	}
	d.mu.Lock()
	if o, ok := d.cache[n]; ok {
		if hueco.Load() == nil { // con el cerrojo cogido, como al vaciarlos
			hueco.Store(&objRepetido{n, o})
		}
		d.mu.Unlock()
		return o
	}
	d.mu.Unlock()
	o := d.leerObj(n)
	d.mu.Lock()
	d.cache[n] = o
	d.mu.Unlock()
	return o
}

// cabeceraObj lee "n g obj" en i: los dos números y dónde empieza el objeto.
func (d *Doc) cabeceraObj(i int) (num, gen, j int, ok bool) {
	b := d.Datos
	if i < 0 || i >= len(b) {
		return 0, 0, 0, false
	}
	if num, j, ok = leerEntero(b, SaltarBlancos(b, i)); !ok {
		return 0, 0, 0, false
	}
	if gen, j, ok = leerEntero(b, SaltarBlancos(b, j)); !ok {
		g, k, esNum := LeerNumero(b, j) // de tantas cifras que no cabe
		if !esNum {
			return 0, 0, 0, false
		}
		gen, _ = Int(g)
		j = k
	}
	j = SaltarBlancos(b, j)
	return num, gen, j + 3, bytes.HasPrefix(b[j:], []byte("obj"))
}

// lugar dice qué generación es la del objeto n, que está tal cual en el fichero (tipo 1), y dónde empieza. Si no está
// donde dice la tabla (no hay nada, o hay otro), vale el último que haya en el fichero.
func (d *Doc) lugar(n int) (gen, i int, ok bool) {
	num, gen, i, ok := d.cabeceraObj(int(d.xref[n].off))
	if ok && num == n {
		return gen, i, true
	}
	s := d.scanned()
	if n >= len(s.objs) || s.objs[n].tipo == 0 {
		return 0, 0, false
	}
	_, gen, i, ok = d.cabeceraObj(int(s.objs[n].off))
	return gen, i, ok
}

// leerDirecto lee el objeto n, que está tal cual en el fichero (tipo 1). Con sinStms no carga ningún object
// stream (ver parser.sinStms).
func (d *Doc) leerDirecto(n int, sinStms bool) any {
	gen, i, ok := d.lugar(n)
	if !ok {
		return nil
	}
	b := d.Datos
	// Un objeto sin cerrar se lee hasta el final del fichero; con miles de ellos no se acabaría nunca.
	tope := d.mirados.Load() > 3*int64(len(b))+topeMirados
	if tope {
		b = b[:min(len(b), i+largoTrasTope)]
	}
	p := &parser{b: b, i: i, doc: d, sinStms: sinStms}
	o, err := p.objeto(0)
	d.mirados.Add(int64(p.i - i - p.saltado))
	if err != nil || tope && p.i >= len(b) && len(b) < len(d.Datos) {
		return nil
	}
	if s, ok := o.(*Stream); ok {
		s.Ref = Ref{n, 0}
	}
	if d.cif != nil && n != d.cif.num {
		o = d.cif.objeto(d, o, n, gen, sinStms)
	}
	return o
}

// topeMirados: lo que se lee en busca de objetos, además de tres veces el fichero, antes de dar por perdidos los
// que no acaban en largoTrasTope octetos. En un fichero sano cada octeto se mira una o dos veces.
const (
	topeMirados   = 4 << 20
	largoTrasTope = 4096
)

func (d *Doc) leerObj(n int) any {
	e := d.xref[n]
	switch e.tipo {
	case 1:
		return d.leerDirecto(n, false)
	case 4:
		p := &parser{b: d.stmDir[e.off].datos, i: int(e.idx), doc: d}
		o, err := p.objeto(0)
		if err != nil {
			return nil
		}
		return o
	case 2:
		return d.objStream(int(e.off)).objeto(d, n, int(e.idx))
	}
	return nil
}

// objeto lee del object stream el objeto n, que según la tabla es el k-ésimo.
func (st *objStm) objeto(d *Doc, n, k int) any {
	if st.err != nil {
		return nil
	}
	if k < 0 || k >= len(st.offs) || int(st.nums[k]) != n {
		// El índice no cuadra: búsqueda lineal.
		k = -1
		for t, m := range st.nums {
			if int(m) == n {
				k = t
				break
			}
		}
		if k < 0 {
			return nil
		}
	}
	p := &parser{b: st.datos, i: int(st.offs[k]), doc: d}
	o, err := p.objeto(0)
	if err != nil {
		return nil
	}
	return o
}

func (d *Doc) objStream(n int) *objStm {
	d.mu.Lock()
	st := d.stms[n]
	if st == nil {
		st = &objStm{}
		d.stms[n] = st
	}
	d.mu.Unlock()
	st.once.Do(func() {
		quedan := maxRefsStm
		st.cargar(d, n, nil, &quedan)
		d.mu.Lock()
		if d.enStms += len(st.datos); d.enStms > maxEnStms {
			d.stms, d.enStms = map[int]*objStm{n: st}, len(st.datos)
		}
		d.mu.Unlock()
	})
	return st
}

// maxEnStms: lo que se guarda de los object streams descomprimidos. Cada objeto leído ya tiene su sitio, y al stream que
// haga falta otra vez se le vuelve a descomprimir.
var maxEnStms = 256 << 20

// maxStmsAnidados: object streams que hay que leer para poder leer otro, como mucho.
const maxStmsAnidados = 4

// maxRefsStm: referencias que se siguen para leer uno (con las de los que necesita), como mucho.
const maxRefsStm = 256

// valorStm resuelve lo que hay en el diccionario de un object stream que se está cargando. No puede pasar por
// Resolver: si el valor está dentro del propio stream (o de otro que necesita este), se esperaría a sí mismo. Los
// streams que hagan falta se cargan aparte, y lo que lleva a uno de los que ya se están cargando (vistos) es nil.
func (d *Doc) valorStm(o any, vistos []int, prof int, quedan *int) any {
	if prof > 8 {
		return nil
	}
	switch v := o.(type) {
	case Ref:
		if *quedan--; *quedan < 0 || v.N <= 0 || v.N >= len(d.xref) {
			return nil
		}
		switch e := d.xref[v.N]; e.tipo {
		case 1:
			o = d.leerDirecto(v.N, true)
		case 2:
			m := int(e.off)
			if len(vistos) >= maxStmsAnidados || slices.Contains(vistos, m) {
				return nil
			}
			st := &objStm{}
			st.cargar(d, m, vistos, quedan)
			o = st.objeto(d, v.N, int(e.idx))
		default:
			o = d.leerObj(v.N)
		}
		return d.valorStm(o, vistos, prof+1, quedan)
	case Array:
		r := make(Array, len(v))
		for i, x := range v {
			r[i] = d.valorStm(x, vistos, prof+1, quedan)
		}
		return r
	case Dict:
		r := make(Dict, len(v))
		for k, x := range v {
			r[k] = d.valorStm(x, vistos, prof+1, quedan)
		}
		return r
	}
	return o
}

// cargar lee el object stream n; vistos son los que se están cargando y lo necesitan.
func (st *objStm) cargar(d *Doc, n int, vistos []int, quedan *int) {
	// Un object stream no puede ir dentro de otro: siempre está tal cual en el fichero, aunque la tabla lo dé por libre.
	var s *Stream
	if n > 0 && n < len(d.xref) {
		s, _ = d.leerDirecto(n, true).(*Stream)
	}
	if s == nil {
		st.err = errors.New("object stream ausente")
		return
	}
	vistos = append(vistos[:len(vistos):len(vistos)], n)
	dic := make(Dict, len(s.Dict))
	for k, v := range s.Dict {
		switch k {
		case "N", "First", "Filter", "F", "DecodeParms", "DP":
			v = d.valorStm(v, vistos, 0, quedan)
		}
		dic[k] = v
	}
	copia := *s
	s = &copia
	s.Dict = dic
	first, _ := Int(dic["First"])
	cuantos, hayN := Int(dic["N"])
	if !hayN {
		// Sin saber cuántos hay: los que quepan antes del primer objeto (cada uno, al menos "n p ").
		cuantos = max(first, 0)/4 + 1
	}
	if cuantos < 0 || cuantos > 1<<24 || first < 0 {
		st.err = errors.New("object stream inválido")
		return
	}
	// Uno de pocos KB puede dar cientos de MB: se descomprime a pasos, y se deja donde acaba su último objeto.
	for tope := max(1<<20, 16*len(s.Raw)); ; tope *= 16 {
		tope = min(tope, s.Tope())
		datos, err := DecodificarHasta(s, d, tope)
		if err != nil {
			st.err = err
			return
		}
		entero := st.leerIndice(datos, first, cuantos, hayN)
		if len(datos) < tope || tope == s.Tope() {
			break
		}
		// Con algo más: el último puede ser una referencia, y skipValue solo pasa su primer número.
		if ult := int(slices.Max(append(st.offs, 0))); entero && ult > 0 {
			if fin, ok := skipValue(datos, ult); ok && fin+64 <= len(datos) {
				st.datos = slices.Clone(datos[:fin+64])
				break
			}
		}
	}
	if first > len(st.datos) {
		st.err = errors.New("object stream inválido")
	}
	for k, off := range st.offs {
		if off < 0 || int(off) >= len(st.datos) || st.nums[k] < 0 || st.nums[k] > maxObject {
			st.nums[k], st.offs[k] = 0, 0 // no es ninguno, pero cuenta para los de detrás
		}
	}
}

// leerIndice lee de datos, lo que hay descomprimido, qué objetos lleva y dónde. Dice si están todos.
func (st *objStm) leerIndice(datos []byte, first, cuantos int, hayN bool) bool {
	st.datos = datos
	st.offs = make([]int32, 0, min(cuantos, len(datos)/4+1))
	st.nums = make([]int32, 0, cap(st.offs))
	i := 0
	for k := 0; k < cuantos; k++ {
		if !hayN && SaltarBlancos(datos, i) >= first {
			break
		}
		na, j, ok := leerEntero(datos, SaltarBlancos(datos, i))
		if !ok {
			a, j1, ok := LeerNumero(datos, SaltarBlancos(datos, i))
			if !ok {
				return false
			}
			na, _ = Int(a)
			j = j1
		}
		nb, j2, ok := leerEntero(datos, SaltarBlancos(datos, j))
		if !ok {
			b, j3, ok := LeerNumero(datos, SaltarBlancos(datos, j))
			if !ok {
				return false
			}
			nb, _ = Int(b)
			j2 = j3
		}
		i = j2
		st.nums = append(st.nums, int32(max(-1, min(maxObject+1, na))))
		if nb < 0 {
			nb = -1 - first
		}
		st.offs = append(st.offs, int32(min(math.MaxInt32, first+nb)))
	}
	return true
}

// maxPrecarga: con más que esto, los object streams se descomprimen según hacen falta, y no se quedan.
const maxPrecarga = 1 << 30

// PrecargarObjStms descomprime en paralelo todos los object streams del documento. Sirve cuando hay que
// recorrer muchos objetos repartidos por ellos (árboles de páginas enormes).
func (d *Doc) PrecargarObjStms() {
	d.precarga.Do(d.precargar)
}

func (d *Doc) precargar() {
	vistos := make([]bool, len(d.xref))
	var lista []int
	for _, e := range d.xref {
		if e.tipo == 2 && e.off > 0 && int(e.off) < len(vistos) && !vistos[e.off] {
			vistos[e.off] = true
			lista = append(lista, int(e.off))
		}
	}
	if len(lista) < 8 {
		return
	}
	var wg sync.WaitGroup
	trabajos := make(chan int, len(lista))
	for _, n := range lista {
		trabajos <- n
	}
	close(trabajos)
	nodos := make([]nodoIdx, len(d.xref))
	// Acceso directo: cada entrada de un objeto comprimido apuntará a su posición dentro de los datos descomprimidos
	// (tipo 4), sin cerrojo ni búsqueda.
	dir := make([]*objStm, len(d.xref))
	var ocupan atomic.Int64
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range trabajos {
				if ocupan.Load() > maxPrecarga {
					continue
				}
				// Cada stream se indexa nada más descomprimirlo, mientras sigue en la caché.
				st := d.objStream(n)
				if indexarStm(st, nodos); st.err == nil {
					dir[n] = st
				}
				ocupan.Add(int64(len(st.datos)))
			}
		}()
	}
	wg.Wait()
	if ocupan.Load() > maxPrecarga {
		return
	}
	d.nodos = nodos
	// Cada entrada es independiente: la tabla (millones de entradas) se reparte entre los hilos.
	nh := runtime.NumCPU()
	for h := 0; h < nh; h++ {
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			for n := a; n < b; n++ {
				e := d.xref[n]
				ok := e.tipo == 2 && e.off > 0 && int(e.off) < len(dir)
				var st *objStm
				k := int(e.idx)
				if ok {
					st = dir[e.off]
					ok = st != nil && k >= 0 && k < len(st.offs) && int(st.nums[k]) == n
				}
				if !ok {
					// Un nodo indexado desde un stream que la tabla no reconoce como suyo (una revisión
					// posterior lo cambió, por ejemplo) no vale: así el recorrido no tiene que mirar la tabla
					// en cada salto.
					if n < len(nodos) && nodos[n].fl != 0 {
						nodos[n] = nodoIdx{}
					}
					continue
				}
				d.xref[n] = entrada{off: e.off, idx: st.offs[k], tipo: 4}
			}
		}(len(d.xref)*h/nh, len(d.xref)*(h+1)/nh)
	}
	wg.Wait()
	d.stmDir = dir
}

// longitud resuelve el /Length de un stream. Si es una referencia, el objeto se lee sin resolver a su vez
// el /Length de lo que encuentre: un /Length que apunta a su propio stream (o a otro que apunta al primero)
// no lleva a una recursión sin fin.
// Con sinStms, uno que esté dentro de un object stream se da por desconocido (ver parser.sinStms).
func (d *Doc) longitud(o any, sinStms bool) any {
	r, ok := o.(Ref)
	if !ok {
		return o
	}
	n := r.N
	if n <= 0 || n >= len(d.xref) {
		return nil
	}
	d.mu.Lock()
	v, ok := d.cache[n]
	d.mu.Unlock()
	if ok {
		return v
	}
	var b []byte
	i := 0
	switch e := d.xref[n]; e.tipo {
	case 1:
		bb, j, ok := d.bytesObj(n)
		if !ok {
			return nil
		}
		b, i = bb, j
	case 4:
		b, i = d.stmDir[e.off].datos, int(e.idx)
	default:
		if sinStms {
			return nil
		}
		return d.Resolver(o)
	}
	p := &parser{b: b, i: i}
	v, err := p.objeto(0)
	if err != nil {
		return nil
	}
	return v
}

// Resolver sigue las referencias indirectas.
func (d *Doc) Resolver(o any) any {
	for k := 0; k < 32; k++ {
		r, ok := o.(Ref)
		if !ok {
			return o
		}
		if d.reusados && d.anticuada(r) {
			return nil
		}
		o = d.Obj(r.N)
	}
	return nil
}

// anticuada dice si r es de un objeto que se borró: su número lo tiene otro, de una generación posterior (7.3.10). Lo han
// de decir la tabla y el propio objeto, que hay ficheros descuidados.
func (d *Doc) anticuada(r Ref) bool {
	if r.N <= 0 || r.N >= len(d.xref) || d.xref[r.N].tipo != 1 || int(d.xref[r.N].idx) <= r.G {
		return false
	}
	num, gen, _, ok := d.cabeceraObj(int(d.xref[r.N].off))
	return ok && num == r.N && gen == int(d.xref[r.N].idx)
}

// Atajos para leer valores ya resueltos.
func (d *Doc) Dic(o any) Dict {
	switch v := d.Resolver(o).(type) {
	case Dict:
		return v
	case *Stream:
		return v.Dict
	}
	return nil
}

func (d *Doc) Arr(o any) Array {
	a, _ := d.Resolver(o).(Array)
	return a
}

func (d *Doc) Num(o any) (float64, bool) { return Num(d.Resolver(o)) }

func (d *Doc) Nombre(o any) Name {
	n, _ := d.Resolver(o).(Name)
	return n
}

func (d *Doc) Str(o any) *Stream {
	s, _ := d.Resolver(o).(*Stream)
	return s
}

// Nums lee un array de números.
func (d *Doc) Nums(o any) []float64 {
	a := d.Arr(o)
	out := make([]float64, 0, len(a))
	for _, v := range a {
		f, _ := d.Num(v)
		out = append(out, f)
	}
	return out
}

// Catalogo devuelve el diccionario /Root.
func (d *Doc) Catalogo() Dict { return d.Dic(d.Trailer["Root"]) }
