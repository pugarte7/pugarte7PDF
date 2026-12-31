package render

import (
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"

	"pugarte7pdf/pdf"
)

// copiaPuntos: the points of a group drawn once (see grupoPorPuntos), the colour already multiplied by the opacity, one byte
// per channel: they only count averaged (see umbrales), and four times more of them fit in the processor's caches than as
// float32.
type copiaPuntos struct {
	usada
	w, h   int      // with a transparent border one point wide, for entre
	p      []uint32 // w by h
	mezcla int64    // how it is read, see entre
}

func (g *copiaPuntos) uso() usada   { return g.usada }
func (g *copiaPuntos) octetos() int { return 4 * len(g.p) }

const azulejoCopia = 256 // side of the pieces a large copy is drawn in: what a core has at hand

var (
	enUnaPieza     = 1 << 21   // points of a small copy, which is drawn at once
	maxPuntosCopia = 200 << 20 // those of all the copies of a page together, half as many again counting the small ones
)

// copiasPrevias: what a pass over the content of the page before drawing it finds out. That pass (see Interprete.soloCopias) only makes
// the copies that are going to be read, one after another and each with every core. Then the pieces of the page can be drawn at
// the same time without any of them waiting for a copy that another one has begun.
type copiasPrevias struct {
	n      atomic.Int64 // groups read from copies
	fin    int          // where the last operator of the page with any of them ends
	sobran atomic.Bool  // there are too many: the page has to be drawn as any other
}

// compensa says whether a group that falls on donde is worth a copy, that many points: if it is going to be read more than once. One
// that is used once costs the same drawn in its place, and comes out a little better.
func (it *Interprete) compensa(k grupoRemClave, puntos int, donde Rect) bool {
	c, grande := it.c, puntos > enUnaPieza
	c.mu.Lock()
	defer c.mu.Unlock()
	if it.soloCopias {
		veces := 1.0
		if grande { // how much of it is seen
			todo := donde.Pixeles()
			v := todo.Interseca(it.pagina)
			veces = float64(v.W()) * float64(v.H()) / (float64(todo.W()) * float64(todo.H()))
		}
		if c.seLeeran == nil {
			c.seLeeran = map[grupoRemClave]float64{}
		}
		c.seLeeran[k] += veces
	}
	if c.copias[k] != nil {
		return true
	}
	if veces, ok := c.seLeeran[k]; ok && veces <= 1 || !ok && grande { // what is inside a mask or a pattern has not been counted
		return false
	}
	tope := maxPuntosCopia
	if !grande {
		tope += maxPuntosCopia / 2
	}
	if c.enCopias+puntos > tope {
		if !grande {
			it.previas.sobran.Store(true)
		}
		return false
	}
	c.enCopias += puntos
	return true
}

// umbrales: from which fraction on the points of each row and column round up. Always from one half on, a whole area of one
// colour would be off by up to half a step, and a little more in every copy of a copy; like this, it is right on average.
var umbrales = func() (t [4][4]float32) {
	for i, b := range [16]int{0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5} {
		t[i/4][i%4] = 1 - (float32(b)+0.5)/16
	}
	return t
}()

// guardar keeps the points of l, whose first column is a multiple of four.
func (g *copiaPuntos) guardar(l *Lienzo) {
	w, trabajo := l.R.W(), l.R.W()*l.R.H()
	if l.serie {
		trabajo = 0
	}
	paralelo(l.R.Y0, l.R.Y1, trabajo, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			s, d, t := l.P[4*(y-l.R.Y0)*w:][:4*w], g.p[(y+1)*g.w+l.R.X0+1:][:w], &umbrales[y&3]
			x := 0
			if hayPuntosN && w >= 4 {
				x = w &^ 3
				guardarPuntosN(&d[0], &s[0], &t[0], x)
			}
			for ; x < w; x++ {
				c, u := (*[4]float32)(s[4*x:]), t[x&3]
				d[x] = conUmbral(c[0], u) | conUmbral(c[1], u)<<8 | conUmbral(c[2], u)<<16 | conUmbral(c[3], u)<<24
			}
		}
	})
}

func conUmbral(v, u float32) uint32 { return uint32(min(max(v*255+u, 0), 255)) }

// entre is the colour at a point of a copy. s: its points; sw, how many there are in a row; u and v, where, in 32 bits of fraction,
// with the first point at 0. mezcla: 255, weighted between the four nearest ones; 0, only the one before.
func entre(s unsafe.Pointer, sw int, u, v, mezcla int64) (c [4]float32) {
	s = unsafe.Add(s, 4*(int(v>>32)*sw+int(u>>32)))
	a, b := (*[8]uint8)(s), (*[8]uint8)(unsafe.Add(s, 4*sw))
	x, y := uint32(u>>24&mezcla), uint32(v>>24&mezcla)
	for i := range c {
		c[i] = float32((uint32(a[i])*(255-y)+uint32(b[i])*y)*(255-x)+(uint32(a[i+4])*(255-y)+uint32(b[i+4])*y)*x) / (255 * 255 * 255)
	}
	return c
}

// elegirMezcla decides how g is read. Between its points, the edges come out clean: the nearest one alone leaves on them the noise of a
// coarse grid. But that is an average, and where the shapes are smaller than the points, blending averages instead of points
// changes the colour of whole areas. So not if many points stand out from their two neighbours.
func (g *copiaPuntos) elegirMezcla() {
	n, sobresalen := 0, 0
	for y := 1; y < g.h; y += max(1, g.h/200) {
		fila := g.p[y*g.w:][:g.w]
		for x := 2; x < len(fila); x++ {
			a, b, c := fila[x-2], fila[x-1], fila[x]
			if a|b|c == 0 {
				continue
			}
			n++
			for i := 0; i < 32; i += 8 {
				if d := int(a>>i&255) + int(c>>i&255) - 2*int(b>>i&255); d > 32 || d < -32 {
					sobresalen++
					break
				}
			}
		}
	}
	if 100*sobresalen < 35*n {
		g.mezcla = 255
	}
}

