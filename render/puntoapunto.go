package render

import (
	"bytes"
	"math"
	"os"
	"strconv"
	"unsafe"

	"pugarte7pdf/pdf"
)

// Punto a punto. El color de la página se define en cada punto (ISO 32000, 11.2), y el de un píxel es la media de los
// de sus puntos. Los modos de fusión no son lineales, así que fundir medias no es hacer la media de lo fundido: medio
// píxel blanco y medio negro, en Difference con lo contrario, dan blanco; sus medias, negro. En un dibujo corriente solo
// se nota en algún borde. En uno hecho de cientos de copias de grupos fundidos unos dentro de otros, donde cada copia
// acaba siendo menor que un píxel, cambia el color de zonas enteras. Una página así se dibuja con hasta ladoPuntosMax²
// puntos por píxel, las copias se leen en el punto que toca, y solo se promedia al final.

const (
	ladoPuntosMax = 24
	ladoPuntosMin = 4         // con menos, no compensa
	maxPuntos     = 600 << 20 // los de una página, como mucho
	azulejoPuntos = 256       // de lado, los de cada trozo de página
	copiasPuntos  = 256       // copias de grupos fundidos que tiene que haber
	formasPuntos  = 64        // de estos formularios distintos como mucho
	nivelesPuntos = 4         // y niveles de unos dentro de otros
	puntosMascara = 4         // de lado, los que comparten valor de una máscara
	minCopiaPunto = 1024      // y se guarda al menos con estos
)

var ladoPuntosFijo, _ = strconv.Atoi(os.Getenv("GOPDF_PUNTOS")) // para comparar: 1, nunca

// veces: lo que se ejecuta al dibujar un contenido, contando lo que se repite.
type veces struct {
	formas  int // formularios
	grupos  int // de ellos, los que son grupos aislados
	niveles int // grupos aislados unos dentro de otros
}

// maxVeces: de más no se lleva la cuenta.
const maxVeces = 1 << 40

// repeticiones cuenta las veces que se dibuja cada formulario mirando solo los Do de los contenidos.
type repeticiones struct {
	c      *Caches
	d      *pdf.Doc
	hechas map[*pdf.Stream]veces
	pagina *veces // las del contenido de la página, si ya se han contado
	nidos  map[*pdf.Stream]int
}

func (r *repeticiones) contar(contenido []byte, recursos pdf.Dict) (t veces) {
	xs := r.d.Dic(recursos["XObject"])
	if len(xs) == 0 {
		return t
	}
	cadaDo(contenido, func(nombre []byte) {
		s := r.d.Str(xs[pdf.Name(nombre)])
		if s == nil || r.d.Nombre(s.Dict["Subtype"]) != "Form" {
			return
		}
		v := r.de(s, recursos)
		t.formas, t.grupos, t.niveles = min(t.formas+v.formas, maxVeces), min(t.grupos+v.grupos, maxVeces), max(t.niveles, v.niveles)
	})
	return t
}

// de cuenta s y lo que lleva dentro. recursos: los de quien lo llama, por si no tiene suyos.
func (r *repeticiones) de(s *pdf.Stream, recursos pdf.Dict) veces {
	v, ok := r.hechas[s]
	if ok {
		return v
	}
	r.hechas[s] = v // si se contiene a sí mismo, no cuenta
	if suyos := r.d.Dic(s.Dict["Resources"]); suyos != nil {
		recursos = suyos
	}
	if len(s.Raw) <= maxContenidoBandas {
		v = r.contar(r.c.contenido(r.d, s), recursos)
	}
	v.formas++
	if aislado, _ := r.d.Resolver(r.d.Dic(s.Dict["Group"])["I"]).(bool); aislado {
		v.grupos, v.niveles = v.grupos+1, v.niveles+1
	}
	r.hechas[s] = v
	return v
}

