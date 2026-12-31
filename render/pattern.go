package render

import (
	"cmp"
	"hash/maphash"
	"maps"
	"math"
	"slices"
	"sync"

	"pugarte7pdf/pdf"
)

// Patron es un /Pattern leído de los recursos, con la matriz base del contenido que lo usa.
type Patron struct {
	Tipo     int
	St       *pdf.Stream
	Dict     pdf.Dict
	M        Matriz // patrón -> espacio por defecto del contenido padre
	Base     Matriz // espacio por defecto del padre -> dispositivo
	Recursos pdf.Dict
	Sh       *Sombreado
	inicio   *inicioContenido // el del padre
}

// inicioContenido: el estado con el que empieza un contenido, que es también con el que empiezan las celdas de sus patrones
// (8.7.3.1).
type inicioContenido struct {
	gs     Estado
	una    sync.Once
	huella uint64 // 0 si es como el de una página
}

var semillaInicio = maphash.MakeSeed()

func (i *inicioContenido) resumen(it *Interprete) uint64 {
	if i == nil {
		return 0
	}
	i.una.Do(func() {
		suyo, pagina := i.gs, estadoInicial(Identidad, nil)
		suyo.Estilo.fino, pagina.Estilo.fino = 0, 0 // cada celda pone el suyo (ver finoCelda)
		if h := it.estadoHeredado(&suyo); h != it.estadoHeredado(&pagina) {
			i.huella = maphash.Comparable(semillaInicio, h) | 1
		}
	})
	return i.huella
}

func (it *Interprete) patron(nombre pdf.Name) *Patron {
	d := it.doc
	o := d.Dic(it.recursos["Pattern"])[nombre]
	if o == nil {
		return nil
	}
	st := d.Str(o)
	dic := d.Dic(o)
	if dic == nil {
		return nil
	}
	p := &Patron{St: st, Dict: dic, M: matrizDe(d, dic), Base: it.base(), inicio: it.inicio}
	p.Tipo, _ = pdf.Int(d.Resolver(dic["PatternType"]))
	p.Recursos = d.Dic(dic["Resources"])
	if p.Recursos == nil {
		p.Recursos = pdf.Dict{}
	}
	if p.Tipo == 2 {
		p.Sh = it.leerSombreado(dic["Shading"])
		if p.Sh == nil {
			return nil
		}
	} else if st == nil {
		return nil
	}
	return p
}

// teselas cacheadas: un patrón dibujado una vez a la escala del dispositivo.
type teselaClave struct {
	s          *pdf.Stream
	a, b, c, d int64
	r, g, bb   int32
	fino       float64    // ver finoFuera
	exacta     Matriz     // ver claveExacta
	color      [3]float32 // lo mismo
	forma      bool       // dibujada con soloForma, y no es lo mismo
	borde      int8       // no es la celda, sino la tira de uno de sus bordes (ver borderStrip)
	inicio     uint64     // ver inicioContenido
}

type tesela struct {
	usada
	w, h  int
	px    []float32 // RGBA premultiplicado
	paso  int       // de la filtrada: a cuántos texeles está cada uno del siguiente (ver filtrar)
	media [4]float32
	// sobre: la misma celda sobre negro y sobre blanco, si se funde con la página (ver blendcell.go). desigual: y no basta.
	sobre    [2]*tesela
	desigual bool

	mu   sync.Mutex
	alin map[claveAlineada]*teselaAlineada

	unaFina sync.Once
	fina    *tesela // filtrada (ver filtrar)
}

// fuentePatron devuelve la fuente de color de un patrón para pintar dentro de r, o nil si hay que dibujarlo directamente.
func (it *Interprete) fuentePatron(p *Patron, col *Color, r IRect) Fuente {
	D := p.M.Mul(p.Base)
	if !D.Finita() {
		return nil
	}
	if p.Tipo == 2 {
		sh := p.Sh
		var f Fuente
		switch sh.Tipo {
		case 1, 2, 3:
			f = it.fuenteSombreado(sh, D)
		default:
			if l := it.mallaEnLienzo(sh, D, it.limite()); l != nil {
				f = &fuenteLienzo{l: l}
			}
		}
		if inv, ok := D.Inversa(); ok && f != nil && len(sh.Caja) >= 4 {
			f = &fuenteRecortada{f: f, inv: inv, x0: min(sh.Caja[0], sh.Caja[2]), y0: min(sh.Caja[1], sh.Caja[3]),
				x1: max(sh.Caja[0], sh.Caja[2]), y1: max(sh.Caja[1], sh.Caja[3])}
		}
		if n := sh.Esp.N(); n > 0 && len(sh.Fondo) >= n {
			// /Background: el color de lo que el sombreado no cubre, también fuera de su /BBox (11.6.7; solo cuando se usa como patrón).
			r, g, b := sh.Esp.RGB(sh.Fondo[:n])
			f = &fuenteConFondo{f: f, r: r, g: g, b: b}
		}
		return f
	}
	d := it.doc
	caja := cajaDe(d, p.Dict)
	xs, _ := d.Num(p.Dict["XStep"])
	ys, _ := d.Num(p.Dict["YStep"])
	if len(caja) < 4 || xs == 0 || ys == 0 {
		return nil
	}
	xs, ys = math.Abs(xs), math.Abs(ys)
	bx0, by0 := min(caja[0], caja[2]), min(caja[1], caja[3])
	// Tamaño de la celda en el dispositivo.
	sx := math.Hypot(D[0], D[1]) * xs
	sy := math.Hypot(D[2], D[3]) * ys
	if celdaEnorme(sx, sy) {
		return nil // demasiado grande: se dibuja celda a celda
	}
	t := it.teselaPatron(p, col, bx0, by0, xs, ys, sx, sy)
	if t == nil {
		return nil
	}
	f := it.fuenteCelda(t, D, bx0, by0, xs, ys, sx, sy, r)
	if t.sobre[0] == nil || f == nil {
		return f
	}
	b := &blendSource{Fuente: f, uneven: t.desigual, w: sx, h: sy}
	for i, t := range t.sobre {
		b.over[i] = it.fuenteCelda(t, D, bx0, by0, xs, ys, sx, sy, r)
	}
	return b
}

// fuenteCelda repite la celda t.
func (it *Interprete) fuenteCelda(t *tesela, D Matriz, bx0, by0, xs, ys, sx, sy float64, r IRect) Fuente {
	if (sx < 1) != (sy < 1) {
		// Más estrecha que un píxel por un lado solo: en ese eje la tesela lleva ya su media (ver aplastar), así que da igual
		// cuántas celdas se cuenten como una.
		if sx < 1 {
			xs *= math.Ceil(1 / sx)
		} else {
			ys *= math.Ceil(1 / sy)
		}
	} else if sx < 1 {
		// Celdas menores que un píxel: el color medio.
		m := t.media
		if m[3] <= 0 {
			return &fuenteVacia{}
		}
		return &fuenteMedia{r: m[0] / m[3], g: m[1] / m[3], b: m[2] / m[3], a: m[3]}
	}
	inv, ok := D.Inversa()
	if !ok {
		return nil
	}
	f := &fuenteTesela{t: t, inv: inv, bx0: bx0, by0: by0, xs: xs, ys: ys}
	f.alinear()
	if l := math.Sqrt(math.Abs(inv.Det()) / (xs * ys) * float64(t.w) * float64(t.h)); f.al == nil && l > 1.5 {
		f.n = muestrasTesela(l)
		if r.W()*r.H() > t.w*t.h/16 || it.enBandas != nil { // r es lo de la banda, y todas tienen que hacer lo mismo
			f.filtrada = f.filtrar()
			f.columnas(r.X0, r.X1)
		}
	}
	return f
}

