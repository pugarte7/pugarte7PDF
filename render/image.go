package render

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"maps"
	"math"
	"runtime"
	"sync"
	"time"

	"gopdf/pdf"
)

type imgClave struct {
	s        *pdf.Stream
	g        rejilla
	espacios string
}

// claveDe da la clave de la imagen s, leída como dice g, en un contenido con esos recursos.
func claveDe(d *pdf.Doc, s *pdf.Stream, g rejilla, recursos pdf.Dict) imgClave {
	k := imgClave{s: s, g: g}
	if cs := d.Dic(recursos["ColorSpace"]); len(cs) > 0 {
		// Los que sustituyen a los de dispositivo (8.6.5.6) y el suyo, si lo llama por su nombre: con otros sale de otro color.
		for _, n := range [...]pdf.Name{"DefaultGray", "DefaultRGB", "DefaultCMYK", d.Nombre(s.Dict["ColorSpace"])} {
			if o, ok := cs[n]; ok {
				k.espacios += fmt.Sprint(n, o)
			}
		}
	}
	return k
}

// imagenDec es una imagen decodificada (quizá reducida): RGBA no premultiplicado.
type imagenDec struct {
	usada
	w, h    int
	px      []float32
	mascara bool // máscara de esténcil: solo alfa, el color es el de relleno
	// Reducción exacta (ver cortes.go): un elemento por píxel, desde (x0, y0), del revés si invX/invY.
	exacta     bool
	invX, invY bool
	suave      bool // pide /Interpolate
	opaca      bool // toda: el alfa de cada elemento es 1
	conMascara bool // la suya, que sustituye a la del estado gráfico
	blanda     bool // y es suave: su alfa es opacidad, y no forma
	cx, cy     *cortesEje
	bits       *filasBits // en vez de px (ver rejilla.porFilas)
	ven        ventana    // si no es la imagen entera
}

// imagen dibuja un Image XObject con la CTM actual.
func (it *Interprete) imagen(s *pdf.Stream) {
	ctm := it.gs.CTM
	if !ctm.Finita() || ctm.Det() == 0 {
		return
	}
	lim := it.limite()
	exacta := ctm // la de una imagen grande que se reduce: el contenido no se mueve, solo se completan los bordes
	if !it.enGlifo {
		ctm = ajustarPixeles(ctm)
	}
	caja := Rect{0, 0, 1, 1}.Transformar(ctm)
	lim = lim.Interseca(caja.Pixeles())
	if lim.Vacio() {
		return
	}
	pix := caja.Pixeles()
	ven := pix.Interseca(it.pagina) // no lim: el trozo vale para todas las bandas
	if ven.Interseca(lim) != lim {
		ven = lim
	}
	g, ok := rejillaImagen(it.doc, s, exacta, ctm, pix, ven)
	if !ok {
		return
	}
	img := it.decodificarImagen(s, g)
	if img == nil {
		return
	}
	if t := it.gs.transfer; t != nil && s.Dict["SMask"] != nil { // no es del todo opaca (11.7.5.2)
		it.gs.transfer = nil
		defer func() { it.gs.transfer = t }()
	}
	borde := ctm
	if img.exacta && it.sinPareja(s) {
		borde = bordeSuave(exacta, ctm, pix, it.pagina)
	}
	it.dibujarImagen(img, ctm, borde, lim, pix)
}

// rejillaImagen decide cómo se reduce la imagen s, que cae en pix. exacta es su transformación y ctm la ajustada a píxeles
// enteros. ven, los píxeles que se ven.
func rejillaImagen(d *pdf.Doc, s *pdf.Stream, exacta, ctm Matriz, pix, ven IRect) (rejilla, bool) {
	w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
	h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
	if w <= 0 || h <= 0 {
		return rejilla{}, false
	}
	fw, fh := math.Hypot(ctm[0], ctm[1]), math.Hypot(ctm[2], ctm[3])
	g := rejillaBloques(w, h, fw, fh)
	mk, _ := mascaraImagen(d, s.Dict)
	mw, mh := medidas(d, mk)
	// Potencias de dos, para que los usos de tamaño parecido compartan la imagen en la caché.
	if g.rx == 1 && mw > w {
		g.mx = potenciaDeDos(fw)
	}
	if g.ry == 1 && mh > h {
		g.my = potenciaDeDos(fh)
	}
	if inv, ok := exacta.Inversa(); ok {
		if ge, ok := rejillaExacta(w, h, exacta, inv, pix, ladoExacta); ok {
			g = ge
		}
	}
	g.porFilas = true
	if inv, ok := ctm.Inversa(); !ok {
	} else if mk != nil {
		// Con máscara no se guarda por filas: 16 octetos por muestra de cada una.
		if tope := minVentana / 8; w > tope/h && !esJPX(d, s) || mw > tope/max(mh, 1) {
			g = g.asomar(w, h, mw, mh, tope, inv, ven)
		}
	} else if w > minVentana/h && !esJPX(d, s) {
		bpc, _ := pdf.Int(d.Resolver(s.Dict["BitsPerComponent"]))
		if f, _ := d.UltimoFiltro(s); f == "CCITTFaxDecode" || f == "CCF" || f == "JBIG2Decode" || d.Resolver(s.Dict["ImageMask"]) == true {
			bpc = 1
		}
		if bpc != 1 || w*h > minVentanaBits {
			g = g.asomar(w, h, 0, 0, minVentana, inv, ven)
		}
	}
	return g, true
}

// medible: una imagen de w x h muestras se puede leer. Cada lado puede ser muy largo, pero no los dos.
func medible(w, h int) bool {
	const lado, todas = 1 << 24, 1 << 40
	return w > 0 && h > 0 && w <= lado && h <= lado && w*h <= todas
}

func medidas(d *pdf.Doc, s *pdf.Stream) (w, h int) {
	if s != nil {
		w, _ = pdf.Int(d.Resolver(s.Dict["Width"]))
		h, _ = pdf.Int(d.Resolver(s.Dict["Height"]))
	}
	return w, h
}

// bordeSuave da exacta con los lados que llegan al filo de la página (no al de la banda) como en ajustada: allí el píxel puede salirse de la
// página, y no hay nada con lo que suavizar.
func bordeSuave(exacta, ajustada Matriz, pix, pagina IRect) Matriz {
	eje := func(o, l, ao, al float64, ini, fin bool) (float64, float64) {
		a, b, aa, ab := min(o, o+l), max(o, o+l), min(ao, ao+al), max(ao, ao+al)
		if ini {
			a = aa
		}
		if fin {
			b = ab
		}
		if l < 0 {
			return b, a - b
		}
		return a, b - a
	}
	m := exacta
	m[4], m[0] = eje(m[4], m[0], ajustada[4], ajustada[0], pix.X0 <= pagina.X0, pix.X1 >= pagina.X1)
	m[5], m[3] = eje(m[5], m[3], ajustada[5], ajustada[3], pix.Y0 <= pagina.Y0, pix.Y1 >= pagina.Y1)
	return m
}

// sinPareja: s se pinta una sola vez, y ninguna otra imagen de los recursos del contenido tiene su ancho o su alto. Los trozos en
// que se parte una imagen comparten uno de los dos con sus vecinos; una sin pareja no es un trozo, no hay rendija que pueda quedar,
// y su borde se suaviza como el de cualquier figura (ver ajustarPixeles).
func (it *Interprete) sinPareja(s *pdf.Stream) bool {
	lados := func(s *pdf.Stream) (int, int) {
		w, _ := pdf.Int(it.doc.Resolver(s.Dict["Width"]))
		h, _ := pdf.Int(it.doc.Resolver(s.Dict["Height"]))
		return w, h
	}
	w, h := lados(s)
	n := 0
	for _, o := range it.doc.Dic(it.recursos["XObject"]) {
		t := it.doc.Str(o)
		if t == nil || it.doc.Nombre(t.Dict["Subtype"]) != "Image" {
			continue
		}
		if tw, th := lados(t); tw == w || th == h {
			n++
		}
	}
	return n == 1 /* ella misma */ && !it.seRepite(s)
}

// seRepite dice si el contenido en curso pinta s más de una vez, o si a él lo pintan más de una vez.
func (it *Interprete) seRepite(s *pdf.Stream) bool {
	for n := 0; it != nil && n < 8; n++ {
		veces := 0
		for nombre, o := range it.doc.Dic(it.recursos["XObject"]) {
			if it.doc.Str(o) == s {
				b := it.cont
				if it.flujo != nil {
					b = it.flujo.Todo()
				}
				veces += contarDo(b, nombre)
			}
		}
		if veces != 1 || it.activos == nil {
			return veces > 1
		}
		s, it = it.activos.s, it.llama
	}
	return false
}

// contarDo cuenta los /nombre Do de b, hasta dos.
func contarDo(b []byte, nombre pdf.Name) (n int) {
	busca := []byte("/" + nombre)
	for n < 2 {
		i := bytes.Index(b, busca)
		if i < 0 {
			break
		}
		b = b[i+len(busca):]
		if c := bytes.TrimLeft(b, "\x00\t\n\f\r "); len(c) < len(b) && len(c) >= 2 && c[0] == 'D' && c[1] == 'o' {
			n++
		}
	}
	return n
}

