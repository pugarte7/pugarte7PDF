package render

import (
	"bytes"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
	"weak"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"

	"pugarte7pdf/pdf"
)

// EstadoTexto: parámetros de texto del estado gráfico.
type EstadoTexto struct {
	Tc, Tw, Tz, TL, Ts float64
	Tr                 int
	Fuente             *Tipo
	Tam                float64
	SinTK              bool // /TK false: sus glifos se transparentan unos a otros (ver textknockout.go)
}

type textoActivo struct {
	tm, tlm Matriz
	recorte *Trazado    // trazados acumulados para los modos de recorte
	mancha  *Interprete // si son demasiados, el que los pinta en un lienzo aparte (ver sumarAlRecorte)
	dentro  bool
	espera  bool // algo de más adelante en este objeto de texto deja ver lo que tiene debajo (ver turnsTranslucent)
}

// copia da t con su propio recorte: el de t sigue creciendo.
func (t textoActivo) copia() textoActivo {
	if r := t.recorte; r != nil {
		t.recorte = &Trazado{Ops: slices.Clone(r.Ops), P: slices.Clone(r.P), hay: r.hay}
	}
	return t
}

// maxOpsRecorteTexto: los trazados de un texto que recorta se guardan hasta aquí. Los de uno de unos MB no caben en memoria: se
// pintan, y el recorte es lo que cubren.
var maxOpsRecorteTexto = 1 << 16

// sumarAlRecorte añade al recorte una letra, que m lleva a píxeles.
func (it *Interprete) sumarAlRecorte(g *glifo, m *Matriz) {
	ta, tr := &it.txt, g.tr
	if ta.recorte == nil {
		ta.recorte = &Trazado{hay: true}
	}
	if fueraDe(&g.caja, m, it.dest.R) {
		return
	}
	r := ta.recorte
	if ta.mancha == nil && len(r.Ops)+len(tr.Ops) > maxOpsRecorteTexto {
		l := NuevoLienzo(it.dest.R)
		l.serie = it.dest.serie
		ta.mancha = nuevoInterprete(it.doc, l, Identidad, nil, nil, it.c, l.R)
		ta.mancha.tr = *r
		ta.mancha.rellenar(false)
		*r = Trazado{hay: true}
	}
	if h := ta.mancha; h != nil {
		h.pintarGlifo(tr, *m, 0)
		return
	}
	r.Ops = append(r.Ops, tr.Ops...)
	for k := 0; k+1 < len(tr.P); k += 2 {
		x, y := m.Aplicar(tr.P[k], tr.P[k+1])
		r.P = append(r.P, x, y)
	}
}

// recortarConMancha interseca el recorte con lo que ha pintado h, que ya no hace falta.
func (it *Interprete) recortarConMancha(h *Interprete) {
	it.sinMarco()
	it.vaciarPend()
	it.liso.vale, it.gs.recCortado = false, false
	h.vaciarPend()
	h.dest.vaciarCola()
	var cov *Cobertura
	if r, l := it.limite(), h.dest; !r.Vacio() {
		cov = &Cobertura{R: r, A: make([]float32, r.W()*r.H())}
		for y := range r.H() {
			p := l.P[4*((r.Y0+y-l.R.Y0)*l.R.W()+r.X0-l.R.X0):]
			for x := range r.W() {
				cov.A[y*r.W()+x] = p[4*x+3]
			}
		}
	}
	h.dest.Liberar()
	it.recortarCon(cov)
}

// glifo es el contorno de un glifo en unidades de texto (1 = tamaño de la fuente), el área que cubre y su caja.
type glifo struct {
	tr    *Trazado
	tinta float64
	caja  Rect // la de todos sus puntos, sin transformar
}

// glifoRapido: un glifo ya hecho y su código.
type glifoRapido struct {
	code int
	g    *glifo
}

// Fuente PDF ya preparada.
type Tipo struct {
	usada
	rapidos  [256]atomic.Pointer[glifoRapido] // los últimos, por código (ver glifoDe)
	tipo     int                              // 0 simple, 1 Type0, 3 Type3
	trae     *incrustado
	sf       *truetype
	prog     *programaFuente // CFF o Type 1 incrustado
	cmaps    *cmapsTT        // las cmap de una TrueType u OpenType incrustada
	gidProg  [256]int
	upem     float64
	anchos   map[int]float64 // en milésimas; los de una Type0, en anchosCID
	anchoDef float64
	gid      [256]int
	runas    [256]rune
	cidGid   []uint16
	identGid bool
	cm       *cmap // Type0: de bytes a CID
	// Escritura vertical: vector y avance por defecto, y los de cada CID (w1, vx, vy), en milésimas.
	dw2       [2]float64
	vert      *byCID[[3]float64]
	anchosCID *byCID[float64]
	de14      bool        // es una de las 14 estándar: se dibuja con su forma aunque /Widths diga otra cosa
	susti     bool        // no va incrustada: sf es una fuente parecida, y sus glifos se ajustan al ancho pedido
	deSis     bool        // sustituida por una del sistema, no por una Go
	aUnic     aUnicode    // Type0 sin incrustar: el carácter de cada CID, por /ToUnicode
	mismoGid  bool        // sustituida por la del mismo nombre: sin /ToUnicode, los CID son sus glifos
	coleccion string      // Type0 sin incrustar: la de sus CID (ver prepararAsia)
	asia      *fuenteAsia // la del sistema con los caracteres de esa colección
	deAsia    bool        // sin incrustar: prog es el de asia
	propia    bool        // sustituta con su propia codificación (Symbol, ZapfDingbats, Wingdings...)
	falta     float64     // ancho de los códigos que no están en /Widths (/MissingWidth)
	// Type3
	procs     map[int]*pdf.Stream
	matriz    Matriz
	recT3     pdf.Dict
	cajaT3    Rect         // su /FontBBox
	boxesT3   map[int]Rect // see paintedBox
	mu        sync.Mutex
	glifos    map[int]*glifo
	caches    *Caches                            // donde está guardada, si lo está
	peso      atomic.Int64                       // lo que ocupan los contornos hechos
	sinContar atomic.Int64                       // de ellos, lo que aún no saben las cachés
	tabla     atomic.Pointer[[256]letraDiminuta] // ver tablaSimple
}

var (
	fuentesGo     = map[string]*truetype{}
	fuentesGoOnce sync.Once
)

func cargarFuentesGo() {
	fuentesGoOnce.Do(func() {
		for nombre, datos := range map[string][]byte{
			"regular": goregular.TTF, "bold": gobold.TTF, "italic": goitalic.TTF, "bolditalic": gobolditalic.TTF,
			"mono": gomono.TTF, "monobold": gomonobold.TTF,
		} {
			fuentesGo[nombre], _ = abrirTrueType(datos, nil)
		}
	})
}

// fuenteGoPara elige una fuente Go parecida a la base pedida.
func fuenteGoPara(base string) *truetype {
	cargarFuentesGo()
	b := enMinusculas(base)
	negrita := strings.Contains(b, "bold") || strings.Contains(b, "black") || strings.Contains(b, "heavy")
	cursiva := strings.Contains(b, "italic") || strings.Contains(b, "oblique")
	if strings.Contains(b, "courier") || strings.Contains(b, "mono") {
		if negrita {
			return fuentesGo["monobold"]
		}
		return fuentesGo["mono"]
	}
	switch {
	case negrita && cursiva:
		return fuentesGo["bolditalic"]
	case negrita:
		return fuentesGo["bold"]
	case cursiva:
		return fuentesGo["italic"]
	}
	return fuentesGo["regular"]
}

type claveSinFuente struct{}

func (c *Caches) fuente(d *pdf.Doc, o any) *Tipo {
	k, cachear := claveObj(o)
	if !cachear { // no está en los recursos, o no es un diccionario: la de reserva
		k, o = claveSinFuente{}, nil
	}
	return unaVez(c, c.fuentes, k, func() *Tipo {
		f := leerFuente(d, d.Dic(o))
		f.caches = c
		return f
	}, func(f *Tipo) { c.marcar(&f.usada) })
}

func (f *Tipo) uso() usada { return f.usada }

// octetos: lo que ocupan el programa que trae incrustado y los contornos que ya se han hecho.
func (f *Tipo) octetos() int {
	n := int(f.peso.Load())
	switch {
	case f.prog != nil:
		n += f.prog.ocupa
	case f.sf != nil && !f.susti:
		n += f.sf.ocupa
	}
	return n
}

