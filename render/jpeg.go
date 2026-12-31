package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// Lector de JPEG secuenciales y progresivos.
//
// De un archivo correcto da lo mismo, octeto a octeto, que image/jpeg, pero reparte el trabajo: un hilo lee los códigos de Huffman y los demás
// hacen las transformadas; con marcas de reinicio, o si se encuentra por dónde cortar (ver arranques), cada tramo se lee aparte; y en los progresivos, cada pasada empieza en
// cuanto acaban las que tocan sus mismos coeficientes. Los colores no se convierten hasta que alguien pide las filas.
//
// De uno estropeado sale lo que hay y lo demás queda en gris, como en los lectores que usan libjpeg: se busca la marca
// siguiente, lo que no es un código vale cero y donde se acaban los datos se acaba el tramo.

var errJPEG = errors.New("jpeg: no hay nada que leer")

type compJPEG struct {
	id     byte
	h, v   int
	tq     byte
	bw, bh int        // bloques por fila y por columna, con los de relleno
	filas  [][]byte   // los píxeles de cada fila de bloques; la que falta es gris
	plano  []byte     // todas seguidas, si se han pedido de una vez
	coefs  [][]int16  // los coeficientes de cada fila de bloques, si llegan en varias pasadas; en la que falta son cero
	vista  bool       // ha salido en alguna pasada
	q      *[64]int32 // la tabla que había en la primera
}

type lectorJPEG struct {
	b    []byte
	w, h int
	g    rejilla
	esc  int // cada bloque se guarda como 8>>esc píxeles por lado
	// porBloque: coeficientes que se guardan de cada bloque de una progresiva, todos o solo el primero.
	porBloque int
	// Con datos para todos los bloques, sus filas se piden de una vez. Si no, según llegan: la memoria no puede depender de unas
	// medidas que dice cualquiera.
	entera bool
	mu     sync.Mutex // de las filas que se piden según llegan
	comp   []compJPEG
	maxH   int
	maxV   int
	mxx    int
	myy    int
	q      [4]*[64]int32 // por columnas, como los coeficientes
	dc     [4]*tablaDC
	ac     [4]*tablaAC
	ri     int
	prog   bool

	arit   bool       // con códigos aritméticos (ver jpegarith.go)
	cond   [2][4]byte // lo que dice de ellos cada tabla
	beyond atomic.Int64

	jfif, adobe bool
	transf      byte

	pasadas []*pasadaJPEG
}

// zigzagJPEG: el lugar de cada coeficiente en un bloque guardado por columnas.
var zigzagJPEG = func() (t [64]uint8) {
	f, c := 0, 0
	for i := range t {
		t[i] = uint8(8*c + f)
		switch {
		case (f+c)&1 == 0: // hacia arriba
			if c == 7 {
				f++
			} else if f == 0 {
				c++
			} else {
				f, c = f-1, c+1
			}
		case f == 7:
			c++
		case c == 0:
			f++
		default:
			f, c = f+1, c-1
		}
	}
	return
}()

// ---------------------------------------------------------------- códigos

// codigosJPEG: una tabla de Huffman para los códigos largos.
type codigosJPEG struct {
	tope  [18]uint32 // primer código de más de n bits, alineado a 16 bits
	resta [17]int32
	vals  [256]byte
	n     int
}

func (c *codigosJPEG) largo(a uint64) (v byte, n int) {
	x := uint32(a >> 48)
	for n = 1; n <= 16; n++ {
		if x < c.tope[n] {
			return c.vals[(int32(x>>(16-n))+c.resta[n])&255], n
		}
	}
	return 0, 0
}

const bitsTablaJPEG = 10

type tablaDC struct {
	codigosJPEG
	t [1 << bitsTablaJPEG]uint16 // valor<<8 | bits
}

// tablaAC: por los siguientes bits, bits que se gastan (los 8 de abajo), ceros que se saltan (4), qué es (4) y el valor o
// cuántos bits tiene (16).
type tablaAC struct {
	codigosJPEG
	t [1 << bitsTablaJPEG]uint32
}

const (
	acValor = 1 << 12 // el valor va en la propia entrada
	acBits  = 1 << 13 // el valor va detrás del código
	acFin   = 1 << 14 // fin de bloque (o de varios)
)

func (c *codigosJPEG) leer(cuenta, vals []byte) error {
	cod, k := uint32(0), 0
	for n := 1; n <= 16; n++ {
		c.resta[n] = int32(k) - int32(cod)
		k += int(cuenta[n-1])
		cod += uint32(cuenta[n-1])
		if cod > 1<<n {
			return errJPEG
		}
		if cuenta[n-1] > 0 {
			c.tope[n] = cod << (16 - n)
		}
		cod <<= 1
	}
	copy(c.vals[:], vals)
	c.n = k
	return nil
}

func nuevaTablaDC(cuenta, vals []byte) (*tablaDC, error) {
	t := &tablaDC{}
	if err := t.codigosJPEG.leer(cuenta, vals); err != nil {
		return nil, err
	}
	for i := range t.t {
		if v, n := t.largo(uint64(i) << (64 - bitsTablaJPEG)); n > 0 && n <= bitsTablaJPEG {
			t.t[i] = uint16(v)<<8 | uint16(n)
		}
	}
	return t, nil
}

func nuevaTablaAC(cuenta, vals []byte) (*tablaAC, error) {
	t := &tablaAC{}
	if err := t.codigosJPEG.leer(cuenta, vals); err != nil {
		return nil, err
	}
	for i := range t.t {
		a := uint64(i) << (64 - bitsTablaJPEG)
		if v, n := t.largo(a); n > 0 && n <= bitsTablaJPEG {
			t.t[i] = entradaAC(v, n)
			if s := int(v & 15); s > 0 && n+s <= bitsTablaJPEG {
				t.t[i] = uint32(uint16(extender(a<<n, s)))<<16 | acValor | uint32(v>>4)<<8 | uint32(n+s)
			}
		}
	}
	return t, nil
}

func entradaAC(v byte, n int) uint32 {
	e := uint32(v>>4)<<8 | uint32(n)
	switch {
	case v&15 != 0:
		return e | acBits | uint32(v&15)<<16
	case v>>4 != 15:
		return e | acFin
	}
	return e // dieciséis ceros
}

// extender: el número con signo de los s primeros bits de a (F.2.2.1).
func extender(a uint64, s int) int32 {
	v := int32(a >> (64 - s))
	if int64(a) >= 0 {
		v += int32(-1)<<s + 1
	}
	return v
}

// bitsJPEG lee bits de un tramo de datos comprimidos. Los n primeros de a (por arriba) están por leer. Pasado el final da
// ceros, y falsos cuenta cuántos.
type bitsJPEG struct {
	b      []byte
	p      int
	a      uint64
	n      int
	falsos int
}