// fuenteRecortada deja otra fuente en la /BBox de su sombreado.
type fuenteRecortada struct {
	f              Fuente
	inv            Matriz
	x0, y0, x1, y1 float64
}

func (f *fuenteRecortada) Fila(y, x0, x1 int, out []float32) {
	f.f.Fila(y, x0, x1, out)
	for x := x0; x < x1; x++ {
		if u, v := f.inv.Aplicar(float64(x)+0.5, float64(y)+0.5); u < f.x0 || u > f.x1 || v < f.y0 || v > f.y1 {
			clear(out[4*(x-x0) : 4*(x-x0)+4])
		}
	}
}

// fuenteConFondo pone un color opaco detrás de otra fuente (que puede ser nil).
type fuenteConFondo struct {
	f       Fuente
	r, g, b float32
}

func (f *fuenteConFondo) Fila(y, x0, x1 int, out []float32) {
	if f.f != nil {
		f.f.Fila(y, x0, x1, out)
	}
	for i := 0; i+3 < len(out); i += 4 {
		o := out[i : i+4 : i+4]
		var a float32
		if f.f != nil {
			a = o[3]
		}
		if a <= 0 {
			o[0], o[1], o[2] = f.r, f.g, f.b
		} else if a < 1 {
			o[0], o[1], o[2] = o[0]*a+f.r*(1-a), o[1]*a+f.g*(1-a), o[2]*a+f.b*(1-a)
		}
		o[3] = 1
	}
}

type fuenteVacia struct{}

func (fuenteVacia) Fila(y, x0, x1 int, out []float32) {
	for i := 3; i < len(out); i += 4 {
		out[i] = 0
	}
}

type fuenteMedia struct{ r, g, b, a float32 }

func (f *fuenteMedia) Fila(y, x0, x1 int, out []float32) {
	for i := 0; i < len(out); i += 4 {
		out[i], out[i+1], out[i+2], out[i+3] = f.r, f.g, f.b, f.a
	}
}

// maxCopiasCelda: celdas que se dibujan como mucho para hacer una, cuando la /BBox se sale mucho de su paso.
const maxCopiasCelda = 1 << 11

// celdasCerca: las ocho celdas de [a, b) más cercanas a la que tiene el origen, o las que haya.
func celdasCerca(a, b, origen float64) (float64, float64) {
	o := min(max(math.Round(origen), a), b-1)
	a = max(a, min(o-4, b-8))
	return a, min(b, a+8)
}

// claveTesela da la clave de la celda de p, y su /PaintType.
func (it *Interprete) claveTesela(p *Patron, col *Color) (teselaClave, int) {
	D := p.M.Mul(p.Base)
	k := teselaClave{s: p.St, a: cuantizar(D[0]), b: cuantizar(D[1]), c: cuantizar(D[2]), d: cuantizar(D[3]), fino: it.finoFuera(p, D), exacta: it.claveExacta(Matriz{D[0], D[1], D[2], D[3]}), inicio: p.inicio.resumen(it)}
	k.forma = it.soloForma && it.c.usos(it.doc, p.Recursos)&(usoOpacidad|usoFusion) != 0
	pt, _ := pdf.Int(it.doc.Resolver(p.Dict["PaintType"]))
	if pt == 2 {
		k.r, k.g, k.bb = int32(col.r*1e4), int32(col.g*1e4), int32(col.b*1e4)
		if it.enBandas != nil {
			k.color = [3]float32{col.r, col.g, col.b}
		}
	}
	return k, pt
}

// teselaPatron dibuja (o recupera) una celda del patrón.
func (it *Interprete) teselaPatron(p *Patron, col *Color, bx0, by0, xs, ys, sx, sy float64) *tesela {
	k, pt := it.claveTesela(p, col)
	it.c.mu.Lock()
	t, ok := it.c.teselas[k]
	if ok {
		it.c.marcar(&t.usada)
	}
	it.c.mu.Unlock()
	if ok {
		return t
	}
	if !it.entrar(p.St) {
		return nil
	}
	defer it.salir()
	return copiaBandas(it, it.c.teselas, k, func() *tesela {
		return it.dibujarTesela(p, col, pt, bx0, by0, xs, ys, sx, sy)
	}, func(t *tesela) { it.c.marcar(&t.usada) })
}

// celda da el intérprete que dibuja en dest, con la matriz ctm, una celda de p.
func (it *Interprete) celda(p *Patron, col *Color, pt int, dest *Lienzo, ctm Matriz, rec *Recorte) *Interprete {
	gs := estadoInicial(ctm, rec)
	if p.inicio != nil {
		gs = p.inicio.gs
		gs.CTM, gs.Rec, gs.recPropio, gs.recCortado = ctm, rec, false, false
		gs.AlfaR, gs.AlfaT, gs.Modo, gs.Mascara = 1, 1, FNormal, nil // la celda es un grupo (11.6.7)
		gs.transfer = nil                                            // se aplica a lo que se pinta con ella
		gs.Estilo.Guiones = append([]float64(nil), gs.Estilo.Guiones...)
	}
	gs.Estilo.fino = it.finoCelda(p, ctm)
	if pt == 2 {
		gs.Relleno = Color{Esp: esRGB{}, C: []float64{float64(col.r), float64(col.g), float64(col.b)}}
		gs.Relleno.actualizar()
		gs.Trazo = gs.Relleno
	}
	h := it.subinterprete(dest, gs, p.Recursos)
	h.baseFija = &ctm
	h.colorFijo = pt == 2 // y si pone colores, los pone aunque pinte un glifo que solo da la forma
	return h
}

// inTile brings the patterns that a cell of p has as its first colours, whose place is on the page, to the tile where T takes p. Every copy
// shows them as the one at the origin.
func (h *Interprete) inTile(p *Patron, T Matriz) {
	inv, ok := p.M.Mul(p.Base).Inversa()
	for _, c := range [2]*Color{&h.gs.Relleno, &h.gs.Trazo} {
		if ok && c.Patron != nil {
			q := *c.Patron
			q.Base = q.Base.Mul(inv).Mul(T)
			c.Patron = &q
		}
	}
}

// finoCelda: lo que mide una línea de ancho 0 en una celda dibujada con ctm. En una tesela, tantos texeles como un píxel.
func (it *Interprete) finoCelda(p *Patron, ctm Matriz) float64 {
	D := p.M.Mul(p.Base)
	f := it.finoFuera(p, D)
	if k := math.Sqrt(math.Abs(ctm.Det() / D.Det())); k < 1<<20 {
		f *= k
	}
	return f
}