// nido da los lienzos que llega a haber a la vez, uno por cada grupo o máscara (o más), mientras se dibuja s.
func (r *repeticiones) nido(s *pdf.Stream, recursos pdf.Dict) int {
	n, ok := r.nidos[s]
	if ok {
		return n
	}
	d := r.d
	r.nidos[s] = 0 // si se contiene a sí mismo, no cuenta
	if suyos := d.Dic(s.Dict["Resources"]); suyos != nil {
		recursos = suyos
	}
	xs, es := d.Dic(recursos["XObject"]), d.Dic(recursos["ExtGState"])
	if len(xs)+len(es) > 0 && len(s.Raw) <= maxContenidoBandas {
		b := r.c.contenido(d, s)
		cadaNombre(b, "Do", func(nombre []byte) {
			if x := d.Str(xs[pdf.Name(nombre)]); x != nil && d.Nombre(x.Dict["Subtype"]) == "Form" {
				n = max(n, r.nido(x, recursos))
			}
		})
		cadaNombre(b, "gs", func(nombre []byte) {
			if g := d.Str(d.Dic(d.Dic(es[pdf.Name(nombre)])["SMask"])["G"]); g != nil {
				n = max(n, r.nido(g, recursos)+1)
			}
		})
	}
	if g := d.Dic(s.Dict["Group"]); d.Nombre(g["S"]) == "Transparency" {
		n++
		if k, _ := d.Resolver(g["K"]).(bool); k {
			n++
		}
		if r.c.usos(d, recursos)&usoFusion != 0 {
			n++
		}
	}
	r.nidos[s] = n
	return n
}

// lienzosDe es nido de un formulario que dibuja it.
func (it *Interprete) lienzosDe(s *pdf.Stream) int {
	c := it.c
	c.muVeces.Lock()
	defer c.muVeces.Unlock()
	return c.repeticiones(it.doc).nido(s, it.recursos)
}

// cadaDo llama a f con el nombre de cada « /Nombre Do » de un contenido, y cadaNombre, con el de los que tienen detrás ese operador.
func cadaDo(b []byte, f func(nombre []byte)) { cadaNombre(b, "Do", f) }

func cadaNombre(b []byte, op string, f func(nombre []byte)) {
	for i := 0; ; {
		j := bytes.Index(b[i:], []byte(op))
		if j < 0 {
			return
		}
		j += i
		if i = j + len(op); i < len(b) && !pdf.EsBlanco(b[i]) && !pdf.EsDelim(b[i]) {
			continue
		}
		for j > 0 && pdf.EsBlanco(b[j-1]) {
			j--
		}
		if k := bytes.LastIndexByte(b[max(0, j-128):j], '/'); k >= 0 {
			nombre := b[max(0, j-128)+k+1 : j]
			if n := bytes.IndexFunc(nombre, func(r rune) bool { return r < 256 && pdf.EsBlanco(byte(r)) }); n >= 0 {
				nombre = nombre[:n] // detrás había un comentario
			}
			f(nombre)
		}
	}
}

// vecesRaiz da las del contenido de la página o, si son más, las del formulario más de fuera de los que se están ejecutando (que puede
// venir de una anotación).
func (it *Interprete) vecesRaiz() veces {
	c := it.c
	c.muVeces.Lock()
	defer c.muVeces.Unlock()
	r := c.repeticiones(it.doc)
	if r.pagina == nil {
		r.pagina = new(veces)
		if p := c.pagina; p != nil && tamContenido(it.doc, p) <= maxContenidoBandas {
			b, _ := it.doc.Contenido(p)
			*r.pagina = r.contar(b, p.Recursos)
		}
	}
	v := *r.pagina
	if a := it.activos; a != nil {
		for a.padre != nil {
			a = a.padre
		}
		if o := r.de(a.s, nil); o.formas > v.formas {
			v = o
		}
	}
	return v
}

// repeticiones da las de esta página (con c.muVeces cogido).
func (c *Caches) repeticiones(d *pdf.Doc) *repeticiones {
	if c.veces == nil {
		c.veces = &repeticiones{c: c, d: d, hechas: map[*pdf.Stream]veces{}, nidos: map[*pdf.Stream]int{}}
	}
	return c.veces
}

// gruposFundidos dice si en esos recursos, o en los de sus formularios, hay algún grupo con otros fundidos dentro, y así
// hasta nivelesPuntos.
func (c *Caches) gruposFundidos(d *pdf.Doc, recursos pdf.Dict, mirados map[*pdf.Stream]bool) bool {
	for _, v := range d.Dic(recursos["XObject"]) {
		s := d.Str(v)
		if s == nil || mirados[s] || len(mirados) >= maxMirarNiveles || d.Nombre(s.Dict["Subtype"]) != "Form" {
			continue
		}
		mirados[s] = true
		suyos := d.Dic(s.Dict["Resources"])
		if d.Nombre(d.Dic(s.Dict["Group"])["S"]) == "Transparency" &&
			c.nivelesFundidos(d, suyos, nivelesPuntos, map[*pdf.Stream]int{}) >= nivelesPuntos || c.gruposFundidos(d, suyos, mirados) {
			return true
		}
	}
	return false
}