// bordeCopia is where the point 0 of a group falls in its copy, for entre: its centre is half a point further on.
func bordeCopia(mezcla int64) float64 {
	if mezcla == 0 {
		return 1
	}
	return 0.5
}

// distintos says whether two colours are more than a rounding apart.
func distintos(a, b uint32) bool {
	for ; a|b != 0; a, b = a>>8, b>>8 {
		if d := int32(a&255) - int32(b&255); d > 8 || d < -8 {
			return true
		}
	}
	return false
}

func (c *Caches) soltarCopias() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.copias)
	c.enCopias, c.seLeeran = 0, nil
}

// hacerCopia draws a whole group with the transformation can, w×h points.
func (it *Interprete) hacerCopia(can Matriz, w, h int, recursos pdf.Dict, contenido *contenidoDec, caja []float64) *copiaPuntos {
	g := &copiaPuntos{w: w + 2, h: h + 2, p: make([]uint32, (w+2)*(h+2))}
	todo := IRect{0, 0, w, h}
	base := it.subinterprete(nil, it.estadoGrupo(can, nil), recursos)
	base.baseFija, base.enCopia, base.destPadre, base.pagina = &can, true, nil, todo
	dibujar := func(l *Lienzo, solo bool) {
		h := new(Interprete)
		*h = *base
		h.dest, h.soloEstado, h.soloCopias, h.covs, h.mascaras = l, solo, solo, &covsBanda{}, new(memoMascaras)
		h.gs.Estilo.Guiones = slices.Clone(base.gs.Estilo.Guiones)
		h.tomarMemoria()
		defer h.devolverMemoria()
		h.recortarCaja(caja)
		h.ejecutarContenido(contenido)
		l.vaciarCola()
		h.soltarMarcos()
	}
	if dibujar(&Lienzo{R: todo}, true); it.previas.sobran.Load() {
		return g // it will not be used
	}
	if w*h <= enUnaPieza {
		l := NuevoLienzo(todo)
		dibujar(l, false)
		g.guardar(l)
		l.Liberar()
	} else {
		nx, ny := (w+azulejoCopia-1)/azulejoCopia, (h+azulejoCopia-1)/azulejoCopia
		porAzulejos(nx*ny, 4*azulejoCopia*azulejoCopia, func(i int, buf []float32) {
			x, y := i%nx*azulejoCopia, i/nx*azulejoCopia
			l := &Lienzo{R: IRect{x, y, min(x+azulejoCopia, w), min(y+azulejoCopia, h)}, serie: true}
			l.P = buf[:4*l.R.W()*l.R.H()]
			clear(l.P)
			dibujar(l, false)
			g.guardar(l)
		})
	}
	g.elegirMezcla()
	return g
}

// porAzulejos calls dibujar with 0 to n-1, in parallel, each worker with its own memory of tam numbers. If one of them
// panics, so does it.
func porAzulejos(n, tam int, dibujar func(i int, buf []float32)) {
	var sig atomic.Int64
	var fallo atomic.Value
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if e := recover(); e != nil {
					fallo.CompareAndSwap(nil, &e)
				}
			}()
			buf := tomarPix(tam, false)
			for i := int(sig.Add(1)) - 1; i < n && fallo.Load() == nil; i = int(sig.Add(1)) - 1 {
				dibujar(i, buf)
			}
			(&Lienzo{P: buf}).Liberar()
		}()
	}
	wg.Wait()
	if e := fallo.Load(); e != nil {
		panic(*e.(*any))
	}
}

// vacioEn says whether nothing has been painted on zona yet.
func (c *Lienzo) vacioEn(zona IRect) bool {
	c.vaciarCola()
	zona = zona.Interseca(c.R)
	for y := zona.Y0; y < zona.Y1; y++ {
		fila := c.P[4*((y-c.R.Y0)*c.R.W()+zona.X0-c.R.X0):][:4*zona.W()]
		for i := 3; i < len(fila); i += 4 {
			if fila[i] != 0 {
				return false
			}
		}
	}
	return true
}

// componerCopia composes g on c (m goes from c to g).
func (c *Lienzo) componerCopia(g *copiaPuntos, m Matriz, alfa float32, modo Fusion, filtro filtroPuntos, zona IRect) {
	c.componerFilas(filaPuntos{s: unsafe.Pointer(&g.p[0]), octetos: true, mezcla: g.mezcla, sw: g.w, alfa: alfa, luz: pesosLuz}, g.h, m, modo, filtro, zona)
}

// leerPuntos fills dst with the points of g (m goes from dst to g).
func leerPuntos(dst *Lienzo, g *copiaPuntos, m Matriz) {
	w := dst.R.W()
	paralelo(dst.R.Y0, dst.R.Y1, w*dst.R.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := dst.P[4*(y-dst.R.Y0)*w:][:4*w]
			clear(fila)
			xa, xb, u, v, du, dv := tramoCopia(g.w, g.h, m, dst.R.X0, y, 0, w, bordeCopia(g.mezcla))
			for x := xa; x < xb; x, u, v = x+1, u+du, v+dv {
				*(*[4]float32)(fila[4*x:]) = entre(unsafe.Pointer(&g.p[0]), g.w, u, v, g.mezcla)
			}
		}
	})
}