// finoFuera es finoCelda en el espacio donde se usa el patrón. Lo que ya tapa la celda entera no hace falta que mida más: así la
// tesela de una que está dentro de muchas otras vale a cualquier profundidad.
func (it *Interprete) finoFuera(p *Patron, D Matriz) float64 {
	f := max(it.gs.Estilo.fino, 1)
	if f == 1 {
		return f
	}
	if c := numsHasta(it.doc, p.Dict["BBox"], 4); len(c) == 4 {
		lados := math.Abs(c[2]-c[0])*math.Hypot(D[0], D[1]) + math.Abs(c[3]-c[1])*math.Hypot(D[2], D[3])
		// Una potencia de dos, para que el redondeo de D no la cambie.
		if m := math.Exp2(math.Ceil(math.Log2(2*lados) - 1e-6)); f > m {
			f = m
		}
	}
	return f
}

// medidaTesela da el tamaño de la tesela de una celda de sx x sy píxeles y la matriz que lleva el patrón a ella.
func medidaTesela(D Matriz, bx0, by0, xs, ys, sx, sy float64) (w, h int, T Matriz) {
	f := escalaTesela(sx, sy, rejillaEntera(D, sx, sy))
	const minimo = 8
	w, h = max(int(math.Ceil(sx*f)), minimo), max(int(math.Ceil(sy*f)), minimo)
	if n := max(w, h); n > 1<<14 { // muy larga: a lo largo, los texeles que quepan
		m := max(int(math.Ceil(4*min(sx, sy))), minimo)
		n = min(n, texelesTesela/4/m)
		if w, h = n, m; sx < sy {
			w, h = m, n
		}
	}
	return w, h, Matriz{float64(w) / xs, 0, 0, float64(h) / ys, -bx0 * float64(w) / xs, -by0 * float64(h) / ys}
}

func (it *Interprete) dibujarTesela(p *Patron, col *Color, pt int, bx0, by0, xs, ys, sx, sy float64) *tesela {
	w, h, T := medidaTesela(p.M.Mul(p.Base), bx0, by0, xs, ys, sx, sy)
	caja := cajaDe(it.doc, p.Dict)
	contenido := it.c.contenido(it.doc, p.St)
	// Copias desplazadas por si la caja se sale de la celda.
	cb := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	i0, i1, j0, j1 := cb.copias(Rect{bx0, by0, bx0 + xs, by0 + ys}, xs, ys)
	if (i1-i0)*(j1-j0) > 64 {
		// Una caja mucho mayor que el paso: solo cuenta lo que se pinta en ella.
		cb = it.cajaPintada(p, col, pt, cb)
		i0, i1, j0, j1 = cb.copias(Rect{bx0, by0, bx0 + xs, by0 + ys}, xs, ys)
	}
	if n := (i1 - i0) * (j1 - j0); !(n <= 64 || n <= maxCopiasCelda && it.spare(int64(n)*int64(len(contenido)+64))) {
		// Y si aún son muchas, las más cercanas al origen del patrón.
		i0, i1 = celdasCerca(i0, i1, bx0/xs)
		j0, j1 = celdasCerca(j0, j1, by0/ys)
	}
	t := it.variantes(p, w, h, func(l *Lienzo) {
		for i := i0; i < i1; i++ {
			for j := j0; j < j1; j++ {
				h := it.celda(p, col, pt, l, Matriz{1, 0, 0, 1, i * xs, j * ys}.Mul(T), nil)
				h.inTile(p, T)
				h.enCopia, h.soloAlfa, h.velado = true, false, false // vale para otros usos
				h.recortarCaja(caja)
				if !h.limite().Vacio() {
					h.Ejecutar(contenido)
				}
			}
		}
	})
	for _, t := range [3]*tesela{t, t.sobre[0], t.sobre[1]} {
		if t != nil {
			t.promediar(sx, sy)
		}
	}
	return t
}

// copias: las celdas [i0, i1) x [j0, j1), de paso xs x ys, cuya caja, que en la primera es c, toca r.
func (c Rect) copias(r Rect, xs, ys float64) (i0, i1, j0, j1 float64) {
	return math.Floor((r.X0 - c.X1) / xs), math.Ceil((r.X1 - c.X0) / xs), math.Floor((r.Y0 - c.Y1) / ys), math.Ceil((r.Y1 - c.Y0) / ys)
}

// cajaPintada estrecha caja, la de una celda de p, a lo que se pinta en ella: la dibuja en pequeño y mira dónde hay algo.
func (it *Interprete) cajaPintada(p *Patron, col *Color, pt int, caja Rect) Rect {
	const lado = 512
	contenido := it.c.contenido(it.doc, p.St)
	for range 3 { // cada vez se ve mejor
		ancho, alto := caja.X1-caja.X0, caja.Y1-caja.Y0
		if !(ancho > 0 && alto > 0) || !it.spare(int64(len(contenido))) {
			break
		}
		k := lado / max(ancho, alto)
		l := it.cellCanvas(IRect{0, 0, int(math.Ceil(ancho * k)), int(math.Ceil(alto * k))})
		T := Matriz{k, 0, 0, k, -caja.X0 * k, -caja.Y0 * k}
		h := it.celda(p, col, pt, l, T, nil)
		h.inTile(p, T)
		h.enCopia, h.soloAlfa, h.velado = true, false, false
		h.recortarCaja([]float64{caja.X0, caja.Y0, caja.X1, caja.Y1})
		h.Ejecutar(contenido)
		l.finish()
		r := IRect{l.R.X1, l.R.Y1, -1, -1}
		for i := 3; i < len(l.P); i += 4 {
			if l.P[i] > 0 {
				x, y := i/4%l.R.X1, i/4/l.R.X1
				r = IRect{min(r.X0, x), min(r.Y0, y), max(r.X1, x+1), max(r.Y1, y+1)}
			}
		}
		l.Liberar()
		if r.Vacio() { // nada, o demasiado fino para verlo
			break
		}
		// Con un píxel de más, que es lo que puede fallar.
		c := Rect{float64(r.X0-1)/k + caja.X0, float64(r.Y0-1)/k + caja.Y0, float64(r.X1+1)/k + caja.X0, float64(r.Y1+1)/k + caja.Y0}
		c = Rect{max(c.X0, caja.X0), max(c.Y0, caja.Y0), min(c.X1, caja.X1), min(c.Y1, caja.Y1)}
		mucho := (c.X1-c.X0)*(c.Y1-c.Y0) > ancho*alto/2
		if caja = c; mucho {
			break
		}
	}
	return caja
}

// variantes da la celda de w x h texeles que pinta dibujar y, si se funde con la página, también sobre negro y sobre blanco.
func (it *Interprete) variantes(p *Patron, w, h int, dibujar func(l *Lienzo)) *tesela {
	hacer := func(preparar func(l *Lienzo)) *tesela {
		l := it.cellCanvas(IRect{0, 0, w, h})
		if preparar != nil {
			l.directo(l.R, preparar)
		}
		dibujar(l)
		l.finish()
		return &tesela{w: w, h: h, px: l.P}
	}
	t := hacer(nil)
	if usos := it.c.usos(it.doc, p.Recursos); usos&usoFusion != 0 && !it.soloForma {
		for i := range t.sobre {
			v := float32(i)
			t.sobre[i] = hacer(func(l *Lienzo) { l.Llenar(v, v, v) })
		}
		t.desigual = usos&usoDesigual != 0
	}
	return t
}

