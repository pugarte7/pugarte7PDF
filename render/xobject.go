package render

import (
	"fmt"
	"maps"
	"math"
	"os"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"pugarte7pdf/pdf"
)

// xobjeto dibuja el XObject /nombre de los recursos.
func (it *Interprete) xobjeto(nombre pdf.Name) {
	d := it.doc
	s := d.Str(d.Dic(it.recursos["XObject"])[nombre])
	if s == nil {
		return
	}
	if oc := s.Dict["OC"]; oc != nil && !it.visibleOC(oc) {
		return
	}
	switch d.Nombre(s.Dict["Subtype"]) {
	case "Form":
		it.formulario(s)
	case "Image":
		if !it.soloCopias {
			it.imagen(s)
		}
	case "PS":
	}
}

// subinterprete crea un intérprete hijo que pinta en dest con el estado dado.
func (it *Interprete) subinterprete(dest *Lienzo, gs Estado, recursos pdf.Dict) *Interprete {
	if gs.Rec != nil && !gs.Rec.compartido {
		gs.Rec.compartido = true
	}
	if dest == nil && it.dest.grab != nil {
		compartirRecorte(gs.Rec) // es para luego (ver directo), y en otro hilo: que entonces siga siendo el de ahora
	}
	gs.recCortado = false // solo cuenta para it, y su recorte puede no estar aquí
	it.vaciarPend()
	if it.dest.grab != nil { // puede que pinte más tarde, y con el recorte de ahora
		compartirRecorte(gs.Rec)
	}
	h := &Interprete{doc: it.doc, dest: dest, gs: gs, recursos: recursos, llama: it, c: it.c, prof: it.prof + 1, pagina: it.pagina, baseFija: it.baseFija, sobre: it.sobre, destPadre: it.dest, enBandas: it.enBandas, enCopia: it.enCopia, alDoble: it.alDoble, unaSola: it.unaSola, directas: it.directas, colorFijo: it.colorFijo, puntos: it.puntos, soloForma: it.soloForma, soloAlfa: it.soloAlfa,
		soloEstado: it.soloCopias, soloCopias: it.soloCopias, previas: it.previas}
	if h.vivos = it.vivos; dest == it.dest {
		h.borde = it.borde
	} else if dest != nil {
		h.vivos += octetosPix * dest.R.W() * dest.R.H()
	}
	h.txt.tm, h.txt.tlm = Identidad, Identidad
	h.enGlifo, h.velado = it.enGlifo, it.velado
	if it.puntos > 0 {
		h.covs = it.covs // en un azulejo, lo de dentro de los grupos acaba también con él
	}
	h.activos, h.trabajo, h.mascaras = it.activos, it.trabajo, it.mascaras
	if recursos["Pattern"] != nil {
		h.inicio = &inicioContenido{gs: gs}
	}
	return h
}

// directo es el del lienzo (ver Lienzo.directo) para lo que se dibuja con el recorte que hay ahora: si queda para después, nadie lo estrecha
// mientras tanto.
func (it *Interprete) directo(r IRect, f func(d *Lienzo)) {
	if it.dest.grab != nil {
		compartirRecorte(it.gs.Rec)
	}
	it.dest.directo(r, f)
}

// pintarEn hace que h pinte en l, y apunta lo que ocupa con n lienzos en total como él.
func (h *Interprete) pintarEn(l *Lienzo, n int) {
	h.dest = l
	h.vivos += n * octetosPix * l.R.W() * l.R.H()
}

// recortarCaja interseca el recorte del intérprete con un rectángulo en su espacio de usuario.
func (h *Interprete) recortarCaja(caja []float64) {
	if len(caja) < 4 {
		return
	}
	x0, y0 := min(caja[0], caja[2]), min(caja[1], caja[3])
	x1, y1 := max(caja[0], caja[2]), max(caja[1], caja[3])
	h.tr.Reset()
	h.tr.Rect(x0, y0, x1-x0, y1-y0)
	h.recortar(false)
	h.tr.Reset()
}

// activo: un contenido (formulario, patrón, glifo o máscara) que se está ejecutando, y el que lo ha llamado.
type activo struct {
	s        *pdf.Stream
	padre    *activo
	repetido bool // está dentro de otro y no es la primera vez
}

// entrar anota que se va a ejecutar s. Devuelve false, y no hay que ejecutarlo, si ya se está ejecutando (se contiene
// a sí mismo, y no acabaría) o si hay demasiados anidados. Después hay que llamar a salir.
func (it *Interprete) entrar(s *pdf.Stream) bool {
	if it.prof >= profMax {
		return it.negar()
	}
	for a := it.activos; a != nil; a = a.padre {
		if a.s == s {
			return it.negar()
		}
	}
	a := &activo{s: s, padre: it.activos}
	if it.prof > 0 && it.trabajo != nil {
		_, a.repetido = it.trabajo.vistos.LoadOrStore(s, struct{}{})
		if a.repetido && !it.gastar(64+int64(len(s.Raw))) {
			return it.negar()
		}
	}
	it.activos = a
	return true
}

// negar cuenta un contenido que se queda sin ejecutar: lo que lo lleva dentro ha salido distinto de como saldría en otro sitio.
func (it *Interprete) negar() bool {
	if it.trabajo != nil {
		it.trabajo.negados.Add(1)
	}
	return false
}