func (r *bitsJPEG) rellenar() {
	if r.p+8 <= len(r.b) {
		v := binary.BigEndian.Uint64(r.b[r.p:])
		if (^v-0x0101010101010101)&v&0x8080808080808080 == 0 { // ningún 0xFF
			r.a |= v >> r.n
			k := (64 - r.n) >> 3
			r.p += k
			r.n += k << 3
			return
		}
	}
	for r.n <= 56 {
		if r.p >= len(r.b) {
			r.falsos += 8
			r.n += 8
			continue
		}
		c := r.b[r.p]
		r.p++
		if c == 0xFF { // detrás va el cero de relleno (ver finTramo), quizá con más 0xFF delante
			for r.p < len(r.b) && r.b[r.p] == 0xFF {
				r.p++
			}
			r.p++
		}
		// Puede haber ahí bits de una lectura de ocho octetos: los mismos.
		r.a |= uint64(c) << (56 - r.n)
		r.n += 8
	}
}

// pasado dice si se han usado bits de más allá del final.
func (r *bitsJPEG) pasado() bool { return r.n < r.falsos }

// finTramo: dónde acaban los datos comprimidos que empiezan en p, y el código de la marca que hay detrás. Los dos son
// len(b) si no hay más.
func finTramo(b []byte, p int) (fin, marca int) {
	for p < len(b) {
		k := bytes.IndexByte(b[p:], 0xFF)
		if k < 0 {
			break
		}
		p += k
		m := p + 1
		for m < len(b) && b[m] == 0xFF {
			m++
		}
		if m >= len(b) || b[m] != 0 {
			return p, min(m, len(b))
		}
		p = m + 1
	}
	return len(b), len(b)
}

// bloque lee un bloque entero de una imagen secuencial en c, que está a ceros. Devuelve si tiene algo más que el primer
// coeficiente.
func (r *bitsJPEG) bloque(c *[64]int16, dc *tablaDC, ac *tablaAC, ant *int32) (lleno, bien bool) {
	if r.n < 32 {
		r.rellenar()
	}
	var s, k int
	if e := dc.t[r.a>>(64-bitsTablaJPEG)]; e != 0 {
		s, k = int(e>>8), int(e&255)
	} else {
		v, n := dc.largo(r.a)
		if n == 0 {
			return false, false
		}
		s, k = int(v), n
	}
	if s > 16 {
		return false, false
	}
	r.a <<= k
	r.n -= k
	if s > 0 {
		*ant += extender(r.a, s)
		r.a <<= s
		r.n -= s
	}
	if *ant != int32(int16(*ant)) {
		return false, false
	}
	c[0] = int16(*ant)
	a, n := r.a, r.n
	for z := 1; z < 64; z++ {
		if n < 32 {
			r.a, r.n = a, n
			r.rellenar()
			a, n = r.a, r.n
		}
		e := ac.t[a>>(64-bitsTablaJPEG)]
		if e&acValor != 0 {
			z += int(e >> 8 & 15)
			if z > 63 {
				return false, false
			}
			a <<= e & 63
			n -= int(e & 63)
			c[zigzagJPEG[z]] = int16(e >> 16)
			lleno = true
			continue
		}
		if e == 0 {
			v, k := ac.largo(a)
			if k == 0 {
				return false, false
			}
			e = entradaAC(v, k)
		}
		a <<= e & 63
		n -= int(e & 63)
		switch {
		case e&acBits != 0:
			z += int(e >> 8 & 15)
			if z > 63 {
				return false, false
			}
			s := int(e >> 16)
			c[zigzagJPEG[z]] = int16(extender(a, s))
			lleno = true
			a <<= s
			n -= s
		case e&acFin != 0:
			if e>>8&15 != 0 {
				return false, false // varios bloques de golpe: solo en las progresivas
			}
			r.a, r.n = a, n
			return lleno, true
		default:
			z += 15
		}
	}
	r.a, r.n = a, n
	return lleno, true
}

// codigo lee un código. Si lo que viene no es ninguno, gasta 17 bits y vale cero.
func (r *bitsJPEG) codigo(c *codigosJPEG) byte {
	if r.n < 32 {
		r.rellenar()
	}
	v, n := c.largo(r.a)
	if n == 0 {
		n = 17
	}
	r.a <<= n
	r.n -= n
	return v
}

// bloqueRoto es bloque para datos estropeados: lee algo pase lo que pase.
func (r *bitsJPEG) bloqueRoto(c *[64]int16, dc *tablaDC, ac *tablaAC, ant *int32) (lleno bool) {
	if s := int(r.codigo(&dc.codigosJPEG)); s > 0 && s <= 16 {
		*ant += extender(r.a, s)
		r.a <<= s
		r.n -= s
	}
	c[0] = int16(*ant)
	for z := 1; z < 64; z++ {
		v := r.codigo(&ac.codigosJPEG)
		s := int(v & 15)
		z += int(v >> 4)
		if s > 0 {
			c[zigzagJPEG[min(z, 63)]] = int16(extender(r.a, s))
			r.a <<= s
			r.n -= s
			lleno = true
		} else if v>>4 != 15 {
			break
		}
	}
	return lleno
}

// ---------------------------------------------------------------- segmentos

// leerJPEG lee b para reducirlo como dice g. w y h son las medidas que da el PDF.
func leerJPEG(b []byte, w, h int, g rejilla) (*imagenJPEG, error) {
	l := &lectorJPEG{b: b, w: w, h: h, g: g, cond: [2][4]byte{{16, 16, 16, 16}, {5, 5, 5, 5}}}
	if err := l.leer(); err != nil {
		return nil, err
	}
	return l.imagen(), nil
}

func (l *lectorJPEG) leer() error {
	b := l.b
	p := bytes.Index(b[:min(len(b), 1024)], []byte{0xFF, 0xD8}) // puede haber algo delante
	if p < 0 {
		return errJPEG
	}
	p += 2
	for !l.completa() {
		m, d, fin := segmento(b, p)
		if m == 0 {
			break
		}
		p = fin
		switch {
		case m == 0xC0 || m == 0xC1 || m == 0xC2 || m == 0xC9 || m == 0xCA:
			if l.comp == nil {
				l.prog, l.arit = m&7 == 2, m > 0xC8
				l.marco(d, p)
			}
		case m == 0xCC:
			for ; len(d) >= 2; d = d[2:] {
				l.cond[d[0]>>4&1][d[0]&3] = d[1]
			}
		case m == 0xC4:
			l.huffman(d)
		case m == 0xDB:
			l.cuantizacion(d)
		case m == 0xDD:
			if len(d) >= 2 {
				l.ri = int(binary.BigEndian.Uint16(d))
			}
		case m == 0xDA:
			p = l.pasada(d, p)
		case m == 0xE0:
			if len(d) >= 5 {
				l.jfif = string(d[:5]) == "JFIF\x00"
			}
		case m == 0xEE:
			if len(d) >= 12 && string(d[:5]) == "Adobe" {
				l.adobe, l.transf = true, d[11]
			}
		}
	}
	return l.acabar()
}

