package render

import (
	"math"
	"math/bits"
)

// Marcas menudas: los puntos y cuadraditos de menos de un píxel con los que muchos planos rellenan una zona, cientos en
// cada píxel y pisándose. Compuestas una detrás de otra como si no tuvieran que ver, en el borde de la zona acaban tapando
// entero un píxel del que solo tocan una esquina. Aquí cada píxel recuerda cuáles de 64 puntos suyos ha tapado ya
// el color con el que se está pintando y cuántas veces: entre todas las marcas de un color tapan lo que suman, menos la parte de
// las veces que son repetidas. La primera, o una sola, deja lo mismo que siempre; en un píxel ya lleno las demás no hacen nada.
//
// Los puntos no van en filas y columnas: cada uno tiene la suya de las 64 del píxel. El c de los ocho de la fila f está en
// x = (8c + f + 1/2)/64, y = (8f + c + 1/2)/64. Así una raya, de pie o tumbada, tapa los que le tocan por su ancho caiga donde
// caiga; en una rejilla, las de un rayado al mismo paso que ella caerían todas entre sus puntos.

// tintaPix es lo que recuerda un píxel.
type tintaPix struct {
	puntos uint64  // los tapados, por filas
	veces  float32 // cuántos han tapado entre todas las marcas, contando los repetidos
	suma   float32 // lo que cubren entre todas si no se pisaran
	cubre  float32 // la cobertura que llevan
	color  uint32  // con qué color (ver huellaColor)
	queda  uint32  // y cómo quedó el píxel: si ya no está así, lo ha pintado otro y no vale
	vez    uint32
}

func huellaPix(d []float32) uint32 {
	return huellaColor(d[0], d[1], d[2]) + math.Float32bits(d[3])*0x9E3779B1
}

func huellaColor(r, g, b float32) uint32 {
	h := uint64(math.Float32bits(r))*0x9E3779B97F4A7C15 ^ uint64(math.Float32bits(g))*0xC2B2AE3D27D4EB4F ^ uint64(math.Float32bits(b))*0x165667B19E3779F9
	return uint32(h>>32) ^ uint32(h) | 1
}

// tintaFila da lo que recuerdan los píxeles de la fila y de c, que solo puede estar pintando este hilo.
func (c *Lienzo) tintaFila(y int) []tintaPix {
	if c.tinta == nil {
		return nil
	}
	f := c.tinta[y-c.R.Y0]
	if len(f) < c.R.W() {
		f = make([]tintaPix, c.R.W())
		c.tinta[y-c.R.Y0] = f
	}
	return f
}

// marcaMenuda pinta en un píxel con col, de huella hc, una marca opaca que lo cubre en a y tapa m.
func marcaMenuda(d []float32, t *tintaPix, m uint64, a float32, col Solida, hc, vez uint32) {
	d = d[:4:4]
	antes, n := float32(0), float32(bits.OnesCount64(m))
	if t.color == hc && t.vez == vez && t.queda == huellaPix(d) {
		antes = t.cubre
		t.puntos |= m
		t.veces += n
		t.suma += a
		tapa, hay := t.suma, float32(bits.OnesCount64(t.puntos))
		if t.veces > 0 {
			tapa *= hay / t.veces
		}
		if hay == 64 && t.veces >= 8*64 {
			tapa = 1 // bastan para darlo por lleno, y las que vengan no hacen nada
		}
		// Las que caen entre los puntos no dicen si se repiten: no pueden pasar de lo que ocupan cuatro.
		if t.cubre = max(antes, min(tapa, (hay+4)/64)); t.cubre == antes {
			return
		}
	} else {
		*t = tintaPix{puntos: m, veces: n, suma: a, cubre: min(a, 1), color: hc, vez: vez}
	}
	if t.cubre >= 1 {
		d[0], d[1], d[2], d[3] = col.R, col.G, col.B, 1
	} else {
		a = (t.cubre - antes) / (1 - antes)
		k := 1 - a
		d[0], d[1], d[2], d[3] = d[0]*k+col.R*a, d[1]*k+col.G*a, d[2]*k+col.B*a, d[3]*k+a
	}
	t.queda = huellaPix(d)
}

