package render

import (
	"math"
	"slices"
	"sort"
)

// Recortes como intervalos exactos en x por subfila (SUB subfilas por píxel). Intersecar dos recortes
// cuesta lo que sus filas, no lo que su área, así que se pueden encadenar cientos de miles de recortes.
//
// Pinturas opacas aplazadas: un relleno opaco que cubre todo el recorte se apunta sin pintarlo. Si el
// recorte se estrecha y después llega otro relleno igual, solo hace falta pintar el anillo que queda fuera
// del recorte nuevo con el color anterior. Los anillos se acumulan por área (cada trozo del píxel con su
// color), que es el filtrado de caja exacto de la escena, y se componen de una vez al final.

const SUB = 4

type tramos struct {
	sy0, sy1 int       // subfilas [sy0, sy1)
	ini      []int32   // len (sy1-sy0)+1: inicio de cada fila en iv
	iv       []float64 // pares x0, x1 ordenados y disjuntos
	paso     *pasoTramos
	edges    *edgeRows // nil: todas las subfilas cuentan lo mismo (ver edgerows.go)
}

// pasoTramos: las listas de paso de tramosDeTrazado. Van con los tramos que prestan su memoria: una página con cien mil
// recortes pedía si no cuatro listas nuevas por cada uno en cada franja.
type pasoTramos struct {
	cuenta, pos []int32
	cruces      crucesPorX
}

// capacidad: los elementos que caben en las listas de t.
func (t *tramos) capacidad() int {
	if t == nil {
		return 0
	}
	n := max(cap(t.ini), cap(t.iv))
	if t.paso != nil {
		n = max(n, cap(t.paso.cruces.x))
	}
	return n
}

func (t *tramos) fila(sy int) []float64 {
	if sy < t.sy0 || sy >= t.sy1 {
		return nil
	}
	k := sy - t.sy0
	return t.iv[t.ini[k]:t.ini[k+1]]
}

func (t *tramos) caja() IRect {
	x0, x1 := math.Inf(1), math.Inf(-1)
	y0, y1 := 0, 0
	hay := false
	for sy := t.sy0; sy < t.sy1; sy++ {
		f := t.fila(sy)
		if len(f) == 0 {
			continue
		}
		if !hay {
			y0, hay = sy, true
		}
		y1 = sy + 1
		x0 = min(x0, f[0])
		x1 = max(x1, f[len(f)-1])
	}
	if !hay {
		return IRect{}
	}
	return IRect{int(math.Floor(x0)), divAbajo(y0, SUB), int(math.Ceil(x1)), divAbajo(y1+SUB-1, SUB)}
}

// rectBase es tramosRect para leerlo y nada más: vale hasta la próxima llamada. Una página con cientos de recortes los
// interseca casi todos con el mismo rectángulo, el suyo.
func (it *Interprete) rectBase(r IRect) *tramos {
	if it.trBase == nil || it.rBase != r {
		it.trBase, it.rBase = tramosRect(r, it.trBase), r
	}
	return it.trBase
}

// tramosRect da los intervalos de un rectángulo; dst, si no es nil, presta su memoria.
func tramosRect(r IRect, dst *tramos) *tramos {
	n := (r.Y1 - r.Y0) * SUB
	if n <= 0 || r.W() <= 0 {
		return &tramos{ini: []int32{0}}
	}
	if dst == nil {
		dst = &tramos{}
	}
	t := dst
	t.edges = nil
	t.sy0, t.sy1 = r.Y0*SUB, r.Y1*SUB
	t.ini = slices.Grow(t.ini[:0], n+1)[:n+1]
	t.ini[0] = 0
	t.iv = slices.Grow(t.iv[:0], 2*n)
	for k := 0; k < n; k++ {
		t.iv = append(t.iv, float64(r.X0), float64(r.X1))
		t.ini[k+1] = int32(len(t.iv))
	}
	return t
}

