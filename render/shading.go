package render

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"pugarte7pdf/pdf"
)

// Sombreado ya leído.
type Sombreado struct {
	Tipo  int
	Esp   EspacioColor
	F     Funcion
	Dict  pdf.Dict
	St    *pdf.Stream
	Caja  []float64
	Fondo []float64
}

func (it *Interprete) leerSombreado(o any) *Sombreado {
	d := it.doc
	var dic pdf.Dict
	st := d.Str(o)
	if st != nil {
		dic = st.Dict
	} else {
		dic = d.Dic(o)
	}
	if dic == nil {
		return nil
	}
	t, _ := pdf.Int(d.Resolver(dic["ShadingType"]))
	if t < 1 || t > 7 {
		return nil
	}
	s := &Sombreado{Tipo: t, Dict: dic, St: st}
	s.Esp = it.c.espacio(d, dic["ColorSpace"], it.recursos)
	if s.Esp == nil || sinColor(s.Esp) {
		return nil
	}
	// Sin la función que le hace falta, o con una que no se entiende, el sombreado no vale: ni siquiera se pinta su fondo.
	if fo := d.Resolver(dic["Function"]); fo != nil || t <= 3 {
		switch s.F = it.c.funcion(d, fo); f := s.F.(type) {
		case nil:
			return nil
		case *funcArray: // una por componente
			if len(f.fs) != s.Esp.N() {
				return nil
			}
		case *funcMuestreada: // de tantas entradas como haga falta para el tipo
			entradas := 1
			if t == 1 {
				entradas = 2
			}
			if len(f.tam) != entradas {
				return nil
			}
		}
	}
	s.Caja = numsHasta(d, dic["BBox"], 4)
	s.Fondo = numsHasta(d, dic["Background"], s.Esp.N())
	return s
}

// sombreado ejecuta el operador sh: pinta el sombreado en toda la zona recortada.
func (it *Interprete) sombreado(nombre pdf.Name) {
	d := it.doc
	o := d.Dic(it.recursos["Shading"])[nombre]
	sh := it.leerSombreado(o)
	if sh == nil {
		return
	}
	lim := it.limite()
	var cov *Cobertura
	if len(sh.Caja) >= 4 {
		r, m := Rect{min(sh.Caja[0], sh.Caja[2]), min(sh.Caja[1], sh.Caja[3]), max(sh.Caja[0], sh.Caja[2]), max(sh.Caja[1], sh.Caja[3])}, it.gs.CTM
		lim = lim.Interseca(r.Transformar(m).Pixeles())
		w, h := r.X1-r.X0, r.Y1-r.Y0
		if recta := min(math.Abs(m[1])*w+math.Abs(m[2])*h, math.Abs(m[0])*w+math.Abs(m[3])*h); !(recta < 0.01) && !lim.Vacio() {
			// Girada: no llega a todos los píxeles del rectángulo que la contiene.
			l := NuevasLineas()
			l.caja(r, m)
			if cov = it.conRecorte(Rasterizar(l, lim, false), false); cov == nil {
				return
			}
			lim = cov.R
		}
	}
	if lim.Vacio() {
		return
	}
	if cov == nil && !it.gs.Rec.esRect() {
		cov = it.gs.Rec.cobertura().comoMascara()
	}
	it.pintarSombreado(sh, it.gs.CTM, lim, cov, it.gs.AlfaR, false)
}

// pintarSombreado pinta sh (en el espacio que da ctm) dentro de lim y la cobertura cov (nil = todo).
// conFondo: para patrones de sombreado, pintar /Background fuera de la forma.
func (it *Interprete) pintarSombreado(sh *Sombreado, ctm Matriz, lim IRect, cov *Cobertura, alfa float32, conFondo bool) {
	switch sh.Tipo {
	case 1, 2, 3:
		zona := lim.Interseca(it.dest.R)
		if cov != nil {
			zona = zona.Interseca(cov.R)
		}
		if zona.Vacio() {
			return
		}
		f := it.fuenteSombreadoEn(sh, ctm, muestrasFuncion(zona.W()*zona.H()))
		if f == nil {
			return
		}
		if it.transfers(&it.gs.Relleno) {
			f = &transferred{f, it.gs.transfer}
		}
		it.dest.Componer(cov, lim, it.pintura(f, alfa))
	case 4, 5, 6, 7:
		l := it.mallaEnLienzo(sh, ctm, lim)
		if l == nil {
			return
		}
		if t := it.transfers(&it.gs.Relleno); t || it.dest.ko { // con exclusión, el recorte es forma, y no opacidad
			f := Fuente(&fuenteLienzo{l})
			if t {
				f = &transferred{f, it.gs.transfer}
			}
			it.dest.Componer(cov, lim.Interseca(l.R), it.pintura(f, alfa))
			return
		}
		if cov != nil && it.gs.Mascara == nil {
			it.dest.ComponerLienzo(l, alfa, it.gs.Modo, cov, lim)
			return
		}
		if cov != nil {
			// El lienzo está en la caché: se trabaja sobre una copia.
			l = &Lienzo{R: l.R, P: append([]float32(nil), l.P...)}
			aplicarCoberturaLienzo(l, cov)
		}
		it.dest.ComponerLienzo(l, alfa, it.gs.Modo, it.gs.Mascara.entera(), lim)
	}
}

// aplicarCoberturaLienzo multiplica un lienzo premultiplicado por una cobertura.
func aplicarCoberturaLienzo(l *Lienzo, cov *Cobertura) {
	for y := l.R.Y0; y < l.R.Y1; y++ {
		for x := l.R.X0; x < l.R.X1; x++ {
			var c float32
			if y >= cov.R.Y0 && y < cov.R.Y1 && x >= cov.R.X0 && x < cov.R.X1 {
				c = cov.A[(y-cov.R.Y0)*cov.R.W()+(x-cov.R.X0)]
			}
			p := l.P[4*((y-l.R.Y0)*l.R.W()+(x-l.R.X0)):]
			p[0] *= c
			p[1] *= c
			p[2] *= c
			p[3] *= c
		}
	}
}

// fuenteSombreado da una fuente de color para los sombreados 1, 2 y 3.
func (it *Interprete) fuenteSombreado(sh *Sombreado, ctm Matriz) Fuente {
	return it.fuenteSombreadoEn(sh, ctm, 1)
}

// fuenteSombreadoEn: con n > 1, un sombreado de función da en cada píxel la media de n x n muestras.
func (it *Interprete) fuenteSombreadoEn(sh *Sombreado, ctm Matriz, n int) Fuente {
	d := it.doc
	switch sh.Tipo {
	case 1:
		dom := numsHasta(d, sh.Dict["Domain"], 4)
		if len(dom) < 4 {
			dom = []float64{0, 1, 0, 1}
		}
		m := Identidad
		if a := d.Arr(sh.Dict["Matrix"]); len(a) == 6 {
			v := d.Nums(a)
			m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
		}
		inv, ok := m.Mul(ctm).Inversa()
		if !ok {
			return nil
		}
		if n > 1 {
			f := 1 / float64(n)
			inv = Matriz{f, 0, 0, f, 0, 0}.Mul(inv)
		}
		s := &fuenteFuncion{n: n, inv: inv, dom: [4]float64{dom[0], dom[1], dom[2], dom[3]}, f: sh.F, esp: sh.Esp}
		if n <= 1 {
			s.fino = newToDomain(m, ctm)
		}
		return s
	case 2, 3:
		coords := numsHasta(d, sh.Dict["Coords"], 6)
		dom := numsHasta(d, sh.Dict["Domain"], 2)
		if len(dom) < 2 {
			dom = []float64{0, 1}
		}
		ext := [2]bool{}
		if e := d.Arr(sh.Dict["Extend"]); len(e) >= 2 {
			ext[0], _ = d.Resolver(e[0]).(bool)
			ext[1], _ = d.Resolver(e[1]).(bool)
		}
		inv, ok := ctm.Inversa()
		if !ok {
			return nil
		}
		f := &fuenteGradiente{inv: inv, tipo: sh.Tipo, ext: ext}
		var largo float64 // el del eje, en píxeles
		if sh.Tipo == 2 {
			if len(coords) < 4 {
				return nil
			}
			copy(f.c[:4], coords)
			if f.c[0] == f.c[2] && f.c[1] == f.c[3] {
				return nil // sin eje no pinta nada (8.7.4.5.3)
			}
			dx, dy := f.c[2]-f.c[0], f.c[3]-f.c[1]
			den := dx*dx + dy*dy
			f.eje = [3]float64{(inv[0]*dx + inv[1]*dy) / den, (inv[2]*dx + inv[3]*dy) / den, ((inv[4]-f.c[0])*dx + (inv[5]-f.c[1])*dy) / den}
			largo = 1 / math.Hypot(f.eje[0], f.eje[1])
		} else {
			if len(coords) < 6 {
				return nil
			}
			copy(f.c[:], coords)
			if f.c[2] == f.c[5] && (f.c[2] == 0 || f.c[0] == f.c[3] && f.c[1] == f.c[4]) {
				return nil // ni con los dos círculos iguales, o entre dos puntos (8.7.4.5.4)
			}
			// Donde los círculos están más separados.
			largo = (math.Hypot(f.c[3]-f.c[0], f.c[4]-f.c[1]) + math.Abs(f.c[5]-f.c[2])) * ctm.EscalaMax()
		}
		f.tabla = it.c.gradient(sh.F, sh.Esp, dom[0], dom[1], largo)
		for i := range f.eje {
			f.eje[i] *= float64(f.tabla.steps)
		}
		return f
	}
	return nil
}