// cuenta un contorno que se va a guardar. Un PDF pequeño puede traer miles de letras de decenas de miles de puntos: cuando
// los de una fuente pasan de su parte se sueltan todos, y se vuelven a hacer los que hagan falta.
func (f *Tipo) cuenta(tr *Trazado) {
	n := int64(cap(tr.Ops) + 8*cap(tr.P))
	if f.peso.Add(n) > int64(maxBytesPagina/8) {
		f.mu.Lock()
		clear(f.glifos)
		for i := range f.rapidos {
			f.rapidos[i].Store(nil)
		}
		f.peso.Store(n)
		f.mu.Unlock()
	}
	if s := f.sinContar.Add(n); s >= 1<<20 && f.caches != nil {
		f.sinContar.Add(-s)
		f.caches.crecido(int(s))
	}
}

// Fuentes que se adelantan como mucho (ver adelantarFuentes), y octetos comprimidos de la más grande.
const (
	maxFuentesAdelantadas = 16
	maxBytesFuente        = 4 << 20
)

// adelantarFuentes empieza a leer, cada una en su hilo, las fuentes incrustadas de una página mientras se descomprime y
// se interpreta su contenido, que esperará a la que le haga falta si aún no está. Si hay muchas, ninguna: puede que la
// página use dos.
func (c *Caches) adelantarFuentes(d *pdf.Doc, recursos pdf.Dict) {
	fs := d.Dic(recursos["Font"])
	if len(fs) < 2 || len(fs) > maxFuentesAdelantadas || runtime.NumCPU() < 2 {
		return
	}
	for _, o := range fs {
		k, cachear := claveObj(o)
		if !cachear {
			continue
		}
		c.mu.Lock()
		_, ya := c.fuentes[k]
		c.mu.Unlock()
		if ya {
			continue
		}
		d.EnSegundoPlano(func() {
			if incrustada(d, d.Dic(o)) {
				c.fuente(d, o)
			}
		})
	}
}

// incrustada dice si la fuente trae su programa y es de un tamaño normal.
func incrustada(d *pdf.Doc, fd pdf.Dict) bool {
	if a, ok := d.Resolver(fd["DescendantFonts"]).(pdf.Array); ok && len(a) > 0 {
		fd = d.Dic(a[0])
	}
	desc := d.Dic(fd["FontDescriptor"])
	for _, k := range []pdf.Name{"FontFile", "FontFile2", "FontFile3"} {
		if s, ok := d.Resolver(desc[k]).(*pdf.Stream); ok {
			n, _ := pdf.Int(d.Resolver(s.Dict["Length"]))
			return n > 0 && n <= maxBytesFuente
		}
	}
	return false
}

