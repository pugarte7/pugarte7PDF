package render

import (
	"bytes"
	"math"
	"os"
	"runtime"
	"slices"
	"sync"
)

// Estilo de trazo.
type Estilo struct {
	Ancho     float64
	fino      float64 // lo que mide la línea de ancho 0, si no es un píxel (ver puntoapunto.go)
	Cap, Join int
	Inglete   float64
	Guiones   []float64
	Fase      float64
}

// Trazar convierte el trazado en segmentos de relleno (regla no nula) en dispositivo. Devuelve también un
// factor de tinta: cuando el patrón de guiones es mucho más fino que un píxel, se dibuja la línea continua
// con la proporción de guion como alfa. Si se da lim, no hace falta lo que quede fuera. Deja en l.mirar si el trazo puede
// pisarse, y si los guiones son muchísimos, en l.guiones cómo hacerlos.
func Trazar(t *Trazado, ctm Matriz, e Estilo, l *Lineas, lim ...IRect) float64 {
	esc := ctm.EscalaMax()
	if esc <= 0 || math.IsNaN(esc) {
		return 1
	}
	l.mirar = true
	escMin := math.Sqrt(math.Abs(ctm.Det()))
	if escMin <= 0 {
		escMin = esc
	}
	// Se aplana con tol en el espacio que da antes; la pluma es redonda ahí, y de ahí se pasa a píxeles con m.
	antes, m, tol, escPluma, hw, fino := Identidad, ctm, 0.1/esc, esc, e.Ancho/2, e.Ancho/2*escMin < 0.25
	ancho := e.Ancho
	if ancho*escMin < 1e-9 {
		// Ancho 0 (o casi): la línea más fina que se pueda dibujar, un píxel, por mucho que la matriz estire hacia un lado.
		antes, m, tol, escPluma, hw, fino = ctm, Identidad, 0.1, 1, max(e.fino, 1)/2, false
		ancho = 2 * hw / escMin
	}
	// Lo visible, con lo que puedan sobresalir remates e ingletes, en el espacio de la pluma o en el del trazado.
	asoma := hw * max(2, e.Inglete)
	inv, invertible := ctm.Inversa()
	visto := func(r IRect, enPluma bool) *Rect {
		v := Rect{float64(r.X0) - 2, float64(r.Y0) - 2, float64(r.X1) + 2, float64(r.Y1) + 2}
		if antes != Identidad {
			v = Rect{v.X0 - asoma, v.Y0 - asoma, v.X1 + asoma, v.Y1 + asoma}
			if !enPluma {
				v = v.Transformar(inv)
			}
			return &v
		}
		v = v.Transformar(inv)
		return &Rect{v.X0 - asoma, v.Y0 - asoma, v.X1 + asoma, v.Y1 + asoma}
	}
	hayVista := invertible && len(lim) > 0
	if hayVista && e.fino > 1 {
		// Por puntos, el mismo trazo se hace para cada azulejo y casi todo cae fuera. En lo demás se deja entero: si el trazo
		// se pisa a sí mismo se mira con todas sus piezas, y tiene que salir lo mismo en cada banda.
		l.ver = visto(lim[0], true)
	}
	// Por debajo de un cuarto de píxel, uniones y remates no aportan nada visible.
	var pluma paraTrazo
	if !fino {
		pluma.hw = hw
	}
	var ps []Polilinea
	tinta, total := 1.0, totalGuiones(e.Guiones)
	if total > 0 && total*esc < 1.0/16 {
		// Un patrón mucho más fino que un píxel: línea continua con menos tinta.
		tinta, total = tintaConRemates(e.Guiones, ancho, e.Cap), 0
	}
	if total > 0 {
		var ver *Rect
		if hayVista {
			ver = visto(lim[0], false)
		}
		if antes != Identidad {
			pluma.hw = 0
		} else if !fino {
			// Un guion puede acabar en cualquier sitio de una curva, y se ve si no lo hace a escuadra.
			pluma.giro = 2 * tol / hw
		}
		c := newDasher(e, total, ver)
		q := dashPen{style: e, hw: hw, scale: escPluma, to: antes, dev: m, fine: fino}
		ps = t.Aplanar(Identidad, 0.1/esc, pluma)
		vistos := 0.0
		for k := range ps {
			if p := &ps[k]; p.Cerrada {
				p.P, p.Cerrada = append(append(make([]float64, 0, len(p.P)+2), p.P...), p.P[0], p.P[1]), false
			}
			vistos += c.count(ps[k].P)
		}
		switch {
		case antes == Identidad && tapanHuecos(e, ps, hw, esc):
			seguidas := ps[:0]
			for _, p := range ps {
				if p.P = c.span(p.P); p.P != nil {
					seguidas = append(seguidas, p)
				}
			}
			ps = seguidas
		case vistos > maxDashesSeen:
			tinta, pluma.giro = tintaConRemates(e.Guiones, ancho, e.Cap), 0
			ps = t.Aplanar(antes, tol, pluma)
		case vistos > maxDashes && hayVista && l.Vacia():
			s := &dashedStroke{pen: q, dasher: c, count: vistos, see: func(r IRect) *Rect { return visto(r, false) }}
			for _, p := range ps {
				if len(p.P) >= 4 {
					s.lines, s.phases = append(s.lines, p.P), append(s.phases, c.phases(p.P))
				}
			}
			caja := t.Caja(ctm)
			d := hw*max(2, e.Inglete)*escPluma + 1
			l.MinX, l.MinY, l.MaxX, l.MaxY = caja.X0-d, caja.Y0-d, caja.X1+d, caja.Y1+d
			l.guiones = s
			return tinta
		default:
			for _, p := range ps {
				q.cut(&c, p.P, nil, l, nil)
			}
			// Los guiones de una recta no se pisan, si no se juntan los remates.
			if p := soloUno(ps); p != nil && len(p.P) == 4 && !p.Cerrada && (e.Cap == 0 || slices.Min(e.Guiones) >= 2*hw) {
				l.mirar = false
			}
			return tinta
		}
	} else {
		if hayVista && bytes.IndexByte(t.Ops, opCurva) >= 0 {
			pluma.ver = visto(lim[0], true)
		}
		if nh := runtime.NumCPU(); !sinTramos && len(t.Ops) >= 1<<17 && nh > 1 {
			trazarPorTramos(t, hw, e, antes, m, l, fino, escPluma, tol, nh, pluma)
			return tinta
		}
		ps = t.Aplanar(antes, tol, pluma)
	}
	if nh := runtime.NumCPU(); len(ps) >= 4096 && nh > 1 {
		// Muchos subtrazados: cada hilo hace los contornos de un tramo seguido y luego se juntan en el
		// mismo orden que en secuencia (el rasterizado sale idéntico).
		partes := make([]Lineas, nh)
		var wg sync.WaitGroup
		for h := 0; h < nh; h++ {
			wg.Add(1)
			go func(h int) {
				defer wg.Done()
				lh := &partes[h]
				lh.Reiniciar().ver = l.ver
				mio := ps[h*len(ps)/nh : (h+1)*len(ps)/nh]
				lh.S = slices.Grow(lh.S, segsEstimados(mio, fino))
				for _, p := range mio {
					trazarPoli(p, hw, e, m, lh, fino, escPluma)
				}
			}(h)
		}
		wg.Wait()
		total := len(l.S)
		for h := range partes {
			total += len(partes[h].S)
		}
		if total >= 4<<20 {
			// Muchísimos segmentos: no se copian, van como trozos (solo los lee el rasterizador).
			for h := range partes {
				lh := &partes[h]
				if len(lh.S) > 0 {
					l.Trozos = append(l.Trozos, lh.S)
				}
				l.MinX, l.MinY = min(l.MinX, lh.MinX), min(l.MinY, lh.MinY)
				l.MaxX, l.MaxY = max(l.MaxX, lh.MaxX), max(l.MaxY, lh.MaxY)
			}
			return tinta
		}
		l.S = slices.Grow(l.S, total-len(l.S))
		for h := range partes {
			lh := &partes[h]
			l.S = append(l.S, lh.S...)
			l.MinX, l.MinY = min(l.MinX, lh.MinX), min(l.MinY, lh.MinY)
			l.MaxX, l.MaxY = max(l.MaxX, lh.MaxX), max(l.MaxY, lh.MaxY)
		}
		return tinta
	}
	if len(ps) > 0 {
		l.S = slices.Grow(l.S, segsEstimados(ps, fino))
	}
	for _, p := range ps {
		trazarPoli(p, hw, e, m, l, fino, escPluma)
	}
	if p := soloUno(ps); p != nil {
		l.mirar = l.pisa || !sinVolver(*p, hw)
		l.una = !l.pisa
	}
	return tinta
}