// muestrasFuncion: muestras por eje y píxel de un sombreado de función que ocupa esos píxeles. Una función puede oscilar
// más deprisa que los píxeles, y con una muestra por píxel sale un color cualquiera de los que hay en él; en una zona
// pequeña (que suele ser una copia reducida que se repite mucho, y con ella su error) cuesta poco hacer la media.
func muestrasFuncion(pixeles int) int {
	return max(1, min(4, int(math.Sqrt(maxMuestrasFuncion/float64(max(1, pixeles))))))
}

const maxMuestrasFuncion = 16 << 10

type fuenteFuncion struct {
	n   int // muestras por eje y píxel (0: 1); inv va de muestras al espacio del sombreado
	inv Matriz
	// fino, si no es nil, hace lo mismo que inv con menos redondeos.
	fino *toDomain
	dom  [4]float64
	f    Funcion
	esp  EspacioColor
}

// punto lleva un punto del lienzo al espacio de la función.
func (s *fuenteFuncion) punto(x, y float64) (float64, float64) {
	if s.fino != nil {
		return s.fino.apply(x, y)
	}
	return s.inv.Aplicar(x, y)
}

// FuncionLote evalúa muchos puntos a la vez.
type FuncionLote interface {
	EvalLote(ins, outs [][]float64, n int)
}

// filasMedia: Filas con s.n x s.n muestras por píxel.
func (s *fuenteFuncion) filasMedia(ya, yb, x0, x1 int, out []float32) {
	n, w := s.n, x1-x0
	una := *s
	una.n = 1
	fino := make([]float32, 4*n*n*w*(yb-ya))
	una.Filas(ya*n, yb*n, x0*n, x1*n, fino)
	for i := 0; i < w*(yb-ya); i++ {
		var r, g, b, a float32
		for sy := range n {
			f := fino[4*n*((i/w*n+sy)*w+i%w):][:4*n]
			for ; len(f) >= 4; f = f[4:] {
				if f[3] != 0 {
					r, g, b, a = r+f[0], g+f[1], b+f[2], a+1
				}
			}
		}
		o := out[4*i : 4*i+4]
		o[3] = a / float32(n*n)
		if a > 0 {
			o[0], o[1], o[2] = r/a, g/a, b/a
		}
	}
}

func (s *fuenteFuncion) Fila(y, x0, x1 int, out []float32) {
	if s.n > 1 {
		s.filasMedia(y, y+1, x0, x1, out)
		return
	}
	if fl, ok := s.f.(FuncionLote); ok {
		s.filaLote(fl, y, x0, x1, out)
		return
	}
	n := s.esp.N()
	var in [2]float64
	var mem [16]float64
	nf := max(n, s.f.NumSalidas())
	res := mem[:]
	if nf > len(res) {
		res = make([]float64, nf)
	}
	py := float64(y) + 0.5
	for x := x0; x < x1; x++ {
		u, v := s.punto(float64(x)+0.5, py)
		o := out[4*(x-x0) : 4*(x-x0)+4]
		if u < s.dom[0] || u > s.dom[1] || v < s.dom[2] || v > s.dom[3] {
			o[3] = 0
			continue
		}
		in[0], in[1] = u, v
		s.f.Eval(in[:], res[:nf])
		o[0], o[1], o[2] = s.esp.RGB(res[:n])
		o[3] = 1
	}
}

type fuenteGradiente struct {
	inv   Matriz
	tipo  int
	c     [6]float64
	ext   [2]bool
	tabla *gradientTable
	eje   [3]float64 // axial: el paso de la tabla que toca en (x, y) es eje[0]*x + eje[1]*y + eje[2]
}

func (g *fuenteGradiente) Fila(y, x0, x1 int, out []float32) {
	py, pasos := float64(y)+0.5, float64(g.tabla.steps)
	var sitios [256]float64
	for x0 < x1 {
		s := sitios[:min(x1-x0, len(sitios))]
		if g.tipo == 2 {
			fila := g.eje[1]*py + g.eje[2]
			for i := range s {
				s[i] = g.eje[0]*(float64(x0+i)+0.5) + fila
			}
			if !g.ext[0] || !g.ext[1] {
				for i, z := range s {
					if z < 0 && !g.ext[0] || z > pasos && !g.ext[1] {
						s[i] = math.NaN()
					}
				}
			}
		} else {
			g.parametros(g.inv[2]*py+g.inv[4], g.inv[3]*py+g.inv[5], g.inv[0], g.inv[1], float64(x0)+0.5, pasos, s)
		}
		g.tabla.paint(s, out[:4*len(s)])
		x0, out = x0+len(s), out[4*len(s):]
	}
}

// parametros deja en s la posición, de 0 a largo, de los puntos (u + (x+i)·du, v + (x+i)·dv) en un gradiente radial; NaN donde no
// pinta.
func (g *fuenteGradiente) parametros(u, v, du, dv, x, largo float64, s []float64) {
	// El mayor t con |p - c(t)| = r(t), r(t) >= 0. Es a·t² - 2b·t + c = 0.
	r0, cdx, cdy, dr := g.c[2], g.c[3]-g.c[0], g.c[4]-g.c[1], g.c[5]-g.c[2]
	a := cdx*cdx + cdy*cdy - dr*dr
	if math.Abs(a) <= 1e-10*(cdx*cdx+cdy*cdy+dr*dr) {
		a = 0 // los círculos se tocan por dentro: lo que queda es el redondeo de las coordenadas
	}
	u, v = u-g.c[0], v-g.c[1]
	b0, db := u*cdx+v*cdy+r0*dr, du*cdx+dv*cdy
	for i := range s {
		k := x + float64(i)
		px, py := u+k*du, v+k*dv
		b, c := b0+k*db, px*px+py*py-r0*r0
		disc := b*b - a*c
		if disc < 0 {
			s[i] = math.NaN()
			continue
		}
		// Sin restar números casi iguales. Con a = 0 solo hay una.
		q := math.Sqrt(disc)
		if b < 0 {
			q = -q
		}
		q += b
		t, otra := q/a, c/q
		if a == 0 || t < otra || t != t {
			t, otra = otra, t
		}
		if t >= 0 && t <= 1 && r0+t*dr >= 0 {
			s[i] = t * largo
			continue
		}
		if !g.vale(t, r0, dr) {
			if t = otra; !g.vale(t, r0, dr) {
				t = math.NaN()
			}
		}
		s[i] = min(max(t, 0), 1) * largo
	}
}

// vale dice si el círculo de la posición t pinta.
func (g *fuenteGradiente) vale(t, r0, dr float64) bool {
	return r0+t*dr >= 0 && (t >= 0 || g.ext[0]) && (t <= 1 || g.ext[1]) && !math.IsInf(t, 0)
}