func leerFuente(d *pdf.Doc, fd pdf.Dict) *Tipo {
	f := &Tipo{anchos: map[int]float64{}, glifos: map[int]*glifo{}, matriz: Matriz{0.001, 0, 0, 0.001, 0, 0}}
	if fd == nil {
		f.sustituir(d, nil, "Helvetica")
		f.upem = float64(f.sf.upem)
		f.prepararSimple(d, nil, "Helvetica")
		return f
	}
	sub := d.Nombre(fd["Subtype"])
	base := string(d.Nombre(fd["BaseFont"]))
	switch sub {
	case "Type0":
		f.tipo = 1
		f.cm = leerCMap(d, fd["Encoding"], 0)
		f.dw2 = [2]float64{880, -1000}
		desc := d.Arr(fd["DescendantFonts"])
		var cid pdf.Dict
		if len(desc) > 0 {
			cid = d.Dic(desc[0])
		}
		f.anchoDef = 1000
		if cid != nil {
			if dw, ok := d.Num(cid["DW"]); ok {
				f.anchoDef = dw
			}
			f.anchosCID = cidWidths(d, cid["W"])
			if f.cm.vertical {
				if v := d.Nums(cid["DW2"]); len(v) >= 2 {
					f.dw2 = [2]float64{v[0], v[1]}
				}
				f.vert = cidVertical(d, cid["W2"])
			}
			fdesc := d.Dic(cid["FontDescriptor"])
			f.trae = fuenteIncrustada(d, fdesc)
			f.sf, f.prog, f.cmaps = f.trae.sf, f.trae.prog, f.trae.cmaps
			switch m := d.Resolver(cid["CIDToGIDMap"]).(type) {
			case *pdf.Stream:
				b, _ := pdf.DecodificarHasta(m, d, 2*(maxCID+1))
				f.cidGid = make([]uint16, len(b)/2)
				for i := range f.cidGid {
					f.cidGid[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
				}
			default:
				f.identGid = true
			}
			// Una CIDFontType2 da números de glifo, también con contornos CFF. Los de un CFF suelto, si trae /CIDToGIDMap.
			if f.prog != nil && d.Nombre(cid["Subtype"]) == "CIDFontType2" && (f.cmaps != nil || f.cidGid != nil) {
				p := *f.prog
				p.cids = nil
				f.prog = &p
			}
		}
		f.prepararAsia(d, cid, base)
		if f.sf == nil && f.prog == nil {
			f.sustituir(d, fd, base)
			f.identGid = false
			f.aUnic = leerAUnicode(d, fd["ToUnicode"], f.cm)
			f.mismoGid = collectionCMaps[f.coleccion] == nil && f.sf != nil && abrirSis(nombreLlano(base)) != nil
			if !f.mismoGid {
				f.cidGid = nil
			}
		}
	case "Type3":
		f.tipo = 3
		if v := d.Nums(fd["FontMatrix"]); len(v) == 6 {
			f.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
		}
		f.recT3 = d.Dic(fd["Resources"])
		if v := d.Nums(fd["FontBBox"]); len(v) == 4 {
			f.cajaT3 = Rect{min(v[0], v[2]), min(v[1], v[3]), max(v[0], v[2]), max(v[1], v[3])}
		}
		f.procs = map[int]*pdf.Stream{}
		procs := d.Dic(fd["CharProcs"])
		nombres := codificacion(d, fd)
		for code := 0; code < 256; code++ {
			if n := nombres[code]; n != "" {
				if s := d.Str(procs[pdf.Name(n)]); s != nil {
					f.procs[code] = s
				}
			}
		}
		leerAnchosSimples(d, fd, f.anchos)
		// Los anchos de Type3 están en espacio de glifo: se pasan a milésimas.
		for k, v := range f.anchos {
			x, _ := f.matriz.Vector(v, 0)
			f.anchos[k] = x * 1000
		}
	default:
		fdesc := d.Dic(fd["FontDescriptor"])
		f.trae = fuenteIncrustada(d, fdesc)
		f.sf, f.prog, f.cmaps = f.trae.sf, f.trae.prog, f.trae.cmaps
		if f.sf == nil && f.prog == nil {
			f.sustituir(d, fd, base)
			f.de14 = sub == "Type1" && (anchosEstandar[base] != [256]uint16{} || strings.HasPrefix(base, "Courier"))
		}
		f.prepararSimple(d, fd, base)
	}
	if f.sf != nil {
		f.upem = float64(f.sf.upem)
	}
	return f
}

// sustituir pone en f una fuente parecida a la que el PDF no trae.
func (f *Tipo) sustituir(d *pdf.Doc, fd pdf.Dict, base string) {
	f.susti = true
	flags := 0
	if fd != nil {
		desc := d.Dic(fd["FontDescriptor"])
		if a := d.Arr(fd["DescendantFonts"]); desc == nil && len(a) > 0 {
			if cid := d.Dic(a[0]); cid != nil {
				desc = d.Dic(cid["FontDescriptor"])
			}
		}
		if desc != nil {
			flags, _ = pdf.Int(d.Resolver(desc["Flags"]))
		}
	}
	e := estiloDe(base, flags)
	if s := fuenteSustituta(base, e); s != nil {
		f.sf, f.deSis = s.sf, true
		if e.familia == "symbol" || e.familia == "dingbats" || s.cmaps.simbolos != nil && s.cmaps.unicode == nil {
			f.cmaps, f.propia = s.cmaps, true
		}
		return
	}
	f.sf = fuenteGoPara(base)
}

// incrustado: el programa que trae una fuente, ya abierto: TrueType, o CFF o Type 1. Es de todas las que traen el mismo stream y no
// cambia.
type incrustado struct {
	sf    *truetype
	prog  *programaFuente
	cmaps *cmapsTT
}

// En pdf.Doc.Aparte, el de cada stream mientras lo tenga alguna fuente.
type (
	claveIncrustado struct{ s *pdf.Stream }
	unIncrustado    struct {
		mu sync.Mutex
		p  weak.Pointer[incrustado]
	}
)

func (u *unIncrustado) abrir(d *pdf.Doc, s *pdf.Stream) *incrustado {
	u.mu.Lock()
	defer u.mu.Unlock()
	p := u.p.Value()
	if p == nil {
		p = abrirIncrustado(d, s)
		u.p = weak.Make(p)
	}
	return p
}

// fuenteIncrustada da el programa de fuente del descriptor, vacío si no lo trae o no se entiende.
func fuenteIncrustada(d *pdf.Doc, fdesc pdf.Dict) *incrustado {
	for _, k := range []pdf.Name{"FontFile2", "FontFile3", "FontFile"} {
		s := d.Str(fdesc[k])
		if s == nil {
			continue
		}
		u := porDocumento(d, claveIncrustado{s}, func() *unIncrustado { return new(unIncrustado) })
		if p := u.abrir(d, s); p.sf != nil || p.prog != nil {
			return p
		}
	}
	return &incrustado{}
}

// abrirIncrustado lee un programa de fuente: TrueType; CFF, solo o en una OpenType; o Type 1.
func abrirIncrustado(d *pdf.Doc, s *pdf.Stream) *incrustado {
	b, err := leerPrograma(d, s)
	if err != nil || len(b) == 0 {
		return &incrustado{}
	}
	// Por su contenido, no por la clave: hay ficheros con un CFF en FontFile, o una TrueType en FontFile3.
	var p *programaFuente
	var cmaps *cmapsTT
	if bytes.HasPrefix(b, []byte("%!")) || b[0] == 0x80 {
		p, err = leerType1(b)
	} else if p, cmaps = abrirOpenTypeCFF(b); p == nil {
		if bytes.HasPrefix(b, []byte("OTTO")) { // un CFF que no se ha podido leer, que no lo siga sfnt: no tiene límites
			b = append([]byte{0, 1, 0, 0}, b[4:]...)
		}
		if f, cm := abrirTrueType(b, &d.PasosFuentes); f != nil {
			f.ocupa += len(b)
			return &incrustado{f, nil, cm}
		}
		if p, err = leerCFF(b); err != nil {
			p, err = leerType1(b)
		}
	}
	if err != nil {
		return &incrustado{}
	}
	p.ocupa, p.pasos = len(b), &d.PasosFuentes
	return &incrustado{nil, p, cmaps}
}

// maxCID: un CID tiene 16 bits.
const maxCID = 65535

// vertical da el avance y el vector de posición de un CID en escritura vertical, en milésimas.
func (f *Tipo) vertical(cid int) (w1, vx, vy float64) {
	cid = f.cidDe(cid)
	if v, ok := f.vert.get(cid); ok {
		return v[0], v[1], v[2]
	}
	return f.dw2[1], f.ancho(cid) / 2, f.dw2[0]
}

// metricaEstandar elige las métricas de la fuente estándar que mejor va con el nombre base.
func metricaEstandar(base string) *[256]uint16 {
	b := enMinusculas(base)
	negrita := strings.Contains(b, "bold") || strings.Contains(b, "black") || strings.Contains(b, "heavy")
	cursiva := strings.Contains(b, "italic") || strings.Contains(b, "oblique")
	n := "Helvetica"
	switch {
	case strings.Contains(b, "courier") || strings.Contains(b, "mono"):
		return nil // la Go Mono también mide 600
	case strings.Contains(b, "symbol") || strings.Contains(b, "dingbats"):
		return nil
	case strings.Contains(b, "times"):
		switch {
		case negrita && cursiva:
			n = "Times-BoldItalic"
		case negrita:
			n = "Times-Bold"
		case cursiva:
			n = "Times-Italic"
		default:
			n = "Times-Roman"
		}
	case negrita:
		n = "Helvetica-Bold"
	}
	t := anchosEstandar[n]
	return &t
}

func leerAnchosSimples(d *pdf.Doc, fd pdf.Dict, out map[int]float64) {
	first, _ := pdf.Int(d.Resolver(fd["FirstChar"]))
	for k, v := range d.Arr(fd["Widths"]) {
		f, _ := d.Num(v)
		out[first+k] = f
	}
}

func (f *Tipo) prepararSimple(d *pdf.Doc, fd pdf.Dict, base string) {
	if fd != nil {
		leerAnchosSimples(d, fd, f.anchos)
	}
	nombres, dichos := codificacionDe(d, fd)
	simbolica := false
	if fd != nil {
		if desc := d.Dic(fd["FontDescriptor"]); desc != nil {
			fl, _ := pdf.Int(d.Resolver(desc["Flags"]))
			simbolica = fl&4 != 0
			f.falta, _ = d.Num(desc["MissingWidth"])
		}
	}
	directa := f.directa(d, fd)
	// Una TrueType con contornos CFF, o un CFF sin nombres (con CID), va por la cmap de su OpenType.
	porCmap := f.prog != nil && f.cmaps != nil && (f.prog.esCID || d.Nombre(fd["Subtype"]) == "TrueType")
	if f.prog != nil && !porCmap {
		// Manda lo que diga /Encoding, aunque la fuente no tenga ese nombre (9.6.6.2); lo que no diga, la codificación de la fuente.
		hay := false
		for _, g := range f.prog.codif {
			hay = hay || g != 0
		}
		for code := 0; code < 256; code++ {
			if hay && !dichos[code] {
				f.gidProg[code] = f.prog.codif[code]
				continue
			}
			g := f.prog.glifoNombre(nombres[code])
			r := runaDeNombre(nombres[code])
			if g == 0 {
				g = f.prog.glifoRuna(r)
			}
			if g == 0 {
				g = f.prog.glifoRuna(gemela(r))
			}
			f.gidProg[code] = g
		}
	}
	for code := 0; code < 256; code++ {
		r := runaDeNombre(nombres[code])
		if nombres[code] == "" {
			switch {
			case f.susti || f.cmaps == nil:
				// Lo que no tiene nombre no es nada; una TrueType sin /Encoding iría por su cmap, que no está.
				if d.Nombre(fd["Subtype"]) == "TrueType" && d.Resolver(fd["Encoding"]) == nil {
					r = rune(winAnsi[code])
				}
			case !simbolica && f.cmaps.unicode != nil && code >= ' ':
				r = rune(code) // va tal cual a la cmap, también a la Unicode
			}
		}
		f.runas[code] = r
		if porCmap {
			f.gidProg[code] = f.gidPorCmap(code, nombres[code], r, dichos[code], simbolica)
		}
		if f.sf == nil {
			continue
		}
		g := 0
		if f.propia {
			// Por nombre si /Differences lo dice; si no, por el código.
			if dichos[code] && nombres[code] != "" {
				if g = f.sf.nombres()[nombres[code]]; g == 0 && f.cmaps.unicode != nil {
					g = f.cmaps.conGemela(r)
				}
			}
			if g == 0 {
				g = f.cmaps.simbolo(code)
			}
			f.gid[code] = g
			continue
		}
		if directa != nil {
			g = directa(code)
		}
		if g == 0 && simbolica && !dichos[code] { // de lo que no hable /Encoding
			if f.cmaps != nil {
				g = f.cmaps.simbolo(code)
			} else if g = f.sf.cmaps.runa(rune(0xF000 + code)); g == 0 {
				if g = f.sf.cmaps.runa(rune(code)); g != 0 {
					f.runas[code] = rune(code) // la que se dibuja es la que se mide
				}
			}
		}
		if g == 0 {
			g = f.sf.cmaps.conGemela(r)
		}
		if g == 0 && nombres[code] != "" {
			g = f.sf.nombres()[nombres[code]]
			if g == 0 && simbolica && f.cmaps != nil {
				g = f.cmaps.simbolo(code)
			}
			if g == 0 && !f.susti && dichos[code] {
				g = glifoNumerado(nombres[code], f.sf.ng)
			}
		}
		if g == 0 && f.cmaps != nil {
			if g = f.cmaps.otra(r); g == 0 {
				g = f.cmaps.otra(gemela(r))
			}
			if g == 0 && (simbolica || r == 0 || f.cmaps.unicode == nil) {
				g = f.cmaps.simbolo(code)
			}
			if g == 0 && f.cmaps.vacia() && code < f.sf.ng {
				g = code // sin cmap ni nombres: los códigos son los glifos
			}
		}
		if g >= f.sf.ng {
			g = 0
		}
		f.gid[code] = g
	}
	// Anchos que no vienen: los del programa incrustado, con el de .notdef donde no hay glifo.
	if len(f.anchos) == 0 && f.prog != nil {
		_, notdef := f.prog.contorno(0)
		for code := 0; code < 256; code++ {
			f.anchos[code] = notdef
			if g := f.gidProg[code]; g != 0 {
				_, f.anchos[code] = f.prog.contorno(g)
			}
		}
	}
	// Una del sistema que no mide lo que la estándar que se le parece lleva sus propios anchos.
	if t := metricaEstandar(base); len(f.anchos) == 0 && f.deSis && t != nil && !f.sf.mide(t) {
		em := float64(f.sf.upem) / 1000
		if f.falta == 0 {
			f.falta = f.sf.avance(f.sf.cmaps.runa(' ')) / em
		}
		for code, g := range f.gid {
			if g != 0 {
				f.anchos[code] = f.sf.avance(g) / em
			}
		}
	}
	// Anchos de las 14 estándar si no vienen: los de sus métricas; lo que no esté en ellas, los de la fuente Go.
	if len(f.anchos) == 0 && f.sf != nil {
		if f.susti {
			t := metricaEstandar(base)
			if f.falta == 0 { // un código sin carácter deja el hueco de .notdef, que en las 14 estándar es el del espacio
				if f.falta = f.sf.avance(f.sf.cmaps.runa(' ')) / float64(f.sf.upem) * 1000; t != nil {
					f.falta = float64(t[' '])
				}
			}
			if t != nil {
				for code := 0; code < 256; code++ {
					r := f.runas[code]
					if nombres[code] == ".notdef" { // sin glifo, pero el hueco es el de su código
						r = rune(winAnsi[code])
					}
					for c, u := range winAnsi {
						if u != 0 && rune(u) == r && t[c] != 0 {
							f.anchos[code] = float64(t[c])
							break
						}
					}
				}
			}
		}
		for code := 0; code < 256; code++ {
			if _, ok := f.anchos[code]; ok || f.gid[code] == 0 && f.susti {
				continue
			}
			f.anchos[code] = f.sf.avance(f.gid[code]) / float64(f.sf.upem) * 1000
		}
	}
}

// directa dice cómo se busca el glifo de cada código en una TrueType incrustada que no pasa por el nombre del carácter, o nil.
// ISO 32000-1, 9.6.6.4: si es simbólica, o no tiene /Encoding, el código va tal cual a la subtabla (3, 0) o a la (1, 0). Menos
// si le han puesto el nombre de WinAnsi o de MacRoman y trae con qué usarlo, una tabla Unicode sin (3, 0): se usa.
// Lo que calla un /Encoding sin base es la codificación de la fuente (tabla 114), y una (3, 0) sola no se busca por nombres.
func (f *Tipo) directa(d *pdf.Doc, fd pdf.Dict) func(code int) int {
	if f.cmaps == nil || f.propia || d.Nombre(fd["Subtype"]) != "TrueType" {
		return nil
	}
	fl, _ := pdf.Int(d.Resolver(d.Dic(fd["FontDescriptor"])["Flags"]))
	base, dicha, cambiados := "", false, [256]bool{}
	switch e := d.Resolver(fd["Encoding"]).(type) {
	case pdf.Dict:
		base, dicha = string(d.Nombre(e["BaseEncoding"])), true
		_, cambiados = codificacionDe(d, pdf.Dict{"Encoding": pdf.Dict{"Differences": e["Differences"]}})
	case pdf.Name:
		base, dicha = string(e), codificacionConocida(string(e))
	}
	conNombre := (base == "WinAnsiEncoding" || base == "MacRomanEncoding") && cambiados == [256]bool{}
	salvoCambiados := func(busca func(int) int) func(int) int {
		return func(code int) int {
			if cambiados[code] {
				return 0
			}
			return busca(code)
		}
	}
	switch {
	case !dicha && fl&32 == 0:
		return f.cmaps.simbolo
	case !dicha, fl&36 == 4 && !(conNombre && f.cmaps.simbolos == nil && f.cmaps.unicode != nil):
		return f.cmaps.codigo
	case fl&36 == 0 && !codificacionConocida(base):
		return salvoCambiados(f.cmaps.simbolo)
	case f.cmaps.unicode == nil && f.cmaps.mac == nil:
		return salvoCambiados(f.cmaps.codigo)
	}
	return nil
}

// glifoNumerado: los nombres que solo son un número de glifo (g123, glyph123, cid123, index123).
func glifoNumerado(nombre string, ng int) int {
	for _, p := range [...]string{"glyph", "index", "cid", "gid", "g"} {
		if s, ok := strings.CutPrefix(nombre, p); ok {
			if v, err := strconv.Atoi(s); err == nil && v > 0 && v < ng {
				return v
			}
		}
	}
	return 0
}

func codificacionConocida(n string) bool {
	return n == "WinAnsiEncoding" || n == "MacRomanEncoding" || n == "StandardEncoding" || n == "MacExpertEncoding"
}

// codificacion devuelve el nombre de glifo de cada código.
func codificacion(d *pdf.Doc, fd pdf.Dict) [256]string {
	n, _ := codificacionDe(d, fd)
	return n
}

// codificacionDe devuelve también de qué códigos habla el PDF, aunque sea para dejarlos sin nombre (los demás los pone la fuente).
func codificacionDe(d *pdf.Doc, fd pdf.Dict) ([256]string, [256]bool) {
	var n [256]string
	var dichos [256]bool
	base, dicha := "StandardEncoding", false
	if _, nombrada := d.Resolver(fd["Encoding"]).(pdf.Name); fd == nil || nombrada && d.Nombre(fd["Subtype"]) == "TrueType" {
		base = "WinAnsiEncoding" // para un nombre desconocido
	}
	var dif pdf.Array
	if fd != nil {
		switch e := d.Resolver(fd["Encoding"]).(type) {
		case pdf.Name:
			if codificacionConocida(string(e)) {
				base, dicha = string(e), true
			}
		case pdf.Dict:
			if b := d.Nombre(e["BaseEncoding"]); codificacionConocida(string(b)) {
				base, dicha = string(b), true
			} else if d.Nombre(fd["Subtype"]) == "Type3" {
				base = ""
			}
			dif = d.Arr(e["Differences"])
		}
	}
	for c := 0; c < 256; c++ {
		switch base {
		case "StandardEncoding":
			n[c] = nombreEstandar(c)
		case "MacExpertEncoding":
			n[c] = nombresExpertos()[c]
		case "MacRomanEncoding":
			if n[c] = nombreDeRuna(rune(macRoman[c])); c == 0xDB {
				n[c] = "currency" // Apple puso ahí el euro; en la norma (anexo D.2, nota 1) sigue la moneda genérica
			}
		case "WinAnsiEncoding":
			if n[c] = nombreDeRuna(rune(winAnsi[c])); n[c] == "" && c > 0o40 && dicha {
				n[c] = "bullet" // los códigos sin usar son viñetas (anexo D.2, nota 3)
			}
		}
		dichos[c] = dicha
	}
	code := 0
	for _, x := range dif {
		switch v := d.Resolver(x).(type) {
		case int:
			code = v
		case float64:
			code = int(v)
		case pdf.Name:
			if code >= 0 && code < 256 {
				n[code], dichos[code] = string(v), true
			}
			code++
		}
	}
	return n, dichos
}

// ---------------------------------------------------------------- glifos

func (f *Tipo) ancho(code int) float64 {
	if f.tipo == 1 {
		if w, ok := f.anchosCID.get(f.cidDe(code)); ok {
			return w
		}
		return f.anchoDef
	}
	if w, ok := f.anchos[code]; ok {
		return w
	}
	return f.falta
}

// glifoDe devuelve el contorno del código en unidades de texto.
func (f *Tipo) glifoDe(code int) *glifo {
	if code >= baseUni && !f.deAsia && !f.susti {
		code = f.cidDe(code) // incrustada: sus glifos van por CID
	}
	// Las bandas preguntan a la vez por cada letra: lo de siempre, sin cerrojo.
	sitio := &f.rapidos[uint(code)%uint(len(f.rapidos))]
	if r := sitio.Load(); r != nil && r.code == code {
		return r.g
	}
	f.mu.Lock()
	g, ok := f.glifos[code]
	f.mu.Unlock()
	if ok {
		sitio.Store(&glifoRapido{code, g})
		return g
	}
	g = &glifo{tr: &Trazado{}}
	if f.prog != nil {
		gid := 0
		switch {
		case f.deAsia:
			gid = f.glifoAsia(code)
		case f.tipo == 1 && f.cidGid != nil && f.prog.cids == nil:
			if code < len(f.cidGid) {
				gid = int(f.cidGid[code])
			}
		case f.tipo == 1:
			gid = f.prog.glifoCID(code)
		case code >= 0 && code < 256:
			gid = f.gidProg[code]
		}
		if gid != 0 || !f.deAsia { // lo que no está en la fuente incrustada se dibuja con su .notdef (9.6.6.2)
			var w float64
			g.tr, w = f.prog.contorno(gid)
			if pide := f.ancho(code); f.deAsia && !f.cm.vertical && pide > 0 && pide < w { // no se ensancha: su CID ya tiene el que le toca
				g.tr = transformarTrazado(g.tr, Matriz{max(pide/w, 0.5), 0, 0, 1, 0, 0})
			}
		}
	} else if f.sf != nil {
		gid := 0
		sf, upem := f.sf, f.upem
		switch {
		case f.tipo == 1 && f.identGid:
			gid = code
		case f.tipo == 1 && f.cidGid != nil:
			if code < len(f.cidGid) {
				gid = int(f.cidGid[code])
			}
		case f.tipo == 1 && f.mismoGid && f.aUnic.runa(code) == 0:
			gid = code
		case f.tipo == 1:
			r := f.runaDe(code)
			if gid = f.sf.cmaps.runa(r); gid == 0 && r > 0x7F {
				// Lo que no tiene la sustituta (chino, coreano...), de una que lo tiene casi todo.
				if u := abrirSis("arialunicode"); u != nil {
					if g := u.sf.cmaps.runa(r); g != 0 {
						gid, sf, upem = g, u.sf, float64(u.sf.upem)
					}
				}
			}
		default:
			if code >= 0 && code < 256 {
				gid = f.gid[code]
			}
		}
		if f.tipo == 1 && !f.susti && (gid >= sf.ng || f.cidGid != nil && code >= len(f.cidGid)) {
			gid = 0 // 9.7.6.3: el CID que no tiene glifo sale con el del CID 0
			if len(f.cidGid) > 0 {
				gid = int(f.cidGid[0])
			}
		}
		if gid != 0 || !f.susti { // lo que no está en la incrustada se dibuja con su .notdef
			ex := 1 / upem // escala horizontal
			if f.susti && !f.de14 {
				w := f.anchos[code]
				if f.tipo == 1 {
					w = f.ancho(code)
				}
				if av := sf.avance(gid); av > 0 && w > 0 {
					ex *= recortar(w/1000/(av/upem), 0.5, 2)
				}
			}
			g.tr = sf.contorno(gid, ex, 1/upem)
		}
	}
	if n := len(g.tr.P); n >= 1<<12 && cap(g.tr.P) > n+n/4 {
		g.tr.Ops, g.tr.P = slices.Clone(g.tr.Ops), slices.Clone(g.tr.P)
	}
	// Se aplana una copia, que Aplanar se queda con su resultado.
	area := 0.0
	plano := Trazado{Ops: g.tr.Ops, P: g.tr.P}
	ps := plano.Aplanar(Identidad, 0.01)
	inv := orientarDisjuntos(ps) // los agujeros restan; las barras de un =, vayan como vayan, no
	for i, p := range ps {
		if a := areaDoble(p.P); inv != nil && inv[i] {
			area -= a
		} else {
			area += a
		}
	}
	g.caja = g.tr.Caja(Identidad)
	if math.Abs(area) > 0 {
		g.tinta = min(math.Abs(area/2), (g.caja.X1-g.caja.X0)*(g.caja.Y1-g.caja.Y0))
	}
	f.cuenta(g.tr)
	f.mu.Lock()
	f.glifos[code] = g
	f.mu.Unlock()
	return g
}

// ---------------------------------------------------------------- operadores

func (it *Interprete) operadorTexto(op string, ops []operando) {
	ts := &it.gs.Texto
	ta := &it.txt
	num := func(k int) []float64 {
		if !it.nums(ops, k) {
			return nil
		}
		r := make([]float64, k)
		for i := 0; i < k; i++ {
			r[i] = ops[len(ops)-k+i].n
		}
		return r
	}
	switch op {
	case "BT":
		ta.tm, ta.tlm = Identidad, Identidad
		ta.dentro = true
		ta.recorte, ta.mancha = nil, nil
	case "ET":
		ta.dentro = false
		if ta.mancha != nil {
			it.recortarConMancha(ta.mancha)
			ta.recorte, ta.mancha = nil, nil
		} else if ta.recorte != nil {
			// Recorte con el texto acumulado (modos 4-7).
			guard := it.tr
			it.tr = *ta.recorte
			gs := it.gs.CTM
			it.gs.CTM = Identidad
			it.recortar(false)
			it.gs.CTM = gs
			it.tr = guard
			ta.recorte = nil
		}
	case "Tc":
		if v := num(1); v != nil {
			ts.Tc = v[0]
		}
	case "Tw":
		if v := num(1); v != nil {
			ts.Tw = v[0]
		}
	case "Tz":
		if v := num(1); v != nil {
			ts.Tz = v[0] / 100
		}
	case "TL":
		if v := num(1); v != nil {
			ts.TL = v[0]
		}
	case "Ts":
		if v := num(1); v != nil {
			ts.Ts = v[0]
		}
	case "Tr":
		if v := num(1); v != nil && v[0] > -1 && v[0] < 8 { // los demás no son ninguno: sigue el que hubiera
			ts.Tr = int(v[0])
		}
	case "Tf":
		if len(ops) >= 2 && ops[len(ops)-2].t == tNombre {
			if u := &it.ultTf; u.f != nil && bytes.Equal(u.nombre, ops[len(ops)-2].s) {
				ts.Fuente = u.f
			} else {
				nombre := pdf.Name(ops[len(ops)-2].s)
				fo := it.doc.Dic(it.recursos["Font"])[nombre]
				ts.Fuente = it.c.fuente(it.doc, fo)
				u.nombre = append(u.nombre[:0], ops[len(ops)-2].s...)
				u.f = ts.Fuente
			}
			ts.Tam = ops[len(ops)-1].n
		}
	case "Td":
		if v := num(2); v != nil {
			ta.tlm = Matriz{1, 0, 0, 1, v[0], v[1]}.Mul(ta.tlm)
			ta.tm = ta.tlm
		}
	case "TD":
		if v := num(2); v != nil {
			ts.TL = -v[1]
			ta.tlm = Matriz{1, 0, 0, 1, v[0], v[1]}.Mul(ta.tlm)
			ta.tm = ta.tlm
		}
	case "Tm":
		if v := num(6); v != nil {
			ta.tlm = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
			ta.tm = ta.tlm
		}
	case "T*":
		ta.tlm = Matriz{1, 0, 0, 1, 0, -ts.TL}.Mul(ta.tlm)
		ta.tm = ta.tlm
	case "Tj":
		if len(ops) >= 1 && ops[len(ops)-1].t == tCadena {
			it.mostrar(ops[len(ops)-1].s)
		}
	case "'":
		ta.tlm = Matriz{1, 0, 0, 1, 0, -ts.TL}.Mul(ta.tlm)
		ta.tm = ta.tlm
		if len(ops) >= 1 && ops[len(ops)-1].t == tCadena {
			it.mostrar(ops[len(ops)-1].s)
		}
	case "\"":
		if len(ops) >= 3 {
			ts.Tw = ops[len(ops)-3].n
			ts.Tc = ops[len(ops)-2].n
		}
		ta.tlm = Matriz{1, 0, 0, 1, 0, -ts.TL}.Mul(ta.tlm)
		ta.tm = ta.tlm
		if len(ops) >= 1 && ops[len(ops)-1].t == tCadena {
			it.mostrar(ops[len(ops)-1].s)
		}
	case "TJ":
		if len(ops) >= 1 && ops[len(ops)-1].t == tObj {
			arr, _ := ops[len(ops)-1].o.(pdf.Array)
			for _, x := range arr {
				switch v := x.(type) {
				case pdf.String:
					it.mostrar(unsafe.Slice(unsafe.StringData(string(v)), len(v))) // sin copiar: mostrar solo lee
				case int, float64:
					f, _ := pdf.Num(v)
					it.ajustarTexto(f)
				}
			}
		} else if len(ops) >= 1 && ops[len(ops)-1].t == tLista {
			it.mostrarLista(ops[len(ops)-1].s)
		}
	}
}

// ajustarTexto: un número de TJ (milésimas del cuerpo, hacia atrás).
func (it *Interprete) ajustarTexto(f float64) {
	ts, ta := &it.gs.Texto, &it.txt
	if ts.Fuente != nil && ts.Fuente.cm != nil && ts.Fuente.cm.vertical {
		ta.tm = Matriz{1, 0, 0, 1, 0, -f / 1000 * ts.Tam}.Mul(ta.tm)
		return
	}
	ta.tm = Matriz{1, 0, 0, 1, -f / 1000 * ts.Tam * ts.Tz, 0}.Mul(ta.tm)
}

// mostrarLista hace TJ con el array tal cual está en el contenido (ver listaCruda).
func (it *Interprete) mostrarLista(b []byte) {
	for i := 1; i < len(b); {
		switch c := b[i]; {
		case c == '(':
			a := i + 1
			i = a + bytes.IndexByte(b[a:], ')')
			it.mostrar(b[a:i:i])
			i++
		case c == ']' || pdf.EsBlanco(c):
			i++
		default:
			var f float64
			f, i = leerNumeroRapido(b, i)
			it.ajustarTexto(f)
		}
	}
}

// mostrar dibuja una cadena con el estado de texto actual.
func (it *Interprete) mostrar(s []byte) {
	ts := &it.gs.Texto
	ta := &it.txt
	f := ts.Fuente
	if f == nil {
		f = it.c.fuente(it.doc, nil)
		ts.Fuente = f
	}
	tam := ts.Tam
	if f.tipo != 3 && (ts.Tr == 0 || ts.Tr == 3) && it.mostrarDiminuto(f, s) {
		return
	}
	// Códigos.
	var codes []int
	var espacios []bool // cuáles son el código 32 de un byte (el único al que se aplica Tw)
	vertical := false
	if f.cm != nil {
		vertical = f.cm.vertical
		for i := 0; i < len(s); {
			cid, n := f.codigo(s[i:])
			codes = append(codes, cid)
			espacios = append(espacios, n == 1 && s[i] == 32)
			i += max(n, 1)
		}
	} else {
		for _, c := range s {
			codes = append(codes, int(c))
		}
	}
	modo := ts.Tr
	it.heldState = nil
	invisible := modo == 3
	for k, code := range codes {
		w0 := f.ancho(code) / 1000
		if f.tipo == 3 {
			// Anchos de Type 3 ya pasados a milésimas.
		}
		var w1, vx, vy float64
		if vertical {
			w1, vx, vy = f.vertical(code)
		}
		if !invisible && (!it.soloEstado || (modo >= 4 && f.tipo != 3)) {
			if f.tipo == 3 {
				it.glifoT3(f, code, tam)
			} else {
				g := f.glifoDe(code)
				if !g.tr.Vacio() {
					m := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
					if vertical {
						m = Matriz{1, 0, 0, 1, -vx / 1000, -vy / 1000}.Mul(m)
					}
					if modo >= 4 {
						it.sumarAlRecorte(g, &m)
					}
					if it.apunte != nil || modo&3 == 1 || modo&3 == 2 || !fueraDe(&g.caja, &m, it.limite()) {
						it.pintarGlifo(g.tr, m, modo)
					}
				}
			}
		}
		// Avance.
		esp := ts.Tc
		if espacios == nil && code == 32 || espacios != nil && espacios[k] {
			esp += ts.Tw
		}
		if vertical {
			ta.tm = Matriz{1, 0, 0, 1, 0, w1/1000*tam + esp}.Mul(ta.tm)
			continue
		}
		ta.tm = Matriz{1, 0, 0, 1, (w0*tam + esp) * ts.Tz, 0}.Mul(ta.tm)
	}
}

// letraDiminuta: lo que hace falta de una letra para pintarla de una vez con sus vecinas, en ems.
type letraDiminuta struct {
	ancho, tinta float64
	caja         Rect
}

// hileraDiminuta: letras seguidas, en ems desde el principio de la cadena. y0 e y1 son sumas: cada letra cuenta según su tinta.
type hileraDiminuta struct {
	tinta, x0, x1, y0, y1 float64
}

// mostrarDiminuto es mostrar para letra tan pequeña que no se le ven las formas: las que van seguidas se pintan como una sola caja
// con su tinta media. Falso si no lo es (y entonces no ha hecho nada).
func (it *Interprete) mostrarDiminuto(f *Tipo, s []byte) bool {
	ts, ta := &it.gs.Texto, &it.txt
	tam := ts.Tam
	m := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
	esc := m.EscalaMax()
	if !(esc < 1.5) || f.cm != nil && f.cm.vertical {
		return false
	}
	visible := ts.Tr != 3 && esc > 0
	var tabla *[256]letraDiminuta
	if f.cm == nil {
		tabla = f.tablaSimple()
	}
	pixel := 1 / math.Hypot(m[0], m[1]) // en ems: un hueco menor no se ve
	var memoria [4]hileraDiminuta
	hs := memoria[:0]
	x, avance := 0.0, 0.0
	for i := 0; i < len(s); {
		var l *letraDiminuta
		esp := ts.Tc
		if tabla != nil {
			l = &tabla[s[i]]
			if s[i] == 32 {
				esp += ts.Tw
			}
			i++
		} else {
			cid, n := f.codigo(s[i:])
			v := f.letraDiminuta(cid)
			l = &v
			if n == 1 && s[i] == 32 {
				esp += ts.Tw
			}
			i += max(n, 1)
		}
		if visible && l.tinta > 0 {
			if max(l.caja.X1-l.caja.X0, l.caja.Y1-l.caja.Y0)*esc > 2 {
				return false // de cuerpo pequeño y dibujo grande
			}
			a, b := x+l.caja.X0, x+l.caja.X1
			if k := len(hs) - 1; k < 0 || a > hs[k].x1+pixel || b < hs[k].x0-pixel {
				hs = append(hs, hileraDiminuta{x0: a, x1: b})
			}
			h := &hs[len(hs)-1]
			h.x0, h.x1 = min(h.x0, a), max(h.x1, b)
			h.tinta += l.tinta
			h.y0 += l.tinta * l.caja.Y0
			h.y1 += l.tinta * l.caja.Y1
		}
		x += l.ancho + esp/tam
		avance += (l.ancho*tam + esp) * ts.Tz
	}
	ta.tm = Matriz{1, 0, 0, 1, avance, 0}.Mul(ta.tm)
	if !it.soloEstado {
		it.heldState = nil
		for i := range hs {
			it.pintarHilera(&hs[i], &m)
		}
	}
	return true
}

// pintarHilera pinta la caja de unas letras diminutas, que m lleva a píxeles.
func (it *Interprete) pintarHilera(h *hileraDiminuta, m *Matriz) {
	y0, y1 := h.y0/h.tinta, h.y1/h.tinta
	q := quadOf(Rect{h.x0, y0, h.x1, y1}, m)
	caja := quadBox(&q)
	if it.apunte != nil {
		it.apunte.nota(caja)
	}
	lim := it.limite()
	if caja.Pixeles().Interseca(lim).Vacio() {
		return
	}
	if it.holds(it.gs.AlfaR) {
		h, m := *h, *m
		it.hold(heldGlyph{quad: q, draw: func(p *Interprete) { p.pintarHilera(&h, &m) }})
		return
	}
	alfa := it.gs.AlfaR * float32(min(h.tinta/((h.x1-h.x0)*(y1-y0)), 1))
	if it.diminutoPintable(&it.gs.Relleno) && it.pintarDiminuto(q[:], &it.gs.Relleno, alfa) {
		return
	}
	l := it.lineas.Reiniciar()
	LineasRelleno([]Polilinea{{P: q[:]}}, l)
	it.rellenarLineas(l, lim, alfa)
}

// rellenarLineas pinta con el color de relleno lo que encierran unas líneas. Como los rellenos: con pintura lisa van a la cola y no
// obligan a pintar lo encolado.
func (it *Interprete) rellenarLineas(l *Lineas, lim IRect, alfa float32) {
	if col, rec, ok := it.pinturaEnCola(&it.gs.Relleno, cajaLineas(l).Interseca(lim), false); ok && it.dest.encolarLineas(l, lim, modoNoNulo, col, alfa, rec) {
		return
	}
	if cov := Rasterizar(l, lim, false); cov != nil {
		it.pintar(it.conRecorte(cov, false), &it.gs.Relleno, alfa)
	}
}

func (f *Tipo) letraDiminuta(code int) letraDiminuta {
	g := f.glifoDe(code)
	return letraDiminuta{f.ancho(code) / 1000, g.tinta, g.caja}
}

// tablaSimple: las letras de los 256 códigos de una fuente de un byte. Se hace una vez por fuente.
func (f *Tipo) tablaSimple() *[256]letraDiminuta {
	if t := f.tabla.Load(); t != nil {
		return t
	}
	t := new([256]letraDiminuta)
	for c := range t {
		t[c] = f.letraDiminuta(c)
	}
	f.tabla.CompareAndSwap(nil, t)
	return f.tabla.Load()
}

// tolGlifo: tolerancia de aplanado para un glifo que m lleva a píxeles. En letra pequeña la de siempre es más
// gruesa que los propios trazos y se los come (un arco fino queda en dos cuerdas que se pisan): una centésima
// del cuerpo.
func tolGlifo(m Matriz) float64 {
	return recortar(m.EscalaMax()*0.01, 0.01, tolAplanado)
}

// fueraDe dice si una letra de caja c, llevada al dispositivo por m, no puede tocar lim, lo que se está pintando. Al dibujar por
// bandas es lo que pasa con casi todas, y mirar la caja es mucho menos que mirar cada punto.
func fueraDe(c *Rect, m *Matriz, lim IRect) bool {
	x, y := m.Aplicar((c.X0+c.X1)/2, (c.Y0+c.Y1)/2)
	w, h := (c.X1-c.X0)/2, (c.Y1-c.Y0)/2
	dx, dy := math.Abs(m[0])*w+math.Abs(m[2])*h+1, math.Abs(m[1])*w+math.Abs(m[3])*h+1
	return x+dx < float64(lim.X0) || x-dx > float64(lim.X1) || y+dy < float64(lim.Y0) || y-dy > float64(lim.Y1)
}

func (it *Interprete) pintarGlifo(tr *Trazado, m Matriz, modo int) {
	lim := it.limite()
	if lim.Vacio() && it.apunte == nil && modo < 4 { // el recorte del texto lo aplica ET, quizá tras una Q
		return
	}
	caja := tr.Caja(m)
	if modo&3 == 1 || modo&3 == 2 { // el trazo sale de la letra: medio grosor, y más en las esquinas a inglete
		e := it.gs.Estilo.Ancho/2*it.gs.CTM.EscalaMax()*max(1, it.gs.Estilo.Inglete) + 1
		caja = Rect{caja.X0 - e, caja.Y0 - e, caja.X1 + e, caja.Y1 + e}
	}
	if it.apunte != nil {
		it.apunte.nota(caja)
		if lim.Vacio() && modo < 4 {
			return
		}
	}
	if caja.Pixeles().Interseca(lim).Vacio() {
		return
	}
	pinta := !it.soloEstado && !lim.Vacio()
	relleno := (modo == 0 || modo == 2 || modo == 4 || modo == 6) && pinta
	trazo := (modo == 1 || modo == 2 || modo == 5 || modo == 6) && pinta
	if !trazo {
		if relleno && it.holds(it.gs.AlfaR) {
			it.hold(heldGlyph{quad: quadOf(tr.Caja(Identidad), &m), tr: tr, m: m})
			relleno = false
		}
	} else if it.holds(it.gs.AlfaT) || relleno && it.holds(it.gs.AlfaR) {
		m := m // solo aquí hace falta en memoria aparte, y las letras son cientos de miles
		it.hold(heldGlyph{quad: quadOf(caja, &Identidad), draw: func(h *Interprete) { h.pintarGlifo(tr, m, modo&3) }})
		relleno, trazo = false, false
	}
	if trazo && relleno && it.trazoTransparente() && !it.dest.ko { // ahí ya lo quita el lienzo
		if r := caja.Pixeles().Interseca(lim); it.trazoEnGrupo(r) {
			it.gs.Mascara.entera().retener()
			it.knockedOut(r, func(h *Interprete) { h.pintarGlifo(tr, m, modo&3) })
			return
		}
		it.trazandoGlifo(tr, m, func() { it.hueco = it.coberturaTrazo() })
	}
	if relleno && it.hueco == nil {
		// Sin aplanarla aquí: lo hace cada núcleo al pintar.
		r := caja.Pixeles()
		r.X1++
		if col, rec, ok := it.pinturaEnCola(&it.gs.Relleno, r.Interseca(lim), false); ok && it.dest.encolarGlifo(tr, m, r, lim, col, it.gs.AlfaR, rec) {
			relleno = false
		}
	}
	if relleno {
		// En la memoria del intérprete, que ahora no usa nadie: un contenido puede tener cientos de miles de letras. El
		// trazado del glifo no se toca, que lo comparten varios hilos.
		l := it.lineas.Reiniciar()
		var ps []Polilinea
		ps, it.tr.bufP = tr.aplanarOps(tr.Ops, tr.P, m, tolGlifo(m), it.tr.bufOut[:0], it.tr.bufP[:0])
		it.tr.bufOut = ps
		LineasRelleno(ps, l)
		if it.hueco == nil {
			it.rellenarLineas(l, lim, it.gs.AlfaR)
		} else if cov := Rasterizar(l, lim, false); cov != nil {
			it.quitarHueco(cov)
			it.pintar(it.conRecorte(cov, false), &it.gs.Relleno, it.gs.AlfaR)
		}
	}
	it.hueco = nil
	if trazo {
		it.trazandoGlifo(tr, m, it.trazar)
	}
}

// trazandoGlifo hace f con el glifo como trazado actual, en espacio de usuario, que es donde está el ancho de línea.
func (it *Interprete) trazandoGlifo(tr *Trazado, m Matriz, f func()) {
	inv, ok := it.gs.CTM.Inversa()
	if !ok {
		return
	}
	actual, prefijo := it.tr, it.prefijo
	it.tr, it.prefijo = *transformarTrazado(tr, m.Mul(inv)), nil
	f()
	it.tr, it.prefijo = actual, prefijo
}

func transformarTrazado(t *Trazado, m Matriz) *Trazado {
	o := &Trazado{Ops: append([]uint8(nil), t.Ops...), P: make([]float64, len(t.P)), hay: t.hay}
	for k := 0; k+1 < len(t.P); k += 2 {
		o.P[k], o.P[k+1] = m.Aplicar(t.P[k], t.P[k+1])
	}
	return o
}

// glifoT3 ejecuta el procedimiento de un glifo Type 3.
func (it *Interprete) glifoT3(f *Tipo, code int, tam float64) {
	s := f.procs[code]
	if s == nil || !it.entrar(s) {
		return
	}
	defer it.salir()
	ts := &it.gs.Texto
	m := f.matriz.Mul(Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}).Mul(it.txt.tm).Mul(it.gs.CTM)
	b := it.c.contenido(it.doc, s)
	if tr := f.contornoT3(code, b); tr != nil && m.Finita() {
		if !tr.Vacio() {
			it.pintarGlifo(tr, m, 0)
		}
		return
	}
	if it.holds(min(it.gs.AlfaR, it.gs.AlfaT)) {
		if caja := it.paintedBox(f, code, b); !caja.Vacio() {
			tm := it.txt.tm
			it.hold(heldGlyph{quad: quadOf(caja, &m), objects: true, draw: func(h *Interprete) {
				h.txt.tm = tm
				h.glifoT3(f, code, tam)
			}})
			if it.apunte != nil {
				it.apunte.todo()
			}
			return
		}
		it.releaseGlyphs()
	}
	gs := it.gs
	gs.CTM = m
	rec := f.recT3
	if rec == nil {
		rec = it.inheritedResources()
	}
	// Sin recursos propios puede usar los de quien lo muestra, y no ser siempre lo mismo.
	medir := it.enBandas != nil && !sinSaltos && len(b) < umbralLexPar && m.Finita() && f.recT3 != nil
	if !medir && it.apunte != nil {
		it.apunte.todo()
	}
	k := claveT3{f, code, [4]float64{m[0], m[1], m[2], m[3]}, gs.Estilo.Ancho, gs.Estilo.Inglete}
	if medir {
		if c, ok := it.filasT3[k]; ok {
			y0, y1 := c.en(m[5])
			if it.apunte != nil {
				it.apunte.y0, it.apunte.y1 = min(it.apunte.y0, y0), max(it.apunte.y1, y1)
			}
			if int(y0) >= it.dest.R.Y1 || int(y1) <= it.dest.R.Y0 {
				if y0 <= y1 {
					it.pintarFondo() // de haberlo pintado, el fondo iría delante
				}
				return
			}
			medir = false
		}
	}
	h := it.subinterprete(it.dest, gs, rec)
	h.enGlifo, h.esGlifo, h.soloForma, h.soloAlfa = true, true, it.soloForma, it.soloAlfa
	if f.recT3 != nil {
		h.baseFija = &m // sus patrones van en el espacio del glifo
	}
	if !medir {
		h.Ejecutar(b)
		return
	}
	h.apunte = &apunteSaltos{tramo: -1, junto: -1, q: []abiertoSaltos{{k: filasDeGlifo, y0: filaMax, y1: filaMin}}}
	h.ejecutarSeguido(b)
	c := h.apunte.filasGlifo(m[5])
	if it.filasT3 == nil {
		it.filasT3 = map[claveT3]filasT3{}
	}
	it.filasT3[k] = c
	if it.apunte != nil {
		y0, y1 := c.en(m[5])
		it.apunte.y0, it.apunte.y1 = min(it.apunte.y0, y0), max(it.apunte.y1, y1)
	}
}

