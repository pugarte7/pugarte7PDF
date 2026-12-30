package render

import (
	"bytes"
	"io"
	"math"
	"slices"
	"sort"
)

// filasImagen da filas de una imagen de 8 bits por canal, en cualquier orden. Cada hilo pide su lector.
type filasImagen struct {
	n        int  // canales
	paso     int  // octetos por fila; si es 0, uno por canal y muestra
	seguidas bool // solo se pueden pedir en orden, y una vez cada una
	acabada  bool // en las seguidas: ya no hay más datos
	nueva    func() func(y int, dst []byte)
	todo     []byte // todas, una tras otra, si ya están en memoria
}

func (f *filasImagen) octetos(w int) int {
	if f.paso > 0 {
		return f.paso
	}
	return f.n * w
}

// maxImagenEntera: octetos de una imagen que se guardan enteros, como mucho, para leerla entre varios hilos.
const maxImagenEntera = 1 << 28

// leerHasta lee n octetos, o los que haya.
func leerHasta(r io.Reader, n int) []byte {
	b := make([]byte, n)
	k, _ := io.ReadFull(r, b)
	return b[:k]
}

// lectorFilas lee seguidas las filas de una imagen, para los caminos que van fila a fila. No hace nada hasta que se usa.
type lectorFilas struct {
	f      *filasImagen
	w, h   int
	quedan *bytes.Reader
}

func (l *lectorFilas) Read(p []byte) (int, error) {
	if l.quedan == nil {
		l.quedan = bytes.NewReader(l.f.todas(l.w, l.h))
	}
	return l.quedan.Read(p)
}

var _ io.Reader = (*lectorFilas)(nil)

func (f *filasImagen) todas(w, h int) []byte {
	if f.todo != nil {
		return f.todo
	}
	paso := f.n * w
	out := make([]byte, paso*h)
	paralelo(0, h, 2*w*h, func(a, b int) {
		fila := f.nueva()
		for y := a; y < b; y++ {
			fila(y, out[y*paso:(y+1)*paso])
		}
	})
	return out
}

// reducir reduce las h primeras filas de la imagen (las que se han podido leer) a los cortes de img.
func (f *filasImagen) reducir(img *imagenDec, w, h int) {
	cx, cy, ow := img.cx, img.cy, img.w
	if ow == w && cx.entero() && cy.entero() {
		f.copiar(img, w, h)
		return
	}
	f.sumar(cx, cy, w, h, func(oy int, tot []uint64, filas int64) {
		volcarSumas(img.px[4*oy*ow:4*(oy+1)*ow], tot, cx, filas, f.n)
	})
}

// porTrozos reparte las salidas [0, oh) entre hilos, o no si las filas van seguidas.
func (f *filasImagen) porTrozos(oh, trabajo int, hacer func(oa, ob int)) {
	if f.seguidas {
		hacer(0, oh)
		return
	}
	paralelo(0, oh, trabajo, hacer)
}

// filasSuma: filas enteras que caben en una suma de 32 bits con pesos de hasta unCorte.
const filasSuma = (1<<32 - 1) / (255 * unCorte)

// sumar suma en paralelo las filas según los cortes y da cada fila de salida, con el peso de las que han entrado en ella.
// Suma primero en vertical, que se hace de muchos en muchos, y en horizontal solo una vez por fila de salida. Las sumas
// son enteras: el orden no cambia nada.
// pasoFilas: lo que usa un trozo de filasImagen.sumar o copiar.
type pasoFilas struct {
	b        []byte
	acc, sig []uint32
	tot      []uint64
}

var pasosFilas prestados[pasoFilas]