// puntosPorPixel da cuántos puntos de lado lleva cada píxel de la página; 1 si se dibuja como siempre.
func puntosPorPixel(d *pdf.Doc, recursos pdf.Dict, contenido func() []byte, pixeles int, c *Caches) int {
	if ladoPuntosFijo == 1 || !c.gruposFundidos(d, recursos, map[*pdf.Stream]bool{}) {
		return 1
	}
	r := c.repeticiones(d)
	v := r.contar(contenido(), recursos)
	r.pagina = &v
	if v.grupos < copiasPuntos || v.niveles < nivelesPuntos || len(r.hechas) > formasPuntos {
		return 1
	}
	k := min(ladoPuntosMax, int(math.Sqrt(maxPuntos/float64(pixeles))))
	if ladoPuntosFijo > 0 {
		k = ladoPuntosFijo
	}
	if k < ladoPuntosMin {
		return 1
	}
	return k
}

// dibujarPorPuntos dibuja así la página, por azulejos. Da nil si no es de esas.
func dibujarPorPuntos(d *pdf.Doc, p *pdf.Pagina, wpx, hpx int, m Matriz, borde [2]float64, recursos pdf.Dict, c *Caches) []byte {
	if t := tamContenido(d, p); t < 0 || t > maxContenidoBandas || wpx*hpx > maxPuntos/(ladoPuntosMin*ladoPuntosMin) {
		return nil
	}
	var contenido []byte
	k := puntosPorPixel(d, recursos, func() []byte { contenido, _ = d.Contenido(p); return contenido }, wpx*hpx, c)
	if k == 1 {
		return nil
	}
	mk := m.Mul(Matriz{float64(k), 0, 0, float64(k), 0, 0})
	bordek := [2]float64{borde[0] * float64(k), borde[1] * float64(k)}
	pagina := IRect{0, 0, wpx * k, hpx * k}
	ko := c.paginaExcluye(d, p, recursos)
	aislada := ko || c.paginaAislada(d, recursos)
	previas := new(copiasPrevias)
	nuevo := func(l *Lienzo) *Interprete {
		it := nuevoInterprete(d, l, mk, nil, recursos, c, pagina)
		it.borde, it.baseFija, it.puntos, it.gs.Estilo.fino, it.previas = bordek, &mk, k, float64(k), previas
		it.tomarMemoria()
		return it
	}
	// Las copias, antes: así ningún azulejo espera a que otro acabe una. De paso se ve hasta dónde hacen falta los puntos: lo
	// que va detrás se dibuja como siempre.
	prev := nuevo(&Lienzo{R: pagina, ko: ko})
	prev.soloEstado, prev.soloCopias = true, true
	prev.Ejecutar(contenido)
	prev.devolverMemoria()
	if previas.sobran.Load() {
		c.soltarCopias()
	}
	if previas.sobran.Load() || previas.n.Load() == 0 {
		return nil
	}
	l := &Lienzo{R: IRect{0, 0, wpx, hpx}, bordes: !sinBordes, ko: ko, P: tomarPix(4*wpx*hpx, false)}
	azulejo := azulejoPuntos / k
	nx, ny := (wpx+azulejo-1)/azulejo, (hpx+azulejo-1)/azulejo
	porAzulejos(nx*ny, 4*azulejo*azulejo*k*k, func(i int, buf []float32) {
		x0, y0 := i%nx*azulejo, i/nx*azulejo
		x1, y1 := min(x0+azulejo, wpx), min(y0+azulejo, hpx)
		a := &Lienzo{R: IRect{x0 * k, y0 * k, x1 * k, y1 * k}, serie: true, bordes: !sinBordes, ko: ko}
		a.P = buf[:4*a.R.W()*a.R.H()]
		clear(a.P)
		if !aislada {
			a.Llenar(1, 1, 1)
		}
		it := nuevo(a)
		it.covs = &covsBanda{}
		it.Ejecutar(contenido[:previas.fin])
		a.vaciarCola()
		it.soltarMarcos()
		it.devolverMemoria()
		w, peso := a.R.W(), 1/float32(k*k)
		for y := y0; y < y1; y++ {
			o := l.P[4*(y*wpx+x0):][:4*(x1-x0)]
			clear(o)
			for j := range k {
				sumarPuntos(o, a.P[4*((y-y0)*k+j)*w:][:4*w], k)
			}
			for x := range o {
				o[x] *= peso
			}
		}
	})
	it := nuevoInterprete(d, l, m, nil, recursos, c, l.R)
	it.tomarMemoria()
	it.borde, it.baseFija, it.colaParaQuienLlama = borde, &m, true
	it.soloEstado = true
	it.Ejecutar(contenido[:previas.fin])
	it.soloEstado = false
	it.Ejecutar(contenido[previas.fin:])
	if p.Dict["Annots"] != nil {
		if aislada {
			l.ponerPapel()
		}
		ia := nuevoInterprete(d, l, m, nil, recursos, c, l.R)
		ia.borde, ia.baseFija = borde, &m
		ia.anotaciones(p)
	}
	out := c.tomarSalida(3 * wpx * hpx)
	l.vaciarYConvertir(out)
	it.devolverMemoria()
	l.Liberar()
	return out
}