// lleno: el píxel d ya lo tapa entero este color.
func (t *tintaPix) lleno(d []float32, hc, vez uint32) bool {
	return t.cubre >= 1 && t.color == hc && t.vez == vez && t.queda == huellaPix(d)
}

// Cuadraditos: sus lados, desde la esquina de sus píxeles (2 x 2 como mucho), en 1/unPixel.
const unPixel = 1 << 14

// puntosIzda: los k puntos de un píxel que están más a la izquierda. Los de más arriba son los k primeros bits.
var puntosIzda = func() (t [65]uint64) {
	for k := range 64 {
		t[k+1] = t[k] | 1<<(k%8*8+k/8)
	}
	return t
}()

// puntosAntes dice cuántos puntos de un píxel que empieza en o están antes de v.
func puntosAntes(v, o uint32) uint32 {
	const u = unPixel / 64
	return min(max((v+u/2-1)/u, o/u)-o/u, 64)
}

// encolarCuadrado guarda el rectángulo q, que cae en los píxeles r (2 x 2 como mucho).
func (c *Lienzo) encolarCuadrado(r IRect, q Rect, col Solida, alfa float32) bool {
	if sinCola || c.ko {
		return false
	}
	f := func(v float64) uint32 { return uint32(max(0, min(v, 2))*unPixel + 0.5) }
	x0, y0, x1, y1 := f(q.X0-float64(r.X0)), f(q.Y0-float64(r.Y0)), f(q.X1-float64(r.X0)), f(q.Y1-float64(r.Y0))
	l := c.cola()
	l.menudas = true
	l.elems = append(conSitio(l.elems, 1), elemCola{r: enCola(r), s0: int32(x0 | x1<<16), s1: int32(y0 | y1<<16), tipo: elemCuadrado, col: col, alfa: alfa, grupo: -1})
	l.coste += 24
	if l.coste > maxCosteCola {
		c.vaciarColaAsinc()
	}
	return true
}

// rectanguloDe dice si el polígono p es un rectángulo paralelo a los ejes.
func rectanguloDe(p []float64) (Rect, bool) {
	n := len(p)
	if n == 10 && p[0] == p[8] && p[1] == p[9] {
		n = 8
	}
	if n != 8 || !(p[0] == p[2] && p[3] == p[5] && p[4] == p[6] && p[7] == p[1] || p[1] == p[3] && p[2] == p[4] && p[5] == p[7] && p[6] == p[0]) {
		return Rect{}, false
	}
	return Rect{min(p[0], p[4]), min(p[1], p[5]), max(p[0], p[4]), max(p[1], p[5])}, true
}

// pintarCuadrado pinta las filas [y0, y1) de e.
func (c *Lienzo) pintarCuadrado(e *elemCola, y0, y1 int, vez uint32) {
	ax, bx, ay, by := uint32(e.s0)&0xFFFF, uint32(e.s0)>>16, uint32(e.s1)&0xFFFF, uint32(e.s1)>>16
	W, hc := c.R.W(), huellaColor(e.col.R, e.col.G, e.col.B)
	for y := y0; y < y1; y++ {
		o := (uint32(y) - uint32(e.r.y0)) * unPixel
		alto := float32(int32(min(by, o+unPixel))-int32(max(ay, o))) / unPixel
		filas := uint64(1)<<puntosAntes(by, o) - uint64(1)<<puntosAntes(ay, o)
		x := int(e.r.x0) - c.R.X0
		d := c.P[4*((y-c.R.Y0)*W+x):]
		var tf []tintaPix
		if e.alfa >= 1 {
			tf = c.tintaFila(y)
		}
		for i := range uint32(e.r.x1 - e.r.x0) {
			a := alto * float32(int32(min(bx, (i+1)*unPixel))-int32(max(ax, i*unPixel))) / unPixel
			if a <= 0 {
				continue
			}
			if tf != nil {
				m := puntosIzda[puntosAntes(bx, i*unPixel)] &^ puntosIzda[puntosAntes(ax, i*unPixel)]
				marcaMenuda(d[4*i:], &tf[x+int(i)], filas&m, a, e.col, hc, vez)
				continue
			}
			sobre(d[4*i:], a*e.alfa, e.col)
		}
	}
}