// maxTrabajo y plazoTrabajo: lo que se repite dentro de otros contenidos (octetos, y píxeles de los grupos) deja de ejecutarse
// cuando en una página pasa de maxTrabajo y hace ya plazoTrabajo que empezó. Si cada nivel llama ocho veces al siguiente no se
// acabaría nunca, aunque ninguno se contenga a sí mismo. La primera vez de cada uno no cuenta: todas juntas no pasan de lo que
// mide el archivo. Y lo que da tiempo a dibujar se dibuja, por mucho que se repita; si se ve de antemano que no, no se espera. El plazo va
// holgado porque el reloj también corre cuando el ordenador está con otras cosas.
const maxTrabajo = 1 << 26

var plazoTrabajo = 20 * time.Second

// maxFormas: los formularios que da tiempo a ejecutar en plazoTrabajo, tirando por lo alto.
const maxFormas = 1 << 23

// maxNido: lo que pueden ocupar los lienzos de unos grupos y máscaras dentro de otros. El de cada nivel sigue vivo hasta que acaban los de
// dentro, y cientos de niveles de una página entera serían GB. A partir de la mitad, y si quedan muchos niveles (minNido), lo que falta se
// dibuja por franjas, que repiten el contenido.
var maxNido = 256 << 20

const (
	minNido    = 8
	octetosPix = 16 // los de un píxel de un lienzo
)

// porFranjas llama a dibujar con lim, o con franjas suyas, para dibujar el grupo o la máscara s.
func (it *Interprete) porFranjas(s *pdf.Stream, lim IRect, dibujar func(lim IRect)) {
	alto, tope, n := lim.H(), maxNido/2, octetosPix*lim.W()*lim.H()
	if it.enBandas != nil || it.puntos > 0 {
		tope /= runtime.NumCPU()
	}
	if it.vivos+n > tope {
		if niveles := it.lienzosDe(s); niveles >= minNido {
			alto = max(1, min(alto, alto*tope/(n*niveles)))
		}
	}
	for y := lim.Y0; y < lim.Y1; y += alto {
		dibujar(IRect{lim.X0, y, lim.X1, min(y+alto, lim.Y1)})
	}
}

// trabajoPagina: lo gastado en una página (o en una banda) y los contenidos que ya se han ejecutado dentro de otros.
type trabajoPagina struct {
	gastado atomic.Int64
	negados atomic.Int64 // ver negar
	vistos  sync.Map
	guiones atomic.Pointer[ultimosGuiones] // ver huella
}

// repite dice si lo que se está ejecutando es una repetición (ver activo).
func (it *Interprete) repite() bool { return it.activos != nil && it.activos.repetido }

// gastar apunta n de trabajo repetido. Devuelve false si ya no se puede repetir más.
func (it *Interprete) gastar(n int64) bool {
	if it.trabajo == nil || it.trabajo.gastado.Add(n) <= maxTrabajo {
		return true
	}
	// Punto a punto casi todo sale de copias: lo que se repita no cuenta.
	return time.Since(it.c.inicio) < plazoTrabajo && (it.puntos > 0 || it.vecesRaiz().formas < maxFormas)
}

func (it *Interprete) salir() { it.activos = it.activos.padre }

// matrizDe da la /Matrix de un formulario o de un patrón, si la tiene, y cajaDe los cuatro números de su /BBox, o nil. Se piden cada vez
// que se dibuja, y las listas pueden ser larguísimas: no se leen enteras.
func matrizDe(d *pdf.Doc, dic pdf.Dict) Matriz {
	a := d.Arr(dic["Matrix"])
	if len(a) != 6 {
		return Identidad
	}
	v := d.Nums(a)
	return Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
}

func cajaDe(d *pdf.Doc, dic pdf.Dict) []float64 {
	a := d.Arr(dic["BBox"])
	if len(a) < 4 {
		return nil
	}
	return d.Nums(a[:4])
}