// tramosDeTrazado calcula los intervalos de un trazado ya aplanado (en píxeles) dentro de lim.
// Solo se calculan las subfilas [syLo, syHi); dst, si no es nil, presta su memoria.
func tramosDeTrazado(ps []Polilinea, lim IRect, parImpar bool, syLo, syHi int, dst *tramos) *tramos {
	miny, maxy := math.Inf(1), math.Inf(-1)
	for _, p := range ps {
		for k := 1; k < len(p.P); k += 2 {
			miny = min(miny, p.P[k])
			maxy = max(maxy, p.P[k])
		}
	}
	sy0 := max(int(math.Ceil(miny*SUB-0.5)), lim.Y0*SUB, syLo)
	sy1 := min(int(math.Ceil(maxy*SUB-0.5)), lim.Y1*SUB, syHi)
	t := dst
	if t == nil {
		t = &tramos{}
	}
	t.edges = nil
	t.sy0, t.sy1 = sy0, max(sy0, sy1)
	n := t.sy1 - t.sy0
	if cap(t.ini) >= n+1 {
		t.ini = t.ini[:n+1]
		t.ini[0] = 0
	} else {
		t.ini = make([]int32, n+1)
	}
	t.iv = t.iv[:0]
	if n == 0 {
		return t
	}
	if len(ps) == 1 && tramosMonotono(ps[0].P, t, lim) {
		return t
	}
	// Cruces por fila (CSR): primero contar, luego rellenar.
	e := t.paso
	if e == nil {
		e = &pasoTramos{}
		if dst != nil {
			t.paso = e
		}
	}
	cuenta := aCeros(&e.cuenta, n+1)
	recorrer := func(f func(sy int, x float64, dir int8)) {
		for _, p := range ps {
			m := len(p.P) / 2
			if m < 2 {
				continue
			}
			for k := 0; k < m; k++ {
				j := (k + 1) % m
				x0, y0, x1, y1 := p.P[2*k], p.P[2*k+1], p.P[2*j], p.P[2*j+1]
				var dir int8 = 1
				if y0 > y1 {
					x0, y0, x1, y1 = x1, y1, x0, y0
					dir = -1
				}
				a := max(int(math.Ceil(y0*SUB-0.5)), sy0)
				b := min(int(math.Ceil(y1*SUB-0.5)), t.sy1)
				if a >= b {
					continue
				}
				dxdy := (x1 - x0) / (y1 - y0)
				for sy := a; sy < b; sy++ {
					yc := (float64(sy) + 0.5) / SUB
					f(sy, x0+(yc-y0)*dxdy, dir)
				}
			}
		}
	}
	// Cuántos por fila: cada arista suma uno a un intervalo de ellas. Se apunta dónde empieza y dónde acaba.
	total := 0
	for _, p := range ps {
		m := len(p.P) / 2
		for k := 0; k < m && m > 1; k++ {
			j := (k + 1) % m
			y0, y1 := p.P[2*k+1], p.P[2*j+1]
			if y0 > y1 {
				y0, y1 = y1, y0
			}
			a, b := max(int(math.Ceil(y0*SUB-0.5)), sy0), min(int(math.Ceil(y1*SUB-0.5)), t.sy1)
			if a < b {
				cuenta[a-sy0+1]++
				if b < t.sy1 {
					cuenta[b-sy0+1]--
				}
				total += b - a
			}
		}
	}
	if total > maxCruces {
		t.tramosPorCeldas(ps, lim, parImpar)
		return t
	}
	for k := 2; k <= n; k++ {
		cuenta[k] += cuenta[k-1]
	}
	for k := 1; k <= n; k++ {
		cuenta[k] += cuenta[k-1]
	}
	// Se llenan enteras: no hace falta ponerlas a cero.
	xs := slices.Grow(e.cruces.x[:0], int(cuenta[n]))[:cuenta[n]]
	ds := slices.Grow(e.cruces.d[:0], int(cuenta[n]))[:cuenta[n]]
	pos := append(e.pos[:0], cuenta[:n]...)
	e.cruces.x, e.cruces.d, e.pos = xs, ds, pos
	recorrer(func(sy int, x float64, dir int8) {
		k := sy - sy0
		xs[pos[k]] = x
		ds[pos[k]] = dir
		pos[k]++
	})
	lx0, lx1 := float64(lim.X0), float64(lim.X1)
	for k := 0; k < n; k++ {
		a, b := cuenta[k], cuenta[k+1]
		fx, fd := xs[a:b], ds[a:b]
		if len(fx) == 2 {
			if fx[0] > fx[1] {
				fx[0], fx[1] = fx[1], fx[0]
			}
		} else if len(fx) > 2 {
			ordenarCruces(fx, fd)
		}
		w := 0
		for i := 0; i < len(fx); i++ {
			antes := w
			if parImpar {
				w ^= 1
			} else {
				w += int(fd[i])
			}
			if antes == 0 && w != 0 {
				t.iv = append(t.iv, fx[i])
			} else if antes != 0 && w == 0 {
				t.iv = append(t.iv, fx[i])
				// Recortar al límite y descartar vacíos.
				m := len(t.iv)
				x0, x1 := max(t.iv[m-2], lx0), min(t.iv[m-1], lx1)
				if x1 <= x0 {
					t.iv = t.iv[:m-2]
				} else {
					t.iv[m-2], t.iv[m-1] = x0, x1
				}
			}
		}
		if len(t.iv)%2 == 1 {
			t.iv = t.iv[:len(t.iv)-1]
		}
		t.ini[k+1] = int32(len(t.iv))
	}
	return t
}