// segmento busca desde p la siguiente marca con datos detrás, y dice dónde acaban. Lo que haya hasta ella sobra. m es cero si no
// hay más.
func segmento(b []byte, p int) (m byte, d []byte, fin int) {
	for {
		_, k := finTramo(b, p)
		if p = k + 1; p+2 > len(b) || b[k] == 0xD9 {
			return 0, nil, p
		}
		n := int(binary.BigEndian.Uint16(b[p:]))
		if m = b[k]; m < 0xC0 || m >= 0xD0 && m <= 0xD8 || n < 2 {
			continue // no lleva nada detrás, o no es una marca
		}
		if p+n > len(b) {
			return 0, nil, p
		}
		return m, b[p+2 : p+n], p + n
	}
}

// completa dice si ya no hace falta leer más: una secuencial trae cada componente en una sola pasada.
func (l *lectorJPEG) completa() bool {
	return !l.prog && l.comp != nil && !slices.ContainsFunc(l.comp, func(c compJPEG) bool { return !c.vista })
}

// lineas: las de un marco que acaba en p y no las dice. Van en otro segmento detrás de la primera pasada (B.2.5); si no está, las
// del PDF.
func (l *lectorJPEG) lineas(p int) int {
	for {
		m, d, fin := segmento(l.b, p)
		if m == 0 {
			return l.h
		}
		if m == 0xDC && len(d) >= 2 {
			return int(binary.BigEndian.Uint16(d))
		}
		p = fin
	}
}

// marco lee las medidas y los componentes, en d, del que acaba en p. Si no son de los que se saben leer, como si no estuviera.
func (l *lectorJPEG) marco(d []byte, p int) {
	if len(d) < 6 || d[0] != 8 || len(d) < 6+3*int(d[5]) {
		return
	}
	nc := int(d[5])
	h, w := int(binary.BigEndian.Uint16(d[1:])), int(binary.BigEndian.Uint16(d[3:]))
	if h == 0 {
		h = l.lineas(p)
	}
	if w == 0 || h == 0 || nc < 1 || nc > 4 {
		return
	}
	var c []compJPEG
	l.maxH, l.maxV = 1, 1
	for i := range nc {
		x := compJPEG{id: d[6+3*i], h: int(d[7+3*i] >> 4), v: int(d[7+3*i] & 15), tq: d[8+3*i]}
		if nc == 1 {
			x.h, x.v = 1, 1
		}
		if x.tq > 3 || x.h < 1 || x.h > 4 || x.v < 1 || x.v > 4 {
			return
		}
		c = append(c, x)
		l.maxH, l.maxV = max(l.maxH, x.h), max(l.maxV, x.v)
	}
	l.mxx, l.myy = (w+8*l.maxH-1)/(8*l.maxH), (h+8*l.maxV-1)/(8*l.maxV)
	bloques := 0
	for i := range c {
		c[i].bw, c[i].bh = l.mxx*c[i].h, l.myy*c[i].v
		c[i].filas = make([][]byte, c[i].bh)
		bloques += c[i].bw * c[i].bh
	}
	l.comp = c
	l.medir(w, h, 64*bloques)
}

// Muestras a partir de las que una imagen se guarda reducida, si en la página sale más pequeña, y a partir de las que se
// guarda reducida siempre. De una progresiva con más de maxCoefsJPEG solo se guarda el primer coeficiente de cada bloque.
var (
	muestrasJPEG    = 1 << 27
	maxMuestrasJPEG = 1 << 30
	maxCoefsJPEG    = 1 << 28
)

// medir decide cómo se guarda una imagen de w x h, con n muestras entre todos los componentes.
func (l *lectorJPEG) medir(w, h, n int) {
	if n > muestrasJPEG && l.g.nx == 0 && l.w > 0 && l.h > 0 { // g se hizo con las medidas del PDF, que pueden ser otras
		l.g.rx, l.g.ry = max(l.g.rx, l.g.rx*w/l.w), max(l.g.ry, l.g.ry*h/l.h)
	}
	l.w, l.h = w, h
	for l.esc < 3 && n>>(2*l.esc) > muestrasJPEG && (n>>(2*l.esc) > maxMuestrasJPEG || l.g.deja(w, h, l.esc+1)) {
		l.esc++
	}
	// Un bloque gasta al menos dos bits, o uno en la primera pasada de una progresiva.
	l.entera, l.porBloque = n/64 <= 4*len(l.b), 64
	if l.prog || l.arit {
		l.entera = n/64 <= 8*len(l.b)
		if n > maxCoefsJPEG {
			l.esc, l.porBloque = 3, 1
		}
	}
	l.g = l.g.entre(l.esc)
}

// entre da la rejilla de una imagen que llega reducida e veces a la mitad.
func (g rejilla) entre(e int) rejilla {
	if g.nx == 0 {
		g.rx, g.ry = max(1, g.rx>>e), max(1, g.ry>>e)
	}
	if v := &g.ven; !v.entera() {
		v.w, v.h, v.x0, v.y0, v.x1, v.y1 = mitades(v.w, e), mitades(v.h, e), v.x0>>e, v.y0>>e, mitades(v.x1, e), mitades(v.y1, e)
	}
	return g
}

// mitades parte n a la mitad e veces, hacia arriba.
func mitades(n, e int) int { return (n + 1<<e - 1) >> e }

// pedir da n elementos por bloque para cada fila de bloques de un componente, seguidas en todo.
func pedir[T any](c *compJPEG, todo []T, n int) [][]T {
	f := make([][]T, c.bh)
	n *= c.bw
	for y := range f {
		f[y] = todo[y*n : (y+1)*n : (y+1)*n]
	}
	return f
}

func (l *lectorJPEG) pedirPlano(c *compJPEG) {
	if l.entera && c.plano == nil {
		n := 64 >> (2 * l.esc)
		c.plano = planosJPEG.tomar(n * c.bw * c.bh)
		c.filas = pedir(c, c.plano, n)
	}
}

func (l *lectorJPEG) pedirCoefs(c *compJPEG) {
	if c.coefs == nil && l.entera {
		c.coefs = pedir(c, make([]int16, l.porBloque*c.bw*c.bh), l.porBloque)
	} else if c.coefs == nil {
		c.coefs = make([][]int16, c.bh)
	}
}

// fila da la fila de bloques y de c para escribir en ella.
func (l *lectorJPEG) fila(c *compJPEG, y int) []byte {
	if l.entera {
		return c.filas[y]
	}
	return l.filaNueva(c, y)
}