// formulario dibuja un Form XObject.
func (it *Interprete) formulario(s *pdf.Stream) {
	if !it.entrar(s) {
		return
	}
	defer it.salir()
	d := it.doc
	ctm := matrizDe(d, s.Dict).Mul(it.gs.CTM)
	if !ctm.Finita() {
		return
	}
	caja := cajaDe(d, s.Dict)
	lim := it.limite()
	if len(caja) >= 4 {
		r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
		lim = lim.Interseca(r.Transformar(ctm).Pixeles())
	}
	if lim.Vacio() {
		return
	}
	recursos := d.Dic(s.Dict["Resources"])
	if recursos == nil {
		recursos = it.inheritedResources()
	}
	grupo := d.Dic(s.Dict["Group"])
	contenido := it.c.contenidoVivo(d, s)
	vacio := it.lienzoVacio
	it.lienzoVacio = false
	if d.Nombre(grupo["S"]) != "Transparency" {
		gs := it.gs
		gs.CTM = ctm
		it.enSuSitio(gs, recursos, contenido, caja)
		return
	}
	excluye, _ := d.Resolver(grupo["K"]).(bool)
	aislado, _ := d.Resolver(grupo["I"]).(bool)
	usos := it.usosAqui(recursos)
	if it.soloForma {
		excluye, aislado, usos = false, true, 0
	} else if usos&(usoFusion|usoOpacidad) == 0 {
		excluye = false // lo opaco tapa lo que tiene debajo de todas formas
	}
	conCopia := aislado && !excluye && it.conCopia(usos)
	// Un grupo que se compone en modo normal, opaco y sin máscara da lo mismo que dibujar en su sitio lo que lleva, si eso
	// no se funde con lo de debajo de otra manera por estar aparte: porque no usa otros modos, porque el grupo no es aislado y le toca
	// fundirse con ello (11.4.4) o porque debajo no hay nada. Con /K, no: cada objeto borra los anteriores.
	if !conCopia && !excluye && !it.dest.ko && it.gs.AlfaR >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil && (vacio || !aislado || usos&usoFusion == 0) {
		it.enSuSitio(it.estadoGrupo(ctm, it.gs.Rec), recursos, contenido, caja)
		return
	}
	// Los demás se dibujan aparte y se componen con el alfa, el modo y la máscara actuales.
	if it.gs.AlfaR <= 0 && !it.dest.ko {
		return
	}
	if it.repite() && !it.gastar(int64(min(lim.W()*lim.H(), 1<<20)/16)) {
		return
	}
	if !it.velado && (it.gs.AlfaR < 1 || it.gs.Modo != FNormal || it.gs.Mascara != nil) {
		it.velado = true
		defer func() { it.velado = false }()
	}
	if it.soloCopias {
		if it.previas.sobran.Load() || conCopia && it.grupoPorPuntos(s, ctm, lim, recursos, contenido, caja) {
			return
		}
		h := it.subinterprete(&Lienzo{R: it.dest.R, ko: excluye}, it.estadoGrupo(ctm, it.gs.Rec), recursos)
		h.borde, h.vivos, h.baseFija = it.borde, it.vivos, &ctm // no tiene píxeles
		h.recortarCaja(caja)
		h.ejecutarContenido(contenido)
		return
	}
	if conCopia && it.puntos > 0 {
		if it.grupoPorPuntos(s, ctm, lim, recursos, contenido, caja) {
			return
		}
		// Se dibuja una sola vez, o casi: en su sitio, si da lo mismo, sale más exacto que por otras copias.
		if it.gs.AlfaR >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil && (usos&usoFusion == 0 || it.dest.grab == nil && it.dest.vacioEn(lim)) {
			it.enSuSitio(it.estadoGrupo(ctm, it.gs.Rec), recursos, contenido, caja)
			return
		}
		conCopia = false
	}
	aislado = aislado || it.soloAlfa // el fondo no cambia la opacidad del grupo
	fondo := !aislado && usos&usoFusion != 0
	todo := lim
	it.porFranjas(s, lim, func(lim IRect) {
		switch {
		case it.dest.ko:
			it.grupoEnExclusion(ctm, lim, recursos, contenido.todo(), caja, excluye, usos&usoOpacidad == 0, fondo)
			return
		case !aislado && it.gs.Modo == FNormal && (excluye || fondo):
			it.grupoSobreFondo(ctm, lim, recursos, contenido.todo(), caja, excluye)
			return
		case fondo:
			it.grupoFundido(ctm, lim, recursos, contenido.todo(), caja, excluye)
			return
		case conCopia:
			if it.grupoRemuestreado(s, ctm, lim, recursos, contenido, caja) {
				return
			}
		}
		if aislado && !excluye && !it.soloAlfa && !it.soloForma && it.puntos == 0 && it.vaAlDoble(todo, recursos) {
			it.grupoDoble(ctm, lim, recursos, contenido, caja)
		} else {
			it.grupoAparte(ctm, lim, recursos, contenido, caja, excluye)
		}
	})
}