const (
	maxCruces   = 1 << 27 // los de un trazado que se guardan y se ordenan (nueve octetos cada uno)
	celdasCruce = 8       // por píxel, en tramosPorCeldas
	filasPorVez = 32
)

// tramosPorCeldas es tramosDeTrazado para millones de aristas que cruzan la página entera: dan miles de millones de cruces, que
// ni caben ni da tiempo a ordenar. Se cuentan en celdas de un octavo de píxel, y los intervalos van de celda en celda.
func (t *tramos) tramosPorCeldas(ps []Polilinea, lim IRect, parImpar bool) {
	sy0, n, ancho := t.sy0, t.sy1-t.sy0, lim.W()*celdasCruce
	filas := make([][]float64, n)
	paralelo(0, (n+filasPorVez-1)/filasPorVez, math.MaxInt/2, func(ga, gb int) {
		celdas := make([]int32, filasPorVez*(ancho+1))
		for g := ga; g < gb; g++ {
			ya, yb := sy0+g*filasPorVez, min(sy0+(g+1)*filasPorVez, t.sy1)
			clear(celdas)
			for _, p := range ps {
				m := len(p.P) / 2
				for k := 0; k < m && m > 1; k++ {
					j := k + 1
					if j == m {
						j = 0
					}
					x0, y0, x1, y1 := p.P[2*k], p.P[2*k+1], p.P[2*j], p.P[2*j+1]
					dir := int32(1)
					if y0 > y1 {
						x0, y0, x1, y1 = x1, y1, x0, y0
						if !parImpar {
							dir = -1
						}
					}
					a, b := max(int(math.Ceil(y0*SUB-0.5)), ya), min(int(math.Ceil(y1*SUB-0.5)), yb)
					if a >= b {
						continue
					}
					dx := (x1 - x0) / (y1 - y0)
					x := (x0+((float64(a)+0.5)/SUB-y0)*dx-float64(lim.X0))*celdasCruce + 0.5
					dx *= celdasCruce / float64(SUB)
					for i := (a - ya) * (ancho + 1); a < b; a++ {
						celdas[i+int(min(max(x, 0), float64(ancho)))] += dir
						x += dx
						i += ancho + 1
					}
				}
			}
			for y := ya; y < yb; y++ {
				w, dentro := int32(0), false
				var iv []float64
				for i, v := range celdas[(y-ya)*(ancho+1):][:ancho+1] {
					w += v
					if d := w != 0 && (!parImpar || w&1 != 0) && i < ancho; d != dentro {
						iv = append(iv, float64(lim.X0)+float64(i)/celdasCruce)
						dentro = d
					}
				}
				filas[y-sy0] = iv
			}
		}
	})
	for k, iv := range filas {
		t.iv = append(t.iv, iv...)
		t.ini[k+1] = int32(len(t.iv))
	}
}