func (l *lectorJPEG) filaNueva(c *compJPEG, y int) []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c.filas[y] == nil {
		c.filas[y] = bytes.Repeat([]byte{128}, c.bw*64>>(2*l.esc))
	}
	return c.filas[y]
}

func (l *lectorJPEG) filaCoefs(c *compJPEG, y int) []int16 {
	if l.entera {
		return c.coefs[y]
	}
	return l.coefsNuevos(c, y)
}

func (l *lectorJPEG) coefsNuevos(c *compJPEG, y int) []int16 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c.coefs[y] == nil {
		c.coefs[y] = make([]int16, l.porBloque*c.bw)
	}
	return c.coefs[y]
}

// huffman lee tablas de códigos hasta la primera que no se entienda; las de antes siguen valiendo.
func (l *lectorJPEG) huffman(d []byte) {
	for len(d) >= 17 {
		n := 0
		for _, v := range d[1:17] {
			n += int(v)
		}
		cl, i := d[0]>>4, d[0]&15
		if cl > 1 || i > 3 || n > 256 || len(d) < 17+n {
			return
		}
		if cl == 0 {
			if t, err := nuevaTablaDC(d[1:17], d[17:17+n]); err == nil {
				l.dc[i] = t
			}
		} else if t, err := nuevaTablaAC(d[1:17], d[17:17+n]); err == nil {
			l.ac[i] = t
		}
		d = d[17+n:]
	}
}

// deFabrica: las tablas del anexo K del T.81, que son las que valen si no llega otra. Los fotogramas de un vídeo las callan.
var deFabrica = sync.OnceValue(func() *lectorJPEG {
	l := &lectorJPEG{}
	l.huffman([]byte("\x00\x00\x01\x05\x01\x01\x01\x01\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b" +
		"\x10\x00\x02\x01\x03\x03\x02\x04\x03\x05\x05\x04\x04\x00\x00\x01\x7d\x01\x02\x03\x00\x04\x11\x05\x12\x21\x31\x41\x06" +
		"\x13\x51\x61\x07\x22\x71\x14\x32\x81\x91\xa1\x08\x23\x42\xb1\xc1\x15\x52\xd1\xf0\x24\x33\x62\x72\x82\x09\x0a\x16\x17" +
		"\x18\x19\x1a\x25\x26\x27\x28\x29\x2a\x34\x35\x36\x37\x38\x39\x3a\x43\x44\x45\x46\x47\x48\x49\x4a\x53\x54\x55\x56\x57" +
		"\x58\x59\x5a\x63\x64\x65\x66\x67\x68\x69\x6a\x73\x74\x75\x76\x77\x78\x79\x7a\x83\x84\x85\x86\x87\x88\x89\x8a\x92\x93" +
		"\x94\x95\x96\x97\x98\x99\x9a\xa2\xa3\xa4\xa5\xa6\xa7\xa8\xa9\xaa\xb2\xb3\xb4\xb5\xb6\xb7\xb8\xb9\xba\xc2\xc3\xc4\xc5" +
		"\xc6\xc7\xc8\xc9\xca\xd2\xd3\xd4\xd5\xd6\xd7\xd8\xd9\xda\xe1\xe2\xe3\xe4\xe5\xe6\xe7\xe8\xe9\xea\xf1\xf2\xf3\xf4\xf5" +
		"\xf6\xf7\xf8\xf9\xfa\x01\x00\x03\x01\x01\x01\x01\x01\x01\x01\x01\x01\x00\x00\x00\x00\x00\x00\x01\x02\x03\x04\x05\x06" +
		"\x07\x08\x09\x0a\x0b\x11\x00\x02\x01\x02\x04\x04\x03\x04\x07\x05\x04\x04\x00\x01\x02\x77\x00\x01\x02\x03\x11\x04\x05" +
		"\x21\x31\x06\x12\x41\x51\x07\x61\x71\x13\x22\x32\x81\x08\x14\x42\x91\xa1\xb1\xc1\x09\x23\x33\x52\xf0\x15\x62\x72\xd1" +
		"\x0a\x16\x24\x34\xe1\x25\xf1\x17\x18\x19\x1a\x26\x27\x28\x29\x2a\x35\x36\x37\x38\x39\x3a\x43\x44\x45\x46\x47\x48\x49" +
		"\x4a\x53\x54\x55\x56\x57\x58\x59\x5a\x63\x64\x65\x66\x67\x68\x69\x6a\x73\x74\x75\x76\x77\x78\x79\x7a\x82\x83\x84\x85" +
		"\x86\x87\x88\x89\x8a\x92\x93\x94\x95\x96\x97\x98\x99\x9a\xa2\xa3\xa4\xa5\xa6\xa7\xa8\xa9\xaa\xb2\xb3\xb4\xb5\xb6\xb7" +
		"\xb8\xb9\xba\xc2\xc3\xc4\xc5\xc6\xc7\xc8\xc9\xca\xd2\xd3\xd4\xd5\xd6\xd7\xd8\xd9\xda\xe2\xe3\xe4\xe5\xe6\xe7\xe8\xe9" +
		"\xea\xf2\xf3\xf4\xf5\xf6\xf7\xf8\xf9\xfa"))
	return l
})

func (l *lectorJPEG) cuantizacion(d []byte) {
	for len(d) > 0 {
		i, k := d[0]&15, 1+int(d[0]>>4)
		if i > 3 || k > 2 || len(d) < 1+64*k {
			return
		}
		q := new([64]int32)
		for z := range q {
			if k == 1 {
				q[zigzagJPEG[z]] = int32(d[1+z])
			} else {
				q[zigzagJPEG[z]] = int32(binary.BigEndian.Uint16(d[1+2*z:]))
			}
		}
		l.q[i] = q
		d = d[1+64*k:]
	}
}

// ---------------------------------------------------------------- pasadas

type compPasada struct {
	*compJPEG
	i      int
	uh, uv int // bloques por unidad en esta pasada
	dc     *tablaDC
	ac     *tablaAC
	tdc    byte
	tac    byte
}

type pasadaJPEG struct {
	comp           []compPasada
	z0, z1, ah, al int
	tramos         [][]byte // pueden faltar los últimos
	porTramo       int      // unidades en cada uno
	total          int
	ancho          int // unidades por fila
	bloques        int // por unidad
	cabe           int // unidades en un lote
	cond           [2][4]byte
	hecha          chan struct{}
}

