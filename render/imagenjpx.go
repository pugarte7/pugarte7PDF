package render

import (
	"encoding/binary"
	"math"
	"slices"

	"pugarte7pdf/jpx"
	"pugarte7pdf/pdf"
)

// Imágenes JPEG 2000 (filtro JPXDecode, ISO 32000 7.4.9).

// imagenJPX son las muestras de 8 bits de una, ya en el orden del espacio de color.
type imagenJPX struct {
	w, h, n int
	px      []byte
	alfa    []byte // si el PDF pide usar la opacidad que lleva dentro, o da una clave de color
	esp     EspacioColor
	g       rejilla
}

// margenJPX: muestras por píxel que se dejan, como poco, al saltarse niveles de resolución; el resto de la reducción
// se hace promediando.
const margenJPX = 2

// deja dice si a una imagen de w x h, reducida e veces a la mitad, le quedan esas muestras.
func (g rejilla) deja(w, h, e int) bool {
	k := float64(int(1) << e)
	if g.nx > 0 {
		return float64(w)/k*math.Abs(g.bx) >= margenJPX && float64(h)/k*math.Abs(g.by) >= margenJPX
	}
	return float64(g.rx)/k >= margenJPX && float64(g.ry)/k >= margenJPX
}

// leerJPX decodifica raw a la resolución que hace falta para g. esp es el espacio de color del PDF, o nil si no lo da
// y vale el del fichero. opacidad es la clave /SMaskInData, y mate, el color con que ya va mezclada la imagen si vale 2. claves es la
// máscara por clave de color: aquí, porque cuenta con todos los bits de las muestras.
func leerJPX(raw []byte, esp EspacioColor, g rejilla, opacidad int, claves []uint32, mate ...float64) *imagenJPX {
	im, err := jpx.Abrir(raw)
	if err != nil {
		return nil
	}
	_, indexado := esp.(*esIndexado)
	// La media de unos índices es otro color, y la de unos colores sin multiplicar por su opacidad cuenta los que no se ven: esos
	// se reducen después.
	entera := indexado || im.Paleta != nil || claves != nil && opacidad == 0 ||
		opacidad == 1 && slices.ContainsFunc(im.Canales, func(c jpx.Canal) bool { return c.Tipo == 1 })
	reducir := 0
	dx, dy := im.Paso()
	q := g
	q.rx, q.ry = g.rx/dx, g.ry/dy
	for !entera && reducir < im.Niveles() && q.deja(im.W/dx, im.H/dy, reducir+1) {
		reducir++
	}
	for reducir < im.Niveles() && !im.Cabe(reducir) {
		reducir++
	}
	planos, err := im.Decodificar(reducir)
	if err != nil {
		return nil
	}
	o := &imagenJPX{w: planos[0].W, h: planos[0].H, g: g}
	for _, p := range planos { // con submuestreo manda el más grande
		o.w, o.h = max(o.w, p.W), max(o.h, p.H)
	}
	if g.nx == 0 { // para las muestras que hay: con submuestreo, o si no han llegado, son menos
		o.g.rx, o.g.ry = max(1, g.rx*o.w/im.W), max(1, g.ry*o.h/im.H)
	}
	canales := canalesJPX(im, planos, indexado)

	// Qué canal es cada color y cuál la opacidad.
	var color []int
	alfa, premult := -1, false
	for i := range canales {
		tipo, asoc := 0, i+1
		for _, c := range im.Canales {
			if c.Indice == i {
				tipo, asoc = c.Tipo, c.Asoc
			}
		}
		switch {
		case tipo == 0 && asoc >= 1 && asoc <= len(canales):
			for len(color) < asoc {
				color = append(color, -1)
			}
			color[asoc-1] = i
		case tipo == 1 || tipo == 2:
			if alfa < 0 {
				alfa, premult = i, tipo == 2
			}
		}
	}
	for i, c := range color {
		if c < 0 {
			color[i] = min(i, len(canales)-1)
		}
	}
	if len(color) == 0 {
		color = []int{0}
	}
	var pasar func([]byte)
	if esp == nil || esp.N() > len(color) {
		esp, pasar = espacioDeJPX(im.Espacios, len(color), canales[color[0]].bits)
	}
	o.esp, o.n = esp, esp.N()
	color = color[:o.n]
	if opacidad == 0 {
		alfa = -1
	}
	if claves = claves[:min(len(claves), 2*o.n)]; opacidad != 0 || len(claves) < 2*o.n {
		claves = nil
	}
	o.px = make([]byte, o.w*o.h*o.n)
	if alfa >= 0 || claves != nil {
		o.alfa = make([]byte, o.w*o.h)
	}
	paralelo(0, o.h, len(o.px), func(ya, yb int) {
		var muestras []uint32
		if claves != nil {
			muestras = make([]uint32, o.w)
		}
		for y := ya; y < yb; y++ {
			for i := range len(claves) / 2 {
				canales[color[i]].crudas(y, o.h, muestras)
				for x, v := range muestras {
					if v < claves[2*i] || v > claves[2*i+1] {
						o.alfa[y*o.w+x] = 255
					}
				}
			}
			for c, k := range color {
				canales[k].fila(y, o.w, o.h, o.px[y*o.w*o.n+c:], o.n, !indexado)
			}
			f := o.px[y*o.w*o.n : (y+1)*o.w*o.n]
			if pasar != nil {
				pasar(f)
			}
			if alfa >= 0 {
				a := o.alfa[y*o.w : (y+1)*o.w]
				canales[alfa].fila(y, o.w, o.h, a, 1, true)
				if premult || opacidad == 2 {
					for i := range f {
						if q := a[i/o.n]; q > 0 {
							m := float32(0)
							if len(mate) == o.n {
								m = float32(mate[i%o.n]) * 255
							}
							f[i] = octeto(m + (float32(f[i])-m)*255/float32(q))
						}
					}
				}
			}
		}
	})
	return o
}