// ajustarPixeles estira hacia fuera, hasta píxeles enteros, el rectángulo en que cae una imagen que no está torcida. Es
// lo que hacen todos los lectores: los bordes salen limpios y las imágenes partidas en trozos no dejan rendijas.
func ajustarPixeles(m Matriz) Matriz {
	const e = 0.001 // lo que se perdona por el redondeo
	eje := func(o, l float64) (float64, float64) {
		a, b := math.Floor(min(o, o+l)+e), math.Ceil(max(o, o+l)-e)
		if b <= a {
			b = a + 1
		}
		if l < 0 {
			return b, a - b
		}
		return a, b - a
	}
	switch {
	case math.Abs(m[1]) < e && math.Abs(m[2]) < e:
		m[4], m[0] = eje(m[4], m[0])
		m[5], m[3] = eje(m[5], m[3])
		m[1], m[2] = 0, 0
	case math.Abs(m[0]) < e && math.Abs(m[3]) < e:
		m[4], m[2] = eje(m[4], m[2])
		m[5], m[1] = eje(m[5], m[1])
		m[0], m[3] = 0, 0
	}
	return m
}

// rejillaBloques: una imagen de w x h muestras no necesita más resolución que los fw x fh píxeles que ocupa.
func rejillaBloques(w, h int, fw, fh float64) rejilla {
	eje := func(n int, f float64) int {
		switch {
		case f < 0.5:
			return n
		case float64(n) > 2*f:
			return int(float64(n) / f)
		}
		return 1
	}
	return rejilla{rx: eje(w, fw), ry: eje(h, fh)}
}

// potenciaDeDos: la primera que no es menor que v.
func potenciaDeDos(v float64) int {
	p := 1
	for float64(p) < v && p < 1<<20 {
		p *= 2
	}
	return p
}

// dibujarImagen pinta img dentro de borde. pix son los píxeles de la imagen entera (solo hacen falta si es exacta).
func (it *Interprete) dibujarImagen(img *imagenDec, ctm, borde Matriz, lim, pix IRect) {
	if !img.ven.entera() {
		ctm = img.ven.matriz().Mul(ctm)
	}
	inv, ok := ctm.Inversa()
	if !ok {
		return
	}
	// Cobertura del paralelogramo de la imagen (bordes suavizados) y del recorte; nil si tapa lim entero.
	var cov *Cobertura
	if img.mascara || !cubre(borde, lim) || !it.gs.Rec.libre(lim) {
		tr := &Trazado{}
		tr.Rect(0, 0, 1, 1)
		l := NuevasLineas()
		LineasRelleno(tr.Aplanar(borde, tolAplanado), l)
		cov = it.conRecorte(Rasterizar(l, lim, false))
		if cov == nil {
			return
		}
		lim = cov.R
	}
	f := &fuenteImagen{img: img, inv: inv, x0: pix.X0, y0: pix.Y0, kx: 1, ky: 1}
	if !img.exacta && !img.suave {
		if k := math.Hypot(ctm[0], ctm[1]) / float64(img.w); k >= ampliaNitida {
			f.kx = k
		}
		if k := math.Hypot(ctm[2], ctm[3]) / float64(img.h); k >= ampliaNitida {
			f.ky = k
		}
	}
	if img.mascara {
		if it.gs.Relleno.Patron == nil && sinColor(it.gs.Relleno.Esp) {
			return
		}
		s := it.solid(&it.gs.Relleno)
		f.col = [3]float32{s.R, s.G, s.B}
		if it.gs.Relleno.Patron != nil {
			// Máscara pintada con un patrón: se usa la máscara como cobertura.
			mc := &Cobertura{R: cov.R, A: make([]float32, len(cov.A))}
			fila := make([]float32, 4*cov.R.W())
			for y := cov.R.Y0; y < cov.R.Y1; y++ {
				f.Fila(y, cov.R.X0, cov.R.X1, fila)
				for x := 0; x < cov.R.W(); x++ {
					mc.A[(y-cov.R.Y0)*cov.R.W()+x] = cov.A[(y-cov.R.Y0)*cov.R.W()+x] * fila[4*x+3]
				}
			}
			it.pintar(mc, &it.gs.Relleno, it.gs.AlfaR)
			return
		}
	}
	p := it.pintura(f, it.gs.AlfaR)
	if !img.mascara && it.transfers(&it.gs.Relleno) {
		p.Fuente = &transferred{f, it.gs.transfer}
	}
	if p.Blanda = img.blanda; img.blanda && it.soloForma && !it.gs.alfaForma {
		p.Fuente = Solida{}
	}
	if img.conMascara {
		p.Mascara = nil // nunca cuentan las dos (11.6.4.3)
	}
	it.dest.Componer(cov, lim, p)
}

// cubre dice si el cuadrado unidad, llevado por m sin girarlo, tapa enteros los píxeles r.
func cubre(m Matriz, r IRect) bool {
	if (m[1] != 0 || m[2] != 0) && (m[0] != 0 || m[3] != 0) {
		return false
	}
	c := Rect{0, 0, 1, 1}.Transformar(m)
	return c.X0 <= float64(r.X0) && c.Y0 <= float64(r.Y0) && c.X1 >= float64(r.X1) && c.Y1 >= float64(r.Y1)
}

// ampliaNitida: una imagen que no pide /Interpolate se suaviza si se amplía menos que esto; si no, cada muestra es un
// rectángulo (8.9.5.3). Los demás motores cambian entre 2 y 4.
const ampliaNitida = 3

type fuenteImagen struct {
	img *imagenDec
	inv Matriz
	col [3]float32
	// Esquina de los píxeles de una imagen exacta.
	x0, y0 int
	// Píxeles por muestra en cada eje si se ven nítidas; 1, si se interpola.
	kx, ky  float64
	nitidas sync.Pool // *filasNitidas
}

// nitido pasa el peso t de la muestra siguiente, el de interpolar, a la parte del píxel que cae en ella cuando cada
// muestra ocupa k píxeles.
func nitido(t, k float64) float64 { return recortar((t-0.5)*k+0.5, 0, 1) }

// filaExacta: cada píxel es un elemento de la imagen.
func (f *fuenteImagen) filaExacta(y, x0, x1 int, out []float32) {
	im := f.img
	j := min(max(y-f.y0, 0), im.h-1)
	if im.invY {
		j = im.h - 1 - j
	}
	var fila []float32
	if im.bits != nil {
		b := im.bits.coger(im)
		defer im.bits.libres.Put(b)
		fila = b.fila(im, j)
	} else {
		fila = im.px[4*j*im.w : 4*(j+1)*im.w]
	}
	if !im.invX && !im.mascara && x0 >= f.x0 && x1 <= f.x0+im.w {
		copy(out, fila[4*(x0-f.x0):4*(x1-f.x0)])
		return
	}
	for x := x0; x < x1; x++ {
		i := min(max(x-f.x0, 0), im.w-1)
		if im.invX {
			i = im.w - 1 - i
		}
		o := out[4*(x-x0) : 4*(x-x0)+4 : 4*(x-x0)+4]
		copy(o, fila[4*i:4*i+4])
		if im.mascara {
			o[0], o[1], o[2] = f.col[0], f.col[1], f.col[2]
		}
	}
}