// grupoAparte dibuja el grupo en su propio lienzo y lo compone con el alfa, el modo y la máscara actuales.
func (it *Interprete) grupoAparte(ctm Matriz, lim IRect, recursos pdf.Dict, contenido *contenidoDec, caja []float64, excluye bool) {
	g := it.fittedCanvas(lim, nil)
	g.ko = excluye
	g.serie = it.puntos > 0 && it.dest.serie // cada hilo tiene ya su azulejo
	h := it.subinterprete(g, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	h.tomarMemoria()
	defer h.devolverMemoria()
	h.borde = it.borde
	h.baseFija = &ctm
	h.recortarCaja(caja)
	h.ejecutarContenido(contenido)
	g.fit()
	if it.puntos > 0 && it.dest.grab == nil && !g.ko && !g.R.Vacio() {
		g.vaciarCola()
		it.dest.componerPuntos(g, Matriz{1, 0, 0, 1, -float64(g.R.X0), -float64(g.R.Y0)}, it.gs.AlfaR, it.gs.Modo, filtroPuntos{masc: it.gs.Mascara}, lim.Interseca(it.dest.R))
	} else {
		it.dest.ComponerLienzo(g, it.gs.AlfaR, it.gs.Modo, it.gs.Mascara.entera(), lim)
	}
	g.Liberar()
}

// usosAqui son los de un contenido con esos recursos que hereda los patrones del estado.
func (it *Interprete) usosAqui(recursos pdf.Dict) uso {
	u := it.c.usos(it.doc, recursos)
	for _, p := range [...]*Patron{it.gs.Relleno.Patron, it.gs.Trazo.Patron} {
		if p != nil {
			u |= it.c.usos(it.doc, p.Recursos)
		}
	}
	return u
}

// enSuSitio ejecuta el contenido de un formulario sobre el mismo lienzo, con ese estado.
func (it *Interprete) enSuSitio(gs Estado, recursos pdf.Dict, contenido *contenidoDec, caja []float64) {
	h := it.subinterprete(it.dest, gs, recursos)
	h.tomarMemoria()
	defer h.devolverMemoria()
	h.baseFija = &gs.CTM
	h.recortarCaja(caja)
	h.ejecutarContenido(contenido)
}

// factorCanonico: las copias canónicas de los grupos remuestreados se dibujan a entre 2√2 y 4 veces la escala real.
// Con menos, un grupo hecho de otros (fractales) se emborrona un poco en cada nivel; con más no mejora.
const factorCanonico = 2 * math.Sqrt2

// maxRemuestreado: un grupo de más píxeles de lado se dibuja en su sitio: sale nítido y no se repetirá mucho.
const maxRemuestreado = 300

// maxCanonica: píxeles de una copia canónica, como mucho.
const maxCanonica = 1 << 22

// maxEnSitio: grupos aislados que puede dibujar una página, contando los que se repiten, sin que ninguno se saque de una copia.
var maxEnSitio = 1 << 16

// conCopia dice si un grupo aislado con esos usos se saca de una copia que comparten todos los que lo dibujan, a la escala, el giro
// y el sitio que sean. La copia lo emborrona, así que solo si lleva dentro otros y entre todos se repiten tanto que dibujar cada uno
// no se acabaría (fractales); y no si puede llevar un patrón de quien lo llama, que está fijo en la página. Punto a punto, siempre:
// allí se lee sin promediar.
func (it *Interprete) conCopia(usos uso) bool {
	if it.soloAlfa || it.dest.ko || sinCacheGrupos || it.gs.Relleno.Patron != nil || it.gs.Trazo.Patron != nil {
		return false
	}
	return it.puntos > 0 || usos&usoGrupos != 0 && it.vecesRaiz().grupos > maxEnSitio
}

// claveMascara: lo que decide cómo sale una máscara.
type claveMascara struct {
	g                *pdf.Stream
	alfa             bool
	bc               string
	tr               any
	recursos         uintptr
	ctm              Matriz
	lim              IRect
	puntos           int
	fino, sobre      float64
	alDoble, enGlifo bool
}

type mascHecha struct {
	cov *Cobertura
	vez int // la última que se pidió
}

// memoMascaras: las máscaras de una página, de una banda, de un azulejo o de una copia. Un contenido las elige una y otra vez, y con máscaras dentro
// de máscaras cada nivel que usa dos multiplicaría por dos el trabajo de todos los de dentro.
type memoMascaras struct {
	mu      sync.Mutex
	hechas  map[claveMascara]*mascHecha
	vez     int
	octetos int
}

// maxBytesMascaras: lo que se guarda de máscaras, entre todos los hilos. Con más se sueltan las que hace más que no se piden.
var maxBytesMascaras = 128 << 20

// mascaraSuave da la máscara de un /SMask de ExtGState con la CTM actual.
func (it *Interprete) mascaraSuave(sm pdf.Dict) *Cobertura {
	if it.soloCopias {
		return nil
	}
	d := it.doc
	g := d.Str(sm["G"])
	if g == nil {
		return nil
	}
	k := claveMascara{g: g, alfa: d.Nombre(sm["S"]) == "Alpha", recursos: reflect.ValueOf(it.recursos).Pointer(), ctm: it.gs.CTM, lim: it.limite(),
		puntos: it.puntos, fino: it.gs.Estilo.fino, sobre: it.sobre, alDoble: it.alDoble, enGlifo: it.enGlifo}
	if bc := numsHasta(d, sm["BC"], maxNumerosFuncion); len(bc) > 0 {
		k.bc = fmt.Sprint(bc)
	}
	if tr := sm["TR"]; tr != nil {
		var ok bool
		if k.tr, ok = claveObj(tr); !ok {
			k.tr = reflect.ValueOf(sm).Pointer()
		}
	}
	t, m := it.trabajo, it.mascaras
	m.mu.Lock()
	m.vez++
	if h := m.hechas[k]; h != nil {
		h.vez = m.vez
		m.mu.Unlock()
		return h.cov
	}
	m.mu.Unlock()
	negados := t.negados.Load()
	cov := it.dibujarMascara(sm)
	if t.negados.Load() == negados {
		m.guardar(k, cov, it.enBandas != nil || it.puntos > 0)
	}
	return cov
}

// guardar deja cov para quien la vuelva a pedir. unHilo: solo la van a usar en este, y hay otros con otras.
func (m *memoMascaras) guardar(k claveMascara, cov *Cobertura, unHilo bool) {
	tope := maxBytesMascaras
	if unHilo {
		tope /= runtime.NumCPU()
	} else {
		cov.retener() // ya: luego la pueden estar usando varios (ver interpar.go)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hechas == nil {
		m.hechas = map[claveMascara]*mascHecha{}
	}
	if m.hechas[k] != nil {
		return // la ha hecho a la vez otro hilo
	}
	m.hechas[k] = &mascHecha{cov, m.vez}
	if m.octetos += cov.octetos(); m.octetos <= tope {
		return
	}
	for _, k := range slices.SortedFunc(maps.Keys(m.hechas), func(a, b claveMascara) int { return m.hechas[a].vez - m.hechas[b].vez }) {
		if m.octetos <= tope/2 {
			break
		}
		m.octetos -= m.hechas[k].cov.octetos()
		delete(m.hechas, k)
	}
}

// octetos: los que ocupa, o los que ocupará entera, y los de su entrada.
func (c *Cobertura) octetos() int { return 4*c.R.W()*c.R.H() + 512 }

// soltar devuelve la memoria de las máscaras, cuando ya no queda nada por pintar con ellas.
func (m *memoMascaras) soltar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range m.hechas {
		if h.cov.poca != nil {
			h.cov.poca.Soltar()
		}
		h.cov.Soltar()
	}
	m.hechas, m.octetos = nil, 0
}