// ---------------------------------------------------------------- mallas

// lectorBits lee enteros de n bits de un stream de malla.
type lectorBits struct {
	b   []byte
	pos int // en bits
}

func (l *lectorBits) leer(n int) (uint64, bool) {
	if n <= 0 {
		return 0, true
	}
	if (l.pos+n+7)/8 > len(l.b) {
		return 0, false
	}
	v := l.en(l.pos, n)
	l.pos += n
	return v, true
}

// en da los n bits que hay desde pos, que tienen que estar.
func (l *lectorBits) en(pos, n int) uint64 {
	if i := pos >> 3; n > 0 && n <= 56 && i+8 <= len(l.b) {
		return binary.BigEndian.Uint64(l.b[i:]) << (pos & 7) >> (64 - n)
	}
	var v uint64
	for k := pos; k < pos+n; k++ {
		v = v<<1 | uint64(l.b[k>>3]>>(7-uint(k&7))&1)
	}
	return v
}

func (l *lectorBits) alinear() { l.pos = (l.pos + 7) &^ 7 }

// vertice: dónde cae y su color (o el parámetro de la función), en una memoria que no es de ningún otro.
type vertice struct {
	x, y float64
	c    []float64
}

// lectorMalla lee los puntos y los colores de una malla. Los da en píxeles y en el espacio en que se interpolan.
type lectorMalla struct {
	lectorBits
	ctm              Matriz
	bpf, bpc, bpcomp int
	nums             int         // números de cada color en el flujo
	paleta           *esIndexado // si son índices, de esta
	ncomp            int         // componentes del color ya leído
	dec              []float64
	maxC, maxK       float64
}

// nuevoLectorMalla: nil si al diccionario le falta algo. El espacio que da es el de los colores que se leen.
func nuevoLectorMalla(d *pdf.Doc, sh *Sombreado, datos []byte, ctm Matriz) (*lectorMalla, EspacioColor) {
	l := &lectorMalla{lectorBits: lectorBits{b: datos}, ctm: ctm}
	l.bpf, _ = pdf.Int(d.Resolver(sh.Dict["BitsPerFlag"]))
	l.bpc, _ = pdf.Int(d.Resolver(sh.Dict["BitsPerCoordinate"]))
	l.bpcomp, _ = pdf.Int(d.Resolver(sh.Dict["BitsPerComponent"]))
	esp := sh.Esp
	l.nums = esp.N()
	if sh.F != nil {
		l.nums = 1
	}
	l.dec = numsHasta(d, sh.Dict["Decode"], 4+2*l.nums)
	l.ncomp = l.nums
	if p, ok := esp.(*esIndexado); ok && sh.F == nil {
		// Los índices pasan al espacio de base antes de interpolar nada (8.7.4.4).
		l.paleta, esp = p, p.base
		l.ncomp = esp.N()
	}
	// Los bits que puede haber son los de las tablas 82 a 84. La de tipo 5 no lleva banderas.
	if len(l.dec) < 4+2*l.nums || !slices.Contains([]int{1, 2, 4, 8, 12, 16, 24, 32}, l.bpc) || !slices.Contains([]int{1, 2, 4, 8, 12, 16}, l.bpcomp) ||
		sh.Tipo != 5 && !slices.Contains([]int{2, 4, 8}, l.bpf) {
		return nil, nil
	}
	l.maxC, l.maxK = math.Pow(2, float64(l.bpc))-1, math.Pow(2, float64(l.bpcomp))-1
	return l, esp
}

// bitsPunto y bitsColor: lo que ocupan en el flujo.
func (l *lectorMalla) bitsPunto() int { return 2 * l.bpc }
func (l *lectorMalla) bitsColor() int { return l.nums * l.bpcomp }

// punto da el que hay en pos.
func (l *lectorMalla) punto(pos int) (float64, float64) {
	x := l.dec[0] + float64(l.en(pos, l.bpc))*(l.dec[1]-l.dec[0])/l.maxC
	y := l.dec[2] + float64(l.en(pos+l.bpc, l.bpc))*(l.dec[3]-l.dec[2])/l.maxC
	return l.ctm.Aplicar(x, y)
}

// color deja en c el que hay en pos.
func (l *lectorMalla) color(pos int, c []float64) {
	if l.paleta != nil {
		l.paleta.enBase(l.dec[4]+float64(l.en(pos, l.bpcomp))*(l.dec[5]-l.dec[4])/l.maxK, c)
		return
	}
	for k := range c {
		c[k] = l.dec[4+2*k] + float64(l.en(pos, l.bpcomp))*(l.dec[5+2*k]-l.dec[4+2*k])/l.maxK
		pos += l.bpcomp
	}
}

// zona da la parte de lim en la que cae la malla, según n puntos: sitio dice dónde está cada uno. Con muchos se mira primero
// uno de cada tantos: si ya cogen casi todo lim, no hace falta seguir.
func (l *lectorMalla) zona(lim IRect, n int, sitio func(k int) int) IRect {
	caja := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, paso := range [2]int{max(1, n/256), 1} {
		for k := 0; k < n; k += paso {
			x, y := l.punto(sitio(k))
			caja = Rect{min(caja.X0, x), min(caja.Y0, y), max(caja.X1, x), max(caja.Y1, y)}
		}
		if z := caja.dentroDe(lim); paso == 1 {
			return z
		} else if z.W()*z.H() >= lim.W()*lim.H()/2 {
			break
		}
	}
	return lim
}

// dentroDe da los píxeles de lim que toca r; todos si alguna coordenada no es un número.
func (r Rect) dentroDe(lim IRect) IRect {
	if !(r.X1 >= r.X0) || !(r.Y1 >= r.Y0) {
		return lim
	}
	return Rect{max(r.X0, float64(lim.X0)-2), max(r.Y0, float64(lim.Y0)-2), min(r.X1, float64(lim.X1)+2), min(r.Y1, float64(lim.Y1)+2)}.Pixeles().Interseca(lim)
}

// mallaEnLienzo dibuja los triángulos de una malla en un lienzo (premultiplicado) con lo que cae de ella en lim.
func (it *Interprete) mallaEnLienzo(sh *Sombreado, ctm Matriz, lim IRect) *Lienzo {
	if sh.St == nil {
		return nil
	}
	k := mallaClave{sh.St, sh.Esp, ctm, lim}
	it.c.mu.Lock()
	l, ok := it.c.mallas[k]
	if ok && l != nil {
		it.c.marcar(&l.usada)
	}
	it.c.mu.Unlock()
	if ok {
		return l
	}
	l = it.mallaEnLienzoSin(sh, ctm, lim)
	it.c.mu.Lock()
	if l != nil {
		it.c.marcar(&l.usada)
	}
	it.c.mallas[k] = l
	it.c.guardado(l)
	it.c.mu.Unlock()
	return l
}

type mallaClave struct {
	s   *pdf.Stream
	esp EspacioColor // depende también de los recursos de quien la dibuja
	ctm Matriz
	lim IRect
}