// espacioDeJPX da el espacio de una imagen de n canales de color: el primero de los suyos que se conozca o, si no, el que toca a ese
// número (7.4.9). Si el suyo no es de los de un PDF, antes hay que pasar cada fila por la función.
func espacioDeJPX(suyos []jpx.Espacio, n, bits int) (EspacioColor, func([]byte)) {
	alReves := func(f []byte) {
		for i, v := range f {
			f[i] = 255 - v
		}
	}
	for _, s := range suyos {
		if s.Perfil != nil {
			if len(s.Perfil) > 132 {
				if p := leerICC(s.Perfil, n); p != nil {
					return p.simple(), nil
				}
			}
			continue
		}
		var esp EspacioColor
		var pasar func([]byte)
		switch s.Enum { // los de la norma del JPX, en sus dos partes
		case 0: // blanco y negro, y el uno es negro
			esp, pasar = esGray{}, alReves
		case 15, 17:
			esp = esGray{}
		case 1:
			esp, pasar = esRGB{}, deYCC(0.2126, 0.0722, true, 3)
		case 3, 18:
			esp, pasar = esRGB{}, deYCC(0.299, 0.114, false, 3)
		case 4:
			esp, pasar = esRGB{}, deYCC(0.299, 0.114, true, 3)
		case 11: // CMY
			esp, pasar = esRGB{}, alReves
		case 12:
			esp = esCMYK{}
		case 13: // YCCK
			esp, pasar = esCMYK{}, deYCC(0.299, 0.114, false, 4)
		case 14:
			esp = labJPX(s.Datos, bits)
		case 16:
			esp = esRGB{}
		}
		if esp != nil && esp.N() <= n && (esp.N() > 1 || n < 3) {
			return esp, pasar
		}
	}
	switch {
	case n < 3:
		return esGray{}, nil
	case n == 3:
		return esRGB{}, nil
	}
	return esCMYK{}, nil
}

// deYCC pasa a RGB las filas de un YCbCr en que el rojo y el azul pesan kr y kb. Si es corto no usa los 256 valores, como el del
// vídeo. Con cuatro canales, los tres primeros salen al revés: son tintas.
func deYCC(kr, kb float32, corto bool, n int) func([]byte) {
	ky, kc, negro := float32(1), float32(1), float32(0)
	if corto {
		ky, kc, negro = 255.0/219, 255.0/224, 16
	}
	r, b := 2*(1-kr)*kc, 2*(1-kb)*kc
	gu, gv := b*kb/(1-kr-kb), r*kr/(1-kr-kb)
	return func(f []byte) {
		for i := 0; i+n <= len(f); i += n {
			q := f[i : i+n]
			l, u, v := ky*(float32(q[0])-negro), float32(q[1])-128, float32(q[2])-128
			q[0], q[1], q[2] = octeto(l+r*v), octeto(l-gu*u-gv*v), octeto(l+b*u)
			if n == 4 {
				q[0], q[1], q[2] = 255-q[0], 255-q[1], 255-q[2]
			}
		}
	}
}

// labJPX: el CIELab de un JPX. datos dice cuánto miden a* y b* y qué muestra es su cero; si no están, los de costumbre.
func labJPX(datos []byte, bits int) EspacioColor {
	tope := float64(uint64(1)<<bits - 1)
	ra, a0, rb, b0 := 170.0, (tope+1)/2, 200.0, (tope+1)*3/8
	if len(datos) >= 24 {
		de := func(i int) float64 { return float64(binary.BigEndian.Uint32(datos[4*i:])) }
		ra, a0, rb, b0 = de(2), de(3), de(4), de(5)
	}
	return esLab{rango: [4]float64{-a0 * ra / tope, ra - a0*ra/tope, -b0 * rb / tope, rb - b0*rb/tope}}.con(blancoD50)
}