// promediar deja en la tesela lo que se usa de una celda que mide menos de un píxel (ver fuenteCelda).
func (t *tesela) promediar(sx, sy float64) {
	if (sx < 1) != (sy < 1) {
		t.aplastar(sx < 1)
	} else if sx < 1 {
		var s [4]float64
		for i := 0; i < len(t.px); i += 4 {
			for c := range s {
				s[c] += float64(t.px[i+c])
			}
		}
		for c := range s {
			t.media[c] = float32(s[c] / float64(t.w*t.h))
		}
	}
}

// aplastar pone en cada texel la media de su fila, o la de su columna.
func (t *tesela) aplastar(filas bool) {
	n, m, paso, otro := t.h, t.w, 4, 4*t.w
	if !filas {
		n, m, paso, otro = t.w, t.h, 4*t.w, 4
	}
	for i := range n {
		var s [4]float64
		for j := range m {
			for c, v := range t.px[i*otro+j*paso:][:4] {
				s[c] += float64(v)
			}
		}
		for j := range m {
			for c := range s {
				t.px[i*otro+j*paso+c] = float32(s[c] / float64(m))
			}
		}
	}
}

// mejorDirecto: las celdas del patrón son grandes, no caen sobre los píxeles (la tesela habría que remuestrearla, y
// con tantos píxeles no cabe dibujarla con más detalle) y la zona r a pintar no es mucho menor que una. Entonces se
// dibujan en su sitio, como las enormes: salen nítidas y son pocas.
func (it *Interprete) mejorDirecto(p *Patron, r IRect) bool {
	if p.Tipo != 1 || it.directas == nil {
		return false
	}
	D := p.M.Mul(p.Base)
	sx, sy := it.medidaCelda(p, D)
	if !celdaDirecta(D, sx, sy) {
		return false
	}
	celdas := float64(r.W()) * float64(r.H()) / (sx * sy)
	if it.enBandas != nil {
		// r es lo que cae en la banda, y todas tienen que decidir lo mismo: por las celdas que caben en la página. Si
		// una llega al cupo, la página entera.
		if it.enBandas.pixeles/(sx*sy)+1 > maxDirectas {
			return false
		}
		if it.directas[p.St]+celdas+1 > maxDirectas {
			it.salirDeBandas()
		}
	} else if celdas < 0.25 || it.directas[p.St]+celdas+1 > maxDirectas {
		return false
	}
	it.directas[p.St] += celdas + 1
	return true
}

// medidaCelda: los píxeles que mide una celda de p, que D lleva al dispositivo.
func (it *Interprete) medidaCelda(p *Patron, D Matriz) (sx, sy float64) {
	xs, _ := it.doc.Num(p.Dict["XStep"])
	ys, _ := it.doc.Num(p.Dict["YStep"])
	return math.Hypot(D[0], D[1]) * math.Abs(xs), math.Hypot(D[2], D[3]) * math.Abs(ys)
}

// celdaDirecta: las celdas de sx x sy píxeles salen mejor dibujadas en su sitio.
func celdaDirecta(D Matriz, sx, sy float64) bool {
	return sx*sy > maxEnTesela && !rejillaEntera(D, sx, sy) && !celdaFina(sx, sy)
}

// celdaEnorme: no cabe en una tesela.
func celdaEnorme(sx, sy float64) bool {
	return (sx > 2048 || sy > 2048 || sx*sy > 1<<21) && !celdaFina(sx, sy)
}

// celdaFina: las celdas de sx x sy píxeles son tan estrechas que, recortadas una a una en su sitio, perderían parte de lo que pintan.
func celdaFina(sx, sy float64) bool { return min(sx, sy) < 3 && max(sx, sy) < 1<<15 }

// maxDirectas: celdas de un patrón que se dibujan en su sitio por página. Pasado el cupo se usa la tesela, que se
// dibuja una vez: así un patrón pintado mil veces, o patrones dentro de patrones, no multiplican el trabajo.
const maxDirectas = 24

// texelesTesela: lo que ocupa como mucho una tesela dibujada con más de dos texeles por píxel.
const texelesTesela = 1 << 20

// maxEnSuSitio: celdas que se dibujan una a una de una vez.
const maxEnSuSitio = 1 << 12

// maxEnTesela: píxeles de la celda más grande que cabe en una tesela con mucho detalle.
const maxEnTesela = 1 << 15

// rejillaEntera: la celda no está girada y mide un número entero de píxeles.
func rejillaEntera(D Matriz, sx, sy float64) bool {
	entero := func(v float64) bool { return math.Abs(v-math.Round(v)) < 1e-6*v }
	return D[1] == 0 && D[2] == 0 && entero(sx) && entero(sy)
}

// escalaTesela: texeles por píxel con que se dibuja una celda de sx x sy píxeles. Hasta ocho, mientras no pase de
// texelesTesela: con dos queda borrosa si hay que remuestrearla, y aunque la rejilla caiga justo sobre los píxeles (ver
// alinear) lo que se funde dentro de la celda se funde ya promediado. Las grandes, con dos o con uno.
//
// Si la rejilla no cae sobre los píxeles, siete en vez de ocho: hay que filtrarla (ver filtrar), que cuesta como la cuarta
// potencia, y no se nota.
func escalaTesela(sx, sy float64, entera bool) float64 {
	switch {
	case sx*sy*64 <= texelesTesela && !entera:
		return 7
	case sx*sy*64 <= texelesTesela:
		return 8
	case sx*sy*16 <= texelesTesela:
		return 4
	}
	if sx*sy*4 > 1<<21 {
		return 1
	}
	return 2
}

type fuenteTesela struct {
	t        *tesela
	inv      Matriz
	bx0, by0 float64
	xs, ys   float64

	// Rejilla alineada (ver alinear): cada píxel es un elemento de al, ya mezclado.
	al       *teselaAlineada
	ai0, aj0 int // elemento de al del píxel (0, 0)
	ajPaso   int // +1 o -1: sentido de las filas de al al bajar una fila de píxeles

	// Rejilla sin alinear: muestras por eje de cada píxel, y la tesela ya filtrada con ellas (ver filaFina).
	n        int
	filtrada *tesela

	// Si la celda no está girada, los texeles y los pesos de cada columna desde colX0 valen para todas las filas (ver
	// filaRecta).
	colX0    int
	colDesde []int32
	colPesos [][4]float32
}

// teselaAlineada guarda, para una tesela dibujada a doble resolución, la media de cada bloque de 2x2
// texeles (con la paridad y el sentido vertical dados), ya en el formato de salida de Fila: es lo que
// dan las cuatro submuestras bilineales cuando caen justo en los centros de los texeles.
type teselaAlineada struct {
	w, h int
	px   []float32
}

type claveAlineada struct{ pi, pj, dir int }