func (f *filasImagen) sumar(cx, cy *cortesEje, w, h int, salida func(oy int, tot []uint64, filas int64)) {
	n, ow, oh := f.n, cx.n(), cy.n()
	f.porTrozos(oh, 2*w*h, func(oa, ob int) {
		t := pasosFilas.tomar()
		defer pasosFilas.devolver(t)
		dar, b := f.nueva(), aCeros(&t.b, n*w)
		acc, sig := aCeros(&t.acc, n*w), aCeros(&t.sig, n*w)
		tot := aCeros(&t.tot, n*ow)
		enAcc := 0
		pasar := func() {
			cx.sumarColumnas(acc, n, tot)
			clear(acc)
			enAcc = 0
		}
		sumar := func(y int, p, ps int32) {
			if p == 0 && ps == 0 {
				return
			}
			if enAcc++; enAcc >= filasSuma {
				pasar()
			}
			dar(y, b)
			if p > 0 {
				sumarPeso(acc, b, uint32(p))
			}
			if ps > 0 {
				sumarPeso(sig, b, uint32(ps))
			}
		}
		oy, filas := oa, int64(0)
		volcar := func() {
			pasar()
			salida(oy, tot, filas)
			clear(tot)
			acc, sig = sig, acc
			oy, filas, enAcc = oy+1, 0, 1
		}
		y := sort.Search(h, func(y int) bool { return int(cy.de[y]) >= oa })
		if y > 0 && int(cy.de[y-1]) == oa-1 {
			// La última de la salida anterior también da a la primera de este trozo.
			p := cy.siguiente(y - 1)
			sumar(y-1, p, 0)
			filas = int64(p)
		}
		for ; y < h && int(cy.de[y]) < ob && !f.acabada; y++ {
			for int(cy.de[y]) > oy {
				volcar()
				if y > 0 && int(cy.de[y-1]) == oy-1 {
					filas = int64(cy.siguiente(y - 1))
				}
			}
			ps := cy.siguiente(y)
			if oy+1 >= ob {
				ps = 0 // es de otro trozo
			}
			sumar(y, cy.p[y], ps)
			filas += int64(cy.p[y])
		}
		for oy < ob {
			volcar()
			if f.acabada {
				break // lo demás, sin pintar
			}
			if y > 0 && int(cy.de[y-1]) == oy-1 {
				filas = int64(cy.siguiente(y - 1))
			}
		}
	})
}

// unidadByte: los octetos, de 0 a 1.
var unidadByte = func() (t [256]float32) {
	for v := range t {
		t[v] = float32(v) / 255
	}
	return
}()

// octetosAColor pasa una fila de n canales (uno, gris; tres, RGB) a píxeles opacos.
func octetosAColor(o []float32, b []byte, n int) {
	if n == 1 {
		o = o[:4*len(b)]
		for x, v := range b {
			q, u := o[4*x:4*x+4:4*x+4], unidadByte[v]
			q[0], q[1], q[2], q[3] = u, u, u, 1
		}
		return
	}
	for x := range min(len(o)/4, len(b)/3) {
		q, p := o[4*x:4*x+4:4*x+4], b[3*x:3*x+3:3*x+3]
		q[0], q[1], q[2], q[3] = unidadByte[p[0]], unidadByte[p[1]], unidadByte[p[2]], 1
	}
}