// tramosMonotono es el caso de un polígono cerrado que sube por un lado y baja por el otro (un convexo, por
// ejemplo): cada subfila tiene exactamente dos cruces, uno por cadena, y no hace falta contar ni ordenar.
// Devuelve false si el polígono no es así; entonces t no se ha tocado.
func tramosMonotono(P []float64, t *tramos, lim IRect) bool {
	m := len(P) / 2
	if m < 3 {
		return false
	}
	// Cambios de sentido en y (ignorando tramos horizontales): tiene que haber exactamente dos.
	cambios := 0
	prev := 0
	primero := 0
	for k := 0; k < m; k++ {
		j := (k + 1) % m
		d := 0
		if P[2*j+1] > P[2*k+1] {
			d = 1
		} else if P[2*j+1] < P[2*k+1] {
			d = -1
		}
		if d == 0 {
			continue
		}
		if prev == 0 {
			primero = d
		} else if d != prev {
			cambios++
		}
		prev = d
	}
	if prev != 0 && prev != primero {
		cambios++
	}
	if cambios != 2 {
		return false
	}
	n := t.sy1 - t.sy0
	if cap(t.iv) >= 2*n {
		t.iv = t.iv[:2*n]
	} else {
		t.iv = make([]float64, 2*n)
	}
	// Cada subfila recibe un cruce de la cadena que sube y otro de la que baja: se guardan en iv[2k] e
	// iv[2k+1] y luego se ordenan. Las subfilas sin dos cruces (no debería haberlas dentro de la caja) se
	// marcan con NaN.
	for k := range t.iv {
		t.iv[k] = math.NaN()
	}
	sy0, sy1 := t.sy0, t.sy1
	for k := 0; k < m; k++ {
		j := (k + 1) % m
		x0, y0, x1, y1 := P[2*k], P[2*k+1], P[2*j], P[2*j+1]
		lado := 0
		if y0 > y1 {
			x0, y0, x1, y1 = x1, y1, x0, y0
			lado = 1
		}
		a := max(int(math.Ceil(y0*SUB-0.5)), sy0)
		b := min(int(math.Ceil(y1*SUB-0.5)), sy1)
		if a >= b {
			continue
		}
		dxdy := (x1 - x0) / (y1 - y0)
		for sy := a; sy < b; sy++ {
			yc := (float64(sy) + 0.5) / SUB
			t.iv[2*(sy-sy0)+lado] = x0 + (yc-y0)*dxdy
		}
	}
	lx0, lx1 := float64(lim.X0), float64(lim.X1)
	w := 0
	for k := 0; k < n; k++ {
		x0, x1 := t.iv[2*k], t.iv[2*k+1]
		if x0 > x1 {
			x0, x1 = x1, x0
		}
		x0, x1 = max(x0, lx0), min(x1, lx1)
		if x1 > x0 { // falso también con NaN
			t.iv[w], t.iv[w+1] = x0, x1
			w += 2
		}
		t.ini[k+1] = int32(w)
	}
	t.iv = t.iv[:w]
	return true
}

// ordenarCruces ordena los cruces de una fila por x. Casi siempre son unos pocos.
func ordenarCruces(x []float64, d []int8) {
	if len(x) > 12 {
		sort.Sort(&crucesPorX{x, d})
		return
	}
	d = d[:len(x)]
	for i := 1; i < len(x); i++ {
		for j := i; j > 0 && x[j] < x[j-1]; j-- {
			x[j], x[j-1] = x[j-1], x[j]
			d[j], d[j-1] = d[j-1], d[j]
		}
	}
}

type crucesPorX struct {
	x []float64
	d []int8
}

func (c *crucesPorX) Len() int           { return len(c.x) }
func (c *crucesPorX) Less(i, j int) bool { return c.x[i] < c.x[j] }
func (c *crucesPorX) Swap(i, j int) {
	c.x[i], c.x[j] = c.x[j], c.x[i]
	c.d[i], c.d[j] = c.d[j], c.d[i]
}