// soloUno da el único subtrazado de ps que se pinta, o nil si no es uno. Tras cerrar uno queda empezado otro, de un punto, que no
// pinta nada.
func soloUno(ps []Polilinea) *Polilinea {
	var uno *Polilinea
	for i := range ps {
		if len(ps[i].P) == 2 && !ps[i].Cerrada {
			continue
		}
		if uno != nil {
			return nil
		}
		uno = &ps[i]
	}
	return uno
}

// totalGuiones es lo que mide un patrón entero, o 0 si no lo es (8.4.3.6): entonces la línea es continua.
func totalGuiones(g []float64) float64 {
	total := 0.0
	for _, v := range g {
		if v < 0 {
			return 0
		}
		total += v
	}
	return total * float64(1+len(g)%2) // con una lista impar, a la segunda vuelta los guiones son huecos
}

// maxMuesca: lo que puede hundirse, en píxeles, el borde de un trazo entre dos remates redondos para que no se vea.
const maxMuesca = 0.02

// tapanHuecos dice si los remates redondos de los guiones tapan los huecos, y entonces solo se ve una línea continua.
func tapanHuecos(e Estilo, ps []Polilinea, hw, esc float64) bool {
	if e.Cap != 1 {
		return false
	}
	for k, h := range e.Guiones {
		if (k%2 == 1 || len(e.Guiones)%2 == 1) && !(h < 2*hw && (hw-math.Sqrt(hw*hw-h*h/4))*esc < maxMuesca) {
			return false
		}
	}
	// En una esquina que cae en un hueco no hay unión.
	return e.Join == 1 || !slices.ContainsFunc(ps, func(p Polilinea) bool { return len(p.P) > 4 })
}