// dibujarMascara dibuja el grupo de sm y lo pasa a opacidades.
func (it *Interprete) dibujarMascara(sm pdf.Dict) *Cobertura {
	d := it.doc
	g := d.Str(sm["G"])
	lum := d.Nombre(sm["S"]) != "Alpha"
	// Basta con lo que deja ver el recorte: mientras valga esta máscara solo puede encoger, y Q devuelve los dos a la vez.
	todo := it.limite()
	lim := todo
	ctm := matrizDe(d, g.Dict).Mul(it.gs.CTM)
	if caja := cajaDe(d, g.Dict); caja != nil {
		r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
		lim = lim.Interseca(r.Transformar(ctm).Pixeles())
	}
	var bc [3]float32
	if lum {
		esp := it.c.espacio(d, d.Dic(g.Dict["Group"])["CS"], it.recursos)
		if v := numsHasta(d, sm["BC"], maxNumerosFuncion); len(v) > 0 {
			if esp != nil && len(v) >= esp.N() && esp.N() > 0 {
				bc[0], bc[1], bc[2] = esp.RGB(v)
			}
		}
		// Sin /BC, el color inicial del espacio, que es el negro (11.6.5.2): también en CMYK, y con el grupo vacío.
	}
	tr := it.c.funcion(d, sm["TR"])
	if d.Nombre(sm["TR"]) == "Identity" || tr != nil && tr.NumSalidas() != 1 {
		tr = nil
	}
	// Fuera de la caja del grupo solo está el fondo.
	fuera := lum3(bc)
	if tr != nil {
		var o [1]float64
		tr.Eval([]float64{float64(fuera)}, o[:])
		fuera = float32(recortar(o[0], 0, 1))
	}
	if fuera > 0 {
		lim = todo
	}
	if lim.Vacio() {
		return &Cobertura{R: IRect{}}
	}
	// Punto a punto, la máscara se hace con menos: es una opacidad, y lo compuesto con la media de unos puntos vecinos es
	// la media de lo compuesto.
	f, base := 1, it.gs.CTM
	if it.puntos >= 2*puntosMascara {
		f = puntosMascara
		base = base.Mul(Matriz{1. / puntosMascara, 0, 0, 1. / puntosMascara, 0, 0})
		lim = IRect{lim.X0 & -f, lim.Y0 & -f, (lim.X1 + f - 1) & -f, (lim.Y1 + f - 1) & -f}
	}
	aislado, _ := d.Resolver(d.Dic(g.Dict["Group"])["I"]).(bool)
	sobreFondo := lum && !aislado // lo de dentro se funde con el fondo, que es opaco (11.5.3)
	r := IRect{lim.X0 / f, lim.Y0 / f, lim.X1 / f, lim.Y1 / f}
	var papel func(l *Lienzo)
	if sobreFondo {
		papel = func(l *Lienzo) { l.Llenar(bc[0], bc[1], bc[2]) }
	}
	var cov *Cobertura
	it.porFranjas(g, r, func(franja IRect) {
		l := it.fittedCanvas(franja, papel)
		// Se dibuja el grupo con un estado limpio, sin la máscara que se está definiendo.
		gs := estadoInicial(base, nil)
		h := it.subinterprete(l, gs, it.recursos)
		h.tomarMemoria()
		defer h.devolverMemoria()
		if f > 1 {
			patrones := it.base().Mul(Matriz{1. / puntosMascara, 0, 0, 1. / puntosMascara, 0, 0})
			h.baseFija, h.puntos = &patrones, 0
		}
		h.gs.Estilo.fino = it.gs.Estilo.fino / float64(f)
		h.lienzoVacio, h.velado, h.soloForma, h.soloAlfa, h.colorFijo = !sobreFondo, true, false, false, false
		h.formulario(g)
		l.fit() // fuera de lo que queda solo está el fondo
		if cov == nil {
			if f == 1 && fuera <= 0 && franja == r {
				r = l.R
			}
			cov = &Cobertura{R: r, A: pedirCov(r.W() * r.H())}
			if fuera > 0 && l.R != r {
				for i := range cov.A {
					cov.A[i] = fuera
				}
			}
		}
		w := l.R.W()
		paralelo(l.R.Y0, l.R.Y1, w*l.R.H(), func(ya, yb int) {
			ant, antTr := float32(-1), float32(0) // el último valor y lo que da en /TR: suele haber muchos seguidos iguales
			for y := ya; y < yb; y++ {
				fila, out := l.P[4*(y-l.R.Y0)*w:][:4*w], cov.A[(y-r.Y0)*r.W()+l.R.X0-r.X0:][:w]
				for i := range out {
					p := fila[4*i : 4*i+4]
					var v float32
					if lum {
						// Grupo compuesto sobre el fondo BC.
						a := p[3]
						r := p[0] + bc[0]*(1-a)
						gg := p[1] + bc[1]*(1-a)
						b := p[2] + bc[2]*(1-a)
						v = 0.3*r + 0.59*gg + 0.11*b
					} else {
						v = p[3]
					}
					if tr != nil {
						if v != ant {
							var o [1]float64
							tr.Eval([]float64{float64(v)}, o[:])
							ant, antTr = v, float32(recortar(o[0], 0, 1))
						}
						v = antTr
					}
					out[i] = v
				}
			}
		})
		l.Liberar()
	})
	if f > 1 {
		cov = &Cobertura{R: lim, poca: cov}
	}
	return cov
}