// intersecar devuelve a ∩ b, con las alturas de las subfilas de a (o las de b, si en a cuentan todas lo mismo). Si quitado no es nil, se
// le llama con lo que a pierde en cada fila.
func intersecar(a, b *tramos, dst *tramos, quitado func(sy int, x0, x1 float64)) *tramos {
	sy0, sy1 := max(a.sy0, b.sy0), min(a.sy1, b.sy1)
	if quitado != nil {
		for sy := a.sy0; sy < a.sy1; sy++ {
			if sy == sy0 && sy1 > sy0 {
				sy = sy1 - 1
				continue
			}
			f := a.fila(sy)
			for i := 0; i+1 < len(f); i += 2 {
				quitado(sy, f[i], f[i+1])
			}
		}
	}
	if dst == nil {
		dst = &tramos{}
	}
	if sy1 < sy0 {
		sy1 = sy0
	}
	n := sy1 - sy0
	ini := slices.Grow(dst.ini[:0], n+1)[:n+1]
	iv := slices.Grow(dst.iv[:0], 2*n)
	ini[0] = 0
	var inia, inib []int32
	if n > 0 {
		inia, inib = a.ini[sy0-a.sy0:][:n+1], b.ini[sy0-b.sy0:][:n+1]
	}
	for k := range n {
		sy := sy0 + k
		fa, fb := a.iv[inia[k]:inia[k+1]], b.iv[inib[k]:inib[k+1]]
		if len(fa) == 2 && len(fb) == 2 {
			// Lo más común: un intervalo en cada uno.
			x0, x1 := max(fa[0], fb[0]), min(fa[1], fb[1])
			if x1 > x0 {
				iv = append(iv, x0, x1)
				if quitado != nil {
					if fa[0] < x0 {
						quitado(sy, fa[0], x0)
					}
					if x1 < fa[1] {
						quitado(sy, x1, fa[1])
					}
				}
			} else if quitado != nil {
				quitado(sy, fa[0], fa[1])
			}
			ini[k+1] = int32(len(iv))
			continue
		}
		inicio := len(iv)
		i, j := 0, 0
		for i+1 < len(fa) && j+1 < len(fb) {
			x0 := max(fa[i], fb[j])
			x1 := min(fa[i+1], fb[j+1])
			if x1 > x0 {
				iv = append(iv, x0, x1)
			}
			if fa[i+1] < fb[j+1] {
				i += 2
			} else {
				j += 2
			}
		}
		if quitado != nil {
			// a menos la intersección de esta fila.
			res := iv[inicio:]
			k := 0
			for i := 0; i+1 < len(fa); i += 2 {
				x := fa[i]
				for k+1 < len(res) && res[k+1] <= fa[i] {
					k += 2
				}
				kk := k
				for kk+1 < len(res) && res[kk] < fa[i+1] {
					if res[kk] > x {
						quitado(sy, x, res[kk])
					}
					x = max(x, res[kk+1])
					kk += 2
				}
				if x < fa[i+1] {
					quitado(sy, x, fa[i+1])
				}
			}
		}
		ini[k+1] = int32(len(iv))
	}
	dst.sy0, dst.sy1, dst.ini, dst.iv = sy0, sy1, ini, iv
	if dst.edges = a.edges; dst.edges == nil {
		dst.edges = b.edges
	}
	return dst
}

// sumarTramo añade a acc (RGBA premultiplicado sobre r) el color c en el intervalo [x0, x1) de la subfila sy, que cuenta w.
func sumarTramo(acc []float32, r IRect, sy int, x0, x1, w float64, c [3]float32) {
	y := divAbajo(sy, SUB)
	if y < r.Y0 || y >= r.Y1 {
		return
	}
	x0 = max(x0, float64(r.X0))
	x1 = min(x1, float64(r.X1))
	if x1 <= x0 {
		return
	}
	fila := acc[4*(y-r.Y0)*r.W():]
	xa, xb := int(math.Floor(x0)), int(math.Ceil(x1))-1
	if xa == xb {
		v := float32((x1 - x0) * w)
		p := fila[4*(xa-r.X0):]
		p[0] += c[0] * v
		p[1] += c[1] * v
		p[2] += c[2] * v
		p[3] += v
		return
	}
	add := func(x int, v float32) {
		p := fila[4*(x-r.X0) : 4*(x-r.X0)+4]
		p[0] += c[0] * v
		p[1] += c[1] * v
		p[2] += c[2] * v
		p[3] += v
	}
	add(xa, float32((float64(xa+1)-x0)*w))
	if xa+1 < xb {
		v := float32(w)
		sumarIgual(fila[4*(xa+1-r.X0):4*(xb-r.X0)], &[4]float32{c[0] * v, c[1] * v, c[2] * v, v})
	}
	add(xb, float32((x1-float64(xb))*w))
}