// sinVolver dice si un trazo que no se pisa en las esquinas tampoco puede pisarse en otro sitio, porque siempre avanza hacia el
// mismo lado, o porque se cierra y es convexo.
func sinVolver(p Polilinea, hw float64) bool {
	n := len(p.P)
	if p.Cerrada {
		return n >= 6 && convex(p.P)
	}
	if n <= 4 {
		return true
	}
	dx, dy := p.P[n-2]-p.P[0], p.P[n-1]-p.P[1]
	largo := math.Hypot(dx, dy)
	// Hacia dónde: a lo largo de x, de y o de la recta que une las puntas, que tienen que estar a más de lo que mide la pluma.
	enX, enY, enD := math.Abs(dx) > 2*hw, math.Abs(dy) > 2*hw, largo > 2*hw
	for k := 0; k+3 < n && (enX || enY || enD); k += 2 {
		ex, ey := p.P[k+2]-p.P[k], p.P[k+3]-p.P[k+1]
		enX, enY, enD = enX && ex*dx >= 0, enY && ey*dy >= 0, enD && ex*dx+ey*dy >= 0
	}
	return enX || enY || enD
}

// tintaConRemates da qué parte de la línea tapan unos guiones finísimos contando sus remates: cada uno se mete
// medio ancho en los huecos de al lado, y si el hueco es menor que el ancho puede no quedar nada de él.
func tintaConRemates(g []float64, ancho float64, remate int) float64 {
	vacio, total := 0.0, totalGuiones(g)
	n := len(g)
	if n%2 == 1 {
		n *= 2 // con una lista impar, a la segunda vuelta los guiones son huecos
	}
	for k := 1; k < n; k += 2 {
		h := g[k%len(g)]
		if h <= 0 {
			continue
		}
		tapado := min(h, ancho)
		if remate == 0 {
			tapado = 0
		} else if remate == 1 {
			// Dos semicírculos enfrentados: la media, a lo ancho, de lo que tapan del hueco.
			if u := h / ancho; u < 1 {
				tapado = ancho * (math.Asin(u) + u*math.Sqrt(1-u*u)) / 2
			} else {
				tapado = ancho * math.Pi / 4
			}
		}
		vacio += h - tapado
	}
	return max(0, min(1, 1-vacio/total))
}

// sinTramos: GOPDF_SINTRAMOS=1 traza los trazados enormes aplanándolos enteros primero (para comparar).
var sinTramos = os.Getenv("GOPDF_SINTRAMOS") != ""

// loteTramo: operadores que aplana de una vez cada hilo de trazarPorTramos (y luego, más hasta el siguiente
// moveto).
const loteTramo = 4096

// trazarPorTramos es lo que hace Trazar sin guiones con un trazado enorme, sin aplanarlo entero (cientos de
// MB de polilíneas que se leen una vez): cada hilo toma un tramo seguido de subtrazados (ver tramos), lo
// aplana por lotes de subtrazados enteros y hace los contornos de cada lote según sale, en trozos de
// segmentos que no se copian. Las polilíneas son las mismas que aplanando todo y los segmentos salen en el
// mismo orden que trazando en secuencia: el rasterizado es idéntico.
func trazarPorTramos(t *Trazado, hw float64, e Estilo, antes, ctm Matriz, l *Lineas, fino bool, esc, tol float64, nh int, pluma paraTrazo) {
	cortes, usa := t.tramos(nh)
	nt := len(cortes) - 1
	partes := make([]Lineas, nt)
	trozos := make([][][]float64, nt)
	var wg sync.WaitGroup
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			ops, P := t.Ops[cortes[c]:cortes[c+1]], t.P[usa[c]:usa[c+1]]
			lh := &partes[c]
			lh.Reiniciar()
			var out []Polilinea
			var buf []float64
			for a, pa := 0, 0; a < len(ops); {
				b := min(a+loteTramo, len(ops))
				for b < len(ops) && ops[b] != opMover {
					b++
				}
				pb := pa + numerosOps(ops[a:b])
				out, buf = t.aplanarOps(ops[a:b], P[pa:pb], antes, tol, out[:0], buf[:0], pluma)
				// Un trozo nuevo si lo que se espera no cabe en el actual (si aun así crece, da igual).
				if est := segsEstimados(out, fino); cap(lh.S)-len(lh.S) < est {
					if len(lh.S) > 0 {
						trozos[c] = append(trozos[c], lh.S)
					}
					lh.S = make([]float64, 0, max(est, 1<<20))
				}
				for _, p := range out {
					trazarPoli(p, hw, e, ctm, lh, fino, esc)
				}
				a, pa = b, pb
			}
			if len(lh.S) > 0 {
				trozos[c] = append(trozos[c], lh.S)
			}
		}(c)
	}
	wg.Wait()
	// Como al juntar las partes en Trazar: muchos segmentos van como trozos; si no, seguidos en l.S.
	total := len(l.S)
	for _, tc := range trozos {
		for _, s := range tc {
			total += len(s)
		}
	}
	muchos := total >= 4<<20
	if !muchos {
		l.S = slices.Grow(l.S, total-len(l.S))
	}
	for c := range partes {
		lh := &partes[c]
		for _, s := range trozos[c] {
			if muchos {
				l.Trozos = append(l.Trozos, s)
			} else {
				l.S = append(l.S, s...)
			}
		}
		l.MinX, l.MinY = min(l.MinX, lh.MinX), min(l.MinY, lh.MinY)
		l.MaxX, l.MaxY = max(l.MaxX, lh.MaxX), max(l.MaxY, lh.MaxY)
	}
}