func (f *fuenteImagen) Fila(y, x0, x1 int, out []float32) {
	im := f.img
	if im.exacta {
		f.filaExacta(y, x0, x1, out)
		return
	}
	if f.filaNitida(y, x0, x1, out) {
		return
	}
	recta := f.inv[1] == 0 // toda la fila cae a la misma altura de la imagen
	if !recta && im.bits != nil && im.bits.oct != nil {
		f.filaGirada(y, x0, x1, out)
		return
	}
	py := float64(y) + 0.5
	W, H := float64(im.w), float64(im.h)
	// px son las filas de la imagen desde la j0: todas, o las dos que hacen falta.
	px, j0 := im.px, 0
	if im.bits != nil {
		if recta {
			_, v := f.inv.Aplicar(float64(x0)+0.5, py)
			j0 = int(min(max(math.Floor((1-v)*H-0.5), 0), H-2))
			b := im.bits.coger(im)
			defer im.bits.libres.Put(b)
			px = b.dos(im, j0)
		} else {
			px = im.bits.entera(im)
		}
	}
	var fila0, fila1 []float32
	var wy0, wy1 float32
	xa, xb := x1, x1
	if im.opaca && f.kx == 1 && f.ky == 1 {
		// Con los cuatro vecinos dentro, de una vez. En una imagen opaca los pesos suman uno.
		u, v := f.inv.Aplicar(float64(x0)+0.5, py)
		u0, v0 := u*W-0.5, (1-v)*H-0.5
		du, dv := f.inv[0]*W, -f.inv[1]*H
		a, b := tramoDentro(u0, du, 0, W-1, 0, x1-x0)
		if a, b = tramoDentro(v0, dv, 0, H-1, a, b); a < b {
			o := out[4*a : 4*b]
			clear(o)
			bilineal(o, px, im.w, u0, v0-float64(j0), du, dv, a, 1)
			for i := 3; i < len(o); i += 4 {
				o[i] = 1
			}
			xa, xb = x0+a, x0+b
		}
	}
	primera := true
	for x := x0; x < x1; x++ {
		if x == xa {
			x = xb - 1
			continue
		}
		u, v := f.inv.Aplicar(float64(x)+0.5, py)
		// Bilineal. La fila 0 de la imagen está arriba (v = 1).
		fx := u*W - 0.5
		if !recta || primera {
			primera = false
			fy := (1-v)*H - 0.5
			iy := int(math.Floor(fy))
			wy1 = float32(nitido(fy-float64(iy), f.ky))
			wy0 = 1 - wy1
			y0, y1 := min(max(iy, 0), im.h-1), min(max(iy+1, 0), im.h-1)
			fila0, fila1 = px[4*(y0-j0)*im.w:4*(y0-j0+1)*im.w], px[4*(y1-j0)*im.w:4*(y1-j0+1)*im.w]
		}
		ix := int(math.Floor(fx))
		wx1 := float32(nitido(fx-float64(ix), f.kx))
		wx0 := 1 - wx1
		i0, i1 := 4*min(max(ix, 0), im.w-1), 4*min(max(ix+1, 0), im.w-1)
		o := out[4*(x-x0) : 4*(x-x0)+4 : 4*(x-x0)+4]
		p00, p01 := fila0[i0:i0+4:i0+4], fila0[i1:i1+4:i1+4]
		p10, p11 := fila1[i0:i0+4:i0+4], fila1[i1:i1+4:i1+4]
		w00, w01 := wx0*wy0*p00[3], wx1*wy0*p01[3]
		w10, w11 := wx0*wy1*p10[3], wx1*wy1*p11[3]
		a := w00 + w01 + w10 + w11
		if a <= 0 {
			o[3] = 0
			continue
		}
		if im.mascara {
			o[0], o[1], o[2], o[3] = f.col[0], f.col[1], f.col[2], a
			continue
		}
		r := p00[0] * w00
		r += p01[0] * w01
		r += p10[0] * w10
		r += p11[0] * w11
		g := p00[1] * w00
		g += p01[1] * w01
		g += p10[1] * w10
		g += p11[1] * w11
		b := p00[2] * w00
		b += p01[2] * w01
		b += p10[2] * w10
		b += p11[2] * w11
		o[0], o[1], o[2], o[3] = r/a, g/a, b/a, a
		if im.opaca {
			o[3] = 1 // los pesos suman uno, salvo redondeo
		}
	}
}

// decodificarImagen lee la imagen reduciéndola como dice g.
func (it *Interprete) decodificarImagen(s *pdf.Stream, g rejilla) *imagenDec {
	defer it.pagadoUnaVez(time.Now())
	c := it.c
	k := claveDe(it.doc, s, g, it.recursos)
	return unaVez(c, c.imagenes, k, func() *imagenDec {
		m, _ := mascaraImagen(it.doc, s.Dict)
		defer c.leyendo.reservar(it.octetosImagen(s) + it.octetosImagen(m))()
		return it.decodificar(s, s.Dict, g, nil, c.otraVez(s))
	}, func(img *imagenDec) {
		if img != nil {
			c.marcar(&img.usada)
		}
	})
}

// imagenLeida es una imagen sin reducir, como la da su filtro. Se guarda la que se lee más de una vez, en otro sitio o a otro
// tamaño. Nadie la cambia.
type imagenLeida struct {
	usada
	datos []byte
	foto  *imagenJPEG // si es un JPEG
	bits  *filasBits  // si es un JBIG2; quien la use, una copia (ver otra)
	// Si es una máscara, sus opacidades (ver leerPesos).
	pesos *pesosMascara
	opaca bool
}

// leidaClave: w x h muestras de tantos bits o, si bits no es positivo, las opacidades que una máscara da a una imagen de w x h.
type leidaClave struct {
	s          *pdf.Stream
	w, h, bits int
}

func (l *imagenLeida) uso() usada { return l.usada }

func (l *imagenLeida) octetos() int {
	n := cap(l.datos)
	if l.foto != nil {
		n += l.foto.octetos()
	}
	if l.bits != nil {
		n += l.bits.ocupa
	}
	if l.pesos != nil {
		n += cap(l.pesos.a)
	}
	return n
}

// otraVez dice si la imagen s ya se ha leído, y lo apunta.
func (c *Caches) otraVez(s *pdf.Stream) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	otra := c.vistas[s]
	c.vistas[s] = true
	return otra
}

// leer da lo que da hacer y, si es de una imagen que se repite, lo guarda para la próxima.
func (c *Caches) leer(repetida bool, k leidaClave, hacer func() *imagenLeida) *imagenLeida {
	if !repetida {
		return hacer()
	}
	return unaVez(c, c.leidas, k, hacer, func(l *imagenLeida) { c.marcar(&l.usada) })
}

// octetosImagen: lo que ocupan, más o menos, las muestras de s sin reducir.
func (it *Interprete) octetosImagen(s *pdf.Stream) int {
	w, h := medidas(it.doc, s)
	if w <= 0 || h <= 0 || w > 1<<40/h {
		return 0
	}
	bits, _ := pdf.Int(it.doc.Resolver(s.Dict["BitsPerComponent"]))
	if cs := it.doc.Resolver(s.Dict["ColorSpace"]); cs != nil {
		if e := it.c.espacio(it.doc, cs, it.recursos); e != nil {
			bits *= max(e.N(), 1)
		}
	}
	return min(w*h*max(bits, 1)/8, maxImagenEntera)
}

// lecturas cuenta los octetos de las imágenes que se están leyendo: muchas grandes a la vez no caben en memoria.
type lecturas struct {
	mu      sync.Mutex
	hay     *sync.Cond
	octetos int
}

// maxLeyendo: los de todas a la vez, como mucho. Una que pase ella sola se lee cuando no haya otra.
const maxLeyendo = 128 << 20

// reservar espera a que quepan n más, y devuelve lo que hay que llamar al acabar.
func (l *lecturas) reservar(n int) func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hay == nil {
		l.hay = sync.NewCond(&l.mu)
	}
	for l.octetos > 0 && l.octetos+n > maxLeyendo {
		l.hay.Wait()
	}
	l.octetos += n
	return func() {
		l.mu.Lock()
		l.octetos -= n
		l.mu.Unlock()
		l.hay.Broadcast()
	}
}

func (it *Interprete) entero(dic pdf.Dict, largo, corto pdf.Name) int {
	v, ok := dic[largo]
	if !ok {
		v = dic[corto]
	}
	n, _ := pdf.Int(it.doc.Resolver(v))
	return n
}

// minReducirParalelo: octetos comprimidos a partir de los que una imagen se infla y reduce a la vez.
var minReducirParalelo = 32 << 20