// pasada lee la que empieza en p, con la cabecera d, y dice dónde acaba. Si la cabecera no se entiende, se salta.
func (l *lectorJPEG) pasada(d []byte, p int) int {
	if l.comp == nil || len(d) < 1 || d[0] == 0 || int(d[0]) > len(l.comp) || len(d) < 1+2*int(d[0]) {
		return p
	}
	s := &pasadaJPEG{z1: 63, cond: l.cond}
	n := int(d[0])
	if l.prog {
		if len(d) < 4+2*n {
			return p
		}
		s.z0, s.z1, s.ah, s.al = int(d[1+2*n]), int(d[2+2*n]), int(d[3+2*n]>>4), int(d[3+2*n]&15)
		if s.z0 == 0 && s.z1 != 0 || s.z0 > s.z1 || s.z1 > 63 || s.z0 > 0 && n > 1 || s.ah != 0 && s.ah != s.al+1 || s.al > 13 {
			return p
		}
	}
	for i := range n {
		id, t := d[1+2*i], d[2+2*i]
		k := -1
		for j := range l.comp { // con los nombres repetidos, por orden
			if k < 0 && l.comp[j].id == id && !slices.ContainsFunc(s.comp, func(o compPasada) bool { return o.i == j }) {
				k = j
			}
		}
		if k < 0 || t>>4 > 3 || t&15 > 3 {
			return p
		}
		c := compPasada{compJPEG: &l.comp[k], i: k, uh: 1, uv: 1, dc: l.dc[t>>4], ac: l.ac[t&15], tdc: t >> 4, tac: t & 15}
		if n > 1 {
			c.uh, c.uv = c.h, c.v
		}
		faltaDC, faltaAC := s.z0 == 0 && s.ah == 0 && c.dc == nil && !l.arit, s.z1 > 0 && c.ac == nil && !l.arit
		if faltaDC {
			c.dc = deFabrica().dc[t>>4]
		}
		if faltaAC {
			c.ac = deFabrica().ac[t&15]
		}
		if c.q == nil && l.q[c.tq] == nil && !l.prog || faltaDC && c.dc == nil || faltaAC && c.ac == nil {
			return p
		}
		s.bloques += c.uh * c.uv
		s.comp = append(s.comp, c)
	}
	s.cabe = max(1, bloquesLote/s.bloques)
	s.ancho, s.total = l.mxx, l.mxx*l.myy
	if n == 1 {
		aw, ah := l.enBloques(s.comp[0].compJPEG)
		s.ancho, s.total = aw, aw*ah
	}
	s.porTramo = s.total
	if l.ri > 0 {
		s.porTramo = min(l.ri, s.total)
	}
	p = l.partir(s, p)
	for _, c := range s.comp {
		c.vista = true
		if c.q == nil {
			c.q = l.q[c.tq]
		}
		if l.prog || l.arit {
			l.pedirCoefs(c.compJPEG)
		} else {
			l.pedirPlano(c.compJPEG)
		}
	}
	if !l.prog && !l.arit {
		l.directa(s)
	} else if s.z0 == 0 || l.porBloque > 1 {
		l.lanzar(s)
	}
	return p
}

// partir corta los datos de una pasada, que empiezan en p, por sus marcas de reinicio, y dice dónde acaban. Si una marca no es
// la que toca se decide como libjpeg: si es de las dos siguientes, o de otra cosa, espera, y el tramo queda vacío; si es de
// las dos anteriores, o no es nada, se salta con lo que tenga detrás; y si no, vale.
func (l *lectorJPEG) partir(s *pasadaJPEG, p int) int {
	b := l.b
	fin, m := finTramo(b, p)
	s.tramos = append(s.tramos, b[p:fin:fin])
	for k := 1; k*s.porTramo < s.total; {
		if m >= len(b) || b[m] >= 0xC0 && b[m] < 0xD0 || b[m] > 0xD7 {
			break // ya no hay más
		}
		dif := (b[m] - 0xD0 - byte(k-1)) & 7
		switch {
		case b[m] < 0xC0 || dif >= 6:
			_, m = finTramo(b, m+1)
			continue
		case dif == 1 || dif == 2:
			s.tramos = append(s.tramos, nil)
		default:
			p = m + 1
			fin, m = finTramo(b, p)
			s.tramos = append(s.tramos, b[p:fin:fin])
		}
		k++
	}
	return m - 1
}

// enBloques: los bloques de un componente que tienen algo de la imagen.
func (l *lectorJPEG) enBloques(c *compJPEG) (w, h int) {
	return ((l.w*c.h+l.maxH-1)/l.maxH + 7) / 8, ((l.h*c.v+l.maxV-1)/l.maxV + 7) / 8
}

// lote: unidades (MCU) seguidas de una pasada directa, ya leídas y por transformar.
// bloquesLote: los que lleva un lote.
const bloquesLote = 768

var lotesJPEG prestados[loteJPEG]

// loteJPEG: los coeficientes de uno prestado están a cero, salvo los usados.
type loteJPEG struct {
	ini, n int
	c      []int16
	lleno  []bool
	usado  int // coeficientes que pueden no ser cero
}

func nuevoLote() *loteJPEG {
	t := lotesJPEG.tomar()
	if t.c == nil {
		t.c, t.lleno = make([]int16, 64*bloquesLote), make([]bool, bloquesLote)
	}
	return t
}

// gris deja en t las unidades [ini, ini+n) sin nada.
func (s *pasadaJPEG) gris(t *loteJPEG, ini, n int) {
	clear(t.c[:t.usado])
	clear(t.lleno)
	t.ini, t.n, t.usado = ini, n, 0
}

// leer lee en t las siguientes n unidades del tramo de r, y dice si quedan datos para las que van detrás.
func (s *pasadaJPEG) leer(r *bitsJPEG, ant *[4]int32, t *loteJPEG, ini, n int) bool {
	clear(t.c[:t.usado])
	t.ini, t.n, t.usado = ini, n, 64*s.bloques*n
	r0, ant0 := *r, *ant
	k, bien := 0, true
	for m := 0; m < n && bien; m++ {
		for i := range s.comp {
			c := &s.comp[i]
			for range c.uh * c.uv {
				if t.lleno[k], bien = r.bloque((*[64]int16)(t.c[64*k:]), c.dc, c.ac, &ant[i]); !bien {
					break
				}
				k++
			}
			if !bien {
				break
			}
		}
	}
	if bien && !r.pasado() {
		return true
	}
	// Algo está mal: otra vez desde el principio, con más paciencia.
	*r, *ant = r0, ant0
	s.gris(t, ini, n)
	t.usado = 64 * s.bloques * n
	k = 0
	for range n {
		for i := range s.comp {
			c := &s.comp[i]
			for range c.uh * c.uv {
				t.lleno[k] = r.bloqueRoto((*[64]int16)(t.c[64*k:]), c.dc, c.ac, &ant[i])
				k++
			}
		}
		if r.pasado() {
			return false
		}
	}
	return true
}