// tramosDirectos: en cuántas partes se reparte un trazo de trazarDirecto. Fijo, para que las sumas salgan igual con
// cualquier número de núcleos.
const tramosDirectos = 16

// Un trazo enorme se guarda entero, para mirar dónde se pisa, si no tiene más operadores que estos ni cruzan más filas de píxeles.
const (
	maxOpsTrazo   = 1 << 20
	maxFilasTrazo = 1 << 23
)

// cabe dice si los contornos de un trazo y lo que hace falta para mirar dónde se pisan caben en una memoria razonable.
func (t *Trazado) cabe(m Matriz) bool {
	filas, i, y, ini := 0.0, 0, 0.0, 0.0
	for _, op := range t.Ops {
		n := 1
		switch op {
		case opCurva:
			n = 3
		case opCerrar:
			filas, y, n = filas+math.Abs(ini-y), ini, 0
		}
		for ; n > 0; n-- {
			v := t.P[i]*m[1] + t.P[i+1]*m[3]
			if op == opMover {
				ini = v
			} else {
				filas += math.Abs(v - y)
			}
			y, i = v, i+2
		}
	}
	return len(t.Ops) <= maxOpsTrazo && filas <= maxFilasTrazo
}

// trazarDirecto hace el contorno y la cobertura de un trazado enorme (dentro de r) sin guardar sus segmentos, que
// pueden ser cientos de MB: cada tramo acumula las áreas según hace los contornos, y al final se suman los tramos, sin mirar dónde se
// pisan. Falso si el trazo no es de los que lo aprovechan, y entonces no ha hecho nada.
func trazarDirecto(t *Trazado, ctm Matriz, e Estilo, r IRect) (*Cobertura, bool) {
	esc, escMin := ctm.EscalaMax(), math.Sqrt(math.Abs(ctm.Det()))
	w, h := r.W(), r.H()
	if len(e.Guiones) > 0 || len(t.Ops) < 1<<19 || runtime.NumCPU() == 1 || r.Vacio() || (w+2)*h > len(t.Ops)*4 ||
		!(escMin > 0) || math.IsInf(esc, 0) || e.Ancho*escMin < 1e-9 {
		return nil, false
	}
	hw, tol := e.Ancho/2, 0.1/esc
	fino := hw*escMin < 0.25
	var pluma paraTrazo
	if !fino {
		pluma.hw = hw
	}
	cortes, usa := t.tramos(tramosDirectos)
	nt := len(cortes) - 1
	accs, rngs := make([][]float32, nt), make([][]int32, nt)
	var wg sync.WaitGroup
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			ops, P := t.Ops[cortes[c]:cortes[c+1]], t.P[usa[c]:usa[c+1]]
			acc, rng := pedirAcc((w+2)*h), rangosVacios(h)
			accs[c], rngs[c] = acc, rng
			lh := NuevasLineas()
			lh.directa = &areasDirectas{acc: acc, rng: rng, ox: r.X0, oy: r.Y0, w: w, h: h}
			var out []Polilinea
			var buf []float64
			for a, pa := 0, 0; a < len(ops); {
				b := min(a+loteTramo/4, len(ops))
				for b < len(ops) && ops[b] != opMover {
					b++
				}
				pb := pa + numerosOps(ops[a:b])
				out, buf = t.aplanarOps(ops[a:b], P[pa:pb], Identidad, tol, out[:0], buf[:0], pluma)
				for k := 0; k < len(out); k += 256 {
					lh.S = lh.S[:0]
					for _, p := range out[k:min(k+256, len(out))] {
						trazarPoli(p, hw, e, ctm, lh, fino, esc)
					}
					acumular(lh.S, acc, rng, float64(r.X0), float64(r.Y0), w, h, 0, h)
				}
				a, pa = b, pb
			}
		}(c)
	}
	wg.Wait()
	cov := &Cobertura{R: r, A: pedirCov(w * h), Fil: rngs[0]}
	st := w + 2
	paralelo(0, h, w*h*nt, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			q := rngs[0][2*y : 2*y+2]
			d := accs[0][y*st : y*st+st]
			for c := 1; c < nt; c++ {
				x0, x1 := rngs[c][2*y], rngs[c][2*y+1]
				if x0 > x1 {
					continue
				}
				x1 = min(x1+1, int32(st-1))
				f := accs[c][y*st+int(x0) : y*st+int(x1)+1]
				o := d[x0:][:len(f)]
				for i, v := range f {
					o[i] += v
				}
				q[0], q[1] = min(q[0], x0), max(q[1], rngs[c][2*y+1])
			}
		}
		integrar(accs[0], rngs[0], cov.A, w, h, ya, yb, modoNoNulo)
	})
	for c := range accs {
		devolverAcc(accs[c], rngs[c], w)
	}
	return cov, true
}

// segsEstimados: floats de segmentos que dejan los contornos de ps (dos bordes por tramo, y lo que añaden las uniones), para
// reservar de una vez en vez de crecer copiando (la memoria que no se llega a tocar no cuesta nada).
func segsEstimados(ps []Polilinea, fino bool) int {
	n := 0
	for _, p := range ps {
		n += len(p.P) / 2
	}
	if fino {
		return 10*n + 64
	}
	return 16*n + 64
}