// ---------------------------------------------------------------- tablas

// winAnsi: código -> Unicode (CP1252).
var winAnsi = func() [256]uint16 {
	var t [256]uint16
	for i := 32; i < 127; i++ {
		t[i] = uint16(i)
	}
	for i := 160; i < 256; i++ {
		t[i] = uint16(i)
	}
	extra := map[int]uint16{128: 0x20AC, 130: 0x201A, 131: 0x0192, 132: 0x201E, 133: 0x2026, 134: 0x2020, 135: 0x2021,
		136: 0x02C6, 137: 0x2030, 138: 0x0160, 139: 0x2039, 140: 0x0152, 142: 0x017D, 145: 0x2018, 146: 0x2019,
		147: 0x201C, 148: 0x201D, 149: 0x2022, 150: 0x2013, 151: 0x2014, 152: 0x02DC, 153: 0x2122, 154: 0x0161,
		155: 0x203A, 156: 0x0153, 158: 0x017E, 159: 0x0178}
	for k, v := range extra {
		t[k] = v
	}
	return t
}()

var macRoman = func() [256]uint16 {
	var t [256]uint16
	for i := 32; i < 127; i++ {
		t[i] = uint16(i)
	}
	alto := []uint16{0xC4, 0xC5, 0xC7, 0xC9, 0xD1, 0xD6, 0xDC, 0xE1, 0xE0, 0xE2, 0xE4, 0xE3, 0xE5, 0xE7, 0xE9, 0xE8,
		0xEA, 0xEB, 0xED, 0xEC, 0xEE, 0xEF, 0xF1, 0xF3, 0xF2, 0xF4, 0xF6, 0xF5, 0xFA, 0xF9, 0xFB, 0xFC,
		0x2020, 0xB0, 0xA2, 0xA3, 0xA7, 0x2022, 0xB6, 0xDF, 0xAE, 0xA9, 0x2122, 0xB4, 0xA8, 0x2260, 0xC6, 0xD8,
		0x221E, 0xB1, 0x2264, 0x2265, 0xA5, 0xB5, 0x2202, 0x2211, 0x220F, 0x3C0, 0x222B, 0xAA, 0xBA, 0x3A9, 0xE6, 0xF8,
		0xBF, 0xA1, 0xAC, 0x221A, 0x192, 0x2248, 0x2206, 0xAB, 0xBB, 0x2026, 0xA0, 0xC0, 0xC3, 0xD5, 0x152, 0x153,
		0x2013, 0x2014, 0x201C, 0x201D, 0x2018, 0x2019, 0xF7, 0x25CA, 0xFF, 0x178, 0x2044, 0x20AC, 0x2039, 0x203A, 0xFB01, 0xFB02,
		0x2021, 0xB7, 0x201A, 0x201E, 0x2030, 0xC2, 0xCA, 0xC1, 0xCB, 0xC8, 0xCD, 0xCE, 0xCF, 0xCC, 0xD3, 0xD4,
		0xF8FF, 0xD2, 0xDA, 0xDB, 0xD9, 0x131, 0x2C6, 0x2DC, 0xAF, 0x2D8, 0x2D9, 0x2DA, 0xB8, 0x2DD, 0x2DB, 0x2C7}
	for i, v := range alto {
		t[128+i] = v
	}
	return t
}()