// grupoPorPuntos dibuja un grupo aislado leyendo, en cada punto, una copia hecha una vez por escala. Falso si no puede.
func (it *Interprete) grupoPorPuntos(s *pdf.Stream, ctm Matriz, lim IRect, recursos pdf.Dict, contenido *contenidoDec, caja []float64) bool {
	if len(caja) < 4 {
		return false
	}
	r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	escala, lado := ctm.EscalaMax(), max(r.X1-r.X0, r.Y1-r.Y0)
	inv, ok := ctm.Inversa()
	if !ok || !(escala > 0) || !(lado > 0) {
		return false
	}
	// Casi un punto de la copia por cada uno de los que se leen, o más, y nunca pocos: el color de una copia menor que un
	// punto es el de uno cualquiera de los suyos, y tiene que haber donde elegir.
	e := int(math.Ceil(2*math.Log2(max(escala, minCopiaPunto/lado)) - 0.3))
	sb := math.Pow(2, float64(e)/2)
	w, h := max(1, math.Ceil((r.X1-r.X0)*sb)), max(1, math.Ceil((r.Y1-r.Y0)*sb))
	k := grupoRemClave{s: s, escala: e, puntos: it.puntos, heredado: it.heredado(s)}
	if w*h > float64(maxPuntosCopia) || !it.compensa(k, int(w*h), r.Transformar(ctm)) {
		return false
	}
	can := Matriz{sb, 0, 0, -sb, -sb * r.X0, sb * r.Y1}
	hacer := func() *copiaPuntos { return it.hacerCopia(can, int(w), int(h), recursos, contenido, caja) }
	usar := func(g *copiaPuntos) { it.c.marcar(&g.usada) }
	var g *copiaPuntos
	if it.enCopia { // sin esperar a otro hilo: dos copias que se necesitasen la una a la otra no acabarían nunca
		g = copiaBandas(it, it.c.copias, k, hacer, usar)
	} else {
		g = unaVez(it.c, it.c.copias, k, hacer, usar)
	}
	if it.soloCopias {
		it.previas.n.Add(1)
		return true
	}
	zona := lim.Interseca(it.dest.R)
	if zona.Vacio() {
		return true
	}
	if it.dest.grab == nil && !it.dest.ko {
		it.dest.componerCopia(g, inv.Mul(can), it.gs.AlfaR, it.gs.Modo, it.filtroPuntos(), zona)
		return true
	}
	tmp := NuevoLienzo(zona)
	leerPuntos(tmp, g, inv.Mul(can))
	it.dest.ComponerLienzo(tmp, it.gs.AlfaR, it.gs.Modo, it.mascaraConRecorte(), zona)
	tmp.Liberar()
	return true
}

// sumarPuntos suma a cada píxel de d los k puntos siguientes de s.
func sumarPuntos(d, s []float32, k int) {
	if hayPuntosN {
		sumarPuntosN(&d[0], &s[0], len(d)/4, k)
		return
	}
	for i, v := range s {
		d[i/(4*k)*4+i%4] += v
	}
}

// componerPuntos compone src sobre c, cada punto con el de src en el que cae (m va de c a src).
func (c *Lienzo) componerPuntos(src *Lienzo, m Matriz, alfa float32, modo Fusion, filtro filtroPuntos, zona IRect) {
	c.componerFilas(filaPuntos{s: unsafe.Pointer(&src.P[0]), sw: src.R.W(), alfa: alfa, luz: pesosLuz}, src.R.H(), m, modo, filtro, zona)
}