// tramoVisible da entre qué posiciones (0 a 1) del segmento está dentro de r; si no lo toca, da 1, 1.
func tramoVisible(x0, y0, x1, y1 float64, r *Rect) (float64, float64) {
	a, b := 0.0, 1.0
	for _, e := range [2][4]float64{{x0, x1 - x0, r.X0, r.X1}, {y0, y1 - y0, r.Y0, r.Y1}} {
		if e[1] == 0 {
			if e[0] < e[2] || e[0] > e[3] {
				return 1, 1
			}
			continue
		}
		p, q := (e[2]-e[0])/e[1], (e[3]-e[0])/e[1]
		a, b = max(a, min(p, q)), min(b, max(p, q))
	}
	if !(a < b) {
		return 1, 1
	}
	return a, b
}

// poligono añade un polígono (espacio de usuario) transformado, siempre con la misma orientación.
func poligono(l *Lineas, m Matriz, p []float64) {
	n := len(p) / 2
	if n < 3 {
		return
	}
	area := 0.0
	for k := 0; k < n; k++ {
		j := (k + 1) % n
		area += p[2*k]*p[2*j+1] - p[2*j]*p[2*k+1]
	}
	if m.Det() < 0 {
		area = -area
	}
	// Los vértices se transforman según se usan (sin arrays en la pila, que habría que poner a cero en
	// cada llamada; da lo mismo: la misma cuenta para cada vértice).
	if area >= 0 {
		x0, y0 := m.Aplicar(p[0], p[1])
		xa, ya := x0, y0
		for k := 0; k < n; k++ {
			xb, yb := x0, y0
			if k+1 < n {
				xb, yb = m.Aplicar(p[2*k+2], p[2*k+3])
			}
			l.Add(xa, ya, xb, yb)
			xa, ya = xb, yb
		}
	} else {
		xl, yl := m.Aplicar(p[2*n-2], p[2*n-1])
		xa, ya := xl, yl
		for k := n - 1; k >= 0; k-- {
			xb, yb := xl, yl
			if k > 0 {
				xb, yb = m.Aplicar(p[2*k-2], p[2*k-1])
			}
			l.Add(xa, ya, xb, yb)
			xa, ya = xb, yb
		}
	}
}

// maxLados: lados de un círculo, como mucho. Llega para que uno de 700 píxeles de radio se separe del de verdad menos de
// una décima de píxel.
const maxLados = 240

// ladosCirculo: en cuántos lados se parte un círculo de radio rd píxeles. Como el polígono tiene su misma área (ver
// fueraDelArco), se separa de él rd·(2π/n)²/12 como mucho: 0,025 píxeles.
func ladosCirculo(rd float64) int {
	return int(max(8, min(maxLados, math.Ceil(11.5*math.Sqrt(rd)))))
}

// fueraDelArco da por cuánto se multiplica el radio en los vértices de en medio de un arco partido en n cuerdas de ángulo ang, para
// que el área sea la del arco: con todos en él, el trazo saldría más flaco. Los de los extremos se quedan en su sitio.
func fueraDelArco(n, ang float64) float64 {
	k := ang / math.Sin(ang)
	if n < 3 {
		return k
	}
	return (math.Sqrt(1+n*(n-2)*k) - 1) / (n - 2)
}

func circulo(l *Lineas, m Matriz, cx, cy, r, esc float64) {
	n := ladosCirculo(r * esc)
	ang := 2 * math.Pi / float64(n)
	r *= math.Sqrt(ang / math.Sin(ang)) // su misma área
	if l.tmp == nil {
		l.tmp = new([2*maxLados + 8]float64)
	}
	p := l.tmp
	for k := 0; k < n; k++ {
		a := 2 * math.Pi * float64(k) / float64(n)
		p[2*k] = cx + r*math.Cos(a)
		p[2*k+1] = cy + r*math.Sin(a)
	}
	poligono(l, m, p[:2*n])
}

// porcion pinta la parte de un círculo que hay al girar de (ax, ay) a (bx, by), vistos desde su centro, por el lado que
// diga signo. Es una unión redonda (tabla 55): el círculo entero asomaría por detrás si el trazo empieza o acaba junto
// a la esquina.
func porcion(l *Lineas, m Matriz, cx, cy, ax, ay, bx, by, signo, r, esc float64) {
	giro := math.Atan2(math.Abs(ax*by-ay*bx), ax*bx+ay*by)
	n := int(math.Ceil(giro / (2 * math.Pi) * float64(ladosCirculo(r*esc))))
	if l.tmp == nil {
		l.tmp = new([2*maxLados + 8]float64)
	}
	p := append(l.tmp[:0], cx, cy, cx+ax, cy+ay)
	if n > 1 {
		ang := giro / float64(n)
		f := fueraDelArco(float64(n), ang)
		sen, cos := math.Sincos(signo * ang)
		for x, y := ax*f, ay*f; n > 1; n-- {
			x, y = x*cos-y*sen, x*sen+y*cos
			p = append(p, cx+x, cy+y)
		}
	}
	poligono(l, m, append(p, cx+bx, cy+by))
}

// radioPunto: radio (en píxeles) a partir del cual el punto de un trazo de longitud cero es un círculo de
// verdad; por debajo basta un octógono con su misma área.
const radioPunto = 1.0