// cobertura de unos tramos (por área, con SUB subfilas).
func (t *tramos) cobertura(r IRect) *Cobertura {
	if r.Vacio() {
		return nil
	}
	w := r.W()
	cov := &Cobertura{R: r, A: pedirCov(w * r.H()), llenas: make([][2]int32, r.H())}
	paralelo(r.Y0, r.Y1, w*r.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := cov.A[(y-r.Y0)*w:][:w]
			// En un rectángulo casi todas las filas son la misma.
			if y > ya && t.igualQueAntes(y) {
				copy(fila, cov.A[(y-1-r.Y0)*w:][:w])
				cov.llenas[y-r.Y0] = cov.llenas[y-1-r.Y0]
				continue
			}
			var ok bool
			if cov.llenas[y-r.Y0], ok = t.cubrirFila(y, r.X0, fila); !ok {
				cov.llenas[y-r.Y0] = masLlena(fila)
			}
		}
	})
	return cov
}

// cubrirFila suma en fila, que empieza en la columna ini, lo que cubren los tramos de la fila de píxeles y. Si cada subfila es un solo
// intervalo da además los píxeles que cubren entre todas.
func (t *tramos) cubrirFila(y, ini int, fila []float32) (llena [2]int32, ok bool) {
	x0, x1 := float64(ini), float64(ini+len(fila))
	// Lo que cubren las cuatro subfilas, si cada una es un solo intervalo, se llena de una vez.
	a, b := 0, len(fila)
	for sy := y * SUB; sy < (y+1)*SUB && a < b; sy++ {
		f := t.fila(sy)
		if len(f) != 2 || f[0] >= f[1] || f[1] <= x0 || f[0] >= x1 {
			b = 0
			break
		}
		a = max(a, int(math.Ceil(max(f[0], x0)))-ini)
		b = min(b, int(math.Floor(min(f[1], x1)))-ini)
	}
	if a < b {
		todo := 0.0
		for sy := y * SUB; sy < (y+1)*SUB; sy++ {
			todo += t.weight(sy)
		}
		uno := fila[a:b]
		uno[0] = float32(todo)
		for n := 1; n < len(uno); n *= 2 {
			copy(uno[n:], uno[:n])
		}
		xa, xb := float64(a+ini), float64(b+ini)
		for sy := y * SUB; sy < (y+1)*SUB; sy++ {
			f, w := t.fila(sy), t.weight(sy)
			sumarSubfila(fila, ini, max(f[0], x0), xa, w)
			sumarSubfila(fila, ini, xb, min(f[1], x1), w)
		}
		return [2]int32{int32(a), int32(b)}, todo >= 1
	}
	for sy := y * SUB; sy < (y+1)*SUB; sy++ {
		f, w := t.fila(sy), t.weight(sy)
		for i := 0; i+1 < len(f); i += 2 {
			sumarSubfila(fila, ini, max(f[i], x0), min(f[i+1], x1), w)
		}
	}
	return llena, false
}

// igualQueAntes dice si las subfilas de la fila y tienen los mismos intervalos que las de la anterior.
func (t *tramos) igualQueAntes(y int) bool {
	if t.weight(y*SUB) != t.weight((y-1)*SUB) {
		return false
	}
	for sy := y * SUB; sy < (y+1)*SUB; sy++ {
		if !slices.Equal(t.fila(sy), t.fila(sy-SUB)) {
			return false
		}
	}
	return true
}

// sumarSubfila suma en fila, que empieza en el píxel ini, lo que cubre el intervalo [x0, x1) de una subfila, que cuenta w.
func sumarSubfila(fila []float32, ini int, x0, x1, w float64) {
	if x1 <= x0 {
		return
	}
	xa, xb := int(math.Floor(x0)), int(math.Ceil(x1))-1
	if xa == xb {
		fila[xa-ini] += float32((x1 - x0) * w)
		return
	}
	fila[xa-ini] += float32((float64(xa+1) - x0) * w)
	medio, v := fila[xa+1-ini:xb-ini], float32(w)
	if n := len(medio) &^ 3; n >= 16 {
		sumarIgual(medio[:n], &[4]float32{v, v, v, v})
		medio = medio[n:]
	}
	for x := range medio {
		medio[x] += v
	}
	fila[xb-ini] += float32((x1 - float64(xb)) * w)
}

// ---------------------------------------------------------------- recorte