func (it *Interprete) mallaEnLienzoSin(sh *Sombreado, ctm Matriz, lim IRect) *Lienzo {
	d := it.doc
	t0 := time.Now()
	datos, err := it.c.inflar(d, sh.St, sh.St.Tope())
	if err != nil {
		return nil
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "malla: inflar", len(datos)>>20, "MB en", time.Since(t0))
		defer func() { fmt.Fprintln(os.Stderr, "malla: total", time.Since(t0)) }()
	}
	lec, esp := nuevoLectorMalla(d, sh, datos, ctm)
	if lec == nil {
		return nil
	}
	pintor := func(l *Lienzo) *rasTri { return nuevoRasTri(l, sh.F, esp, lec.ncomp) }
	switch sh.Tipo {
	case 4:
		// Cada vértice ocupa octetos enteros (8.7.4.5.5).
		bits := (lec.bpf + lec.bitsPunto() + lec.bitsColor() + 7) &^ 7
		n := len(datos) * 8 / bits
		zona := lec.zona(lim, n, func(k int) int { return k*bits + lec.bpf })
		if zona.Vacio() {
			return nil
		}
		ras := pintor(NuevoLienzo(zona))
		a, b, c := -1, 0, 0 // dónde empiezan los vértices del último triángulo
		k := 0
		lec.pintar(ras, n, func(t []triMalla) int {
			m := 0
			for ; k < n && m < len(t); k++ {
				pos := k*bits + lec.bpf
				// De la bandera solo cuentan los dos últimos bits (tabla 82).
				switch f := lec.en(k*bits, lec.bpf) & 3; {
				case f == 0:
					if k+2 >= n {
						k = n
						return m
					}
					// Los dos siguientes son del mismo triángulo.
					a, b, c = pos, pos+bits, pos+2*bits
					k += 2
				case a < 0 || f == 3:
					continue
				case f == 1:
					a, b, c = b, c, pos
				case f == 2:
					b, c = c, pos
				}
				t[m].pos = [3]int{a, b, c}
				m++
			}
			return m
		})
		return ras.l
	case 5:
		vpr, _ := pdf.Int(d.Resolver(sh.Dict["VerticesPerRow"]))
		// Hacen falta dos filas enteras: con menos datos no hay ningún triángulo, y el número de vértices por fila es
		// lo que diga el fichero.
		bits := lec.bitsPunto() + lec.bitsColor()
		if vpr < 2 || vpr > len(datos)*8/(2*bits) {
			return nil
		}
		if conRelleno(len(datos), bits, vpr) {
			bits = (bits + 7) &^ 7
		}
		filas := len(datos) * 8 / bits / vpr
		if filas < 2 {
			return nil
		}
		zona := lec.zona(lim, filas*vpr, func(k int) int { return k * bits })
		if zona.Vacio() {
			return nil
		}
		ras := pintor(NuevoLienzo(zona))
		if vpr >= 64 && len(datos) > 1<<20 && lec.reticulaFina(zona, bits, vpr, filas) {
			mallaReticulaParalela(ras, lec, bits, vpr, filas)
			return ras.l
		}
		f, k := 0, 0
		lec.pintar(ras, 2*(filas-1)*(vpr-1), func(t []triMalla) int {
			m := 0
			for ; f+1 < filas && m+2 <= len(t); m += 2 {
				p, q := (f*vpr+k)*bits, ((f+1)*vpr+k)*bits
				t[m].pos, t[m+1].pos = [3]int{p, p + bits, q}, [3]int{p + bits, q + bits, q}
				if k++; k+1 == vpr {
					f, k = f+1, 0
				}
			}
			return m
		})
		return ras.l
	case 6, 7:
		return lec.parches(sh.Tipo, lim, pintor)
	}
	return nil
}

// conRelleno dice si los datos (n octetos) de una malla en retícula llevan cada vértice, de esos bits, completado hasta el
// octeto, como manda la norma (8.7.4.5.5 y 6). Si solo cuadran sin completar, los ha escrito quien no lo hace.
func conRelleno(n, bits, vpr int) bool {
	fila := (bits + 7) / 8 * vpr
	filas := n * 8 / (bits * vpr)
	return n%fila == 0 || (filas*bits*vpr+7)/8 != n
}

// triMalla: dónde empiezan en el flujo los vértices de un triángulo, dónde caen y en qué filas [y0, y1) puede pintar.
type triMalla struct {
	pos    [3]int
	x, y   [3]float64
	y0, y1 int32
}

// maxLoteTri: cuántos triángulos se leen antes de dibujarlos.
const maxLoteTri = 1 << 14

// pintar pinta en ras los triángulos de una malla, que son n como mucho. siguientes llena los pos de los que quepan en t y
// dice cuántos son: cero si no quedan.
func (l *lectorMalla) pintar(ras *rasTri, n int, siguientes func(t []triMalla) int) {
	R := ras.l.R
	lote := make([]triMalla, min(n, maxLoteTri))
	for {
		t := lote[:siguientes(lote)]
		if len(t) == 0 {
			return
		}
		paralelo(0, len(t), 16*len(t), func(a, b int) {
			for k := a; k < b; k++ {
				q := &t[k]
				for i, pos := range q.pos {
					q.x[i], q.y[i] = l.punto(pos)
				}
				y0, y1 := centros(min(q.y[0], q.y[1], q.y[2]), max(q.y[0], q.y[1], q.y[2]), R.Y0, R.Y1)
				if x0, x1 := centros(min(q.x[0], q.x[1], q.x[2]), max(q.x[0], q.x[1], q.x[2]), R.X0, R.X1); x0 >= x1 {
					y1 = y0
				}
				q.y0, q.y1 = int32(y0), int32(y1)
			}
		})
		filas, m, ya, yb := 0, 0, R.Y1, R.Y0
		for i := range t {
			if q := &t[i]; q.y0 < q.y1 {
				filas += int(q.y1 - q.y0)
				ya, yb = min(ya, int(q.y0)), max(yb, int(q.y1))
				m++
			}
		}
		if m == 0 {
			continue
		}
		trabajo := 8*len(t) + R.W()*min(filas/2, yb-ya)
		ras.porFranjas(ya, yb, filas/m, trabajo, func(r *rasTri) {
			mem := make([]float64, 3*l.ncomp)
			var v [3]vertice
			for i := range v {
				v[i].c = mem[i*l.ncomp : (i+1)*l.ncomp]
			}
			for k := len(t) - 1; k >= 0; k-- {
				q := &t[k]
				if max(int(q.y0), r.y0) >= min(int(q.y1), r.y1) {
					continue
				}
				for i := range v {
					v[i].x, v[i].y = q.x[i], q.y[i]
					l.color(q.pos[i]+l.bitsPunto(), v[i].c)
				}
				r.tri(&v[0], &v[1], &v[2])
			}
		})
	}
}

// centros da los píxeles [i, j) de [r0, r1) cuyo centro está entre a y b.
func centros(a, b float64, r0, r1 int) (int, int) {
	i, j := int(math.Ceil(max(a, float64(r0))-0.5)), int(math.Floor(min(b, float64(r1))-0.5))+1
	return max(i, r0), min(j, r1)
}

// reticulaFina dice si las celdas de una retícula son de pocos píxeles, según unas cuantas.
func (l *lectorMalla) reticulaFina(zona IRect, bits, vpr, filas int) bool {
	const muestras, media = 256, 256
	area := 0
	for i := range muestras {
		k := i * ((filas-1)*(vpr-1) - 1) / (muestras - 1)
		p := (k/(vpr-1)*vpr + k%(vpr-1)) * bits
		x, y := l.punto(p)
		caja := Rect{x, y, x, y}
		for _, q := range [3]int{p + bits, p + vpr*bits, p + (vpr+1)*bits} {
			x, y := l.punto(q)
			caja = Rect{min(caja.X0, x), min(caja.Y0, y), max(caja.X1, x), max(caja.Y1, y)}
		}
		if z := caja.dentroDe(zona); !z.Vacio() {
			area += z.W() * z.H()
		}
	}
	return area < muestras*media
}

// rasTri pinta triángulos de Gouraud muestreando el centro de cada píxel. Los posteriores tapan a los anteriores, como manda
// la especificación: en cada lote se pintan empezando por el último, y donde ya hay uno no se pinta otro.
type rasTri struct {
	l        *Lienzo
	f        Funcion // si no es nil, lo que se interpola es su parámetro
	esp      EspacioColor
	col, out []float64
	y0, y1   int      // las filas que puede escribir
	hechos   []uint64 // los píxeles pintados en este lote, un bit cada uno
	ancho    int      // palabras de hechos por fila
	ini, fin [3][2]float64
}

func nuevoRasTri(l *Lienzo, f Funcion, esp EspacioColor, ncomp int) *rasTri {
	r := &rasTri{l: l, f: f, esp: esp, col: make([]float64, ncomp), y0: l.R.Y0, y1: l.R.Y1, ancho: (l.R.W() + 63) / 64}
	r.hechos = make([]uint64, r.ancho*l.R.H())
	if f != nil {
		r.out = make([]float64, max(esp.N(), f.NumSalidas()))
	}
	return r
}