// decodificar lee una imagen (de XObject o en línea). repetida: ver Caches.leer.
func (it *Interprete) decodificar(s *pdf.Stream, dic pdf.Dict, g rejilla, recursos pdf.Dict, repetida bool) *imagenDec {
	porFilasBits, porFilasOct := g.porFilas, g.porFilas
	prestada := g.prestada
	g.porFilas, g.prestada = false, false // las máscaras, no
	d := it.doc
	get := func(largo, corto pdf.Name) any {
		if v, ok := dic[largo]; ok {
			return d.Resolver(v)
		}
		return d.Resolver(dic[corto])
	}
	w, _ := pdf.Int(get("Width", "W"))
	h, _ := pdf.Int(get("Height", "H"))
	if !medible(w, h) {
		return nil
	}
	esMascara, _ := get("ImageMask", "IM").(bool)
	bpc, _ := pdf.Int(get("BitsPerComponent", "BPC"))
	if esMascara {
		bpc = 1
	}
	filtro, _ := d.UltimoFiltro(s)
	var esp EspacioColor = esGray{}
	var cso any
	if !esMascara {
		cso = get("ColorSpace", "CS")
		if recursos == nil {
			recursos = it.recursos
		}
		if cso != nil {
			esp = it.c.espacio(d, abreviaturaEspacio(cso), recursos)
		} else if filtro != "JPXDecode" && filtro != "JBIG2Decode" {
			return nil // hace falta, salvo en los JPX (tabla 89); un JBIG2 lo pintan sin él mupdf y pdfium
		}
		if esp == nil || sinColor(esp) {
			return nil
		}
	}
	dec := d.Nums(get("Decode", "D"))
	var r io.Reader
	var err error
	var jp *imagenJPX
	var jb *filasBits         // la página de un JBIG2
	var enMemoria []byte      // los píxeles, si están ya enteros
	var porFilas *filasImagen // o quien da cualquier fila
	var foto *imagenJPEG
	comun := false // foto está guardada, y otros la leen
	if filtro == "DCTDecode" || filtro == "DCT" {
		leerFoto := func() *imagenJPEG {
			r, err := d.Lector(s)
			if err != nil {
				return nil
			}
			raw, _ := io.ReadAll(r)
			m, err := leerJPEG(raw, w, h, g)
			if err != nil {
				return nil
			}
			_, prm := d.UltimoFiltro(s)
			if ct, ok := pdf.Int(d.Resolver(prm["ColorTransform"])); ok {
				m.colorTransform(ct != 0)
			}
			return m
		}
		foto = it.c.leer(repetida, leidaClave{s, w, h, 8}, func() *imagenLeida {
			m := leerFoto()
			if repetida && m != nil && (m.esc > 0 || m.g != g) {
				m = nil // así de grande, llega reducida para quien la pide: no vale para otros
			}
			return &imagenLeida{foto: m}
		}).foto
		if comun = repetida && foto != nil; comun {
			suya := *foto
			foto = &suya
		} else {
			if foto == nil {
				foto = leerFoto()
			}
			if foto == nil {
				return nil
			}
			g = foto.g
		}
		w, h, bpc = foto.w, foto.h, 8
		if foto.nc == 2 && esp.N() != 2 {
			foto.nc = 1 // nadie dice qué es el segundo
		}
		// El espacio que dice el diccionario vale si cuadra con los componentes que trae.
		if esp.N() != foto.nc {
			switch foto.nc {
			case 1:
				esp = esGray{}
			case 3:
				esp = esRGB{}
			default:
				esp = esCMYK{}
			}
		}
		porFilas = &filasImagen{n: foto.nc, nueva: func() func(int, []byte) { return foto.lector().fila }}
		r = &lectorFilas{f: porFilas, w: w, h: h}
	} else if filtro == "CCITTFaxDecode" || filtro == "CCF" {
		if s == nil {
			return nil
		}
		r, err = d.Lector(s)
		if err != nil {
			return nil
		}
		bpc = 1
		if !esMascara && esp.N() != 1 {
			esp = esGray{}
		}
		_, prm := d.UltimoFiltro(s)
		r, err = pdf.NuevoLectorCCITT(r, prm, d, w, h, restoCCITT(esp, dec, esMascara))
		if err != nil {
			return nil
		}
	} else if filtro == "JPXDecode" {
		if r, err = d.Lector(s); err != nil {
			return nil
		}
		raw, _ := io.ReadAll(r)
		if esMascara {
			var bits []byte
			if bits, w, h = bitsJPX(raw); bits == nil {
				return nil
			}
			r = bytes.NewReader(bits)
		} else if jp = leerJPX(raw, espacioJPX(cso, esp), g, opacidadJPX(d, dic), clavesColor(d, dic), d.Nums(dic["Matte"])...); jp == nil {
			return nil
		} else {
			w, h, bpc, esp, g = jp.w, jp.h, 8, jp.esp, jp.g
			// Fuera de una /ImageMask no cuenta (7.4.9), salvo en las tintas: un JPX las guarda como grises, al revés, y los PDF de verdad
			// les dan la vuelta con él.
			if _, tintas := esp.(*esSeparacion); !tintas {
				dec = nil
			}
			r = bytes.NewReader(jp.px)
			enMemoria = jp.px
		}
	} else if filtro == "JBIG2Decode" && s != nil {
		if jb = it.c.leer(repetida, leidaClave{s, w, h, 1}, func() *imagenLeida {
			if pag := leerJBIG2(d, s, w, h); pag != nil {
				return &imagenLeida{bits: filasJBIG2(pag, w, h)}
			}
			return &imagenLeida{}
		}).bits; jb == nil {
			return nil
		}
		jb = jb.otra()
		bpc = 1
		if !esMascara && esp.N() != 1 {
			esp = esGray{}
		}
	} else {
		if s != nil {
			r, err = d.Lector(s)
			if err != nil {
				return nil
			}
		} else {
			return nil
		}
	}
	if bpc <= 0 {
		bpc = 8
	}
	if bpc > 16 {
		return nil // no los hay
	}
	n := esp.N()
	if n <= 0 {
		n = 1
		esp = esGray{}
	}
	ven, venMascara := g.ven, g.venMascara
	g.ven, g.venMascara = ventana{}, ventana{}
	if ven.w != w || ven.h != h || jp != nil {
		ven = ventana{} // los datos miden otra cosa que el diccionario
	}
	if !ven.entera() {
		l := &lectorVentana{r: r, paso: (w*n*bpc + 7) / 8, a: ven.x0 * n * bpc / 8, salta: ven.y0, filas: ven.y1 - ven.y0}
		if porFilas != nil {
			porFilas = porFilas.asomada(ven)
		}
		w, h = ven.x1-ven.x0, ven.y1-ven.y0
		l.n = (w*n*bpc + 7) / 8
		r, enMemoria = l, nil
		if jb != nil {
			jb.asomar(ven)
		}
		if g.nx > 0 { // una máscara: su rejilla es la de la imagen entera
			g.ax, g.bx = g.ax*float64(ven.w)/float64(w)-float64(ven.x0)/float64(w), g.bx*float64(ven.w)/float64(w)
			g.ay, g.by = g.ay*float64(ven.h)/float64(h)-float64(ven.y0)/float64(h), g.by*float64(ven.h)/float64(h)
		}
	}
	if total := (w*n*bpc + 7) / 8 * h; repetida && porFilas == nil && enMemoria == nil && jb == nil && ven.entera() && total <= maxImagenEntera {
		enMemoria = it.c.leer(true, leidaClave{s, w, h, n * bpc}, func() *imagenLeida {
			b := d.ImagenEntera(s, total)
			if b == nil {
				b = leerHasta(r, total)
			}
			return &imagenLeida{datos: b}
		}).datos
		r = bytes.NewReader(enMemoria)
	}
	_, indexado := esp.(*esIndexado)
	maxv := float64(int(1)<<uint(bpc) - 1)
	dmin, dmax := rangosMuestra(esp, dec, n, maxv)
	img := &imagenDec{mascara: esMascara, ven: ven}
	img.suave, _ = get("Interpolate", "I").(bool)
	minimo := 1.01
	if prestada { // una máscara: sus salidas pueden ser sus muestras
		minimo = 1 - 1e-9
	}
	if g.nx > 0 && (float64(w)*math.Abs(g.bx) < minimo || float64(h)*math.Abs(g.by) < minimo) {
		// Los datos (un JPEG, una máscara) tienen menos resolución de la que se esperaba: sin reducir.
		g = rejilla{rx: 1, ry: 1, mx: potenciaDeDos(float64(g.nx)), my: potenciaDeDos(float64(g.ny))}
	}
	if g.nx > 0 {
		img.exacta = true
		img.cx, img.invX = cortesExactos(w, g.nx, g.ax, g.bx)
		img.cy, img.invY = cortesExactos(h, g.ny, g.ay, g.by)
	} else {
		img.cx, img.cy = cortesBloques(w, g.rx), cortesBloques(h, g.ry)
	}
	cx, cy := img.cx, img.cy
	ow, oh := cx.n(), cy.n()
	bytesFila := (w*n*bpc + 7) / 8
	porFilasBits = porFilasBits && ow*oh >= minFilasBits && oh > 1 && bpc == 1 && n == 1 && jp == nil && s != nil && (jb != nil || bytesFila*h <= maxOctetosBits) &&
		d.Str(dic["SMask"]) == nil && d.Str(dic["Mask"]) == nil
	porFilasOct = porFilasOct && ow*oh >= minFilasBits && oh > 1 && ow == w && cx.entero() && cy.entero() && bpc == 8 && s != nil && !esMascara &&
		d.Str(dic["SMask"]) == nil && d.Str(dic["Mask"]) == nil && (jp == nil || jp.alfa == nil)
	img.w, img.h = ow, oh
	pedirPx := func() {
		if img.px == nil {
			// La de color, si su máscara puede tener más resolución: entonces se cambia por otra (ver ponerMascara).
			if prestada || g.mx > 0 || g.my > 0 {
				img.px = tomarPix(4*ow*oh, true)
				return
			}
			img.px = make([]float32, 4*ow*oh)
		}
	}
	if !porFilasBits && !porFilasOct {
		pedirPx()
	}
	var br io.Reader = &lectorPerezoso{de: r, tam: bytesFila * h}
	fila := make([]byte, bytesFila)
	// Atajo: 8 bits RGB o gris sin Decode raro y sin reducir de más: se acumulan bytes enteros.
	rapido := bpc == 8 && !indexado && (n == 3 || n == 1) && esDecodeNormal(dmin, dmax)
	// Con un perfil ICC también: se reduce tal cual y se convierten los píxeles que salen.
	icc, _ := esp.(*esICC)
	if icc != nil && icc.lab {
		icc = nil
	}
	if _, ok := esp.(esRGB); n == 3 && !ok && icc == nil {
		rapido = false
	}
	if _, ok := esp.(esGray); n == 1 && !ok && icc == nil {
		rapido = false
	}
	var claves []uint32
	if k := clavesColor(d, dic); !esMascara && jp == nil && len(k) >= 2*n {
		claves, rapido = k[:2*n], false
	}
	var m *pdf.Stream // la máscara
	esStencil := false
	if !esMascara && s != nil && (jp == nil || jp.alfa == nil) {
		m, esStencil = mascaraImagen(d, dic)
	}
	// El color con que ya vienen mezclados los de la imagen (11.6.5.3): al promediarlos cuentan por su opacidad, y basta con
	// quitarlo al final si pasarlos a RGB no los tuerce. Si los tuerce, se quita muestra a muestra, antes.
	var mate []float64
	if m != nil && !esStencil {
		if mate = d.Nums(m.Dict["Matte"]); len(mate) != n {
			mate = nil
		}
	}
	sinTorcer := indexado || rapido
	switch esp.(type) {
	case esGray, esRGB:
		sinTorcer = true
	}
	var mascara func() *imagenDec
	var tx, ty ejeMascara
	mw, mh := medidas(d, m)
	leerMascara := func() {
		tx, ty = ejeDeMascara(cx, g.rx, ven.w, ven.x0, mw, g.mx, venMascara.x0, venMascara.x1), ejeDeMascara(cy, g.ry, ven.h, ven.y0, mh, g.my, venMascara.y0, venMascara.y1)
		gm := rejilla{nx: tx.n, ny: ty.n, ax: tx.a, bx: tx.b, ay: ty.a, by: ty.b, ven: venMascara}
		if g.nx > 0 {
			gm = g // los mismos píxeles
		}
		gm.prestada = true
		m, suyo := m, sinMascaras(d, m.Dict)
		if f, _ := d.UltimoFiltro(m); f != "JPXDecode" && it.c.espacio(d, suyo["ColorSpace"], nil) == nil {
			suyo = maps.Clone(suyo)
			suyo["ColorSpace"] = pdf.Name("DeviceGray") // el que tiene que ser (tabla 145)
		}
		// Sin recursos: sus muestras son opacidades, y /DefaultGray no las cambia.
		mascara = aLaVez(func() *imagenDec { return it.decodificar(m, suyo, gm, pdf.Dict{}, repetida) })
	}
	if m != nil && (mw != w || mh != h) {
		leerMascara() // a la vez que el color: no dependen una del otro
	}
	var pesos *pesosMascara
	pesadas := maxMuestrasPesadas
	if jb != nil { // lo que dice que mide puede ser mucho más que lo que trae
		pesadas = min(pesadas, 1<<24+2*jb.w*jb.h)
	}
	if jp != nil && jp.alfa != nil {
		if w <= pesadas/h && (ow < w || oh < h) {
			pesos = &pesosMascara{w: w, h: h, a: jp.alfa}
		}
	} else if m != nil && ven.entera() && w <= pesadas/h && (mate == nil && (ow < w || oh < h) || mate != nil && !sinTorcer) {
		k := leidaClave{s: m, w: w, h: h}
		if esStencil {
			k.bits = -1
		}
		l := it.c.leer(repetida, k, func() *imagenLeida {
			p, opaca := it.leerPesos(m, esStencil, w, h)
			return &imagenLeida{pesos: p, opaca: opaca}
		})
		if pesos = l.pesos; l.opaca {
			m, mate, mascara, img.conMascara = nil, nil, nil, true
		}
	}
	if jb != nil && pesos != nil {
		porFilas = jb.crudas(bytesFila)
	}
	// Los pesos de una máscara igual que la imagen la dicen entera (ver dividir).
	if m != nil && mascara == nil && (pesos == nil || !pesos.igual) {
		leerMascara()
	}
	var mateRGB [3]float32
	if mate != nil {
		if icc != nil && rapido { // aún sin convertir
			for k := range mateRGB {
				mateRGB[k] = float32(mate[min(k, n-1)])
			}
		} else {
			mateRGB[0], mateRGB[1], mateRGB[2] = esp.RGB(mate)
		}
	}
	quitado := mate != nil && pesos != nil
	if n == 4 && bpc == 8 && claves == nil && w > 0 && !quitado {
		if conv := convertirTintas(esp, dmin, dmax); conv != nil {
			f := porFilas
			if f == nil && enMemoria == nil && s != nil && ven.entera() && h*bytesFila <= maxImagenEntera {
				enMemoria = d.ImagenEntera(s, h*bytesFila)
			}
			if px := enMemoria; f == nil && len(px) >= h*bytesFila {
				f = &filasImagen{n: 4, nueva: func() func(int, []byte) {
					return func(y int, dst []byte) { copy(dst, px[y*bytesFila:]) }
				}}
			}
			br, enMemoria = &lectorPerezoso{de: nuevoLectorTintas(br, w, conv), tam: 3 * w * h}, nil
			if f != nil {
				porFilas = &filasImagen{n: 3, nueva: func() func(int, []byte) {
					fila, cmyk := f.nueva(), make([]byte, 4*w)
					return func(y int, dst []byte) {
						fila(y, cmyk)
						conv(dst, cmyk)
					}
				}}
			}
			n, esp, icc, rapido = 3, esRGB{}, nil, true
			fila = fila[:3*w]
		}
	}
	// Colores precalculados para índices de 8 bits o menos.
	var tablaIdx [][3]float32
	if n == 1 && bpc <= 8 && !rapido && !esMascara && !quitado {
		tablaIdx = make([][3]float32, int(maxv)+1)
		for v := range tablaIdx {
			r, g, b := esp.RGB([]float64{dmin[0] + float64(v)*(dmax[0]-dmin[0])/maxv})
			tablaIdx[v] = [3]float32{r, g, b}
		}
	}
	hecha := false // ya reducida, por otro camino
	if rapido && pesos == nil && enMemoria == nil && s != nil && ven.entera() && len(s.Raw) > minReducirParalelo && flateSimple(d, s, w, n) {
		pedirPx()
		if reducirParalelo(s.Raw, img, w, h, n, conPredictor(d, s)) {
			hecha = true
		} else {
			// Se sigue por el camino normal (que ya sabe tratar datos rotos).
			clear(img.px)
		}
	}
	unBit := bpc == 1 && n == 1 && pesos == nil
	leidasBits := 0
	if unBit {
		var val [2]muestraBit
		for v := range val {
			m := &val[v]
			m.a = 1
			if esMascara { // la muestra 0 se pinta, salvo con /Decode [1 0]
				if (v == 1) != (len(dec) >= 2 && dec[0] == 1) {
					m.a = 0
				}
				continue
			}
			r, g, b := esp.RGB([]float64{dmin[0] + float64(v)*(dmax[0]-dmin[0])})
			m.r, m.g, m.b = float64(r), float64(g), float64(b)
			if claves != nil && uint32(v) >= claves[0] && uint32(v) <= claves[1] {
				m.a = 0
			}
		}
		if jb != nil {
			jb.val, jb.cortes = [2]muestraBit{val[1], val[0]}, nuevosCortesBits(cx, jb.w)
			if leidasBits = h; porFilasBits {
				img.bits = jb
			} else {
				jb.reducir(img)
			}
		} else if bytesFila*h > maxOctetosBits {
			leidasBits = reducirBitsSeguido(img, br, bytesFila, w, h, val)
		} else {
			datos := enMemoria
			var llegan *filasLlegando
			if datos != nil {
			} else if porFilasBits && (filtro == "CCITTFaxDecode" || filtro == "CCF") && bytesFila*h >= minBitsLlegando && runtime.NumCPU() >= 4 {
				datos, llegan = leerBitsLlegando(d, r, bytesFila, h)
			} else {
				datos = leerBits(br, bytesFila*h)
			}
			if porFilasBits {
				img.bits = &filasBits{datos: datos, llegan: llegan, paso: bytesFila, w: w, h: min(h, len(datos)/bytesFila), val: val, cortes: nuevosCortesBits(cx, w), c: it.c}
			} else {
				reducirBits(img, datos, bytesFila, w, h, val)
			}
			leidasBits = len(datos) / bytesFila
		}
		hecha = true
	}
	leidas := h
	if !hecha {
		seguidas := false
		if porFilas == nil && enMemoria == nil {
			// Entera en memoria se puede repartir. Si faltan datos, se sigue con los que hay.
			if seguidas = h*len(fila) > maxImagenEntera; !seguidas {
				if s != nil && ven.entera() && filtro != "JBIG2Decode" && len(fila) == bytesFila {
					enMemoria = d.ImagenEntera(s, h*bytesFila)
				}
				if enMemoria == nil {
					enMemoria = leerHasta(br, h*len(fila))
				}
			}
		}
		if porFilas == nil && !seguidas {
			px, paso := enMemoria, len(fila)
			leidas = min(h, len(px)/paso)
			porFilas = &filasImagen{n: n, paso: paso, nueva: func() func(int, []byte) {
				return func(y int, dst []byte) { copy(dst, px[y*paso:]) }
			}}
			if bpc == 8 {
				porFilas.todo = px
			}
		}
		f := porFilas
		if seguidas {
			f = &filasImagen{n: n, paso: len(fila), seguidas: true, nueva: func() func(int, []byte) {
				return func(y int, dst []byte) {
					if _, err := io.ReadFull(br, dst); err != nil {
						clear(dst)
						leidas = min(leidas, y)
						f.acabada = true
					}
				}
			}}
		}
		if rapido {
			if pesos != nil {
				f = pesos.pesar(f, w, h)
			}
			if porFilasOct && !hecha && pesos == nil && !seguidas && leidas == h && (n == 1 || n == 3) {
				img.px = nil
				img.bits = &filasBits{oct: f, icc: icc, w: w, h: h, c: it.c}
			} else {
				pedirPx()
				f.reducir(img, w, leidas)
			}
		} else {
			pedirPx()
			m := &muestrasImagen{n: n, bpc: bpc, esp: esp, dmin: dmin, dmax: dmax, maxv: maxv, tabla: tablaIdx, claves: claves, pesos: pesos, w: w, h: h}
			if quitado {
				m.mate = mate
			}
			var q *filasImagen
			if tablaIdx != nil && claves == nil && pesos == nil && !seguidas {
				q = filasDePaleta(f, tablaIdx, w, bpc)
			}
			if q != nil {
				q.reducir(img, w, leidas)
			} else {
				m.reducir(img, f, leidas)
			}
		}
		if seguidas && leidas < h {
			clear(img.px[4*ow*min(int(cy.de[leidas])+1, oh):])
		}
	}
	if pesos != nil {
		pesos.dividir(img, w, h, m != nil && mascara == nil)
	}
	if foto != nil && img.bits == nil && !comun {
		foto.soltar()
	}
	if icc != nil && rapido && img.bits == nil && mate == nil {
		icc.convertir(img.px)
	}
	// Los datos truncados dejan partes transparentes.
	img.opaca = !esMascara && claves == nil && (!hecha && leidas == h || hecha && (!unBit || leidasBits >= h))
	img.conMascara = img.conMascara || claves != nil
	if m != nil && mascara == nil { // la han puesto los pesos
		img.opaca, img.conMascara, img.blanda = false, true, !esStencil
	}
	// Máscara suave o máscara explícita.
	if jp != nil && jp.alfa != nil {
		aplicarMascaraImagen(img, jp.mascara(img), false)
		img.conMascara, img.blanda = true, opacidadJPX(d, dic) != 0
	} else if mascara != nil {
		if m := mascara(); m != nil {
			img.ponerMascara(m, tx, ty, esStencil)
			img.conMascara, img.blanda = true, !esStencil
			if mate != nil && !quitado {
				img.quitarMate(mateRGB)
			}
		}
		if icc != nil && rapido && mate != nil {
			icc.convertir(img.px)
		}
	}
	return img
}