func (rc *Recorte) cobertura() *Cobertura {
	if rc == nil {
		return nil
	}
	if c := rc.lista.Load(); c != nil {
		return c
	}
	// Un recorte compartido puede pedirse desde varios hilos (ver interpar.go).
	rc.muCov.Lock()
	defer rc.muCov.Unlock()
	if rc.Cov == nil && rc.igual != nil {
		rc.Cov = rc.igual.cobertura()
	}
	if rc.Cov == nil && rc.tr != nil {
		rc.Cov = rc.tramos().cobertura(rc.R)
		if rc.Cov == nil {
			rc.Cov = &Cobertura{R: IRect{}}
		} else if it := rc.dueño; it != nil {
			it.covs.apuntar(rc.Cov)
		}
	}
	if rc.Cov == nil && rc.marco != nil {
		rc.Cov = rc.hecho.cobertura()
	}
	if rc.Cov != nil && rc.Cov.fb == nil {
		rc.Cov.fb = &fondoBorde{de: rc, padre: rc.padre}
	}
	if rc.multihilo {
		rc.Cov.retener() // ahora, que aún no la tiene ningún otro hilo
	}
	rc.lista.Store(rc.Cov)
	return rc.Cov
}

// esRect: el recorte es exactamente el rectángulo R.
func (rc *Recorte) esRect() bool {
	return rc == nil || rc.tr == nil && rc.marco == nil && rc.Cov == nil // Cov, la última: en los otros la pone cualquier hilo
}

// recortarTramos interseca el recorte con el trazado actual usando intervalos. Devuelve falso si el
// recorte actual no se puede expresar con intervalos (es una máscara).
func (it *Interprete) recortarTramos(parImpar bool) bool {
	rc := it.gs.Rec
	if rc != nil && rc.tr == nil && rc.Cov != nil {
		return false
	}
	lim := it.dest.R
	var base *tramos
	if rc == nil {
		base = it.rectBase(lim)
	} else if rc.tr == nil {
		base = it.rectBase(rc.R.Interseca(lim))
	} else {
		base = rc.tr
	}
	propio := rc != nil && rc.tr != nil && rc.dueño == it && !rc.compartido
	recto, esRecto := it.rectanguloRecto()
	if propio && esRecto && rc.anidado(maxMarcosRellenos) < maxMarcosRellenos {
		propio = false // en otro, que tiene exacto el borde (ver edgerows.go)
	}
	if propio && !sinClipAplazado {
		// Se apunta y se aplica más tarde, por franjas en paralelo (ver clipaplazado.go).
		var pp *pinturaPend
		if p := it.pend; p != nil && p.rc == rc {
			pp = p
		}
		rc.aplazar(it.tr.Aplanar(it.gs.CTM, tolAplanado), lim, parImpar, pp)
		return true
	}
	if rc != nil && rc.tr != nil {
		base = rc.tramos()
	}
	// Solo hacen falta las subfilas en las que el recorte actual tiene algo.
	syLo, syHi := base.sy0, base.sy1
	for syLo < syHi && base.ini[syLo-base.sy0] == base.ini[syLo-base.sy0+1] {
		syLo++
	}
	for syHi > syLo && base.ini[syHi-1-base.sy0] == base.ini[syHi-base.sy0] {
		syHi--
	}
	ps := it.tr.Aplanar(it.gs.CTM, tolAplanado)
	var nuevo *tramos
	if esRecto && !propio && base.edges == nil {
		nuevo = rectRows(recto, lim)
	} else {
		nuevo = tramosDeTrazado(ps, lim, parImpar, syLo, syHi, it.trTemp)
		it.trTemp = nuevo
	}
	var quitado func(sy int, x0, x1 float64)
	if p := it.pend; p != nil && p.rc == rc && rc != nil {
		if propio {
			acc := p.anillos()
			quitado = func(sy int, x0, x1 float64) { sumarTramo(acc, p.r, sy, x0, x1, base.weight(sy), p.color) }
		} else {
			it.vaciarPend()
		}
	}
	if propio {
		rc.tr = intersecar(base, nuevo, nil, quitado)
		rc.olvidarCov()
		rc.R = rc.tr.caja()
		return true
	}
	t := intersecar(base, nuevo, nil, nil)
	it.gs.Rec = &Recorte{R: t.caja(), tr: t, dueño: it, padre: padreDe(rc), forma: rc.outlineWith(ps)}
	return true
}

// ---------------------------------------------------------------- pintura aplazada

type pinturaPend struct {
	rc    *Recorte
	color [3]float32
	r     IRect
	acc   []float32  // lo que ha ido quedando fuera del recorte al estrecharlo (ver anillos), o nil
	antes *Cobertura // la del recorte al aplazarla, si hay que cuidar su borde (ver bordes.go)
}