// otro da uno igual para otro hilo, que solo escribe las filas [y0, y1).
func (r *rasTri) otro(y0, y1 int) *rasTri {
	o := *r
	o.col, o.out = make([]float64, len(r.col)), make([]float64, len(r.out))
	o.y0, o.y1 = y0, y1
	return &o
}

// porFranjas pinta un lote en las filas [y0, y1), repartidas entre los hilos. alto es el medio de sus piezas: las que caen en
// dos franjas se miran en las dos, así que no son mucho más bajas que ellas.
func (r *rasTri) porFranjas(y0, y1, alto, trabajo int, pintar func(r *rasTri)) {
	if y0 >= y1 {
		return
	}
	hilos := 4 * runtime.NumCPU()
	alto = max(8, (y1-y0+hilos-1)/hilos, min(32, alto))
	paralelo(0, (y1-y0+alto-1)/alto, trabajo, func(a, b int) {
		o := r.otro(y0+a*alto, min(y0+b*alto, y1))
		clear(o.hechos[(o.y0-r.l.R.Y0)*r.ancho : (o.y1-r.l.R.Y0)*r.ancho])
		pintar(o)
	})
}

// color da el de los valores que hay en col.
func (r *rasTri) color() (float32, float32, float32) {
	if r.f != nil {
		r.f.Eval(r.col[:1], r.out)
		return r.esp.RGB(r.out[:r.esp.N()])
	}
	return r.esp.RGB(r.col)
}

func (r *rasTri) tri(a, b, c *vertice) {
	R := r.l.R
	y0, y1 := centros(min(a.y, b.y, c.y), max(a.y, b.y, c.y), r.y0, r.y1)
	if y0 >= y1 {
		return
	}
	x0, x1 := centros(min(a.x, b.x, c.x), max(a.x, b.x, c.x), R.X0, R.X1)
	if x0 >= x1 {
		return
	}
	den := (b.y-c.y)*(a.x-c.x) + (c.x-b.x)*(a.y-c.y)
	if den == 0 {
		return
	}
	inv := 1 / den
	const eps = -1e-9
	// Dónde empieza o acaba el triángulo en cada fila, por cada peso: en las anchas no se miran los demás píxeles.
	ni, nf := 0, 0
	if x1-x0 > 16 {
		dx := [3]float64{(b.y - c.y) * inv, (c.y - a.y) * inv, (a.y - b.y) * inv}
		dy := [3]float64{(c.x - b.x) * inv, (a.x - c.x) * inv, (b.x - a.x) * inv}
		for i, d := range dx {
			// El peso es d·x + dy·y, desde el vértice c; en el tercero, uno más.
			k := [2]float64{(eps - float64(i/2)) / d, -dy[i] / d}
			if k[0] += c.x - 0.5; d > 0 {
				r.ini[ni] = k
				ni++
			} else if d < 0 {
				r.fin[nf] = k
				nf++
			}
		}
	}
	col := r.col
	ca, cb, cc := a.c[:len(col)], b.c[:len(col)], c.c[:len(col)]
	for y := y0; y < y1; y++ {
		py := float64(y) + 0.5
		xa, xb := x0, x1
		if ni+nf > 0 {
			fa, fb := float64(x0), float64(x1)
			for _, k := range r.ini[:ni] {
				fa = max(fa, k[0]+k[1]*(py-c.y))
			}
			for _, k := range r.fin[:nf] {
				fb = min(fb, k[0]+k[1]*(py-c.y))
			}
			if !(fa <= fb+1) {
				continue
			}
			// Uno más por cada lado, que el que decide es el peso.
			xa, xb = max(x0, int(fa)-1), min(x1, int(fb)+2)
		}
		fila := r.hechos[(y-R.Y0)*r.ancho:][:r.ancho]
		for x := xa - R.X0; x < xb-R.X0; x++ {
			if h := fila[x>>6] >> (x & 63); h&1 != 0 {
				x += bits.TrailingZeros64(^h) - 1 // los pintados que van seguidos
				continue
			}
			px := float64(x+R.X0) + 0.5
			w0 := ((b.y-c.y)*(px-c.x) + (c.x-b.x)*(py-c.y)) * inv
			w1 := ((c.y-a.y)*(px-c.x) + (a.x-c.x)*(py-c.y)) * inv
			w2 := 1 - w0 - w1
			if w0 < eps || w1 < eps || w2 < eps {
				continue
			}
			fila[x>>6] |= 1 << (x & 63)
			for k := range col {
				col[k] = w0*ca[k] + w1*cb[k] + w2*cc[k]
			}
			rr, gg, bb := r.color()
			p := r.l.P[4*((y-R.Y0)*R.W()+x):]
			p[0], p[1], p[2], p[3] = rr, gg, bb, 1
		}
	}
}

// parche: los puntos de control, ya en píxeles, y los colores de las esquinas, uno detrás de otro.
type parche struct {
	p      [16]vertice2
	col    []float64
	n      int // trozos por lado; 0 si no pinta nada
	x0, y0 float64
	x1, y1 float64 // la caja en la que cae
}

type vertice2 struct{ x, y float64 }

// sitioParche: dónde empiezan en el flujo los puntos de un parche y qué borde del anterior comparte (0, ninguno).
type sitioParche struct {
	pos   int
	borde uint8
}

// puntosComunes y coloresComunes: con cada borde, cuáles del parche anterior son los primeros del nuevo (tabla 85).
var (
	puntosComunes  = [4][4]int{1: {3, 4, 5, 6}, 2: {6, 7, 8, 9}, 3: {9, 10, 11, 0}}
	coloresComunes = [4][2]int{1: {1, 2}, 2: {2, 3}, 3: {3, 0}}
)

// maxLoteParches: cuántos se leen antes de dibujarlos. Todos de una vez serían muchos megas en una malla enorme.
const maxLoteParches = 4096

// parches pinta los de Coons (tipo 6) o tensoriales (7). Lo que ocupa cada uno depende solo de su bandera: se buscan en un
// momento, y luego todos los hilos los leen y los dibujan.
func (l *lectorMalla) parches(tipo int, lim IRect, pintor func(*Lienzo) *rasTri) *Lienzo {
	npts := 12
	if tipo == 7 {
		npts = 16
	}
	// Lo que ocupa uno sin contar la bandera: entero o con un borde ya dado.
	todo := npts*l.bitsPunto() + 4*l.bitsColor()
	resto := (npts-4)*l.bitsPunto() + 2*l.bitsColor()
	relleno := l.parchesConRelleno(todo, resto)
	fin := len(l.b) * 8
	siguiente := func(pos int, primero bool) (sitioParche, int, bool) {
		if pos+l.bpf > fin {
			return sitioParche{}, 0, false
		}
		s, bits := sitioParche{pos: pos + l.bpf}, todo
		if f := l.en(pos, l.bpf) & 3; f != 0 && !primero {
			s.borde, bits = uint8(f), resto
		}
		if pos = s.pos + bits; relleno {
			pos = (pos + 7) &^ 7
		}
		return s, pos, s.pos+bits <= fin
	}
	var sitios []sitioParche
	pos := 0
	leerSitios := func() {
		sitios = sitios[:0]
		for len(sitios) < maxLoteParches {
			s, sig, ok := siguiente(pos, pos == 0)
			if !ok {
				pos = fin + 1
				return
			}
			sitios, pos = append(sitios, s), sig
		}
	}
	if leerSitios(); len(sitios) == 0 {
		return nil
	}
	var ras *rasTri
	var R IRect
	nc := 4 * l.ncomp
	lote, cols := make([]parche, len(sitios)), make([]float64, len(sitios)*nc)
	var ult parche // el último del lote anterior
	ult.col = make([]float64, nc)
	for ; len(sitios) > 0; leerSitios() {
		lote = lote[:len(sitios)]
		paralelo(0, len(sitios), 64*len(sitios)*npts, func(a, b int) {
			for k := a; k < b; k++ {
				q := &lote[k]
				q.col = cols[k*nc : (k+1)*nc]
				l.parche(sitios, k, npts, &ult, q)
				q.medir(lim)
			}
		})
		trabajo, altos, area, n := 0, 0.0, 0.0, 0
		caja := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for i := range lote {
			if q := &lote[i]; q.n > 0 {
				trabajo += (q.n + 1) * (q.n + 1)
				altos += q.y1 - q.y0
				area += (q.x1 - q.x0) * (q.y1 - q.y0)
				n++
				caja = Rect{min(caja.X0, q.x0), min(caja.Y0, q.y0), max(caja.X1, q.x1), max(caja.Y1, q.y1)}
			}
		}
		if ras == nil {
			R = lim
			if pos > fin {
				// No hay más parches: basta un lienzo con lo que cogen.
				if n == 0 {
					return nil
				}
				R = caja.dentroDe(lim)
			}
			ras = pintor(NuevoLienzo(R))
		}
		if n > 0 {
			z := caja.dentroDe(R)
			trabajo = 64*trabajo + int(min(area, float64(z.W()*z.H())))
			ras.porFranjas(z.Y0, z.Y1, int(min(32, altos/float64(n))), trabajo, func(r *rasTri) {
				var g rejillaParche
				for i := len(lote) - 1; i >= 0; i-- {
					if q := &lote[i]; q.n > 0 && q.y1 >= float64(r.y0) && q.y0 <= float64(r.y1) {
						q.triangulos(r, &g)
					}
				}
			})
		}
		col := ult.col
		ult = lote[len(lote)-1]
		ult.col = append(col[:0], ult.col...)
	}
	return ras.l
}