// restoCCITT: los octetos de las filas que le falten a un CCITT. No se pintan si es una máscara; si no, son del color más claro.
func restoCCITT(esp EspacioColor, dec []float64, esMascara bool) byte {
	uno := len(dec) < 2 || dec[0] != 1
	if !esMascara {
		dmin, dmax := rangosMuestra(esp, dec, 1, 1)
		r0, g0, b0 := esp.RGB(dmin)
		r1, g1, b1 := esp.RGB(dmax)
		uno = r1+g1+b1 >= r0+g0+b0
	}
	if uno {
		return 0xFF
	}
	return 0
}

// clavesColor: la máscara por clave de color (8.9.6.4). No se pintan las muestras con todos los componentes, sin decodificar, dentro
// de sus rangos. Una /SMask manda más.
func clavesColor(d *pdf.Doc, dic pdf.Dict) (claves []uint32) {
	if mk, ok := d.Resolver(dic["Mask"]).(pdf.Array); ok && d.Str(dic["SMask"]) == nil {
		for _, v := range d.Nums(mk) {
			claves = append(claves, uint32(max(v, 0)))
		}
	}
	return
}

// aLaVez empieza a hacer f en otro hilo; lo que devuelve espera a que acabe y da el resultado.
func aLaVez[V any](f func() V) func() V {
	var v V
	var fallo any
	fin := make(chan struct{})
	go func() {
		defer close(fin)
		defer func() { fallo = recover() }()
		v = f()
	}()
	return func() V {
		<-fin
		if fallo != nil {
			panic(fallo)
		}
		return v
	}
}