// alinear mira si la rejilla de la tesela cae exactamente sobre los píxeles: sin giro, con dos texeles
// por píxel en cada eje y las submuestras en los centros de los texeles. Entonces la fila es una copia.
func (f *fuenteTesela) alinear() {
	t := f.t
	if t.w%2 != 0 || t.h%2 != 0 {
		return
	}
	W, H := float64(t.w), float64(t.h)
	m := f.inv
	// Texel (sin el desplazamiento de medio texel) en función del píxel: tu = a*x + b*y + c, tv = d*x + e*y + g.
	a, b, c := m[0]/f.xs*W, m[2]/f.xs*W, (m[4]-f.bx0)/f.xs*W
	d, e, g := m[1]/f.ys*H, m[3]/f.ys*H, (m[5]-f.by0)/f.ys*H
	const tol = 1e-7 // en texeles por píxel: menos de 1e-3 texeles de deriva en 10^4 píxeles
	if math.Abs(a-2) > tol || math.Abs(b) > tol || math.Abs(d) > tol || math.Abs(math.Abs(e)-2) > tol {
		return
	}
	// La submuestra (x+0.25, y+0.25) cae en el texel tu-0.5 = 2x + c, que tiene que ser entero.
	ci, gi := math.Round(c), 0.0
	dir := 1
	if e < 0 {
		dir = -1
		gi = math.Round(g - 1) // tv-0.5 = -2y - 1 + g en la submuestra de arriba
	} else {
		gi = math.Round(g)
	}
	if math.Abs(c-ci) > 1e-4 || (dir > 0 && math.Abs(g-gi) > 1e-4) || (dir < 0 && math.Abs(g-1-gi) > 1e-4) {
		return
	}
	if math.Abs(ci) > 1<<40 || math.Abs(gi) > 1<<40 {
		return
	}
	I0, J0 := modEntero(int64(ci), t.w), modEntero(int64(gi), t.h)
	f.al = t.alineada(claveAlineada{I0 & 1, J0 & 1, dir})
	f.ai0, f.aj0, f.ajPaso = I0>>1, J0>>1, dir
}

func modEntero(v int64, n int) int {
	r := int(v % int64(n))
	if r < 0 {
		r += n
	}
	return r
}

// alineada devuelve (y guarda) la tabla de bloques de 2x2 de la tesela con esa paridad y sentido.
func (t *tesela) alineada(k claveAlineada) *teselaAlineada {
	t.mu.Lock()
	defer t.mu.Unlock()
	if a, ok := t.alin[k]; ok {
		return a
	}
	w, h := t.w/2, t.h/2
	a := &teselaAlineada{w: w, h: h, px: make([]float32, 4*w*h)}
	for jj := 0; jj < h; jj++ {
		// Fila de texeles de las submuestras de arriba (y+0.25) y de abajo (y+0.75).
		j0 := 2*jj + k.pj
		j1 := j0 + k.dir
		j0, j1 = modEntero(int64(j0), t.h), modEntero(int64(j1), t.h)
		for ii := 0; ii < w; ii++ {
			i0 := 2*ii + k.pi
			i1 := (i0 + 1) % t.w
			i0 %= t.w
			// El mismo orden de sumas que Fila: (i0,j0), (i1,j0), (i0,j1), (i1,j1).
			var acc [4]float32
			for _, q := range [4][2]int{{i0, j0}, {i1, j0}, {i0, j1}, {i1, j1}} {
				p := t.px[4*(q[1]*t.w+q[0]):]
				acc[0] += p[0]
				acc[1] += p[1]
				acc[2] += p[2]
				acc[3] += p[3]
			}
			o := a.px[4*(jj*w+ii) : 4*(jj*w+ii)+4]
			al := acc[3] / 4
			if al <= 1e-6 {
				continue // o[3] = 0
			}
			o[0], o[1], o[2], o[3] = acc[0]/acc[3], acc[1]/acc[3], acc[2]/acc[3], min(al, 1)
		}
	}
	if t.alin == nil {
		t.alin = map[claveAlineada]*teselaAlineada{}
	}
	t.alin[k] = a
	return a
}

func (f *fuenteTesela) Fila(y, x0, x1 int, out []float32) {
	if a := f.al; a != nil {
		jj := modEntero(int64(f.aj0)+int64(f.ajPaso)*int64(y), a.h)
		fila := a.px[4*jj*a.w : 4*(jj+1)*a.w]
		ii := modEntero(int64(f.ai0)+int64(x0), a.w)
		o := out[:4*(x1-x0)]
		for len(o) > 0 {
			n := copy(o, fila[4*ii:])
			o = o[n:]
			ii = 0
		}
		return
	}
	t := f.t
	W, H := float64(t.w), float64(t.h)
	tw, th := t.w, t.h
	px := t.px
	// La transformación es afín: la posición en celdas de cada submuestra avanza de forma constante a lo
	// largo de la fila.
	m := f.inv
	dfu, dfv := m[0]/f.xs, m[1]/f.ys
	if f.n > 0 {
		f.filaFina(y, x0, x1, out)
		return
	}
	// Con más de dos texeles por píxel hacen falta más muestras para promediarlos todos.
	sub := subMuestras[:]
	if math.Hypot(m[0]/f.xs*W, m[1]/f.ys*H) > 2.5 || math.Hypot(m[2]/f.xs*W, m[3]/f.ys*H) > 2.5 {
		sub = subMuestras16[:]
	}
	nSub := float32(len(sub))
	var fu0, fv0 [16]float64
	for k, of := range sub {
		u, v := m.Aplicar(float64(x0)+of[0], float64(y)+of[1])
		fu0[k] = (u - f.bx0) / f.xs
		fv0[k] = (v - f.by0) / f.ys
	}
	n := x1 - x0
	out = out[:4*n]
	clear(out)
	// Si la fila sigue muchos píxeles dentro de una celda sin tocar su borde, esos van de una vez.
	du, dv := dfu*W, dfv*H
	largos := math.Abs(dfu) < 1.0/8 && math.Abs(dfv) < 1.0/8
	const margen = 1e-6 // el redondeo no puede sacarlos de la celda
	for k := range sub {
		for x := 0; x < n; x++ {
			dx := float64(x)
			fu := fu0[k] + dx*dfu
			fv := fv0[k] + dx*dfv
			tu := (fu-math.Floor(fu))*W - 0.5
			tv := (fv-math.Floor(fv))*H - 0.5
			if largos && tu >= margen && tv >= margen && tu < W-1-margen && tv < H-1-margen {
				u0, v0 := (fu0[k]-math.Floor(fu))*W-0.5, (fv0[k]-math.Floor(fv))*H-0.5
				_, xb := tramoDentro(u0, du, margen, W-1-margen, x, n)
				if _, xb = tramoDentro(v0, dv, margen, H-1-margen, x, xb); xb-x >= 3 {
					bilineal(out[4*x:4*xb], px, tw, u0, v0, du, dv, x, 1)
					x = xb - 1
					continue
				}
			}
			i0 := int(math.Floor(tu))
			j0 := int(math.Floor(tv))
			ax := float32(tu - float64(i0))
			ay := float32(tv - float64(j0))
			i1, j1 := i0+1, j0+1
			if i0 < 0 {
				i0 += tw
			}
			if j0 < 0 {
				j0 += th
			}
			if i1 >= tw {
				i1 -= tw
			}
			if j1 >= th {
				j1 -= th
			}
			p00 := px[4*(j0*tw+i0) : 4*(j0*tw+i0)+4 : 4*(j0*tw+i0)+4]
			p10 := px[4*(j0*tw+i1) : 4*(j0*tw+i1)+4 : 4*(j0*tw+i1)+4]
			p01 := px[4*(j1*tw+i0) : 4*(j1*tw+i0)+4 : 4*(j1*tw+i0)+4]
			p11 := px[4*(j1*tw+i1) : 4*(j1*tw+i1)+4 : 4*(j1*tw+i1)+4]
			w00 := (1 - ax) * (1 - ay)
			w10 := ax * (1 - ay)
			w01 := (1 - ax) * ay
			w11 := ax * ay
			acc := out[4*x : 4*x+4 : 4*x+4]
			acc[0] += p00[0]*w00 + p10[0]*w10 + p01[0]*w01 + p11[0]*w11
			acc[1] += p00[1]*w00 + p10[1]*w10 + p01[1]*w01 + p11[1]*w11
			acc[2] += p00[2]*w00 + p10[2]*w10 + p01[2]*w01 + p11[2]*w11
			acc[3] += p00[3]*w00 + p10[3]*w10 + p01[3]*w01 + p11[3]*w11
		}
	}
	for x := range n {
		o := out[4*x : 4*x+4 : 4*x+4]
		a := o[3] / nSub
		if a <= 1e-6 {
			o[3] = 0
			continue
		}
		o[0], o[1], o[2], o[3] = o[0]/o[3], o[1]/o[3], o[2]/o[3], min(a, 1)
	}
}