// anillos da dónde se suma lo que se queda fuera del recorte.
func (p *pinturaPend) anillos() []float32 {
	if p.acc == nil {
		p.acc = tomarPix(4*p.r.W()*p.r.H(), true)
	}
	return p.acc
}

// rellenoAplazable: relleno opaco y liso que cubre todo un recorte de intervalos.
func (it *Interprete) rellenoAplazable() bool {
	gs := &it.gs
	rc := gs.Rec
	if rc == nil || rc.tr == nil && rc.marco == nil || it.dest.ko || gs.AlfaR < 1 || gs.Modo != FNormal || gs.Mascara != nil || gs.Relleno.Patron != nil {
		return false
	}
	if sinColor(gs.Relleno.Esp) {
		return false
	}
	q, ok := it.rectanguloRecto()
	r := rc.R
	return ok && q.X0 <= float64(r.X0) && q.X1 >= float64(r.X1) && q.Y0 <= float64(r.Y0) && q.Y1 >= float64(r.Y1)
}

func (it *Interprete) aplazarRelleno() {
	it.sinMarco()
	rc := it.gs.Rec
	s := it.solid(&it.gs.Relleno)
	col := [3]float32{s.R, s.G, s.B}
	if p := it.pend; p != nil && p.rc == rc {
		p.color = col
		return
	}
	it.vaciarPend()
	r := rc.R.Interseca(it.dest.R)
	if r.Vacio() {
		return
	}
	it.pend = &pinturaPend{rc: rc, color: col, r: r}
	if rc.usado() || rc.igual != nil {
		it.pend.antes = rc.cobertura()
	}
}

// vaciarPend pinta la pintura aplazada en el lienzo.
func (it *Interprete) vaciarPend() {
	p := it.pend
	if p == nil {
		return
	}
	it.pend = nil
	t := p.rc.tramos()
	var rec *Cobertura
	if it.gs.Rec.dentroDe(p.rc) { // se va a pintar más con él
		rec = p.rc.cobertura()
	}
	if p.acc == nil { // el recorte sigue como estaba
		if p.antes == nil {
			p.antes = rec
		}
		if it.dest.encolarTramos(t, p.r, Solida{p.color[0], p.color[1], p.color[2]}, p.antes) {
			return
		}
	}
	if g := it.dest.grab; g != nil {
		it.dest.sellar()
		peso := 4*len(p.acc) + 8*len(t.iv) + 4*len(t.ini) + g.pesar(p.antes) + g.pesar(rec)
		g.apuntar(cmdGrab{f: func(d *Lienzo) { p.componer(d, t, rec) }, r: p.r}, peso)
		return
	}
	it.dest.directo(p.r, func(d *Lienzo) { p.componer(d, t, rec) })
}

// componer pinta en d lo acumulado y lo que queda del recorte, t. rec es su cobertura, si se va a pintar más con él.
func (p *pinturaPend) componer(d *Lienzo, t *tramos, rec *Cobertura) {
	d.ultimo = nil
	r, antes := p.r, p.antes
	if !d.bordes {
		antes, rec = nil, nil
	}
	acc := p.anillos()
	paralelo(r.Y0, r.Y1, r.W()*r.H(), func(ya, yb int) {
		for sy := max(ya*SUB, t.sy0); sy < min(yb*SUB, t.sy1); sy++ {
			f, w := t.fila(sy), t.weight(sy)
			for i := 0; i+1 < len(f); i += 2 {
				sumarTramo(acc, r, sy, f[i], f[i+1], w, p.color)
			}
		}
		for y := ya; y < yb; y++ {
			if antes != nil {
				d.dejarFondo(antes, y, r.X0, r.X1)
			}
			componerPremul(d.P[4*((y-d.R.Y0)*d.R.W()+(r.X0-d.R.X0)):], acc[4*(y-r.Y0)*r.W():4*(y-r.Y0+1)*r.W()])
			if rec != nil && rec != antes {
				d.apuntarFondo(rec, y, r.X0, r.X1, [4]float32{p.color[0], p.color[1], p.color[2], 1})
			}
		}
	})
	poolPix.guardar(acc)
	p.acc = nil
}

// divAbajo divide redondeando hacia menos infinito (también con negativos).
func divAbajo(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