// lectorPerezoso es un bufio.Reader que no reserva su búfer hasta que se lee de él. tam es lo que se espera leer: una página
// puede llevar miles de imágenes de unos pocos octetos.
type lectorPerezoso struct {
	de  io.Reader
	tam int
	br  *bufio.Reader
}

func (l *lectorPerezoso) Read(p []byte) (int, error) {
	if l.br == nil {
		l.br = bufio.NewReaderSize(l.de, min(max(l.tam, 512), 1<<20))
	}
	return l.br.Read(p)
}

// mascaraImagen da la máscara de la imagen dic, y si es de las que dicen dónde se pinta (8.9.6.3). Una /Mask que no se declara así
// cuenta como una /SMask.
func mascaraImagen(d *pdf.Doc, dic pdf.Dict) (m *pdf.Stream, explicita bool) {
	if m = d.Str(dic["SMask"]); m == nil {
		if m = d.Str(dic["Mask"]); m != nil {
			explicita = d.Resolver(m.Dict["ImageMask"]) == true
		}
	}
	return m, explicita
}

// sinMascaras devuelve dic sin las máscaras que tenga: la imagen que hace de máscara no puede tener otra, que podría
// ser ella misma.
func sinMascaras(d *pdf.Doc, dic pdf.Dict) pdf.Dict {
	if d.Str(dic["SMask"]) == nil && d.Str(dic["Mask"]) == nil {
		return dic
	}
	dic = maps.Clone(dic)
	delete(dic, "SMask")
	delete(dic, "Mask")
	return dic
}

// volcarSumas pasa a colores una fila de sumas de bytes (n canales). filas es el peso de las filas sumadas.
func volcarSumas(o []float32, acc []uint64, cx *cortesEje, filas int64, n int) {
	for x := 0; x < cx.n(); x++ {
		den := float32(cx.peso(x)*filas) * 255
		if den <= 0 {
			continue
		}
		if n == 3 {
			o[4*x], o[4*x+1], o[4*x+2] = float32(acc[3*x])/den, float32(acc[3*x+1])/den, float32(acc[3*x+2])/den
		} else {
			v := float32(acc[x]) / den
			o[4*x], o[4*x+1], o[4*x+2] = v, v, v
		}
		o[4*x+3] = 1
	}
}

// maxMuestrasPesadas: las de una imagen, como mucho, para pesar cada una con su opacidad.
const maxMuestrasPesadas = 1 << 32

// ejeMascara: las salidas que tiene, en un eje, una imagen con su máscara. Son las de la imagen o, si no se reduce en él y la
// máscara es más fina, las de ella, para no perder el contorno.
type ejeMascara struct {
	n             int
	a, b          float64 // la salida i empieza en la fracción a+b·i del eje
	total, x0, x1 int     // de qué muestras salen: de todas las del eje, las de [x0, x1)
	fina          bool    // son las de la máscara
}

// ejeDeMascara: c reparte las muestras de la imagen, de r en r, que son las que hay desde x0 de total (0, todas). La máscara tiene m
// en ese eje y se leen las de [m0, m1) (0, todas); lado es rejilla.mx o my.
func ejeDeMascara(c *cortesEje, r, total, x0, m, lado, m0, m1 int) ejeMascara {
	if total == 0 {
		total, x0 = len(c.de), 0
	}
	if r > 1 || lado == 0 || m <= total {
		return ejeMascara{n: c.n(), a: float64(x0) / float64(total), b: float64(r) / float64(total), total: total, x0: x0, x1: x0 + len(c.de)}
	}
	if m1 == 0 {
		m1 = m
	}
	r = max(m/lado, 1)
	return ejeMascara{n: (m1 - m0 + r - 1) / r, a: float64(m0) / float64(m), b: float64(r) / float64(m), total: m, x0: m0, x1: m1, fina: true}
}

// bordes da la fracción del eje entero en que empieza cada salida, y al final en la que acaba la última. c son los cortes de la
// imagen.
func (t ejeMascara) bordes(c *cortesEje) []float64 {
	f := make([]float64, t.n+1)
	for i := range f {
		if t.fina {
			f[i] = min(t.a+t.b*float64(i), 1)
		} else {
			f[i] = (float64(t.x0) + float64(c.e[i])/unCorte) / float64(t.total)
		}
	}
	return f
}

// cercanas: la muestra en que cae el centro de cada salida, de las n que hay desde x0 de un eje de total.
func cercanas(bordes []float64, total, x0, n int) []int {
	l := make([]int, len(bordes)-1)
	for i := range l {
		l[i] = min(max(int((bordes[i]+bordes[i+1])/2*float64(total))-x0, 0), n-1)
	}
	return l
}

// quitarMate deshace la mezcla previa de los colores con el mate m (11.6.5.3): c = m + (c' - m) / alfa.
func (m *imagenDec) quitarMate(mate [3]float32) {
	for i := 0; i+3 < len(m.px); i += 4 {
		if a := m.px[i+3]; a > 0 && a < 1 {
			for k, q := range mate {
				m.px[i+k] = min(max(q+(m.px[i+k]-q)/a, 0), 1)
			}
		}
	}
}