// muestrasTesela: por eje, para los texeles que abarca un píxel. Tienen que ser los mismos: así, si la celda cae justo
// sobre los píxeles, cada muestra da en el centro de un texel y no se emborrona nada; y si está girada cuentan todos.
func muestrasTesela(l float64) int { return min(max(int(math.Round(l)), 2), 8) }

// muestraTesela suma en s la media de n x n muestras interpoladas desde (u, v), en texeles, con pasos (du, dv) y (eu, ev).
func (t *tesela) muestraTesela(u, v, du, dv, eu, ev float64, n int) (s [4]float32) {
	tw, th, px := t.w, t.h, t.px
	for j := range n {
		su, sv := u+float64(j)*eu, v+float64(j)*ev
		for range n {
			fu, fv := math.Floor(su), math.Floor(sv)
			ax, ay := float32(su-fu), float32(sv-fv)
			a, b := int(fu), int(fv)
			for a < 0 {
				a += tw
			}
			for a >= tw {
				a -= tw
			}
			for b < 0 {
				b += th
			}
			for b >= th {
				b -= th
			}
			a1, b1 := a+1, b+1
			if a1 == tw {
				a1 = 0
			}
			if b1 == th {
				b1 = 0
			}
			p, q := px[4*b*tw:][:4*tw], px[4*b1*tw:][:4*tw]
			p0, p1, q0, q1 := p[4*a:][:4], p[4*a1:][:4], q[4*a:][:4], q[4*a1:][:4]
			w11 := ax * ay
			w10, w01 := ax-w11, ay-w11
			w00 := 1 - ax - w01
			s[0] += p0[0]*w00 + p1[0]*w10 + q0[0]*w01 + q1[0]*w11
			s[1] += p0[1]*w00 + p1[1]*w10 + q0[1]*w01 + q1[1]*w11
			s[2] += p0[2]*w00 + p1[2]*w10 + q0[2]*w01 + q1[2]*w11
			s[3] += p0[3]*w00 + p1[3]*w10 + q0[3]*w01 + q1[3]*w11
			su += du
			sv += dv
		}
	}
	inv := 1 / float32(n*n)
	for k := range s {
		s[k] *= inv
	}
	return s
}

// columnas prepara filaRecta para las columnas [x0, x1).
func (f *fuenteTesela) columnas(x0, x1 int) {
	m, t := f.inv, f.filtrada
	if !hayCubicaN || m[1] != 0 || m[2] != 0 || x1 <= x0 || 4*(x1-x0) < t.w || t.w < 4 || t.h < 4 {
		return
	}
	medio := 0.5
	if f.n%2 == 0 {
		medio = 1
	}
	f.colX0, f.colDesde, f.colPesos = x0, make([]int32, x1-x0), make([][4]float32, x1-x0)
	for i := range f.colDesde {
		u, _ := m.Aplicar(float64(x0+i)+0.5, 0)
		u = (u - f.bx0) / f.xs
		u = (u-math.Floor(u))*float64(t.w) - medio
		fu := math.Floor(u)
		f.colPesos[i] = cubica(float32(u - fu))
		f.colDesde[i] = int32(16 * modEntero(int64(fu)-1, t.w))
	}
}

var poolLinea sync.Pool // *[]float32: filas mezcladas (ver filaRecta)

// filaRecta es filaFina con la tesela filtrada y sin girar: todos los píxeles de la fila mezclan las mismas cuatro filas
// de texeles con los mismos pesos, así que se mezclan antes y a cada uno le quedan cuatro texeles en vez de dieciséis.
func (f *fuenteTesela) filaRecta(y, x0, x1 int, medio float64, out []float32) bool {
	t := f.filtrada
	i, n := x0-f.colX0, x1-x0
	if f.colDesde == nil || i < 0 || x1-f.colX0 > len(f.colDesde) || 4*n < t.w {
		return false
	}
	_, v := f.inv.Aplicar(0, float64(y)+0.5)
	v = (v - f.by0) / f.ys
	v = (v-math.Floor(v))*float64(t.h) - medio
	fv := math.Floor(v)
	cv := cubica(float32(v - fv))
	var filas [4][]float32
	for j := range filas {
		filas[j] = t.px[4*t.w*modEntero(int64(fv)-1+int64(j), t.h):][:4*t.w]
	}
	b, _ := poolLinea.Get().(*[]float32)
	if b == nil || cap(*b) < 4*(t.w+3) {
		b = new([]float32)
		*b = make([]float32, 4*(t.w+3))
	}
	l := (*b)[:4*(t.w+3)]
	mezclarFilasN(&l[0], &filas[0][0], &filas[1][0], &filas[2][0], &filas[3][0], &cv, t.w)
	copy(l[4*t.w:], l[:12]) // la celda se repite
	out = out[:4*n]
	filaCubicaN(&out[0], &l[0], &f.colDesde[i], &f.colPesos[i], n, 1e-6)
	poolLinea.Put(b)
	return true
}

// filaFina es Fila para una rejilla que no cae sobre los píxeles. Si f.filtrada, con una sola muestra de la tesela ya
// filtrada (ver filtrar).
func (f *fuenteTesela) filaFina(y, x0, x1 int, out []float32) {
	t, m, n := f.t, f.inv, f.n
	W, H := float64(t.w), float64(t.h)
	du, dv := m[0]/f.xs*W/float64(n), m[1]/f.ys*H/float64(n)
	eu, ev := m[2]/f.xs*W/float64(n), m[3]/f.ys*H/float64(n)
	c, medio := 0.5/float64(n), 0.5
	if f.filtrada != nil {
		if n%2 == 0 {
			medio = 1
		}
		t, n, c = f.filtrada, 1, 0.5
		if f.filaRecta(y, x0, x1, medio, out) {
			return
		}
	}
	out = out[:4*(x1-x0)]
	for x := x0; x < x1; x++ {
		u, v := m.Aplicar(float64(x)+c, float64(y)+c)
		u, v = (u-f.bx0)/f.xs, (v-f.by0)/f.ys
		u, v = (u-math.Floor(u))*W-medio, (v-math.Floor(v))*H-medio
		var s [4]float32
		if f.filtrada != nil {
			s = t.muestraCubica(u, v)
		} else {
			s = t.muestraTesela(u, v, du, dv, eu, ev, n)
		}
		o := out[4*(x-x0):][:4]
		if a := s[3]; a > 1e-6 {
			o[0], o[1], o[2], o[3] = s[0]/a, s[1]/a, s[2]/a, min(a, 1)
		} else {
			o[3] = 0
		}
	}
}