// puntoDeTrazo añade a q el polígono que pinta un trazo de longitud cero en (x, y) con ese remate: nada si no
// es redondo, o si es un círculo de radio en píxeles rd >= radioPunto.
func puntoDeTrazo(q []float64, x, y, hw, rd float64, remate int) []float64 {
	if remate == 1 && rd < radioPunto {
		// Octógono regular de área pi·hw²: circunradio hw·sqrt(pi / (2·sqrt 2)) y sus proyecciones a 22,5°.
		const r = 1.0539263 // sqrt(pi/(2*sqrt(2)))
		a, b := hw*r*0.92387953, hw*r*0.38268343
		return append(q, x+a, y-b, x+a, y+b, x+b, y+a, x-b, y+a, x-a, y+b, x-a, y-b, x-b, y-a, x+b, y-a)
	}
	return q
}

// fuera dice si de una pieza del trazo que va de (x0, y0) a (x1, y1) no se ve nada.
func (l *Lineas) fuera(x0, y0, x1, y1 float64) bool {
	v := l.ver
	return v != nil && (max(x0, x1) < v.X0 || min(x0, x1) > v.X1 || max(y0, y1) < v.Y0 || min(y0, y1) > v.Y1)
}

// bordesTrazo hace el contorno de un trazo con sus dos bordes a la vez, el a hacia delante y el b hacia atrás, así que
// juntos rodean la tinta siempre en el mismo sentido (el de poligono). En una esquina, los bordes de los dos tramos se
// cortan por dentro y se unen por fuera: el contorno solo se pisa donde el tramo es más corto que lo que habría que
// cortarle, o donde el trazo vuelve sobre sí mismo.
type bordesTrazo struct {
	l       *Lineas
	m       Matriz
	hw, esc float64
	lado    float64 // 1 si el borde a queda a la izquierda de la marcha en el espacio del trazado, -1 si a la derecha
	abierto bool
	ax, ay  float64 // por dónde va cada borde, en píxeles
	bx, by  float64
	ini     [4]float64 // y dónde empezaron el a y el b
}

func (c *bordesTrazo) va(x, y float64) {
	x, y = c.m.Aplicar(x, y)
	c.l.Add(c.ax, c.ay, x, y)
	c.ax, c.ay = x, y
}

func (c *bordesTrazo) vuelve(x, y float64) {
	x, y = c.m.Aplicar(x, y)
	c.l.Add(x, y, c.bx, c.by)
	c.bx, c.by = x, y
}

// lleva el borde a, o el b, a un punto.
func (c *bordesTrazo) lleva(a bool, x, y float64) {
	if a {
		c.va(x, y)
	} else {
		c.vuelve(x, y)
	}
}

// hasta lleva los dos bordes a los puntos que se dan. Si no hay contorno empezado, lo empieza ahí.
func (c *bordesTrazo) hasta(ax, ay, bx, by float64) {
	if c.abierto {
		c.va(ax, ay)
		c.vuelve(bx, by)
		return
	}
	c.abierto = true
	c.ax, c.ay = c.m.Aplicar(ax, ay)
	c.bx, c.by = c.m.Aplicar(bx, by)
	c.ini = [4]float64{c.ax, c.ay, c.bx, c.by}
}

// extremo empieza (con la dirección d dada al revés) o acaba el contorno en la punta (x, y) del trazo, con su remate.
func (c *bordesTrazo) extremo(x, y, dx, dy float64, remate int, fino bool) {
	empieza := !c.abierto
	nx, ny := -dy*c.hw*c.lado, dx*c.hw*c.lado
	if empieza {
		nx, ny = -nx, -ny // d apunta hacia fuera
	}
	if ext := c.hw; remate == 2 || remate == 1 && fino {
		if remate == 1 {
			ext *= math.Pi / 4 // tan fino, del semicírculo solo cuenta su área: un rectángulo que mide lo mismo
		}
		x, y = x+dx*ext, y+dy*ext
	}
	c.hasta(x+nx, y+ny, x-nx, y-ny)
	// Del final de a al de b, o del principio de b al de a: siempre hacia el mismo lado, pasando por fuera.
	px, py, fx, fy := c.ax, c.ay, c.bx, c.by
	if empieza {
		px, py, fx, fy = fx, fy, px, py
		nx, ny = -nx, -ny
	}
	if remate == 1 && !fino {
		n := (ladosCirculo(c.hw*c.esc) + 1) / 2
		ang := math.Pi / float64(n)
		f := fueraDelArco(float64(n), ang)
		nx, ny = nx*f, ny*f
		sen, cos := math.Sincos(-c.lado * ang)
		for ; n > 1; n-- {
			nx, ny = nx*cos-ny*sen, nx*sen+ny*cos
			qx, qy := c.m.Aplicar(x+nx, y+ny)
			c.l.Add(px, py, qx, qy)
			px, py = qx, qy
		}
	}
	c.l.Add(px, py, fx, fy)
}

// maxPico: lo que puede asomar, en píxeles, el corte de los dos bordes de fuera cuando la unión no es en inglete.
const maxPico = 0.05