// parchesConRelleno dice si cada parche va completado hasta el octeto. La norma remite a los vértices del tipo 4, que lo van,
// pero casi nadie lo hace ni lo espera: solo si así los datos acaban justo donde acaba un parche, y seguidos no.
func (l *lectorMalla) parchesConRelleno(todo, resto int) bool {
	if (l.bpf+todo)%8 == 0 && (l.bpf+resto)%8 == 0 {
		return false
	}
	con, limpioCon := l.sobra(todo, resto, 7)
	if con != 0 {
		return false
	}
	// Con pocos parches pueden cuadrar las dos cuentas.
	sin, limpioSin := l.sobra(todo, resto, 0)
	return sin >= 8 || limpioCon && !limpioSin
}

// sobra da los bits que quedan detrás del último parche entero si cada uno se completa hasta un múltiplo de relleno+1, y si
// son ceros los del relleno y los que no cuentan de las banderas.
func (l *lectorMalla) sobra(todo, resto, relleno int) (bits int, limpio bool) {
	limpio = true
	fin := len(l.b) * 8
	for pos, primero := 0, true; ; primero = false {
		if pos+l.bpf > fin {
			return fin - pos, limpio
		}
		f, acaba := l.en(pos, l.bpf), pos+l.bpf+todo
		if f&3 != 0 && !primero {
			acaba = pos + l.bpf + resto
		}
		sig := (acaba + relleno) &^ relleno
		if sig > fin {
			return fin - pos, limpio
		}
		limpio = limpio && f < 4 && l.en(acaba, sig-acaba) == 0
		pos = sig
	}
}

// parche lee el k de sitios en q, menos lo que calcula medir. ult es el que hay antes del primero.
func (l *lectorMalla) parche(sitios []sitioParche, k, npts int, ult, q *parche) {
	ini, ncol := 0, 0
	if sitios[k].borde != 0 {
		for i := range 4 {
			q.p[i] = l.puntoParche(sitios, k, i, ult)
		}
		for i := range 2 {
			l.colorParche(sitios, k, i, npts, ult, q.col[i*l.ncomp:(i+1)*l.ncomp])
		}
		ini, ncol = 4, 2
	}
	// Las coordenadas van seguidas; los colores, al final.
	pos := sitios[k].pos
	for i := ini; i < npts; i++ {
		q.p[i].x, q.p[i].y = l.punto(pos)
		pos += l.bitsPunto()
	}
	for i := ncol; i < 4; i++ {
		l.color(pos, q.col[i*l.ncomp:(i+1)*l.ncomp])
		pos += l.bitsColor()
	}
	if npts == 12 {
		interiores(&q.p)
	}
}

// puntoParche da el punto i del parche k. Los cuatro primeros pueden ser del anterior, y en él del de antes.
func (l *lectorMalla) puntoParche(sitios []sitioParche, k, i int, ult *parche) vertice2 {
	for ; k >= 0; k-- {
		s := sitios[k]
		if s.borde == 0 || i >= 4 {
			if s.borde != 0 {
				i -= 4
			}
			x, y := l.punto(s.pos + i*l.bitsPunto())
			return vertice2{x, y}
		}
		i = puntosComunes[s.borde][i]
	}
	return ult.p[i]
}

// colorParche deja en c el color i del parche k, que puede ser de otro como los puntos.
func (l *lectorMalla) colorParche(sitios []sitioParche, k, i, npts int, ult *parche, c []float64) {
	for ; k >= 0; k-- {
		s := sitios[k]
		if s.borde == 0 || i >= 2 {
			n := npts
			if s.borde != 0 {
				i, n = i-2, npts-4
			}
			l.color(s.pos+n*l.bitsPunto()+i*l.bitsColor(), c)
			return
		}
		i = coloresComunes[s.borde][i]
	}
	copy(c, ult.col[i*l.ncomp:(i+1)*l.ncomp])
}

// sinCentro dice si de a hasta b no hay ningún centro de píxel.
func sinCentro(a, b float64) bool { return math.Ceil(a-0.5) > math.Floor(b-0.5) }

// medir calcula en cuántos trozos se parte y dónde cae. No se sale de sus puntos de control: ninguno si queda fuera de R o
// entre centros de píxel.
func (q *parche) medir(R IRect) {
	x0, y0, x1, y1 := q.p[0].x, q.p[0].y, q.p[0].x, q.p[0].y
	for _, v := range q.p[1:] {
		x0, x1 = min(x0, v.x), max(x1, v.x)
		y0, y1 = min(y0, v.y), max(y1, v.y)
	}
	q.n = 0
	if x1 < float64(R.X0) || x0 > float64(R.X1) || y1 < float64(R.Y0) || y0 > float64(R.Y1) || sinCentro(x0, x1) || sinCentro(y0, y1) {
		return
	}
	q.x0, q.y0, q.x1, q.y1 = x0, y0, x1, y1
	q.n = trozosParche(&q.p)
}

// rejillaParche: los vértices de un parche subdividido. Se reutiliza de uno a otro.
type rejillaParche struct {
	x, y []float64
	v    []vertice
	c    []float64
	con  []bool // cuáles tienen ya color
}

// para la deja lista para m vértices de n componentes, sin colores.
func (g *rejillaParche) para(m, n int) {
	if len(g.v) < m {
		g.x, g.y, g.con = make([]float64, m), make([]float64, m), make([]bool, m)
		g.v, g.c = make([]vertice, m), make([]float64, m*n)
		for k := range g.v {
			g.v[k].c = g.c[k*n : (k+1)*n]
		}
	}
	clear(g.con[:m])
}