// filaGirada es Fila para una imagen girada de un octeto por canal. Siempre son opacas (ver decodificar).
func (f *fuenteImagen) filaGirada(y, x0, x1 int, out []float32) {
	im := f.img
	src, n := im.bits.muestras(im)
	w, h := im.w, im.h
	u, v := f.inv.Aplicar(float64(x0)+0.5, float64(y)+0.5)
	u0, v0 := u*float64(w)-0.5, (1-v)*float64(h)-0.5
	du, dv := f.inv[0]*float64(w), -f.inv[1]*float64(h)
	for x := range x1 - x0 {
		u, v := u0+float64(x)*du, v0+float64(x)*dv
		i, j := int(math.Floor(u)), int(math.Floor(v))
		u, v = u-float64(i), v-float64(j)
		if f.kx != 1 || f.ky != 1 {
			u, v = nitido(u, f.kx), nitido(v, f.ky)
		}
		// Las cuatro vecinas; fuera de la imagen, la del filo.
		di, dj := n, n*w
		if i < 0 {
			i, di = 0, 0
		} else if i >= w-1 {
			i, di = w-1, 0
		}
		if j < 0 {
			j, dj = 0, 0
		} else if j >= h-1 {
			j, dj = h-1, 0
		}
		fx, fy := float32(u), float32(v)
		w00, w01, w10, w11 := (1-fx)*(1-fy)*(1./255), fx*(1-fy)*(1./255), (1-fx)*fy*(1./255), fx*fy*(1./255)
		k := n * (j*w + i)
		o := out[4*x : 4*x+4 : 4*x+4]
		if n == 1 {
			g := float32(src[k])*w00 + float32(src[k+di])*w01 + float32(src[k+dj])*w10 + float32(src[k+dj+di])*w11
			o[0], o[1], o[2], o[3] = g, g, g, 1
			continue
		}
		p, q := src[k:k+3:k+3], src[k+di:k+di+3:k+di+3]
		k += dj
		r, s := src[k:k+3:k+3], src[k+di:k+di+3:k+di+3]
		o[0] = float32(p[0])*w00 + float32(q[0])*w01 + float32(r[0])*w10 + float32(s[0])*w11
		o[1] = float32(p[1])*w00 + float32(q[1])*w01 + float32(r[1])*w10 + float32(s[1])*w11
		o[2] = float32(p[2])*w00 + float32(q[2])*w01 + float32(r[2])*w10 + float32(s[2])*w11
		o[3] = 1
	}
}

// copiar: la imagen no se reduce.
func (f *filasImagen) copiar(img *imagenDec, w, h int) {
	f.porTrozos(h, 2*w*h, func(ya, yb int) {
		t := pasosFilas.tomar()
		defer pasosFilas.devolver(t)
		dar, b := f.nueva(), aCeros(&t.b, f.n*w)
		for y := ya; y < yb && !f.acabada; y++ {
			o := img.px[4*y*w : 4*(y+1)*w]
			dar(y, b)
			octetosAColor(o, b, f.n)
		}
	})
}

// entero: cada muestra va entera a su salida.
func (c *cortesEje) entero() bool {
	return c.n() == len(c.de) && c.e[0] == 0 && !slices.ContainsFunc(c.p, func(p int32) bool { return p != unCorte })
}

// sumarColumnas suma en tot (n canales por salida, en 1/unCorte) las muestras de v, de n canales.
func (c *cortesEje) sumarColumnas(v []uint32, n int, tot []uint64) {
	for o := range c.n() {
		a, z := c.e[o], c.e[o+1]
		if a >= z {
			continue
		}
		xa, xz := int(a/unCorte), int(z/unCorte)
		fa, fz := uint64(a%unCorte), uint64(z%unCorte)
		// De xa (sin lo que falta por delante) a xz, más la parte de xz.
		if n == 1 {
			s := uint64(0)
			for _, q := range v[xa:xz] {
				s += uint64(q)
			}
			s *= unCorte
			if fa > 0 {
				s -= uint64(v[xa]) * fa
			}
			if fz > 0 {
				s += uint64(v[xz]) * fz
			}
			tot[o] += s
			continue
		}
		var s0, s1, s2 uint64
		for p := v[3*xa : 3*xz]; len(p) >= 3; p = p[3:] {
			s0 += uint64(p[0])
			s1 += uint64(p[1])
			s2 += uint64(p[2])
		}
		s0, s1, s2 = s0*unCorte, s1*unCorte, s2*unCorte
		if fa > 0 {
			p := v[3*xa : 3*xa+3]
			s0, s1, s2 = s0-uint64(p[0])*fa, s1-uint64(p[1])*fa, s2-uint64(p[2])*fa
		}
		if fz > 0 {
			p := v[3*xz : 3*xz+3]
			s0, s1, s2 = s0+uint64(p[0])*fz, s1+uint64(p[1])*fz, s2+uint64(p[2])*fz
		}
		t := tot[3*o : 3*o+3]
		t[0] += s0
		t[1] += s1
		t[2] += s2
	}
}