// tramo deja en los planos las unidades [m, fin), que están en r. Las que no lleguen quedan en gris, como están ya las filas que
// se piden según llegan.
func (l *lectorJPEG) tramo(s *pasadaJPEG, t *loteJPEG, r bitsJPEG, ant [4]int32, m, fin int) {
	hay := len(r.b) > 0
	for n := 0; m < fin; m += n {
		n = min(s.cabe, fin-m)
		if hay {
			hay = s.leer(&r, &ant, t, m, n)
		} else if l.entera {
			s.gris(t, m, n)
		} else {
			return
		}
		l.transformar(s, t)
	}
}

// directa lee una pasada de una secuencial y deja los píxeles en los planos.
func (l *lectorJPEG) directa(s *pasadaJPEG) {
	if n := (s.total + s.porTramo - 1) / s.porTramo; n > 1 {
		if !l.entera {
			n = len(s.tramos)
		}
		paralelo(0, n, 64*s.bloques*s.total, func(ta, tb int) {
			t := nuevoLote()
			defer lotesJPEG.devolver(t)
			for k := ta; k < tb; k++ {
				var r bitsJPEG
				if k < len(s.tramos) {
					r.b = s.tramos[k]
				}
				l.tramo(s, t, r, [4]int32{}, k*s.porTramo, min((k+1)*s.porTramo, s.total))
			}
		})
		return
	}
	jpegEnCurso.Add(1)
	defer jpegEnCurso.Add(-1)
	as := l.arranques(s)
	if espiaArranques != nil {
		espiaArranques(s, as)
	}
	if as != nil {
		paralelo(0, len(as), 64*s.bloques*s.total, func(ka, kb int) {
			t := nuevoLote()
			defer lotesJPEG.devolver(t)
			for k := ka; k < kb; k++ {
				fin := s.total
				if k+1 < len(as) {
					fin = as[k+1].m
				}
				l.tramo(s, t, as[k].r, as[k].ant, as[k].m, fin)
			}
		})
		return
	}
	hilos := runtime.NumCPU()
	r, ant := bitsJPEG{b: s.tramos[0]}, [4]int32{}
	if s.total <= s.cabe || hilos == 1 {
		t := nuevoLote()
		defer lotesJPEG.devolver(t)
		l.tramo(s, t, r, ant, 0, s.total)
		return
	}
	n := min(hilos-1, 4, (s.total+s.cabe-1)/s.cabe)
	libres, listos := make(chan *loteJPEG, n+2), make(chan *loteJPEG, n+2)
	for range n + 2 {
		libres <- nil
	}
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range listos {
				l.transformar(s, t)
				libres <- t
			}
		}()
	}
	hay := len(r.b) > 0
	for m := 0; m < s.total && (hay || l.entera); m += s.cabe {
		t := <-libres
		if t == nil {
			t = nuevoLote()
		}
		if hay {
			hay = s.leer(&r, &ant, t, m, min(s.cabe, s.total-m))
		} else {
			s.gris(t, m, min(s.cabe, s.total-m))
		}
		listos <- t
	}
	close(listos)
	wg.Wait()
	close(libres)
	for t := range libres {
		if t != nil {
			lotesJPEG.devolver(t)
		}
	}
}

func (l *lectorJPEG) transformar(s *pasadaJPEG, t *loteJPEG) {
	k := 0
	for m := t.ini; m < t.ini+t.n; m++ {
		mx, my := m%s.ancho, m/s.ancho
		for i := range s.comp {
			c := &s.comp[i]
			paso := 8 * c.bw
			for j := range c.uh * c.uv {
				b := (*[64]int16)(t.c[64*k:])
				dst, x := l.fila(c.compJPEG, my*c.uv+j/c.uh), mx*c.uh+j%c.uh
				if l.esc > 0 {
					l.reducido(b, c.q, t.lleno[k], dst, x, c.bw)
				} else if t.lleno[k] {
					idctBloque(b, c.q, dst[8*x:], paso)
				} else {
					idctPlano(int32(b[0])*c.q[0], dst[8*x:], paso)
				}
				k++
			}
		}
	}
}

// reducido deja en dst, una fila de bw bloques, el bloque x con la media de cada cuadro de 1<<esc píxeles de lado. Si no está lleno,
// solo trae el primer coeficiente.
func (l *lectorJPEG) reducido(b *[64]int16, q *[64]int32, lleno bool, dst []byte, x, bw int) {
	lado := 8 >> l.esc
	paso := lado * bw
	dst = dst[lado*x:]
	if l.esc == 3 || !lleno {
		v := byte(max(0, min(255, (int32(b[0])*q[0]+4)>>3+128)))
		for y := range lado {
			f := dst[y*paso:][:lado]
			for i := range f {
				f[i] = v
			}
		}
		return
	}
	var t [64]byte
	idctBloque(b, q, t[:], 8)
	const pares = 0x00FF00FF00FF00FF
	for y := range lado {
		suma := uint64(0) // cuatro sumas de 16 bits, o dos de 32
		for k := range 1 << l.esc {
			f := binary.LittleEndian.Uint64(t[8*(y<<l.esc+k):])
			suma += f&pares + f>>8&pares
		}
		if l.esc == 2 {
			suma = suma&0xFFFF0000FFFF + suma>>16&0xFFFF0000FFFF
		}
		f := dst[y*paso:][:lado]
		for i := range f {
			f[i] = byte((suma>>(64/lado*i)&0xFFFF + 1<<(2*l.esc-1)) >> (2 * l.esc))
		}
	}
}

// lanzar lee una pasada parcial en otro hilo, cuando acaben las anteriores que tocan lo mismo.
func (l *lectorJPEG) lanzar(s *pasadaJPEG) {
	var antes []*pasadaJPEG
	for _, o := range l.pasadas {
		if s.z0 > o.z1 || o.z0 > s.z1 {
			continue
		}
		for _, c := range s.comp {
			for _, d := range o.comp {
				if c.i == d.i {
					antes = append(antes, o)
				}
			}
		}
	}
	s.hecha = make(chan struct{})
	l.pasadas = append(l.pasadas, s)
	go func() {
		defer close(s.hecha)
		for _, o := range antes {
			<-o.hecha
		}
		paralelo(0, len(s.tramos), 64*s.total, func(a, b int) {
			for k := a; k < b; k++ {
				if l.arit {
					l.arithmetic(s, k)
				} else {
					l.leerParcial(s, k)
				}
			}
		})
	}()
}