func lum3(c [3]float32) float32 { return 0.3*c[0] + 0.59*c[1] + 0.11*c[2] }

// ---------------------------------------------------------------- caché de grupos

// grupoRemClave: grupo dibujado una vez por escala (potencias de raíz de 2) y estado heredado.
type grupoRemClave struct {
	s        *pdf.Stream
	escala   int
	puntos   int // si no es cero, es para leerla punto a punto
	heredado heredado
}

// estadoGrupo es el estado con el que empieza un grupo de transparencia: hereda el del Do, salvo el alfa,
// el modo de fusión y la máscara suave, que se aplican al componer el grupo.
func (it *Interprete) estadoGrupo(ctm Matriz, rec *Recorte) Estado {
	g := it.gs
	g.CTM = ctm
	g.Rec = rec
	g.AlfaR, g.AlfaT = 1, 1
	g.Modo = FNormal
	g.Mascara, g.apartadas = nil, nil
	return g
}

// heredado: todo lo que un grupo puede usar de quien lo llama sin fijarlo él. Con patrones no hay copias.
type heredado struct {
	estadoHeredado
	recursos uintptr
	fijo     bool // ver colorFijo
	glifo    bool // ver enGlifo
	velado   bool
	transfer *transferFunction
}

// estadoHeredado: la parte que es del estado gráfico.
type estadoHeredado struct {
	espR, espT any
	r, t       [3]float32
	patR, patT *Patron
	estilo     [4]float64
	cap, join  int
	guiones    huellaGuiones
	texto      EstadoTexto
	alfaForma  bool
}

// huellaGuiones identifica unos guiones por lo que valen.
type huellaGuiones struct {
	n int
	h uint64
}

// huella da la de g. Recuerda la última: miles de grupos pueden heredar la misma lista, larguísima (y nadie cambia una ya puesta).
func (t *trabajoPagina) huella(g []float64) huellaGuiones {
	if len(g) == 0 {
		return huellaGuiones{}
	}
	if u := t.guiones.Load(); u != nil && u.de == &g[0] && u.n == len(g) {
		return u.huellaGuiones
	}
	h := huellaGuiones{n: len(g)}
	for _, v := range g {
		h.h = (h.h ^ math.Float64bits(v)) * 0x9E3779B97F4A7C15
		h.h ^= h.h >> 32
	}
	t.guiones.Store(&ultimosGuiones{&g[0], h})
	return h
}

type ultimosGuiones struct {
	de *float64
	huellaGuiones
}

func (it *Interprete) estadoHeredado(g *Estado) estadoHeredado {
	e := &g.Estilo
	return estadoHeredado{espR: idEspacio(g.Relleno.Esp), espT: idEspacio(g.Trazo.Esp), r: [3]float32{g.Relleno.r, g.Relleno.g, g.Relleno.b},
		t: [3]float32{g.Trazo.r, g.Trazo.g, g.Trazo.b}, patR: g.Relleno.Patron, patT: g.Trazo.Patron, estilo: [4]float64{e.Ancho, e.fino, e.Inglete, e.Fase},
		cap: e.Cap, join: e.Join, guiones: it.trabajo.huella(e.Guiones), texto: g.Texto, alfaForma: g.alfaForma}
}

func (it *Interprete) heredado(s *pdf.Stream) heredado {
	h := heredado{estadoHeredado: it.estadoHeredado(&it.gs), fijo: it.colorFijo, glifo: it.enGlifo, velado: it.velado, transfer: it.gs.transfer}
	if it.doc.Dic(s.Dict["Resources"]) == nil {
		h.recursos = reflect.ValueOf(it.recursos).Pointer()
	}
	return h
}

// idEspacio da algo que identifica un espacio de color y se puede comparar.
func idEspacio(e EspacioColor) any {
	if reflect.ValueOf(e).Comparable() {
		return e
	}
	return fmt.Sprintf("%T%v", e, e)
}