// filtrar da la tesela con la media de las muestras de un píxel centrado en cada texel o, si n es par, en su esquina: es
// donde caen los centros de los píxeles cuando la rejilla coincide, y ahí no hay que interpolar. Son las mismas para todos
// los píxeles, así que sale a cuenta si se van a pintar más píxeles que texeles tiene.
func (f *fuenteTesela) filtrar() *tesela {
	t, m, n := f.t, f.inv, f.n
	t.unaFina.Do(func() {
		W, H := float64(t.w), float64(t.h)
		du, dv := m[0]/f.xs*W/float64(n), m[1]/f.ys*H/float64(n)
		eu, ev := m[2]/f.xs*W/float64(n), m[3]/f.ys*H/float64(n)
		c := float64(n-1) / 2
		medio := 0.0
		if n%2 == 0 {
			medio = 0.5
		}
		// La tesela lleva un margen que la repite, para no mirar los bordes en cada muestra.
		mg := int(math.Ceil(c*max(math.Abs(du)+math.Abs(eu), math.Abs(dv)+math.Abs(ev)))) + 3
		aw := t.w + 2*mg
		// Todas las muestras, interpoladas, son una sola suma con pesos de los texeles de alrededor.
		pesos := map[[2]int]float32{}
		for k := range n * n {
			ki, kj := float64(k%n)-c, float64(k/n)-c
			u, v := medio+ki*du+kj*eu, medio+ki*dv+kj*ev
			fu, fv := math.Floor(u), math.Floor(v)
			i, j, x, y := int(fu), int(fv), float32(u-fu), float32(v-fv)
			q := 1 / float32(n*n)
			pesos[[2]int{j, i}] += (1 - x) * (1 - y) * q
			pesos[[2]int{j, i + 1}] += x * (1 - y) * q
			pesos[[2]int{j + 1, i}] += (1 - x) * y * q
			pesos[[2]int{j + 1, i + 1}] += x * y * q
		}
		// Interpolar entre dos texeles, a una fracción q de uno, emborrona como una varianza de q(1-q) texeles². Las
		// muestras son las mismas en todos: se quita de una vez, restando esa parte de la segunda derivada.
		var bu, bv float64
		for k := range n * n {
			ki, kj := float64(k%n)-c, float64(k/n)-c
			u, v := medio+ki*du+kj*eu, medio+ki*dv+kj*ev
			u, v = u-math.Floor(u), v-math.Floor(v)
			bu, bv = bu+u*(1-u), bv+v*(1-v)
		}
		if ku, kv := float32(bu/float64(2*n*n)), float32(bv/float64(2*n*n)); ku >= 1e-4 || kv >= 1e-4 {
			sin := pesos
			pesos = make(map[[2]int]float32, 2*len(sin))
			// En orden: el redondeo de las sumas no puede depender del de un mapa.
			for _, p := range slices.SortedFunc(maps.Keys(sin), func(a, b [2]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1]) }) {
				q := sin[p]
				pesos[p] += q * (1 + 2*ku + 2*kv)
				pesos[[2]int{p[0], p[1] - 1}] -= q * ku
				pesos[[2]int{p[0], p[1] + 1}] -= q * ku
				pesos[[2]int{p[0] - 1, p[1]}] -= q * kv
				pesos[[2]int{p[0] + 1, p[1]}] -= q * kv
			}
		}
		tomas := make([]toma, 0, len(pesos))
		for p, q := range pesos {
			if q != 0 {
				tomas = append(tomas, toma{16 * (p[0]*aw + p[1]), q})
			}
		}
		// Siempre en el mismo orden: el redondeo no puede depender del de un mapa.
		slices.SortFunc(tomas, func(a, b toma) int { return a.dist - b.dist })
		r := &tesela{w: t.w, h: t.h, px: make([]float32, len(t.px))}
		paralelo(0, t.h, t.w*t.h*len(tomas)/8, func(ya, yb int) {
			// Por trozos que quepan en la caché, cada uno con sus filas de alrededor.
			trozo := max(2*mg, 32)
			amp := tomarPix(4*aw*(trozo+2*mg), false)
			for ; ya < yb; ya += trozo {
				n := min(trozo, yb-ya)
				for y := range n + 2*mg {
					fila := t.px[4*modEntero(int64(ya+y-mg), t.h)*t.w:][:4*t.w]
					o := amp[4*y*aw:][:4*aw]
					for x := modEntero(int64(-mg), t.w); len(o) > 0; x = 0 {
						o = o[copy(o, fila[4*x:]):]
					}
				}
				for y := range n {
					convolucionar(r.px[4*(ya+y)*t.w:][:4*t.w], amp, 4*((y+mg)*aw+mg), tomas)
				}
			}
			(&Lienzo{P: amp}).Liberar()
		})
		t.mu.Lock()
		t.fina = r
		t.mu.Unlock()
	})
	return t.fina
}

// cubica: los pesos de Catmull-Rom para una fracción q. No emborrona, como sí hace la interpolación lineal.
func cubica(q float32) [4]float32 {
	return [4]float32{q * (-0.5 + q*(1-0.5*q)), 1 + q*q*(-2.5+1.5*q), q * (0.5 + q*(2-1.5*q)), q * q * (-0.5 + 0.5*q)}
}

// muestraCubica lee la tesela, repetida, en (u, v) texeles.
func (t *tesela) muestraCubica(u, v float64) (s [4]float32) {
	fu, fv := math.Floor(u), math.Floor(v)
	cu, cv := cubica(float32(u-fu)), cubica(float32(v-fv))
	a, b := int(fu)-1, int(fv)-1
	if a < 0 || a >= t.w {
		a = modEntero(int64(a), t.w)
	}
	if b < 0 || b >= t.h {
		b = modEntero(int64(b), t.h)
	}
	if hayCubicaN && a+4 <= t.w && b+4 <= t.h {
		_ = t.px[4*((b+3)*t.w+a+4)-1]
		cubicaN(&t.px[4*(b*t.w+a)], 16*t.w, &cu, &cv, &s)
		return s
	}
	var col [4]int
	for i := range col {
		col[i] = 4 * a
		if a++; a == t.w {
			a = 0
		}
	}
	for j := range cv {
		fila := t.px[4*b*t.w:][:4*t.w]
		for i, x := range col {
			p, k := fila[x:][:4], cu[i]*cv[j]
			s[0], s[1], s[2], s[3] = s[0]+k*p[0], s[1]+k*p[1], s[2]+k*p[2], s[3]+k*p[3]
		}
		if b++; b == t.h {
			b = 0
		}
	}
	for i := range s {
		s[i] = max(s[i], 0)
	}
	return s
}