// rangosMuestra da, por componente, los valores de la muestra 0 y de la mayor, maxv: los de dec, el /Decode de la imagen, o los
// propios del espacio de color.
func rangosMuestra(esp EspacioColor, dec []float64, n int, maxv float64) (dmin, dmax []float64) {
	_, indexado := esp.(*esIndexado)
	dmin, dmax = make([]float64, n), make([]float64, n)
	for c := range n {
		if indexado {
			dmax[c] = maxv
		} else {
			dmin[c], dmax[c] = limites(esp, c)
		}
		if len(dec) >= 2*c+2 {
			dmin[c], dmax[c] = dec[2*c], dec[2*c+1]
		}
	}
	return dmin, dmax
}

func esDecodeNormal(dmin, dmax []float64) bool {
	for c := range dmin {
		if dmin[c] != 0 || dmax[c] != 1 {
			return false
		}
	}
	return true
}

// media del canal c en el rectángulo [u0, u1) x [v0, v1), en muestras de m.
func (m *imagenDec) media(c int, u0, u1, v0, v1 float64) float32 {
	var suma, peso float64
	for j := int(max(v0, 0)); j < m.h && float64(j) < v1; j++ {
		fj := min(v1, float64(j+1)) - max(v0, float64(j))
		for i := int(max(u0, 0)); i < m.w && float64(i) < u1; i++ {
			f := fj * (min(u1, float64(i+1)) - max(u0, float64(i)))
			suma += f * float64(m.px[4*(j*m.w+i)+c])
			peso += f
		}
	}
	if peso <= 0 {
		return 0
	}
	return float32(suma / peso)
}

// aplicarMascaraImagen multiplica el alfa de img por la máscara m, que tapa lo mismo, sin cambiarle las salidas.
func aplicarMascaraImagen(img, m *imagenDec, esStencil bool) {
	eje := func(c *cortesEje) ejeMascara { return ejeMascara{n: c.n(), total: len(c.de), x1: len(c.de)} }
	img.ponerMascara(m, eje(img.cx), eje(img.cy), esStencil)
}

// ponerMascara multiplica el alfa de la imagen, que pasa a tener las salidas tx x ty, por el de la máscara m. Si m no está ya
// repartida en ellas, a cada una le toca la media de su trozo o, en una imagen sin reducir, la muestra en que cae.
func (img *imagenDec) ponerMascara(m *imagenDec, tx, ty ejeMascara, esStencil bool) {
	img.opaca = false
	canal := 0 // gris
	if esStencil {
		canal = 3 // ya invertido: 1 donde se pinta
	}
	bx, by := tx.bordes(img.cx), ty.bordes(img.cy)
	mw, mh, mx0, my0 := m.w, m.h, 0, 0
	if !m.ven.entera() {
		mw, mh, mx0, my0 = m.ven.w, m.ven.h, m.ven.x0, m.ven.y0
	}
	reducida := img.cx.n() != len(img.cx.de) || img.cy.n() != len(img.cy.de)
	xs, ys := cercanas(bx, mw, mx0, m.w), cercanas(by, mh, my0, m.h)
	opacidades := func(y int, a []float32) {
		k := m.px[4*ys[y]*m.w:][:4*m.w]
		for x, i := range xs {
			a[x] = k[4*i+canal]
		}
	}
	if m.exacta || m.cx == img.cx && m.cy == img.cy {
		opacidades = func(y int, a []float32) {
			k := m.px[4*y*m.w:][:4*m.w]
			for x := range a {
				a[x] = k[4*x+canal]
			}
		}
	} else if img.exacta || reducida || tx.b*float64(mw) > 1.01 || ty.b*float64(mh) > 1.01 {
		opacidades = func(y int, a []float32) {
			v0, v1 := by[y]*float64(mh)-float64(my0), by[y+1]*float64(mh)-float64(my0)
			for x := range a {
				a[x] = m.media(canal, bx[x]*float64(mw)-float64(mx0), bx[x+1]*float64(mw)-float64(mx0), v0, v1)
			}
		}
	}
	if !tx.fina && !ty.fina {
		paralelo(0, ty.n, tx.n*ty.n, func(ya, yb int) {
			a := make([]float32, tx.n)
			for y := ya; y < yb; y++ {
				opacidades(y, a)
				o := img.px[4*y*tx.n:][:4*tx.n]
				for x, v := range a {
					o[4*x+3] *= v
				}
			}
		})
		poolPix.guardar(m.px) // nadie más la tiene
		return
	}
	// Las muestras de la imagen se repiten en las salidas de la máscara, en el sitio de ella si vale.
	de := func(t ejeMascara, bordes []float64, total, x0, n int) []int {
		if t.fina {
			return cercanas(bordes, total, x0, n)
		}
		l := make([]int, t.n)
		for i := range l {
			l[i] = i
		}
		return l
	}
	w, h := len(img.cx.de), len(img.cy.de)
	if !img.ven.entera() {
		w, h = img.ven.w, img.ven.h
	}
	xs2, ys2 := de(tx, bx, w, img.ven.x0, img.w), de(ty, by, h, img.ven.y0, img.h)
	px := m.px
	if !m.exacta {
		px = make([]float32, 4*tx.n*ty.n)
	}
	paralelo(0, ty.n, tx.n*ty.n, func(ya, yb int) {
		a := make([]float32, tx.n)
		for y := ya; y < yb; y++ {
			opacidades(y, a)
			o, fila := px[4*y*tx.n:][:4*tx.n], img.px[4*ys2[y]*img.w:][:4*img.w]
			for x, i := range xs2 {
				p := (*[4]float32)(fila[4*i:])
				*(*[4]float32)(o[4*x:]) = [4]float32{p[0], p[1], p[2], p[3] * a[x]}
			}
		}
	})
	poolPix.guardar(img.px) // aún no la tiene nadie más
	img.w, img.h, img.px = tx.n, ty.n, px
	if !img.ven.entera() || !m.ven.entera() {
		img.ven = ventana{w: tx.total, h: ty.total, x0: tx.x0, y0: ty.x0, x1: tx.x1, y1: ty.x1}
	}
}

func leerMuestra(fila []byte, i, bpc int) uint32 {
	switch bpc {
	case 8:
		if i < len(fila) {
			return uint32(fila[i])
		}
		return 0
	case 16:
		if 2*i+1 < len(fila) {
			return uint32(fila[2*i])<<8 | uint32(fila[2*i+1])
		}
		return 0
	}
	bit := i * bpc
	b := bit >> 3
	if b >= len(fila) {
		return 0
	}
	sh := 8 - bpc - (bit & 7)
	return uint32(fila[b]>>uint(sh)) & (1<<uint(bpc) - 1)
}

// abreviaturaEspacio traduce los nombres abreviados de las imágenes en línea.
func abreviaturaEspacio(o any) any {
	if n, ok := o.(pdf.Name); ok {
		switch n {
		case "G":
			return pdf.Name("DeviceGray")
		case "RGB":
			return pdf.Name("DeviceRGB")
		case "CMYK":
			return pdf.Name("DeviceCMYK")
		case "I":
			return pdf.Name("Indexed")
		}
	}
	if a, ok := o.(pdf.Array); ok && len(a) > 0 {
		if n, ok := a[0].(pdf.Name); ok && n == "I" {
			b := append(pdf.Array{pdf.Name("Indexed")}, a[1:]...)
			if len(b) > 1 {
				b[1] = abreviaturaEspacio(b[1])
			}
			return b
		}
	}
	return o
}