// esquina une en (x, y) un tramo con el siguiente. En medio de una curva no hay esquina: la pluma gira sobre el punto y barre los dos
// lados. En una racha de giros seguidos, dentro lleva el borde interior ya recortado (ver innerborder.go).
func (c *bordesTrazo) esquina(x, y float64, t0, t1 *strokeSide, e *Estilo, curva, racha bool, dentro []float64) {
	d0x, d0y, l0, d1x, d1y, l1 := t0.dx, t0.dy, t0.ln, t1.dx, t1.dy, t1.ln
	cruz, punto := d0x*d1y-d0y*d1x, d0x*d1x+d0y*d1y
	if math.Abs(cruz) < 1e-12 && punto > 0 {
		if !c.abierto {
			nx, ny := -d0y*c.hw*c.lado, d0x*c.hw*c.lado
			c.hasta(x+nx, y+ny, x-nx, y-ny)
		}
		return
	}
	// 1/cos(theta/2)² = 2/k, con theta lo que gira. Los bordes se cortan a hw/cos(theta/2) de la esquina, y a cada tramo le
	// quitan hw·tan(theta/2) por dentro.
	k := 1 + punto
	corta := k > 1e-9 && c.hw*math.Abs(cruz) <= k*min(l0, l1)/2
	pico := punto > 0 && (1-punto)*c.hw*c.esc <= 4*maxPico || !curva && e.Join == 0 && k > 1e-9 && e.Inglete*e.Inglete*k >= 2
	mx, my := 0.0, 0.0
	if corta || pico {
		f := c.hw * c.lado / k
		mx, my = -(d0y+d1y)*f, (d0x+d1x)*f
	}
	if corta && pico && !racha {
		c.hasta(x+mx, y+my, x-mx, y-my)
		return
	}
	n0x, n0y, n1x, n1y := -d0y*c.hw*c.lado, d0x*c.hw*c.lado, -d1y*c.hw*c.lado, d1x*c.hw*c.lado
	dentroA := cruz*c.lado > 0
	ax, ay, bx, by := x+n0x, y+n0y, x-n0x, y-n0y
	if dentroA && corta || !dentroA && pico {
		ax, ay = x+mx, y+my
	}
	if dentroA && pico || !dentroA && corta {
		bx, by = x-mx, y-my
	}
	if !racha {
		c.hasta(ax, ay, bx, by)
	} else {
		for ; len(dentro) > 0; dentro = dentro[2:] {
			c.lleva(dentroA, dentro[0], dentro[1])
		}
		if dentroA {
			c.vuelve(bx, by)
		} else {
			c.va(ax, ay)
		}
	}
	giro := -c.lado
	if dentroA {
		// El lado de fuera es el b, donde las normales van al revés.
		giro = c.lado
		n0x, n0y, n1x, n1y = -n0x, -n0y, -n1x, -n1y
	}
	if !corta && !racha {
		// Los dos tramos enteros, que se pisan: el borde pasa por la esquina.
		c.l.pisa = true
		c.lleva(dentroA, x, y)
		c.lleva(dentroA, x-n1x, y-n1y)
		if curva {
			porcion(c.l, c.m, x, y, -n0x, -n0y, -n1x, -n1y, giro, c.hw, c.esc)
		}
	}
	if !pico {
		if curva || e.Join == 1 {
			ang := math.Atan2(math.Abs(cruz), punto)
			if n := math.Ceil(ang / (2 * math.Pi) * float64(ladosCirculo(c.hw*c.esc))); n > 1 {
				f := fueraDelArco(n, ang/n)
				sen, cos := math.Sincos(giro * ang / n)
				for px, py := n0x*f, n0y*f; n > 1; n-- {
					px, py = px*cos-py*sen, px*sen+py*cos
					c.lleva(!dentroA, x+px, y+py)
				}
			}
		}
		c.lleva(!dentroA, x+n1x, y+n1y)
	}
}

// cierra une los bordes con donde empezó el contorno de la primera esquina: el de ahora puede ser otro, si en medio hay tramos que no se ven.
func (c *bordesTrazo) cierra(ini [4]float64) {
	c.l.Add(c.ax, c.ay, ini[0], ini[1])
	c.l.Add(ini[2], ini[3], c.bx, c.by)
	c.abierto = false
}

// tramoTrazo da la dirección y el largo del tramo que sale del punto k de pts.
func tramoTrazo(pts []float64, k int) (dx, dy, ln float64) {
	j := 2*k + 2
	if j == len(pts) {
		j = 0
	}
	dx, dy = pts[j]-pts[2*k], pts[j+1]-pts[2*k+1]
	if ln = math.Sqrt(dx*dx + dy*dy); !(ln > 1e-150 && ln < 1e150) {
		ln = math.Hypot(dx, dy)
	}
	return dx / ln, dy / ln, ln
}