// triangulos subdivide el parche en una rejilla y la pinta. En una malla fina casi ningún triángulo coge el centro de un
// píxel, así que los colores se calculan solo para los que sí.
func (q *parche) triangulos(ras *rasTri, g *rejillaParche) {
	N := q.n
	M := N + 1
	g.para(M*M, len(ras.col))
	pesos := pesosBernstein(N)
	X, Y := g.x[:M*M], g.y[:M*M]
	for i := range pesos {
		bu := &pesos[i]
		var a [4]vertice2 // la curva por v que queda en esa u
		for j := range a {
			for k := range bu {
				p := &q.p[ordenTensorial[k][j]]
				a[j].x += bu[k] * p.x
				a[j].y += bu[k] * p.y
			}
		}
		fx, fy := X[i*M:][:len(pesos)], Y[i*M:][:len(pesos)]
		for j := range pesos {
			bv := &pesos[j]
			fx[j] = bv[0]*a[0].x + bv[1]*a[1].x + bv[2]*a[2].x + bv[3]*a[3].x
			fy[j] = bv[0]*a[0].y + bv[1]*a[1].y + bv[2]*a[2].y + bv[3]*a[3].y
		}
	}
	n := len(ras.col)
	c00, c01, c11, c10 := q.col[:n], q.col[n:2*n], q.col[2*n:3*n], q.col[3*n:4*n]
	vert := func(i, j int) *vertice {
		k := i*M + j
		r := &g.v[k]
		if !g.con[k] {
			g.con[k] = true
			r.x, r.y = X[k], Y[k]
			u, v := float64(i)/float64(N), float64(j)/float64(N)
			for k := range r.c {
				// Esquinas: 0 (0,0), 1 (0,1), 2 (1,1), 3 (1,0) según el orden del parche.
				r.c[k] = (1-u)*(1-v)*c00[k] + (1-u)*v*c01[k] + u*v*c11[k] + u*(1-v)*c10[k]
			}
		}
		return r
	}
	ya, yb := float64(ras.y0), float64(ras.y1)
	// Donde el parche se pliega queda encima lo de mayor v y, a igual v, lo de mayor u (8.7.4.5.7).
	for j := N - 1; j >= 0; j-- {
		for i := N - 1; i >= 0; i-- {
			a, b := i*M+j, (i+1)*M+j
			y0, y1 := min(Y[a], Y[a+1], Y[b], Y[b+1]), max(Y[a], Y[a+1], Y[b], Y[b+1])
			if y1 < ya || y0 > yb || sinCentro(y0, y1) || sinCentro(min(X[a], X[a+1], X[b], X[b+1]), max(X[a], X[a+1], X[b], X[b+1])) {
				continue
			}
			ras.tri(vert(i+1, j), vert(i+1, j+1), vert(i, j+1))
			ras.tri(vert(i, j), vert(i+1, j), vert(i, j+1))
		}
	}
}

// pesosBernstein: los de los cuatro puntos de una cúbica en cada i/n.
func pesosBernstein(n int) [][4]float64 {
	if p := bernsteinHechos[n].Load(); p != nil {
		return *p
	}
	p := make([][4]float64, n+1)
	for i := range p {
		t := float64(i) / float64(n)
		s := 1 - t
		p[i] = [4]float64{s * s * s, 3 * s * s * t, 3 * s * t * t, t * t * t}
	}
	bernsteinHechos[n].Store(&p)
	return p
}

var bernsteinHechos [maxTrozosParche + 1]atomic.Pointer[[][4]float64]

// interiores pone los cuatro puntos de control de dentro de un parche de Coons, que lo hacen tensorial (8.7.4.5.8).
func interiores(p *[16]vertice2) {
	poner := func(k, a, b, c, d, e, f, g, h int) {
		q := func(v func(int) float64) float64 {
			return (-4*v(a) + 6*(v(b)+v(c)) - 2*(v(d)+v(e)) + 3*(v(f)+v(g)) - v(h)) / 9
		}
		p[k].x, p[k].y = q(func(i int) float64 { return p[i].x }), q(func(i int) float64 { return p[i].y })
	}
	poner(12, 0, 1, 11, 3, 9, 8, 4, 6)
	poner(13, 3, 2, 4, 0, 6, 7, 11, 9)
	poner(15, 9, 8, 10, 6, 0, 1, 5, 3)
	poner(14, 6, 7, 5, 9, 3, 2, 10, 0)
}

// ordenTensorial: dónde está en el flujo el punto de control p[i][j], con i por u y j por v.
var ordenTensorial = [4][4]int{{0, 1, 2, 3}, {11, 12, 13, 4}, {10, 15, 14, 5}, {9, 8, 7, 6}}

// trozosParche: en cuántos trozos por lado se parte un parche, ya en píxeles, para que cada uno sea casi recto.
func trozosParche(p *[16]vertice2) int {
	d := 0.0
	for i := range 4 {
		for j := range 2 {
			for _, q := range [2][3]int{{ordenTensorial[i][j], ordenTensorial[i][j+1], ordenTensorial[i][j+2]},
				{ordenTensorial[j][i], ordenTensorial[j+1][i], ordenTensorial[j+2][i]}} {
				a, b, c := &p[q[0]], &p[q[1]], &p[q[2]]
				d = max(d, math.Hypot(a.x-2*b.x+c.x, a.y-2*b.y+c.y))
			}
		}
	}
	// La cuerda de un trozo de cúbica se aparta 6·d/(8·N²) como mucho: hasta un cuarto de píxel.
	return int(recortar(math.Ceil(math.Sqrt(3*d)), minTrozosParche, maxTrozosParche))
}

// minTrozosParche: también en los diminutos. Con menos, dos vecinos no siguen igual el borde que comparten y queda una rendija.
const minTrozosParche, maxTrozosParche = 8, 64

// FuenteFilas es una fuente que sabe calcular varias filas de una vez (más barato que fila a fila).
type FuenteFilas interface {
	Filas(ya, yb, x0, x1 int, out []float32)
}

// Filas evalúa las filas [ya, yb) como un solo lote: con funciones caras de duración muy desigual por
// píxel, un lote grande reparte mejor el coste fijo de cada paso entre los píxeles lentos.
func (s *fuenteFuncion) Filas(ya, yb, x0, x1 int, out []float32) {
	if s.n > 1 {
		s.filasMedia(ya, yb, x0, x1, out)
		return
	}
	fl, ok := s.f.(FuncionLote)
	if !ok {
		w := x1 - x0
		for y := ya; y < yb; y++ {
			s.Fila(y, x0, x1, out[4*w*(y-ya):4*w*(y-ya+1)])
		}
		return
	}
	w := x1 - x0
	total := w * (yb - ya)
	bf, _ := poolFilas.Get().(*bufFilas)
	if bf == nil {
		bf = &bufFilas{}
	}
	defer poolFilas.Put(bf)
	u, v, pos := bf.u[:0], bf.v[:0], bf.pos[:0]
	if cap(u) < total {
		u, v, pos = make([]float64, 0, total), make([]float64, 0, total), make([]int32, 0, total)
	}
	for y := ya; y < yb; y++ {
		py := float64(y) + 0.5
		for x := x0; x < x1; x++ {
			i := (y-ya)*w + (x - x0)
			a, b := s.punto(float64(x)+0.5, py)
			if a < s.dom[0] || a > s.dom[1] || b < s.dom[2] || b > s.dom[3] {
				out[4*i+3] = 0
				continue
			}
			u = append(u, a)
			v = append(v, b)
			pos = append(pos, int32(i))
		}
	}
	bf.u, bf.v, bf.pos = u, v, pos
	k := len(pos)
	if k == 0 {
		return
	}
	nf := max(s.esp.N(), s.f.NumSalidas())
	for len(bf.outs) < nf {
		bf.outs = append(bf.outs, nil)
	}
	outs := bf.outs[:nf]
	for i := range outs {
		if cap(outs[i]) < k {
			outs[i] = make([]float64, k)
		}
		outs[i] = outs[i][:k]
		if i >= s.f.NumSalidas() {
			clear(outs[i]) // salidas que la función no escribe
		}
	}
	fl.EvalLote([][]float64{u, v}, outs, k)
	n := s.esp.N()
	c := make([]float64, n)
	for i, p := range pos {
		for j := 0; j < n; j++ {
			c[j] = outs[j][i]
		}
		o := out[4*p : 4*p+4]
		o[0], o[1], o[2] = s.esp.RGB(c)
		o[3] = 1
	}
}

// bufFilas son los búferes de Filas, que se reutilizan de una llamada a otra.
type bufFilas struct {
	u, v []float64
	pos  []int32
	outs [][]float64
}

var poolFilas sync.Pool

func (s *fuenteFuncion) filaLote(fl FuncionLote, y, x0, x1 int, out []float32) {
	w := x1 - x0
	u := make([]float64, w)
	v := make([]float64, w)
	pos := make([]int32, 0, w)
	py := float64(y) + 0.5
	k := 0
	for x := x0; x < x1; x++ {
		a, b := s.punto(float64(x)+0.5, py)
		if a < s.dom[0] || a > s.dom[1] || b < s.dom[2] || b > s.dom[3] {
			out[4*(x-x0)+3] = 0
			continue
		}
		u[k], v[k] = a, b
		pos = append(pos, int32(x-x0))
		k++
	}
	if k == 0 {
		return
	}
	nf := max(s.esp.N(), s.f.NumSalidas())
	outs := make([][]float64, nf)
	for i := range outs {
		outs[i] = make([]float64, k)
	}
	fl.EvalLote([][]float64{u[:k], v[:k]}, outs, k)
	n := s.esp.N()
	c := make([]float64, n)
	for i, p := range pos {
		for j := 0; j < n; j++ {
			c[j] = outs[j][i]
		}
		o := out[4*p : 4*p+4]
		o[0], o[1], o[2] = s.esp.RGB(c)
		o[3] = 1
	}
}