// imagenEnLinea lee BI ... ID datos EI y la dibuja. Devuelve la posición tras EI.
func (it *Interprete) imagenEnLinea(b []byte, i int) int {
	it.pintarFondo() // no pasa por operador
	it.releaseGlyphs()
	it.vaciarPend()
	it.dest.vaciarCola()
	dic := pdf.Dict{}
	for {
		if i = pdf.SaltarBlancos(b, i); i >= len(b) {
			break
		}
		if i+1 < len(b) && b[i] == 'I' && b[i+1] == 'D' && (i+2 >= len(b) || !pdf.EsRegular(b[i+2])) {
			i += 2
			break
		}
		if b[i] != '/' {
			i++
			continue
		}
		k, j := pdf.LeerNombre(b, i)
		v, j2 := pdf.ObjetoDirecto(b, j)
		if j2 <= j {
			j2 = j + 1
		}
		dic[k] = v
		i = min(j2, len(b))
	}
	if i+1 < len(b) && b[i] == '\r' && b[i+1] == '\n' {
		i += 2
	} else if i < len(b) && pdf.EsBlanco(b[i]) {
		i++
	}
	ini := i
	// Filtros abreviados.
	if f, ok := dic["F"]; ok {
		dic["Filter"] = abreviaturaFiltro(f)
	}
	if p, ok := dic["DP"]; ok {
		dic["DecodeParms"] = p
	}
	st := &pdf.Stream{Dict: dic, Raw: b[ini:]}
	// Los datos dicen dónde acaban, y dentro puede haber cualquier cosa, también un «EI». Si no es verdad, el primer "EI" rodeado
	// de blancos.
	fin := -1
	desde := ini
	f := dic["Filter"]
	if a, ok := f.(pdf.Array); ok && len(a) > 0 {
		f = a[0]
	}
	if f == pdf.Name("DCTDecode") {
		if k := bytes.Index(b[ini:], []byte{0xFF, 0xD9}); k >= 0 {
			desde = ini + k + 2 // en un JPEG, después de su marca de fin
		}
	}
	it.doc.FilterEnd(st, it.largoEnLinea(dic), func(k int) bool {
		e := pdf.SaltarBlancos(b, ini+k)
		if e+1 >= len(b) || b[e] != 'E' || b[e+1] != 'I' || e+2 < len(b) && pdf.EsRegular(b[e+2]) {
			return false
		}
		fin = e
		return true
	})
	for k := desde; fin < 0 && k+1 < len(b); k++ {
		if b[k] == 'E' && b[k+1] == 'I' && (k == desde || pdf.EsBlanco(b[k-1])) && (k+2 >= len(b) || pdf.EsBlanco(b[k+2])) && esContenido(b[k+2:]) {
			fin = k
			break
		}
	}
	// Hay quien no deja ningún blanco entre los datos y el EI.
	for k := desde; fin < 0 && k+1 < len(b); k++ {
		if b[k] == 'E' && b[k+1] == 'I' && (k+2 >= len(b) || pdf.EsBlanco(b[k+2])) && esContenido(b[k+2:]) {
			fin = k
		}
	}
	if fin < 0 {
		return len(b)
	}
	st.Raw = b[ini:fin]
	ctm := it.gs.CTM
	if !it.enGlifo {
		ctm = ajustarPixeles(ctm)
	}
	pix := Rect{0, 0, 1, 1}.Transformar(ctm).Pixeles()
	if lim := it.limite().Interseca(pix); !lim.Vacio() && it.oculto == 0 {
		// Una imagen en línea no se guarda para otra vez: puede reducirse justo para su sitio aunque sea pequeña, que
		// es lo que necesitan las letras de mapa de bits para leerse.
		w, h := it.entero(dic, "Width", "W"), it.entero(dic, "Height", "H")
		g := rejillaBloques(w, h, math.Hypot(ctm[0], ctm[1]), math.Hypot(ctm[2], ctm[3]))
		if inv, ok := ctm.Inversa(); ok {
			if ge, ok := rejillaExacta(w, h, ctm, inv, pix, 0); ok {
				g = ge
			}
			if it.entero(dic, "BitsPerComponent", "BPC") != 1 || w*h > minVentanaBits {
				g = g.asomar(w, h, 0, 0, minVentana, inv, lim)
			}
		}
		if img := it.decodificar(st, dic, g, it.recursos, false); img != nil {
			it.dibujarImagen(img, ctm, ctm, lim, pix)
		}
	}
	return fin + 2
}

// largoEnLinea son los octetos que ocupan los datos de una imagen en línea sin filtro; negativo si no se sabe.
func (it *Interprete) largoEnLinea(dic pdf.Dict) int {
	get := func(corto, largo pdf.Name) any {
		if v, ok := dic[corto]; ok {
			return v
		}
		return dic[largo]
	}
	w, _ := pdf.Int(get("W", "Width"))
	h, _ := pdf.Int(get("H", "Height"))
	bpc, n := 1, 1
	if m, _ := get("IM", "ImageMask").(bool); !m {
		bpc, _ = pdf.Int(get("BPC", "BitsPerComponent"))
		cs := get("CS", "ColorSpace")
		if cs == nil {
			return -1
		}
		e := it.c.espacio(it.doc, abreviaturaEspacio(cs), it.recursos)
		if e == nil {
			return -1
		}
		n = e.N()
	}
	if !medible(w, h) || bpc <= 0 || bpc > 16 {
		return -1
	}
	return (w*n*bpc + 7) / 8 * h
}

// esContenido: lo que sigue a un EI parece contenido y no los datos de la imagen, donde EI puede salir por azar.
func esContenido(b []byte) bool {
	for _, c := range b[:min(len(b), 12)] {
		if c >= 0x7F || c < ' ' && !pdf.EsBlanco(c) {
			return false
		}
	}
	return true
}

func abreviaturaFiltro(o any) any {
	mapa := map[pdf.Name]pdf.Name{"AHx": "ASCIIHexDecode", "A85": "ASCII85Decode", "LZW": "LZWDecode",
		"Fl": "FlateDecode", "RL": "RunLengthDecode", "CCF": "CCITTFaxDecode", "DCT": "DCTDecode"}
	switch v := o.(type) {
	case pdf.Name:
		if m, ok := mapa[v]; ok {
			return m
		}
		return v
	case pdf.Array:
		out := pdf.Array{}
		for _, x := range v {
			out = append(out, abreviaturaFiltro(x))
		}
		return out
	}
	return o
}

// flateSimple: el flujo lleva un único FlateDecode, sin predictor o con uno PNG para w muestras de n octetos.
func flateSimple(d *pdf.Doc, s *pdf.Stream, w, n int) bool {
	f := d.Resolver(s.Dict["Filter"])
	if a, ok := f.(pdf.Array); ok {
		if len(a) != 1 {
			return false
		}
		f = d.Resolver(a[0])
	}
	if nm, ok := f.(pdf.Name); !ok || (nm != "FlateDecode" && nm != "Fl") {
		return false
	}
	_, p := d.UltimoFiltro(s)
	num := func(k pdf.Name, def int) int {
		if v, ok := pdf.Int(d.Resolver(p[k])); ok {
			return v
		}
		return def
	}
	switch pred := num("Predictor", 1); {
	case pred <= 1:
		return true
	case pred == 2:
		return false
	}
	return num("Colors", 1) == n && num("BitsPerComponent", 8) == 8 && num("Columns", 1) == w
}

func conPredictor(d *pdf.Doc, s *pdf.Stream) bool {
	_, p := d.UltimoFiltro(s)
	v, ok := pdf.Int(d.Resolver(p["Predictor"]))
	return ok && v > 1
}

// reducirParalelo descomprime en paralelo una imagen de 8 bits (n = 1 o 3 componentes) y la reduce
// directamente en img, con sus cortes. png: las filas llevan predictor PNG.
func reducirParalelo(raw []byte, img *imagenDec, w, h, n int, png bool) bool {
	ow, oh := img.w, img.h
	cx, cy := img.cx, img.cy
	bytesFila := int64(w * n)
	suma := make([]uint64, oh*n*ow)
	cerrojos := make([]sync.Mutex, oh)
	piscina := sync.Pool{New: func() any { s := make([]uint64, n*ow); return &s }}
	// sumar añade los octetos b de la fila y, desde el ini.
	sumar := func(y, ini int, b []byte, loc []uint64) {
		o0, o1 := cx.sumarFila(b, ini, n, loc)
		for v, p := range [2]int32{cy.p[y], cy.siguiente(y)} {
			if p <= 0 {
				continue
			}
			oy := int(cy.de[y]) + v
			cerrojos[oy].Lock()
			fila := suma[oy*n*ow : (oy+1)*n*ow]
			for i := n * o0; i < n*o1; i++ {
				fila[i] += loc[i] * uint64(p)
			}
			cerrojos[oy].Unlock()
		}
		clear(loc[n*o0 : n*o1])
	}
	if png {
		des := pdf.NuevoDesfiltroPNG(w*n, n, h, func(y int, b []byte) {
			lp := piscina.Get().(*[]uint64)
			sumar(y, 0, b, *lp)
			piscina.Put(lp)
		})
		if _, err := pdf.InflarParalelo(raw, des.Poner); err != nil || !des.Completo() {
			return false
		}
	} else {
		total, err := pdf.InflarParalelo(raw, func(off int64, b []byte) {
			lp := piscina.Get().(*[]uint64)
			for len(b) > 0 {
				y := off / bytesFila
				if y >= int64(h) {
					break
				}
				ini := off - y*bytesFila
				k := min(int64(len(b)), bytesFila-ini)
				sumar(int(y), int(ini), b[:k], *lp)
				off += k
				b = b[k:]
			}
			piscina.Put(lp)
		})
		if err != nil || total < bytesFila*int64(h) {
			return false
		}
	}
	for oy := 0; oy < oh; oy++ {
		volcarSumas(img.px[4*oy*ow:4*(oy+1)*ow], suma[oy*n*ow:(oy+1)*n*ow], cx, cy.peso(oy), n)
	}
	return true
}

// sumarCanales suma los bytes de p por canal (p[0] es del canal c0) en acc.
func sumarCanales(p []byte, c0, n int, acc []uint32) {
	if n == 1 {
		s, i := sumarGris(p)
		for _, v := range p[i:] {
			s += uint32(v)
		}
		acc[0] += s
		return
	}
	i := 0
	for c := c0; c%3 != 0 && i < len(p); c++ {
		acc[c] += uint32(p[i])
		i++
	}
	var t [3]uint32
	i += sumarRGB(p[i:], &t)
	r, g, b := t[0], t[1], t[2]
	for ; i+2 < len(p); i += 3 {
		r += uint32(p[i])
		g += uint32(p[i+1])
		b += uint32(p[i+2])
	}
	for c := 0; i < len(p); c++ {
		acc[c] += uint32(p[i])
		i++
	}
	acc[0] += r
	acc[1] += g
	acc[2] += b
}