// componerFilas compone sobre la zona de c los puntos de f, que tiene sh filas.
func (c *Lienzo) componerFilas(f filaPuntos, sh int, m Matriz, modo Fusion, filtro filtroPuntos, zona IRect) {
	c.vaciarCola()
	c.ultimo = nil
	if zona = filtro.en(zona); zona.Vacio() {
		return
	}
	borde := 0.0
	if f.octetos {
		borde = bordeCopia(f.mezcla)
	}
	componer := func(ya, yb int) {
		filas := filtro.filas()
		defer filas.soltar()
		for y := ya; y < yb; y++ {
			f := f
			mk, xa, xb := filas.fila(y)
			xa, xb, f.u, f.v, f.du, f.dv = tramoCopia(f.sw, sh, m, zona.X0, y, xa, xb, borde)
			if xa >= xb {
				continue
			}
			f.d, f.mk, f.n = &c.P[4*((y-c.R.Y0)*c.R.W()+zona.X0-c.R.X0+xa)], &mk[xa], xb-xa
			f.componer(modo)
		}
	}
	if c.serie {
		componer(zona.Y0, zona.Y1) // los demás hilos ya tienen su azulejo
	} else {
		paralelo(zona.Y0, zona.Y1, zona.W()*zona.H(), componer)
	}
}

var pesosLuz = [4]float32{0.3, 0.59, 0.11, 0}

// filaPuntos: n píxeles seguidos de d sobre los que se componen los de s en (u, v), (u+du, v+dv)…, en coma fija de 32
// bits, con la opacidad alfa por la de mk. Los campos, en el orden que espera el ensamblador.
// tramoCopia dice qué puntos de una fila, de xa a xb contados desde x0, caen dentro de una copia de sw×sh (m va de la fila a la
// copia), y dónde cae el primero y cuánto se avanza con cada uno, con 32 bits de fracción. borde: lo que hay que sumar a las
// coordenadas por el borde de una copiaPuntos (ver bordeCopia).
func tramoCopia(sw, sh int, m Matriz, x0, y, xa, xb int, borde float64) (_, _ int, u, v, du, dv int64) {
	const uno = 1 << 32
	u0, v0 := m.Aplicar(float64(x0)+0.5, float64(y)+0.5)
	if borde > 0 {
		u0, v0, sw, sh = u0+borde, v0+borde, sw-1, sh-1
	}
	xa, xb = tramoDentro(u0, m[0], 0, float64(sw), xa, xb)
	xa, xb = tramoDentro(v0, m[1], 0, float64(sh), xa, xb)
	du, dv = int64(m[0]*uno), int64(m[1]*uno)
	u, v = int64(u0*uno)+int64(xa)*du, int64(v0*uno)+int64(xa)*dv
	// En coma fija, los extremos pueden caer una milésima fuera.
	fuera := func(u, v int64) bool { return u < 0 || v < 0 || u>>32 >= int64(sw) || v>>32 >= int64(sh) }
	for xa < xb && fuera(u, v) {
		xa, u, v = xa+1, u+du, v+dv
	}
	for xa < xb && fuera(u+int64(xb-xa-1)*du, v+int64(xb-xa-1)*dv) {
		xb--
	}
	return xa, xb, u, v, du, dv
}

type filaPuntos struct {
	d            *float32
	s            unsafe.Pointer
	mk           *float32
	n            int
	u, v, du, dv int64
	sw           int // píxeles por fila de s
	alfa         float32
	luz          [4]float32 // lo que pesa cada canal en la luminosidad
	mezcla       int64      // y cómo se leen los puntos, si s son los de una copiaPuntos (ver entre)
	octetos      bool
}

func (f *filaPuntos) componer(modo Fusion) {
	if hayPuntosN && f.octetos {
		switch modo {
		case FNormal:
			copiaNormalN(f)
			return
		case FMultiply:
			copiaMultiplyN(f)
			return
		case FScreen:
			copiaScreenN(f)
			return
		case FDifference:
			copiaDifferenceN(f)
			return
		case FLuminosity: // de cuatro en cuatro
			n := f.n &^ 3
			if n > 0 {
				g := *f
				g.n = n
				copiaLuminosityN(&g)
			}
			if n == f.n {
				return
			}
			f.d, f.mk = (*float32)(unsafe.Add(unsafe.Pointer(f.d), 16*n)), (*float32)(unsafe.Add(unsafe.Pointer(f.mk), 4*n))
			f.u, f.v, f.n = f.u+int64(n)*f.du, f.v+int64(n)*f.dv, f.n-n
		}
	} else if hayPuntosN {
		switch modo {
		case FNormal:
			puntosNormalN(f)
			return
		case FMultiply:
			puntosMultiplyN(f)
			return
		case FScreen:
			puntosScreenN(f)
			return
		case FDifference:
			puntosDifferenceN(f)
			return
		case FLuminosity:
			puntosLuminosityN(f)
			return
		}
	}
	f.componerGo(modo)
}