// grupoRemuestreado dibuja un grupo aislado pequeño a partir de una copia hecha una sola vez a una escala
// canónica (sin giro), remuestreada con la transformación real. Así un grupo que se repite con mil giros y
// posiciones distintas (fractales) se dibuja una vez por escala. La copia no depende de cuál la pide primero.
func (it *Interprete) grupoRemuestreado(s *pdf.Stream, ctm Matriz, lim IRect, recursos pdf.Dict, contenido *contenidoDec, caja []float64) bool {
	if len(caja) < 4 {
		return false
	}
	r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	dev := r.Transformar(ctm)
	if dev.X1-dev.X0 > maxRemuestreado || dev.Y1-dev.Y0 > maxRemuestreado {
		return false
	}
	inv, ok := ctm.Inversa()
	if !ok {
		return true // degenerado: no pinta nada
	}
	sm := ctm.EscalaMax()
	if sm <= 0 || r.X1 <= r.X0 || r.Y1 <= r.Y0 {
		return true
	}
	// it.sobre: cuántas veces más fino que el dispositivo real es el espacio actual. La copia canónica se
	// dibuja a unas 3 veces la escala real (no la del nivel anterior), para que no se acumule el desenfoque
	// ni crezca el tamaño de un nivel a otro.
	f := it.sobre
	if f <= 0 {
		f = 1
	}
	real := sm / f
	e := int(math.Ceil(2 * math.Log2(factorCanonico*real)))
	// Pero nunca una copia diminuta: en un grupo hecho de copias de sí mismo (fractales), el color medio de
	// cada nivel sale del de los niveles de debajo, y el error de dibujar a 1 o 2 píxeles un nivel que no
	// cabe en ellos se arrastra hasta arriba. Con minCanonico píxeles de lado, y la reducción promediando
	// toda el área (ver muestrasRemuestreo), cada nivel da su color medio correcto.
	if lado := max(r.X1-r.X0, r.Y1-r.Y0); lado > 0 {
		e = max(e, int(math.Ceil(2*math.Log2(minCanonico/lado))))
	}
	sb := math.Pow(2, float64(e)/2)
	W := int(math.Ceil((r.X1 - r.X0) * sb))
	H := int(math.Ceil((r.Y1 - r.Y0) * sb))
	if W > maxCanonica/H {
		return false
	}
	W, H = max(W, 1), max(H, 1)
	k := grupoRemClave{s: s, escala: e, heredado: it.heredado(s)}
	can := Matriz{sb, 0, 0, -sb, -sb * r.X0, sb * r.Y1}
	g := copiaBandas(it, it.c.gruposRem, k, func() *Lienzo {
		g := NuevoLienzo(IRect{0, 0, W, H})
		gs := it.estadoGrupo(can, nil)
		h := it.subinterprete(g, gs, recursos)
		h.baseFija = &can
		h.sobre, h.gs.Estilo.fino = factorCanonico, factorCanonico // como si fuera la mayor de las que la usan
		h.enCopia = true
		h.recortarCaja(caja)
		h.ejecutarContenido(contenido)
		return g
	}, func(g *Lienzo) { it.c.marcar(&g.usada) })
	// Dispositivo -> copia canónica.
	m := inv.Mul(can)
	zona := lim.Interseca(it.dest.R)
	if zona.Vacio() {
		return true
	}
	tmp := NuevoLienzo(zona)
	ratio := sb / sm
	for ; ratio > maxReduccion && g.R.W()*g.R.H() > 1; ratio /= 2 {
		g = g.reducido()
		m = m.Mul(Matriz{0.5, 0, 0, 0.5, 0, 0})
	}
	remuestrear(tmp, g, m, muestrasRemuestreo(ratio))
	it.dest.ComponerLienzo(tmp, it.gs.AlfaR, it.gs.Modo, it.mascaraConRecorte(), zona)
	tmp.Liberar()
	return true
}

// minCanonico: lado mínimo en píxeles de la copia canónica de un grupo remuestreado.
const minCanonico = 256

// maxReduccion: una copia que haya que reducir más que esto se reduce antes a la mitad, las veces que haga falta. Así
// cuenta toda su área, con pocas muestras: tomándolas de la copia grande, lo que quedase entre ellas se perdería.
const maxReduccion = 4

// reducido da l, que ya no cambia y empieza en (0, 0), a la mitad de tamaño: cada píxel es la media de cuatro (fuera
// de l no hay nada). Se hace una vez.
func (l *Lienzo) reducido() *Lienzo {
	l.unaMitad.Do(func() {
		w, h := l.R.W(), l.R.H()
		r := &Lienzo{R: IRect{0, 0, (w + 1) / 2, (h + 1) / 2}}
		r.P = make([]float32, 4*r.R.X1*r.R.Y1)
		for y := range h {
			fila := r.P[4*(y/2)*r.R.X1:]
			for x := range w {
				p, q := l.P[4*(y*w+x):][:4], fila[4*(x/2):][:4]
				q[0] += p[0] / 4
				q[1] += p[1] / 4
				q[2] += p[2] / 4
				q[3] += p[3] / 4
			}
		}
		l.mitad = r
	})
	return l.mitad
}