// mallaReticulaParalela pinta una malla en retícula (tipo 5) grande, de filas de vpr vértices de esos bits. Los puntos se
// decodifican una vez, en paralelo y por filas; luego se busca el triángulo que queda encima en cada píxel (los posteriores
// tapan a los anteriores), y solo de esos se leen los colores.
func mallaReticulaParalela(ras *rasTri, lec *lectorMalla, bits, vpr, filas int) {
	t0 := time.Now()
	datos, dec, ctm := lec.b, lec.dec, lec.ctm
	ex, ey := (dec[1]-dec[0])/lec.maxC, (dec[3]-dec[2])/lec.maxC
	// Lo habitual: coordenadas de 16 bits, alineadas a byte.
	rapido := lec.bpc == 16 && bits%8 == 0
	xy := make([]float64, 2*filas*vpr)
	// Caja vertical de cada fila de vértices.
	ymin := make([]float64, filas)
	ymax := make([]float64, filas)
	paralelo(0, filas, filas*vpr, func(fa, fb int) {
		for f := fa; f < fb; f++ {
			lo, hi := math.Inf(1), math.Inf(-1)
			fila := xy[2*f*vpr : 2*(f+1)*vpr]
			pos := f * vpr * bits
			for k := 0; k < len(fila); k += 2 {
				var xr, yr int
				if rapido {
					d := datos[pos>>3:][:4]
					xr, yr = int(d[0])<<8|int(d[1]), int(d[2])<<8|int(d[3])
				} else {
					xr, yr = int(lec.en(pos, lec.bpc)), int(lec.en(pos+lec.bpc, lec.bpc))
				}
				pos += bits
				x, y := ctm.Aplicar(dec[0]+float64(xr)*ex, dec[2]+float64(yr)*ey)
				fila[k], fila[k+1] = x, y
				lo, hi = min(lo, y), max(hi, y)
			}
			ymin[f], ymax[f] = lo, hi
		}
	})
	if tiempos {
		fmt.Fprintln(os.Stderr, "malla: vértices", time.Since(t0))
		defer func() { fmt.Fprintln(os.Stderr, "malla: pintar", time.Since(t0)) }()
	}
	l := ras.l
	R := l.R
	W, H := R.W(), R.H()
	// Paso 1: para cada centro de píxel, el último triángulo que lo cubre (índice + 1; 0 es ninguno). Los
	// triángulos se reparten por filas de la malla; el orden se respeta con un máximo atómico.
	gan := make([]uint32, W*H)
	ntri := filas - 1
	paralelo(0, ntri, ntri*vpr*4, func(fa, fb int) {
		for f := fa; f < fb; f++ {
			if max(ymax[f], ymax[f+1]) < float64(R.Y0)-1 || min(ymin[f], ymin[f+1]) > float64(R.Y1)+1 {
				continue
			}
			p := xy[2*f*vpr : 2*(f+1)*vpr]
			q := xy[2*(f+1)*vpr : 2*(f+2)*vpr]
			base := uint32(f*(vpr-1)) * 2
			for k := 0; k+1 < vpr; k++ {
				t := base + uint32(2*k)
				marcarTri(gan, R, p[2*k], p[2*k+1], p[2*k+2], p[2*k+3], q[2*k], q[2*k+1], t+1)
				marcarTri(gan, R, p[2*k+2], p[2*k+3], q[2*k+2], q[2*k+3], q[2*k], q[2*k+1], t+2)
			}
		}
	})
	// Paso 2: el color de cada píxel sale de su triángulo ganador, con las mismas cuentas que rasTri.
	paralelo(0, H, W*H, func(ya, yb int) {
		ras := ras.otro(0, 0)
		n := len(ras.col)
		mem := make([]float64, 3*n)
		ca, cb, cc := mem[:n], mem[n:2*n], mem[2*n:]
		for y := ya; y < yb; y++ {
			py := float64(y+R.Y0) + 0.5
			antes := uint32(0)
			for x := 0; x < W; x++ {
				g := gan[y*W+x]
				if g == 0 {
					continue
				}
				t := int(g - 1)
				f, k := t/2/(vpr-1), t/2%(vpr-1)
				var va, vb, vc int
				if t%2 == 0 {
					va, vb, vc = f*vpr+k, f*vpr+k+1, (f+1)*vpr+k
				} else {
					va, vb, vc = f*vpr+k+1, (f+1)*vpr+k+1, (f+1)*vpr+k
				}
				if g != antes {
					antes = g
					lec.color(va*bits+lec.bitsPunto(), ca)
					lec.color(vb*bits+lec.bitsPunto(), cb)
					lec.color(vc*bits+lec.bitsPunto(), cc)
				}
				ax, ay := xy[2*va], xy[2*va+1]
				bx, by := xy[2*vb], xy[2*vb+1]
				cx, cy := xy[2*vc], xy[2*vc+1]
				den := (by-cy)*(ax-cx) + (cx-bx)*(ay-cy)
				inv := 1 / den
				px := float64(x+R.X0) + 0.5
				w0 := ((by-cy)*(px-cx) + (cx-bx)*(py-cy)) * inv
				w1 := ((cy-ay)*(px-cx) + (ax-cx)*(py-cy)) * inv
				w2 := 1 - w0 - w1
				for q := range ras.col {
					ras.col[q] = w0*ca[q] + w1*cb[q] + w2*cc[q]
				}
				rr, gg, bb := ras.color()
				p := l.P[4*(y*W+x):]
				p[0], p[1], p[2], p[3] = rr, gg, bb, 1
			}
		}
	})
}

// marcarTri apunta el triángulo t en los centros de píxel que cubre, si es posterior al que ya había. La
// prueba de dentro es la misma que la de rasTri.tri, para que el resultado no cambie.
func marcarTri(gan []uint32, R IRect, ax, ay, bx, by, cx, cy float64, t uint32) {
	y0 := int(math.Ceil(min(ay, by, cy) - 0.5))
	y1 := int(math.Floor(max(ay, by, cy) - 0.5))
	y0, y1 = max(y0, R.Y0), min(y1, R.Y1-1)
	if y0 > y1 {
		return
	}
	x0 := int(math.Ceil(min(ax, bx, cx) - 0.5))
	x1 := int(math.Floor(max(ax, bx, cx) - 0.5))
	x0, x1 = max(x0, R.X0), min(x1, R.X1-1)
	if x0 > x1 {
		return
	}
	den := (by-cy)*(ax-cx) + (cx-bx)*(ay-cy)
	if den == 0 {
		return
	}
	// Coordenadas baricéntricas: w0 y w1 son lineales en x y en y.
	inv := 1 / den
	w0x, w0y := (by-cy)*inv, (cx-bx)*inv
	w1x, w1y := (cy-ay)*inv, (ax-cx)*inv
	W := R.W()
	dx := float64(x0) + 0.5 - cx
	for y := y0; y <= y1; y++ {
		dy := float64(y) + 0.5 - cy
		f0, f1 := w0y*dy, w1y*dy
		fila := gan[(y-R.Y0)*W+x0-R.X0:]
		fila = fila[:x1-x0+1]
		dentro := false
		for i := range fila {
			px := dx + float64(i)
			w0, w1 := w0x*px+f0, w1x*px+f1
			const eps = -1e-9
			if min(w0, w1, 1-w0-w1) < eps {
				if dentro {
					break // es convexo: a la derecha ya no hay más
				}
				continue
			}
			dentro = true
			p := &fila[i]
			for {
				v := atomic.LoadUint32(p)
				if v >= t || atomic.CompareAndSwapUint32(p, v, t) {
					break
				}
			}
		}
	}
}