func (f *filaPuntos) componerGo(modo Fusion) {
	dst, mk := unsafe.Slice(f.d, 4*f.n), unsafe.Slice(f.mk, f.n)
	u, v := f.u, f.v
	for x := range f.n {
		var p [4]float32
		if f.octetos {
			p = entre(f.s, f.sw, u, v, f.mezcla)
		} else {
			p = *(*[4]float32)(unsafe.Add(f.s, 16*(int(v>>32)*f.sw+int(u>>32))))
		}
		u, v = u+f.du, v+f.dv
		sobrePunto((*[4]float32)(dst[4*x:]), p, f.alfa*mk[x], modo)
	}
}

// sobrePunto compone s, con la opacidad por k, sobre d. Los dos colores están ya multiplicados por la opacidad, y así no hace
// falta dividir: as·ab·B(cb, cs) sale directo.
func sobrePunto(d *[4]float32, s [4]float32, k float32, modo Fusion) {
	as := s[3] * k
	if as <= 0 {
		return
	}
	r, g, b, ab := s[0]*k, s[1]*k, s[2]*k, d[3]
	q := 1 - as
	switch modo {
	case FNormal:
		d[0], d[1], d[2] = d[0]*q+r, d[1]*q+g, d[2]*q+b
	case FMultiply:
		p := 1 - ab
		d[0], d[1], d[2] = d[0]*(q+r)+r*p, d[1]*(q+g)+g*p, d[2]*(q+b)+b*p
	case FScreen:
		d[0], d[1], d[2] = d[0]+r-d[0]*r, d[1]+g-d[1]*g, d[2]+b-d[2]*b
	case FDifference:
		d[0], d[1], d[2] = d[0]+r-2*min(d[0]*as, r*ab), d[1]+g-2*min(d[1]*as, g*ab), d[2]+b-2*min(d[2]*as, b*ab)
	case FLuminosity:
		// setLum, todo por as·ab.
		t, p, l := as*ab, 1-ab, lum([3]float32{r, g, b})*ab
		x := [3]float32{d[0] * as, d[1] * as, d[2] * as}
		e := l - lum(x)
		x[0], x[1], x[2] = x[0]+e, x[1]+e, x[2]+e
		if n := min(x[0], x[1], x[2]); n < 0 {
			f := l / (l - n)
			x[0], x[1], x[2] = l+(x[0]-l)*f, l+(x[1]-l)*f, l+(x[2]-l)*f
		}
		if n := max(x[0], x[1], x[2]); n > t && n > l {
			f := (t - l) / (n - l)
			x[0], x[1], x[2] = l+(x[0]-l)*f, l+(x[1]-l)*f, l+(x[2]-l)*f
		}
		d[0], d[1], d[2] = d[0]*q+r*p+x[0], d[1]*q+g*p+x[1], d[2]*q+b*p+x[2]
	default:
		if ab > 0 {
			i, j := 1/ab, 1/s[3]
			l := fundir([3]float32{d[0] * i, d[1] * i, d[2] * i}, [3]float32{s[0] * j, s[1] * j, s[2] * j}, modo)
			p, t := 1-ab, as*ab
			d[0], d[1], d[2] = d[0]*q+r*p+l[0]*t, d[1]*q+g*p+l[1]*t, d[2]*q+b*p+l[2]*t
		} else {
			d[0], d[1], d[2] = r, g, b
		}
	}
	d[3] = ab*q + as
}

// ampliar repite f×f veces cada valor de c.
func (c *Cobertura) ampliar(f int, r IRect) *Cobertura {
	w, n := r.W(), c.R.W()
	o := &Cobertura{R: r, A: make([]float32, w*r.H())}
	for y := 0; y < r.H(); y += f {
		fila := o.A[y*w:][:w]
		for x, v := range c.A[y/f*n:][:n] {
			q := fila[x*f:][:f]
			for i := range q {
				q[i] = v
			}
		}
		for j := 1; j < f; j++ {
			copy(o.A[(y+j)*w:][:w], fila)
		}
	}
	return o
}