func trazarPoli(p Polilinea, hw float64, e Estilo, m Matriz, l *Lineas, fino bool, esc float64) {
	pts := p.P
	if fino && len(pts) == 4 && !p.Cerrada && e.Cap == 0 && l.directa != nil {
		// Lo más corriente en un dibujo: un segmento suelto. Sin copiar nada.
		dx, dy := pts[2]-pts[0], pts[3]-pts[1]
		if ln := math.Hypot(dx, dy); ln > 0 && l.directa.segmento(m, pts[0], pts[1], pts[2], pts[3], -dy/ln*hw, dx/ln*hw, 2*hw*esc) {
			return
		}
	}
	// Quita puntos repetidos (en memoria de l, que se reutiliza: solo se usa aquí). El último bit de x no cuenta (ver enCurva).
	limpio := l.limpio[:0]
	for i := 0; i+1 < len(pts); i += 2 {
		if n := len(limpio); n >= 2 && math.Float64bits(limpio[n-2])|1 == math.Float64bits(pts[i])|1 && limpio[n-1] == pts[i+1] {
			continue
		}
		limpio = append(limpio, pts[i], pts[i+1])
	}
	l.limpio = limpio
	pts = limpio
	cerrada := p.Cerrada
	if cerrada && len(pts) >= 4 {
		n := len(pts)
		if math.Float64bits(pts[n-2])|1 == math.Float64bits(pts[0])|1 && pts[n-1] == pts[1] {
			pts = pts[:n-2]
		}
	}
	n := len(pts) / 2
	if n == 1 {
		// Un subtrazado de longitud cero (8.5.3.2) solo pinta con remates redondos, y es un círculo: los
		// cuadrados no tendrían orientación. Un moveto suelto no pinta nada, con ningún remate.
		if len(p.P) == 2 && !p.Cerrada {
			return
		}
		var q [16]float64
		poligono(l, m, puntoDeTrazo(q[:0], pts[0], pts[1], hw, hw*esc, e.Cap))
		if e.Cap == 1 && hw*esc >= radioPunto {
			circulo(l, m, pts[0], pts[1], hw, esc)
		}
		return
	}
	segs := n - 1
	if cerrada {
		segs = n
	}
	c := bordesTrazo{l: l, m: m, hw: hw, esc: esc, lado: -1}
	if m.Det() < 0 {
		c.lado = 1
	}
	if l.directa != nil && fino {
		// Suelto cada tramo, sin uniones: casi todos se suman sin contorno.
		for k := range segs {
			dx, dy, ln := tramoTrazo(pts, k)
			ax, ay := pts[2*k], pts[2*k+1]
			bx, by := ax+dx*ln, ay+dy*ln
			ini, fin := e.Cap, e.Cap
			if cerrada || k > 0 {
				ini = 0
			}
			if cerrada || k < segs-1 {
				fin = 0
			}
			if ini == 0 && fin == 0 && l.directa.segmento(m, ax, ay, bx, by, -dy*hw, dx*hw, 2*hw*esc) {
				continue
			}
			c.extremo(ax, ay, -dx, -dy, ini, true)
			c.extremo(bx, by, dx, dy, fin, true)
			c.abierto = false
		}
		return
	}
	// Un tramo que no se ve no se hace: el contorno acaba recto antes y empieza otro después.
	ve := func(k int) bool {
		j := (k + 1) % n
		return l.ver == nil || !l.fuera(pts[2*k], pts[2*k+1], pts[2*j], pts[2*j+1])
	}
	// Los guiones y los trazos finos pueden ir por tramos sueltos. En ellos, y en los contornos
	// que se cortan por visibilidad, conservamos las mismas uniones con y sin ventana.
	var lados []strokeSide
	var rachas []innerRun
	if cerrada && !fino && len(e.Guiones) == 0 && l.ver == nil && segs >= 3 && segs <= maxSides {
		lados = c.sides(pts, segs)
		rachas = c.innerRuns(pts, lados)
	}
	lado := func(k int) strokeSide {
		if lados != nil {
			return lados[k]
		}
		dx, dy, ln := tramoTrazo(pts, k)
		return strokeSide{dx, dy, ln}
	}
	actual := lado(0)
	ve0 := ve(0)
	junta := cerrada && ve0 && ve(segs-1)
	if junta {
		ultimo := lado(segs - 1)
		c.esquina(pts[0], pts[1], &ultimo, &actual, &e, enCurva(pts[0]), false, nil)
	}
	ini := c.ini
	for k := range segs {
		x1, y1 := pts[0], pts[1]
		if k+1 < n {
			x1, y1 = pts[2*k+2], pts[2*k+3]
		}
		if ve0 && !c.abierto {
			remate := 0
			if k == 0 && !cerrada {
				remate = e.Cap
			}
			c.extremo(pts[2*k], pts[2*k+1], -actual.dx, -actual.dy, remate, fino)
		}
		if k == segs-1 {
			switch {
			case junta:
				c.cierra(ini)
			case ve0 && cerrada:
				c.extremo(x1, y1, actual.dx, actual.dy, 0, fino)
			case ve0:
				c.extremo(x1, y1, actual.dx, actual.dy, e.Cap, fino)
			}
			break
		}
		siguiente := lado(k + 1)
		ve1 := ve(k + 1)
		if ve0 && ve1 {
			for len(rachas) > 0 && rachas[0].hi < k {
				rachas = rachas[1:]
			}
			var dentro []float64
			racha := len(rachas) > 0 && rachas[0].lo <= k
			if racha && rachas[0].lo == k {
				dentro = l.inner[rachas[0].from:rachas[0].to]
			}
			c.esquina(x1, y1, &actual, &siguiente, &e, enCurva(x1), racha, dentro)
		} else if ve0 {
			c.extremo(x1, y1, actual.dx, actual.dy, 0, fino)
			c.abierto = false
		}
		actual, ve0 = siguiente, ve1
	}
}