// Nombres de glifo frecuentes, para no buscarlos en la lista de Adobe, y tres que no están en ella.
var nombresGlifo = map[string]rune{
	"space": ' ', "exclam": '!', "quotedbl": '"', "numbersign": '#', "dollar": '$', "percent": '%',
	"ampersand": '&', "quotesingle": '\'', "parenleft": '(', "parenright": ')', "asterisk": '*', "plus": '+',
	"comma": ',', "hyphen": '-', "period": '.', "slash": '/', "zero": '0', "one": '1', "two": '2', "three": '3',
	"four": '4', "five": '5', "six": '6', "seven": '7', "eight": '8', "nine": '9', "colon": ':', "semicolon": ';',
	"less": '<', "equal": '=', "greater": '>', "question": '?', "at": '@', "bracketleft": '[', "backslash": '\\',
	"bracketright": ']', "asciicircum": '^', "underscore": '_', "grave": '`', "braceleft": '{', "bar": '|',
	"braceright": '}', "asciitilde": '~', "quoteleft": 0x2018, "quoteright": 0x2019, "quotedblleft": 0x201C,
	"quotedblright": 0x201D, "bullet": 0x2022, "endash": 0x2013, "emdash": 0x2014, "ellipsis": 0x2026,
	"fi": 0xFB01, "fl": 0xFB02, "Euro": 0x20AC, "trademark": 0x2122, "copyright": 0xA9, "registered": 0xAE,
	"degree": 0xB0, "aacute": 0xE1, "eacute": 0xE9, "iacute": 0xED, "oacute": 0xF3, "uacute": 0xFA, "ntilde": 0xF1,
	"Aacute": 0xC1, "Eacute": 0xC9, "Iacute": 0xCD, "Oacute": 0xD3, "Uacute": 0xDA, "Ntilde": 0xD1,
	"udieresis": 0xFC, "Udieresis": 0xDC, "ccedilla": 0xE7, "Ccedilla": 0xC7, "agrave": 0xE0, "egrave": 0xE8,
	"questiondown": 0xBF, "exclamdown": 0xA1, "ordfeminine": 0xAA, "ordmasculine": 0xBA, "minus": 0x2212,
	"periodcentered": 0xB7, "section": 0xA7, "paragraph": 0xB6, "dagger": 0x2020, "daggerdbl": 0x2021,
	"guillemotleft": 0xAB, "guillemotright": 0xBB, "nbspace": 0xA0, "germandbls": 0xDF, "multiply": 0xD7,
	"divide": 0xF7, "plusminus": 0xB1, "mu": 0xB5, "adieresis": 0xE4, "odieresis": 0xF6, "Adieresis": 0xC4,
	"Odieresis": 0xD6, "acircumflex": 0xE2, "ecircumflex": 0xEA, "ocircumflex": 0xF4, "edieresis": 0xEB,
	"idieresis": 0xEF, "atilde": 0xE3, "otilde": 0xF5, "aring": 0xE5, "Aring": 0xC5, "ae": 0xE6, "AE": 0xC6,
	"oslash": 0xF8, "Oslash": 0xD8, "cent": 0xA2, "sterling": 0xA3, "yen": 0xA5, "florin": 0x192,
	"allah": 0xFDF2, "riyal": 0xFDFC, "per": 0x214C,
}