// acabar espera a las pasadas de una progresiva y saca sus píxeles.
func (l *lectorJPEG) acabar() error {
	for _, s := range l.pasadas {
		<-s.hecha
	}
	if !slices.ContainsFunc(l.comp, func(c compJPEG) bool { return c.vista }) {
		return errJPEG
	}
	for i := range l.comp {
		c := &l.comp[i]
		q := c.q
		if q == nil {
			q = l.q[c.tq] // ha llegado más tarde
		}
		if c.coefs == nil || q == nil {
			continue
		}
		l.pedirPlano(c)
		aw, ah := l.enBloques(c)
		paralelo(0, ah, 64*aw*ah, func(ya, yb int) {
			for y := ya; y < yb; y++ {
				f := c.coefs[y]
				if f == nil {
					continue
				}
				dst := l.fila(c, y)
				for x := range aw {
					if l.esc == 0 {
						idctBloque((*[64]int16)(f[64*x:]), q, dst[8*x:], 8*c.bw)
						continue
					}
					var b [64]int16
					copy(b[:], f[l.porBloque*x:][:l.porBloque])
					l.reducido(&b, q, true, dst, x, c.bw)
				}
			}
		})
		c.coefs = nil
	}
	return nil
}

// leerParcial lee el tramo k de una pasada de una progresiva, que solo trae una parte de los coeficientes. Si se acaban los
// datos, los que falten se quedan como estaban.
func (l *lectorJPEG) leerParcial(s *pasadaJPEG, k int) {
	r := &bitsJPEG{b: s.tramos[k]}
	if len(r.b) == 0 {
		return
	}
	var ant [4]int32
	ini, fin := k*s.porTramo, min((k+1)*s.porTramo, s.total)
	if len(s.comp) > 1 { // solo el primer coeficiente
		for m := ini; m < fin && !r.pasado(); m++ {
			mx, my := m%l.mxx, m/l.mxx
			for i := range s.comp {
				c := &s.comp[i]
				for j := range c.h * c.v {
					f := l.filaCoefs(c.compJPEG, my*c.v+j/c.h)
					r.primero(&f[l.porBloque*(mx*c.h+j%c.h)], c.dc, &ant[i], s)
				}
			}
		}
		return
	}
	c := &s.comp[0]
	faltan := 0 // bloques seguidos que ya no traen nada
	for m := ini; m < fin && !r.pasado(); m++ {
		if faltan > 0 && s.ah == 0 {
			m += faltan - 1
			faltan = 0
			continue
		}
		f := l.filaCoefs(c.compJPEG, m/s.ancho)[l.porBloque*(m%s.ancho):]
		switch {
		case s.z0 == 0:
			r.primero(&f[0], c.dc, &ant[0], s)
		case s.ah == 0:
			r.banda((*[64]int16)(f), c.ac, s, &faltan)
		default:
			r.afinar((*[64]int16)(f), c.ac, s, &faltan)
		}
	}
}

// primero lee el primer coeficiente de un bloque de una progresiva, o un bit más de él.
func (r *bitsJPEG) primero(c *int16, dc *tablaDC, ant *int32, s *pasadaJPEG) {
	if s.ah != 0 {
		if r.n < 1 {
			r.rellenar()
		}
		if int64(r.a) < 0 {
			*c |= 1 << s.al
		}
		r.a <<= 1
		r.n--
		return
	}
	if r.n < 32 {
		r.rellenar()
	}
	v := byte(0)
	if e := dc.t[r.a>>(64-bitsTablaJPEG)]; e != 0 {
		v = byte(e >> 8)
		r.a <<= e & 255
		r.n -= int(e & 255)
	} else {
		v = r.codigo(&dc.codigosJPEG)
	}
	if v > 0 && v <= 16 {
		*ant += extender(r.a, int(v))
		r.a <<= v
		r.n -= int(v)
	}
	*c = int16(*ant << s.al)
}

// tanda: cuántos bloques más acaban ya, con el código de fin e.
func (r *bitsJPEG) tanda(e int) int {
	if e == 0 {
		return 0
	}
	v := int(r.a >> (64 - e))
	r.a <<= e
	r.n -= e
	return 1<<e + v - 1
}

// banda lee por primera vez los coeficientes z0..z1 de un bloque.
func (r *bitsJPEG) banda(b *[64]int16, ac *tablaAC, s *pasadaJPEG, faltan *int) {
	for z := s.z0; z <= s.z1; z++ {
		if r.n < 32 {
			r.rellenar()
		}
		e := ac.t[r.a>>(64-bitsTablaJPEG)]
		if e == 0 {
			e = entradaAC(r.codigo(&ac.codigosJPEG), 0)
		}
		r.a <<= e & 63
		r.n -= int(e & 63)
		ceros := int(e >> 8 & 15)
		var x int32
		switch {
		case e&acValor != 0:
			x = int32(int16(e >> 16))
		case e&acBits != 0:
			k := int(e >> 16)
			x = extender(r.a, k)
			r.a <<= k
			r.n -= k
		case e&acFin != 0:
			*faltan = r.tanda(ceros)
			return
		default:
			z += 15
			continue
		}
		z += ceros
		b[zigzagJPEG[min(z, 63)]] = int16(x << s.al)
	}
}

// afinar lee un bit más de los coeficientes z0..z1 de un bloque (G.1.2.3).
func (r *bitsJPEG) afinar(b *[64]int16, ac *tablaAC, s *pasadaJPEG, faltan *int) {
	uno := int16(1) << s.al
	z := s.z0
	// saltar pasa por encima de n ceros, afinando lo que no lo es, y se queda en el siguiente cero.
	saltar := func(n int) {
		for ; z <= s.z1; z++ {
			p := &b[zigzagJPEG[z]]
			if *p == 0 {
				if n == 0 {
					return
				}
				n--
				continue
			}
			if r.n < 1 {
				r.rellenar()
			}
			if int64(r.a) < 0 {
				if *p >= 0 {
					*p += uno
				} else {
					*p -= uno
				}
			}
			r.a <<= 1
			r.n--
		}
	}
	if *faltan == 0 {
		for ; z <= s.z1; z++ {
			v := r.codigo(&ac.codigosJPEG)
			ceros, x := int(v>>4), int16(0)
			if v&15 != 0 {
				if x = -uno; int64(r.a) < 0 {
					x = uno
				}
				r.a <<= 1
				r.n--
			} else if ceros != 15 {
				*faltan = r.tanda(ceros) + 1
				break
			}
			saltar(ceros)
			if x != 0 {
				b[zigzagJPEG[min(z, 63)]] = x
			}
		}
	}
	if *faltan > 0 {
		*faltan--
		saltar(-1)
	}
}

// ---------------------------------------------------------------- filas

// imagenJPEG da las filas de un JPEG ya leído, con los colores como los espera un PDF: gris, RGB o tintas tal cual.
type imagenJPEG struct {
	w, h, nc int
	g        rejilla // la que se pidió, para estas medidas
	esc      int     // si llega reducida (ver lectorJPEG)
	gris     []byte  // una fila de las que faltan
	comp     []compJPEG
	maxH     int
	maxV     int
	ycc      bool // los tres primeros son YCbCr
	adobe    bool // lo dice la marca de Adobe
}