var subMuestras = [4][2]float64{{0.25, 0.25}, {0.75, 0.25}, {0.25, 0.75}, {0.75, 0.75}}

// subMuestras16: rejilla de 4x4.
var subMuestras16 = func() (s [16][2]float64) {
	for k := range s {
		s[k] = [2]float64{(float64(k%4) + 0.5) / 4, (float64(k/4) + 0.5) / 4}
	}
	return
}()

// fuenteLienzo lee los colores de un lienzo ya dibujado (premultiplicado).
type fuenteLienzo struct{ l *Lienzo }

func (f *fuenteLienzo) Fila(y, x0, x1 int, out []float32) {
	l := f.l
	for x := x0; x < x1; x++ {
		o := out[4*(x-x0) : 4*(x-x0)+4]
		if y < l.R.Y0 || y >= l.R.Y1 || x < l.R.X0 || x >= l.R.X1 {
			o[3] = 0
			continue
		}
		s := l.P[4*((y-l.R.Y0)*l.R.W()+(x-l.R.X0)):]
		a := s[3]
		if a <= 0 {
			o[3] = 0
			continue
		}
		o[0], o[1], o[2], o[3] = s[0]/a, s[1]/a, s[2]/a, a
	}
}

// caja añade el contorno de r transformado por m.
func (l *Lineas) caja(r Rect, m Matriz) {
	x := [5]float64{r.X0, r.X1, r.X1, r.X0, r.X0}
	y := [5]float64{r.Y0, r.Y0, r.Y1, r.Y1, r.Y0}
	for k := range 4 {
		ax, ay := m.Aplicar(x[k], y[k])
		bx, by := m.Aplicar(x[k+1], y[k+1])
		l.Add(ax, ay, bx, by)
	}
}

// pintarPatronDirecto dibuja un patrón de celdas enormes celda a celda, dentro de la cobertura. forma: ver Pintura.
func (it *Interprete) pintarPatronDirecto(cov *Cobertura, p *Patron, col *Color, alfa float32, forma *Lienzo) {
	if p.Tipo != 1 || !it.entrar(p.St) {
		return
	}
	defer it.salir()
	if it.dest.fitted { // en uno que graba harían falta más lienzos
		it.dest.wake()
	}
	d := it.doc
	D := p.M.Mul(p.Base)
	inv, ok := D.Inversa()
	if !ok {
		return
	}
	caja := cajaDe(d, p.Dict)
	xs, _ := d.Num(p.Dict["XStep"])
	ys, _ := d.Num(p.Dict["YStep"])
	if len(caja) < 4 || xs == 0 || ys == 0 {
		return
	}
	xs, ys = math.Abs(xs), math.Abs(ys)
	cb := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	// Zona visible en el espacio del patrón.
	vis := Rect{float64(cov.R.X0), float64(cov.R.Y0), float64(cov.R.X1), float64(cov.R.Y1)}.Transformar(inv)
	contenido := it.c.contenido(d, p.St)
	pt, _ := pdf.Int(d.Resolver(p.Dict["PaintType"]))
	fi0, fi1, fj0, fj1 := cb.copias(vis, xs, ys)
	if !((fi1-fi0)*(fj1-fj0) <= maxEnSuSitio) {
		fi0, fi1, fj0, fj1 = it.cajaPintada(p, col, pt, cb).copias(vis, xs, ys)
	}
	if !((fi1-fi0)*(fj1-fj0) <= maxEnSuSitio) || fi1 < fi0 || fj1 < fj0 {
		return
	}
	i0, i1, j0, j1 := int(fi0), int(fi1), int(fj0), int(fj1)
	// Si la zona es un rectángulo cubierto del todo (lo normal: "re f") y se pinta opaco y en modo normal,
	// las celdas van directas al destino con un recorte rectangular: sin lienzo intermedio. Pintar encima
	// en orden es lo mismo que componer el lienzo intermedio, que es opaco donde se pintó.
	px, py := math.Hypot(D[0], D[1]), math.Hypot(D[2], D[3]) // píxeles por unidad
	contiguas := math.Abs(cb.X1-cb.X0-xs)*px < 0.01 && math.Abs(cb.Y1-cb.Y0-ys)*py < 0.01
	zona, llena := cov.R, coberturaLlena(cov)
	directo := (!contiguas || it.dest.grab == nil) && alfa >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil && !it.dest.ko && it.gs.transfer == nil && llena
	if directo || llena && it.prof >= lateDepth {
		// No hace falta más, y dentro de estas celdas puede haber muchas otras (ver latecanvas.go).
		cov.Soltar()
		cov = nil
	}
	celdas := func(it *Interprete, dest *Lienzo, rec *Recorte) {
		var js []joint
		if contiguas {
			dest.vaciarCola()
			js = it.joints(p, col, pt, dest, zona, Rect{cb.X0, cb.Y0, cb.X0 + xs, cb.Y0 + ys})
		}
		for i := i0; i <= i1; i++ {
			for j := j0; j <= j1; j++ {
				h := it.celda(p, col, pt, dest, Matriz{1, 0, 0, 1, float64(i) * xs, float64(j) * ys}.Mul(D), rec)
				h.recortarCaja(caja)
				if h.limite().Vacio() {
					continue
				}
				h.Ejecutar(contenido)
			}
		}
		dest.putJoints(js)
	}
	if directo {
		celdas(it, it.dest, &Recorte{R: zona})
		return
	}
	if !it.soloForma && it.c.usos(d, p.Recursos)&usoFusion != 0 {
		ahora := *col // puede que se dibujen más tarde, con otro color ya puesto
		col = &ahora
		it.overBackdrop(cov, zona, alfa, forma, func(it *Interprete) { celdas(it, it.dest, nil) })
		return
	}
	dest := it.cellCanvas(zona)
	celdas(it, dest, nil)
	dest.finish()
	if it.dest.grab != nil {
		dest.retenido = true
		it.dest.sellar()
		it.dest.grab.peso += 4 * len(dest.P)
	}
	pin := it.pintura(it.transferredPattern(&fuenteLienzo{dest}, col), alfa)
	pin.Forma = forma
	it.dest.Componer(cov, zona, pin)
	dest.Liberar()
}

// coberturaLlena dice si la cobertura vale 1 en todo su rectángulo.
func coberturaLlena(c *Cobertura) bool {
	w := c.R.W()
	for y := 0; y < c.R.H(); y++ {
		if c.Fil != nil && (c.Fil[2*y] > 0 || int(c.Fil[2*y+1]) < w-1) {
			return false
		}
		for _, v := range c.A[y*w : (y+1)*w] {
			if v < 1 {
				return false
			}
		}
	}
	return true
}

// bytes: la memoria que ocupa la tesela con sus copias alineadas.
func (t *tesela) octetos() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := cap(t.px)
	for _, s := range t.sobre {
		if s != nil {
			n += s.octetos() / 4
		}
	}
	if t.fina != nil {
		n += cap(t.fina.px)
	}
	for _, a := range t.alin {
		if a != nil {
			n += cap(a.px)
		}
	}
	return 4 * n
}