// bitsJPX da las muestras de una que hace de plantilla: un canal de un bit (7.4.9), ocho en cada octeto.
func bitsJPX(raw []byte) (bits []byte, w, h int) {
	im, err := jpx.Abrir(raw)
	if err != nil {
		return nil, 0, 0
	}
	reducir := 0
	for reducir < im.Niveles() && !im.Cabe(reducir) {
		reducir++
	}
	planos, err := im.Decodificar(reducir)
	if err != nil {
		return nil, 0, 0
	}
	p := &planos[0]
	c, fila, paso := canalJPX{p: p, bits: p.Bits}, make([]byte, p.W), (p.W+7)/8
	bits = make([]byte, paso*p.H)
	for y := range p.H {
		c.fila(y, p.W, p.H, fila, 1, true)
		for x, v := range fila {
			bits[y*paso+x/8] |= v >> 7 << (7 - x%8)
		}
	}
	return bits, p.W, p.H
}

func octeto(v float32) byte { return byte(max(0, min(v+0.5, 255))) }

// canalJPX es un plano, quizá a través de una columna de la paleta.
type canalJPX struct {
	p    *jpx.Plano
	bits int
	pal  []int32 // valores de la columna, o nil
}

func canalesJPX(im *jpx.Imagen, planos []jpx.Plano, indexado bool) (cs []canalJPX) {
	if q := im.Paleta; q != nil && !indexado {
		for i, c := range q.Comp {
			if c >= len(planos) || q.Col[i] >= q.N {
				continue
			}
			k := canalJPX{p: &planos[c], bits: planos[c].Bits}
			if col := q.Col[i]; col >= 0 {
				k.bits = q.Bits[col]
				for j := col; j < len(q.Valores); j += q.N {
					k.pal = append(k.pal, q.Valores[j])
				}
			}
			cs = append(cs, k)
		}
		if len(cs) > 0 {
			return cs
		}
	}
	for i := range planos {
		cs = append(cs, canalJPX{p: &planos[i], bits: planos[i].Bits})
	}
	return cs
}

// crudas deja en o la fila y de una imagen de h filas, con los valores que trae.
func (c *canalJPX) crudas(y, h int, o []uint32) {
	p := c.p
	f := p.V[y*p.H/h*p.W:][:p.W]
	for x := range o {
		v := f[x*p.W/len(o)]
		if c.pal != nil {
			v = c.pal[max(0, min(int(v), len(c.pal)-1))]
		} else if p.Signo {
			v += 1 << uint(p.Bits-1)
		}
		o[x] = uint32(v)
	}
}

// fila escribe la fila y de una imagen de w x h en o, una muestra cada paso octetos. Con escalar, los valores se llevan
// a 0-255; si no (índices), van tal cual.
func (c *canalJPX) fila(y, w, h int, o []byte, paso int, escalar bool) {
	p := c.p
	f := p.V[y*p.H/h*p.W:][:p.W]
	mas := int32(0)
	if p.Signo && c.pal == nil {
		mas = 1 << uint(p.Bits-1)
	}
	tope := int64(1)<<uint(c.bits) - 1
	if p.W == w && c.pal == nil && mas == 0 && (c.bits == 8 || !escalar) {
		for x, v := range f {
			o[x*paso] = byte(v)
		}
		return
	}
	for x := 0; x < w; x++ {
		v := f[x*p.W/w] + mas
		if c.pal != nil {
			v = c.pal[max(0, min(int(v), len(c.pal)-1))]
		}
		if escalar {
			o[x*paso] = byte((int64(v)*255 + tope/2) / tope)
		} else {
			o[x*paso] = byte(v)
		}
	}
}

// mascara reduce la opacidad de una imagen como se ha reducido ella en img.
func (o *imagenJPX) mascara(img *imagenDec) *imagenDec {
	m := &imagenDec{w: img.w, h: img.h, cx: img.cx, cy: img.cy, exacta: img.exacta, px: make([]float32, 4*img.w*img.h)}
	f := &filasImagen{n: 1, nueva: func() func(int, []byte) {
		return func(y int, dst []byte) { copy(dst, o.alfa[y*o.w:]) }
	}}
	f.reducir(m, o.w, o.h)
	return m
}

// espacioJPX: el espacio de color que da el PDF, o nil si no da ninguno.
func espacioJPX(cso any, esp EspacioColor) EspacioColor {
	if cso == nil {
		return nil
	}
	return esp
}

func opacidadJPX(d *pdf.Doc, dic pdf.Dict) int {
	v, _ := pdf.Int(d.Resolver(dic["SMaskInData"]))
	return v
}