func (l *lectorJPEG) imagen() *imagenJPEG {
	m := &imagenJPEG{w: mitades(l.w, l.esc), h: mitades(l.h, l.esc), g: l.g, esc: l.esc, nc: len(l.comp), comp: l.comp, maxH: l.maxH, maxV: l.maxV, adobe: l.adobe}
	for _, c := range l.comp {
		if c.plano == nil {
			m.gris = bytes.Repeat([]byte{128}, max(len(m.gris), 8*c.bw))
		}
	}
	switch c := l.comp; {
	case l.adobe:
		m.ycc = m.nc >= 3 && l.transf != 0
	case m.nc == 3:
		m.ycc = l.jfif || c[0].id != 'R' || c[1].id != 'G' || c[2].id != 'B'
	}
	return m
}

// colorTransform: el PDF dice con /ColorTransform si los tres primeros componentes son YCbCr. La marca de Adobe manda más (tabla 13).
func (m *imagenJPEG) colorTransform(si bool) {
	if m.nc >= 3 && !m.adobe {
		m.ycc = si
	}
}

// filasJPEG es lo que necesita un hilo para sacar filas.
type filasJPEG struct {
	*imagenJPEG
	ancha [4][]byte // la última fila de cada componente que trae menos muestras que píxeles, ampliada
	ya    [4]int    // cuál es, más uno
	rgb   []byte
}

func (m *imagenJPEG) lector() *filasJPEG {
	f := &filasJPEG{imagenJPEG: m}
	for i := range m.comp {
		if m.comp[i].h < m.maxH {
			f.ancha[i] = make([]byte, m.w)
		}
	}
	if m.nc == 4 {
		f.rgb = make([]byte, 3*m.w)
	}
	return f
}

// deComp da la fila y de un componente.
func (m *imagenJPEG) deComp(i, y int) []byte {
	c := &m.comp[i]
	f, paso := c.filas[y>>(3-m.esc)], c.bw<<(3-m.esc)
	if f == nil {
		return m.gris[:paso]
	}
	return f[y&(7>>m.esc)*paso:][:paso]
}

// ampliada da la fila y de la imagen en un componente, con una muestra por píxel.
func (f *filasJPEG) ampliada(i, y int) []byte {
	c := &f.comp[i]
	y = y * c.v / f.maxV
	if c.h == f.maxH {
		return f.deComp(i, y)[:f.w]
	}
	if f.ya[i] != y+1 {
		f.ya[i] = y + 1
		ampliarFila(f.ancha[i], f.deComp(i, y), c.h, f.maxH)
	}
	return f.ancha[i]
}

// fila deja en dst la fila y.
func (f *filasJPEG) fila(y int, dst []byte) {
	lum := f.ampliada(0, y)
	if f.nc == 1 {
		copy(dst, lum)
		return
	}
	cb := f.ampliada(1, y)
	if f.nc == 2 {
		for x, v := range lum {
			dst[2*x], dst[2*x+1] = v, cb[x]
		}
		return
	}
	cr := f.ampliada(2, y)
	if f.nc == 3 {
		if f.ycc {
			yccARGB(dst, lum, cb, cr)
			return
		}
		for x, v := range lum {
			dst[3*x], dst[3*x+1], dst[3*x+2] = v, cb[x], cr[x]
		}
		return
	}
	k := f.ampliada(3, y)
	if f.ycc {
		yccARGB(f.rgb, lum, cb, cr)
		for x, v := range k {
			q, p := dst[4*x:4*x+4:4*x+4], f.rgb[3*x:3*x+3:3*x+3]
			q[0], q[1], q[2], q[3] = 255-p[0], 255-p[1], 255-p[2], v
		}
		return
	}
	for x, v := range k {
		q := dst[4*x : 4*x+4 : 4*x+4]
		q[0], q[1], q[2], q[3] = lum[x], cb[x], cr[x], v
	}
}

// ampliarFila repite las muestras de src, h por cada maxH de dst.
func ampliarFila(dst, src []byte, h, maxH int) {
	if 2*h == maxH {
		doblar(dst, src)
		return
	}
	for i := range dst {
		dst[i] = src[i*h/maxH]
	}
}

// pixeles: todas las filas seguidas.
func (m *imagenJPEG) pixeles() []byte {
	paso := m.nc * m.w
	out := make([]byte, paso*m.h)
	paralelo(0, m.h, 2*m.w*m.h, func(a, b int) {
		f := m.lector()
		for y := a; y < b; y++ {
			f.fila(y, out[y*paso:(y+1)*paso])
		}
	})
	return out
}

// almacenPlanos guarda planos de fotos ya usadas para las siguientes. Uno nuevo de varios MB, en Go, se pone a cero en un
// solo hilo o estrena memoria del sistema, y aquí se escribe entero.
type almacenPlanos struct {
	mu    sync.Mutex
	libre [][]byte
	total int
}

var planosJPEG almacenPlanos

const (
	minPlanoGuardado = 1 << 16
	maxPlanos        = 32 << 20 // octetos guardados como mucho
)

// tomar da n octetos con lo que tuvieran.
func (a *almacenPlanos) tomar(n int) []byte {
	a.mu.Lock()
	mejor := -1
	for i, b := range a.libre {
		if cap(b) >= n && cap(b) <= 2*n && (mejor < 0 || cap(b) < cap(a.libre[mejor])) {
			mejor = i
		}
	}
	if mejor < 0 {
		a.mu.Unlock()
		return make([]byte, n)
	}
	b, u := a.libre[mejor], len(a.libre)-1
	a.libre[mejor], a.libre[u] = a.libre[u], nil
	a.libre = a.libre[:u]
	a.total -= cap(b)
	a.mu.Unlock()
	return b[:n]
}

// octetos: lo que ocupan sus píxeles.
func (m *imagenJPEG) octetos() (n int) {
	for _, c := range m.comp {
		if n += cap(c.plano); c.plano == nil {
			for _, f := range c.filas {
				n += cap(f)
			}
		}
	}
	return n
}

// soltar deja los planos para otra foto. Ya no se pueden pedir filas.
func (m *imagenJPEG) soltar() {
	a := &planosJPEG
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range m.comp {
		b := m.comp[i].plano
		m.comp[i].plano, m.comp[i].filas = nil, nil
		if n := cap(b); n >= minPlanoGuardado && n <= maxPlanos {
			for a.total+n > maxPlanos { // fuera los más antiguos
				a.total -= cap(a.libre[0])
				a.libre = append(a.libre[:0], a.libre[1:]...)
			}
			a.libre = append(a.libre, b)
			a.total += n
		}
	}
}