func sobre(d []float32, a float32, col Solida) {
	d = d[:4:4]
	k := 1 - a
	d[0], d[1], d[2], d[3] = d[0]*k+col.R*a, d[1]*k+col.G*a, d[2]*k+col.B*a, d[3]*k+a
}

// Los puntos repetidos: su máscara solo depende de dónde cae el centro dentro del píxel, que se redondea a 1/pasosPunto.
const pasosPunto = 16

type mascarasPunto struct {
	forma *formaPunto
	hay   [pasosPunto * pasosPunto]bool
	m     [pasosPunto * pasosPunto][9]uint64 // en los 3 x 3 píxeles alrededor del centro
}

func (t *mascarasPunto) de(f *formaPunto, x, y float64) *[9]uint64 {
	if t.forma != f {
		t.forma = f
		clear(t.hay[:])
	}
	i, j := int((x-math.Floor(x))*pasosPunto)&(pasosPunto-1), int((y-math.Floor(y))*pasosPunto)&(pasosPunto-1)
	k := j*pasosPunto + i
	if !t.hay[k] {
		t.hay[k] = true
		m := &t.m[k]
		clear(m[:])
		cx, cy := (float64(i)+0.5)/pasosPunto+1, (float64(j)+0.5)/pasosPunto+1
		n := len(f.p)
		for fila := range 3 * 64 {
			v := (float64(fila)+0.5)/64 - cy
			// Es convexo: a cada altura, un tramo.
			a, b := math.Inf(1), math.Inf(-1)
			for q := 0; q+1 < n; q += 2 {
				x0, y0, x1, y1 := f.p[q], f.p[q+1], f.p[(q+2)%n], f.p[(q+3)%n]
				if y0 <= v == (y1 <= v) {
					continue
				}
				s := x0 + (x1-x0)*(v-y0)/(y1-y0)
				a, b = min(a, s), max(b, s)
			}
			if !(a < b) {
				continue
			}
			k := fila % 64
			for c := range 3 {
				if u := float64(c) + (float64(k%8*8+k/8)+0.5)/64 - cx; u >= a && u < b {
					m[fila/64*3+c] |= 1 << k
				}
			}
		}
	}
	return &t.m[k]
}

// pintarMarca pinta las filas [y0, y1) del punto e, que ocupa 2 x 2 píxeles como mucho.
func (c *Lienzo) pintarMarca(q *colaFranjas, e *elemCola, f *formaPunto, y0, y1 int, t *trabajoFranja) bool {
	if c.tinta == nil {
		return false
	}
	x, y := q.segs[e.s0], q.segs[e.s0+1]
	m := t.mask.de(f, x, y)
	// El píxel del centro es el del medio de los 3 x 3.
	mx, my := int(e.r.x0)-int(math.Floor(x))+1, int(e.r.y0)-int(math.Floor(y))+1
	w, hc, vez := int(e.r.x1-e.r.x0), huellaColor(e.col.R, e.col.G, e.col.B), c.vez
	var cel [4]float32
	hay := false
	for fy := y0; fy < y1; fy++ {
		tf := c.tintaFila(fy)[int(e.r.x0)-c.R.X0:][:w]
		d := c.P[4*((fy-c.R.Y0)*c.R.W()+int(e.r.x0)-c.R.X0):]
		k := fy - int(e.r.y0)
		for i := range tf {
			if tf[i].lleno(d[4*i:], hc, vez) {
				continue
			}
			if !hay {
				hay = true
				if w == 1 && e.r.y1-e.r.y0 == 1 {
					cel[0] = min(f.area, 1)
				} else {
					var p [16]float64
					n := len(f.p)
					for j := 0; j+1 < n; j += 2 {
						p[j], p[j+1] = f.p[j]+x, f.p[j+1]+y
					}
					areasEnCeldas(p[:n], e.r.rect(), &cel)
				}
			}
			if a := cel[k*w+i]; a > 0 {
				marcaMenuda(d[4*i:], &tf[i], m[(my+k)*3+mx+i], a, e.col, hc, vez)
			}
		}
	}
	return true
}