// muestrasRemuestreo: muestras por eje al reducir una copia ratio veces más fina que el destino. Hasta 3,
// 2x2; más, tantas como haga falta para cubrir el área.
func muestrasRemuestreo(ratio float64) int {
	switch {
	case ratio <= 1.4:
		return 1
	case ratio <= 3:
		return 2
	}
	return min(16, int(math.Ceil(ratio)))
}

// remuestrear llena dst con src visto a través de m (de píxeles de dst a píxeles de src), bilineal, con n x n
// muestras por píxel.
func remuestrear(dst, src *Lienzo, m Matriz, n int) {
	w := dst.R.W()
	offs := make([][2]float64, 0, n*n)
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			offs = append(offs, [2]float64{(float64(i) + 0.5) / float64(n), (float64(j) + 0.5) / float64(n)})
		}
	}
	peso := 1 / float32(len(offs))
	sw, sh := src.R.W(), src.R.H()
	// Coordenadas en píxeles de src, ya con el desplazamiento de medio píxel de muestraBilineal: la
	// transformación es afín, así que u y v avanzan de forma constante a lo largo de la fila.
	ox := 0.5 + float64(src.R.X0)
	oy := 0.5 + float64(src.R.Y0)
	du, dv := m[0], m[1]
	paralelo(dst.R.Y0, dst.R.Y1, w*dst.R.H()*len(offs), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := dst.P[4*(y-dst.R.Y0)*w : 4*(y-dst.R.Y0+1)*w]
			clear(fila)
			for _, of := range offs {
				u0, v0 := m.Aplicar(float64(dst.R.X0)+of[0], float64(y)+of[1])
				u0 -= ox
				v0 -= oy
				// Con los cuatro vecinos dentro, de una vez.
				xa, xb := tramoDentro(u0, du, 0, float64(sw-1), 0, w)
				xa, xb = tramoDentro(v0, dv, 0, float64(sh-1), xa, xb)
				if xa < xb {
					bilineal(fila[4*xa:4*xb], src.P, sw, u0, v0, du, dv, xa, peso)
				}
				// Y a los lados, los que tienen alguno.
				ba, bb := tramoDentro(u0, du, -1, float64(sw), 0, w)
				ba, bb = tramoDentro(v0, dv, -1, float64(sh), ba, bb)
				for x := ba; x < bb; x++ {
					if x == xa && xa < xb {
						x = xb - 1
						continue
					}
					u := u0 + float64(x)*du
					v := v0 + float64(x)*dv
					if u <= -1 || v <= -1 || u >= float64(sw) || v >= float64(sh) {
						continue
					}
					o := fila[4*x : 4*x+4 : 4*x+4]
					var acc [4]float32
					muestraBilineal(src, u+ox, v+oy, peso, &acc)
					o[0] += acc[0]
					o[1] += acc[1]
					o[2] += acc[2]
					o[3] += acc[3]
				}
			}
		}
	})
}

// muestraBilineal suma a acc la muestra de src (premultiplicada) en (u, v), en píxeles de src, por peso.
func muestraBilineal(src *Lienzo, u, v float64, peso float32, acc *[4]float32) {
	sw, sh := src.R.W(), src.R.H()
	u -= 0.5 + float64(src.R.X0)
	v -= 0.5 + float64(src.R.Y0)
	if u <= -1 || v <= -1 || u >= float64(sw) || v >= float64(sh) {
		return
	}
	x0, y0 := int(math.Floor(u)), int(math.Floor(v))
	fx, fy := float32(u-float64(x0)), float32(v-float64(y0))
	for j := 0; j < 2; j++ {
		yy := y0 + j
		if yy < 0 || yy >= sh {
			continue
		}
		wy := fy
		if j == 0 {
			wy = 1 - fy
		}
		for i := 0; i < 2; i++ {
			xx := x0 + i
			if xx < 0 || xx >= sw {
				continue
			}
			wx := fx
			if i == 0 {
				wx = 1 - fx
			}
			p := src.P[4*(yy*sw+xx):]
			wt := wx * wy * peso
			acc[0] += p[0] * wt
			acc[1] += p[1] * wt
			acc[2] += p[2] * wt
			acc[3] += p[3] * wt
		}
	}
}

func cuantizar(v float64) int64 { return int64(math.Round(v * 1e6)) }

// mascaraConRecorte junta el recorte actual (si no es un rectángulo) con la máscara suave, para
// componer de una vez algo dibujado sin recortar.
func (it *Interprete) mascaraConRecorte() *Cobertura {
	rc := it.gs.Rec
	it.gs.Mascara.entera()
	if rc.esRect() {
		return it.gs.Mascara
	}
	cov := rc.cobertura() // y no rc, que se estrecha en el sitio
	if it.memoMasc.rec == cov && it.memoMasc.m == it.gs.Mascara {
		return it.memoMasc.res
	}
	res := &Cobertura{R: cov.R, A: append([]float32(nil), cov.A...)}
	defer func() { res.rec = cov }()
	if it.gs.Mascara != nil {
		res = multiplicar(res, it.gs.Mascara)
		if res == nil {
			res = &Cobertura{}
		}
	}
	it.memoMasc.rec, it.memoMasc.m, it.memoMasc.res = cov, it.gs.Mascara, res
	return res
}

var sinCacheGrupos = os.Getenv("GOPDF_SINCACHE") != ""
