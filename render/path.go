package render

import (
	"cmp"
	"math"
	"runtime"
	"slices"

	"sync"
)

const (
	opMover uint8 = iota
	opLinea
	opCurva
	opCerrar
	opNada = 255 // ninguna orden (ver Trazado.ultima)
)

// Trazado en espacio de usuario.
type Trazado struct {
	Ops []uint8
	P   []float64
	// punto actual y comienzo del subtrazado
	cx, cy, sx, sy float64
	hay            bool
	// Para interpretar por trozos (ver interpar.go). pre: 1 + la última orden de un trazado que viene de
	// antes de Ops (de trozos anteriores; 0 si no hay). quitarPre: el primer Mover de Ops sustituye al Mover
	// con el que acaba lo de antes. ligero: solo se lleva la cola (punto actual, comienzo del subtrazado,
	// última orden, si hay alguna) sin guardar la geometría; nl y ultL son entonces las órdenes y la última.
	pre       uint8
	quitarPre bool
	ligero    bool
	nl        int
	ultL      uint8
	// Memoria que Aplanar reutiliza: su resultado vale hasta la siguiente llamada.
	bufP   []float64
	bufOut []Polilinea
	// Lo mismo por trozo, para aplanar en paralelo los trazados enormes.
	bufPPar [][]float64
}

func (t *Trazado) Reset() {
	t.Ops = t.Ops[:0]
	t.P = t.P[:0]
	t.hay = false
	t.pre = 0
	t.quitarPre = false
	t.nl = 0
}

// Vacio: no hay órdenes en Ops (lo que venga de antes, pre, no cuenta).
func (t *Trazado) Vacio() bool {
	if t.ligero {
		return t.nl == 0
	}
	return len(t.Ops) == 0
}

// ultima es la última orden del trazado, contando lo de antes.
func (t *Trazado) ultima() uint8 {
	if t.ligero {
		if t.nl > 0 {
			return t.ultL
		}
	} else if n := len(t.Ops); n > 0 {
		return t.Ops[n-1]
	}
	return t.pre - 1 // opNada si no hay nada antes
}

// sitio deja hueco para un punto. En los trazados grandes, sin append: al crecer pone a cero lo que sobra, y son
// decenas de MB que quizá no se lleguen a tocar.
func (t *Trazado) sitio() {
	if cap(t.P)-len(t.P) < 2 && len(t.P) >= 1<<15 {
		p := make([]float64, len(t.P), 4*len(t.P))
		copy(p, t.P)
		t.P = p
		o := make([]uint8, len(t.Ops), max(cap(t.Ops), 4*len(t.Ops)))
		copy(o, t.Ops)
		t.Ops = o
	}
}

func (t *Trazado) Mover(x, y float64) {
	// Un moveto tras otro sustituye al anterior.
	if t.ligero {
		if t.ultima() != opMover {
			t.nl++
			t.ultL = opMover
		}
	} else if n := len(t.Ops); n > 0 && t.Ops[n-1] == opMover {
		t.P[len(t.P)-2], t.P[len(t.P)-1] = x, y
	} else {
		if n == 0 && t.pre == opMover+1 {
			t.quitarPre = true
		}
		t.sitio()
		t.Ops = append(t.Ops, opMover)
		t.P = append(t.P, x, y)
	}
	t.cx, t.cy, t.sx, t.sy = x, y, x, y
	t.hay = true
}

// Linea y las demás siguen desde el punto actual: si no lo hay, no hacen nada (como en los demás lectores).
func (t *Trazado) Linea(x, y float64) {
	if !t.hay {
		return
	}
	if t.ligero {
		t.nl++
		t.ultL = opLinea
	} else {
		t.sitio()
		t.Ops = append(t.Ops, opLinea)
		t.P = append(t.P, x, y)
	}
	t.cx, t.cy = x, y
}

func (t *Trazado) Curva(x1, y1, x2, y2, x3, y3 float64) {
	if !t.hay {
		return
	}
	if t.ligero {
		t.nl++
		t.ultL = opCurva
	} else {
		t.Ops = append(t.Ops, opCurva)
		t.P = append(t.P, x1, y1, x2, y2, x3, y3)
	}
	t.cx, t.cy = x3, y3
}

func (t *Trazado) Cerrar() {
	if !t.hay || t.ultima() == opCerrar {
		return
	}
	if t.ligero {
		t.nl++
		t.ultL = opCerrar
	} else {
		t.Ops = append(t.Ops, opCerrar)
	}
	t.cx, t.cy = t.sx, t.sy
}

func (t *Trazado) Rect(x, y, w, h float64) {
	t.Mover(x, y)
	t.Linea(x+w, y)
	t.Linea(x+w, y+h)
	t.Linea(x, y+h)
	t.Cerrar()
}

func (t *Trazado) Actual() (float64, float64, bool) { return t.cx, t.cy, t.hay }

// Polilinea es un subtrazado aplanado: puntos x y seguidos y si está cerrado.
type Polilinea struct {
	P       []float64
	Cerrada bool
	Sueltas bool // P son segmentos sueltos, de dos en dos puntos (ver simplificarAristas)
}

// paraTrazo es lo que hay que saber para aplanar, sin transformar, lo que se va a trazar.
type paraTrazo struct {
	hw   float64 // el radio de la pluma, si se llega a ver hacia dónde van las puntas de las curvas
	giro float64 // lo que puede girar un tramo de una curva; 0, lo que salga
	ver  *Rect   // dónde se puede ver el trazo, con lo que sobresalga; nil si no se sabe o importa también lo demás
}

// Aplanar convierte el trazado en polilíneas en el espacio que da m, con tolerancia tol (en ese espacio). Si es para trazarlo,
// los puntos dicen si son esquinas (ver enCurva).
func (t *Trazado) Aplanar(m Matriz, tol float64, trazo ...paraTrazo) []Polilinea {
	if nh := runtime.NumCPU(); len(t.Ops) >= 1<<17 && nh > 1 {
		return t.aplanarParalelo(m, tol, nh, trazo...)
	}
	out, buf := t.aplanarOps(t.Ops, t.P, m, tol, t.bufOut[:0], t.bufP[:0], trazo...)
	t.bufP, t.bufOut = buf, out
	return out
}

// aplanarParalelo corta los operadores en trozos que empiezan en un mover (cada uno empieza su propio
// subtrazado sin nada de antes), los aplana a la vez y junta las polilíneas en orden: lo mismo que en
// secuencia.
func (t *Trazado) aplanarParalelo(m Matriz, tol float64, nh int, trazo ...paraTrazo) []Polilinea {
	cortes, usa := t.tramos(nh)
	nt := len(cortes) - 1
	var wg sync.WaitGroup
	for len(t.bufPPar) < nt {
		t.bufPPar = append(t.bufPPar, nil)
	}
	outs := make([][]Polilinea, nt)
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			outs[c], t.bufPPar[c] = t.aplanarOps(t.Ops[cortes[c]:cortes[c+1]], t.P[usa[c]:usa[c+1]], m, tol, nil, t.bufPPar[c][:0], trazo...)
		}(c)
	}
	wg.Wait()
	total := 0
	for _, o := range outs {
		total += len(o)
	}
	out := t.bufOut[:0]
	if cap(out) < total {
		out = make([]Polilinea, 0, total)
	}
	for _, o := range outs {
		out = append(out, o...)
	}
	t.bufOut = out
	return out
}

// tramos reparte los operadores en hasta nh tramos seguidos que empiezan en un moveto (cada uno, subtrazados
// enteros): el tramo c son los operadores [cortes[c], cortes[c+1]) con los números P[usa[c]:usa[c+1]].
func (t *Trazado) tramos(nh int) (cortes, usa []int) {
	n := len(t.Ops)
	cortes = []int{0}
	for h := 1; h < nh; h++ {
		k := max(cortes[len(cortes)-1]+1, n*h/nh)
		for k < n && t.Ops[k] != opMover {
			k++
		}
		if k >= n {
			break
		}
		cortes = append(cortes, k)
	}
	cortes = append(cortes, n)
	nt := len(cortes) - 1
	// Cuántos números de P consume cada tramo.
	usa = make([]int, nt+1)
	var wg sync.WaitGroup
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			usa[c+1] = numerosOps(t.Ops[cortes[c]:cortes[c+1]])
		}(c)
	}
	wg.Wait()
	for c := 1; c <= nt; c++ {
		usa[c] += usa[c-1]
	}
	return cortes, usa
}

// numerosOps: cuántos números de P usan los operadores ops.
func numerosOps(ops []uint8) int {
	s := 0
	for _, op := range ops {
		switch op {
		case opMover, opLinea:
			s += 2
		case opCurva:
			s += 6
		}
	}
	return s
}

// enCurva dice si el punto de abscisa x lo ha puesto aplanarOps para partir una curva, en un trazado que se va a trazar. Los
// del trazado son esquinas, que se unen como diga el estilo; dentro de una curva no las hay. Se apunta en el último bit de x,
// que no cambia nada: así llega hasta el trazo por donde pasen los puntos.
func enCurva(x float64) bool { return math.Float64bits(x)&1 != 0 }

// aplanarOps aplana los operadores ops (con sus puntos P) en out y buf.
func (t *Trazado) aplanarOps(ops []uint8, P []float64, m Matriz, tol float64, out []Polilinea, buf []float64, trazo ...paraTrazo) ([]Polilinea, []float64) {
	deja := ^uint64(0) // los bits de x que se dejan como están (ver enCurva)
	if len(trazo) > 0 {
		deja = ^uint64(1)
	}
	// Todos los puntos van seguidos en buf; cada polilínea es un trozo. Si buf crece y cambia de sitio,
	// los trozos ya cerrados siguen apuntando a la copia vieja, que no cambia.
	ini := 0
	cerrar := func(c bool) {
		if len(buf)-ini >= 2 {
			out = append(out, Polilinea{P: buf[ini:len(buf):len(buf)], Cerrada: c})
		} else {
			buf = buf[:ini]
		}
		ini = len(buf)
	}
	i := 0
	var lx, ly float64
	for _, op := range ops {
		switch op {
		case opMover:
			cerrar(false)
			x, y := m.Aplicar(P[i], P[i+1])
			i += 2
			buf = append(buf, math.Float64frombits(math.Float64bits(x)&deja), y)
			lx, ly = x, y
		case opLinea:
			x, y := m.Aplicar(P[i], P[i+1])
			i += 2
			buf = append(buf, math.Float64frombits(math.Float64bits(x)&deja), y)
			lx, ly = x, y
		case opCurva:
			x1, y1 := m.Aplicar(P[i], P[i+1])
			x2, y2 := m.Aplicar(P[i+2], P[i+3])
			x3, y3 := m.Aplicar(P[i+4], P[i+5])
			i += 6
			if len(trazo) > 0 {
				buf = trazo[0].cubica(buf, lx, ly, x1, y1, x2, y2, x3, y3, tol)
			} else {
				buf = aplanarCubica(buf, lx, ly, x1, y1, x2, y2, x3, y3, tol)
			}
			lx, ly = x3, y3
		case opCerrar:
			if len(buf)-ini >= 2 {
				sx, sy := buf[ini], buf[ini+1]
				cerrar(true)
				buf = append(buf, sx, sy)
				lx, ly = sx, sy
			}
		}
	}
	cerrar(false)
	return out, buf
}

// aplanarCubica añade a cur la curva partida en rectas que se apartan de ella menos de tol. Con los puntos en la curva,
// las rectas de un círculo quedan siempre por dentro, y en miles de recortes encajados eso se acumula: los puntos van algo
// hacia fuera, lo justo para que las rectas encierren la misma área que la curva.
func aplanarCubica(cur []float64, x0, y0, x1, y1, x2, y2, x3, y3, tol float64) []float64 {
	n := piezasCubica(x0, y0, x1, y1, x2, y2, x3, y3, tol)
	if n > maxPiezas && n <= maxInmensa {
		for _, c := range partirEnDos(x0, y0, x1, y1, x2, y2, x3, y3) {
			if c.toca(&pixelesPosibles) {
				cur = aplanarCubica(cur, c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7], tol)
			} else {
				cur = append(cur, c[6], c[7])
			}
		}
		return cur
	}
	if n > 1 {
		cur = partirCubica(cur, x0, y0, x1, y1, x2, y2, x3, y3, min(n, maxPiezas))
	}
	return append(cur, x3, y3)
}

// Una curva que mide miles de veces la página necesita demasiadas rectas: se parte por la mitad, y la mitad que no toca lo que se ve se
// queda en una. Desde lo que se ve es lo mismo, porque la recta y la curva caben en un convexo que no lo toca.
const (
	maxPiezas  = 1000    // rectas de una curva que se corta entera
	maxInmensa = 1 << 23 // las que necesita la mayor de la que se corta solo lo que se ve; en una mayor no hay precisión para verla
)

// pixelesPosibles: ningún lienzo se sale de aquí.
var pixelesPosibles = Rect{-1 << 16, -1 << 16, 1 << 17, 1 << 17}

type curva [8]float64

// partirEnDos da las dos mitades de una curva.
func partirEnDos(x0, y0, x1, y1, x2, y2, x3, y3 float64) [2]curva {
	ax, ay, bx, by, cx, cy := (x0+x1)/2, (y0+y1)/2, (x1+x2)/2, (y1+y2)/2, (x2+x3)/2, (y2+y3)/2
	dx, dy, ex, ey := (ax+bx)/2, (ay+by)/2, (bx+cx)/2, (by+cy)/2
	mx, my := (dx+ex)/2, (dy+ey)/2
	return [2]curva{{x0, y0, ax, ay, dx, dy, mx, my}, {mx, my, ex, ey, cx, cy, x3, y3}}
}

// toca dice si la caja de los puntos de c toca r.
func (c *curva) toca(r *Rect) bool {
	return min(c[0], c[2], c[4], c[6]) <= r.X1 && max(c[0], c[2], c[4], c[6]) >= r.X0 && min(c[1], c[3], c[5], c[7]) <= r.Y1 && max(c[1], c[3], c[5], c[7]) >= r.Y0
}

// piezasCubica dice en cuántas rectas hay que partir una curva para que se aparten de ella menos de tol. Más de maxInmensa son demasiadas.
func piezasCubica(x0, y0, x1, y1, x2, y2, x3, y3, tol float64) int {
	if (x1 == x0 && y1 == y0 || x1 == x3 && y1 == y3) && (x2 == x3 && y2 == y3 || x2 == x0 && y2 == y0) {
		return 1 // los puntos de control en los extremos: es el segmento
	}
	ddx := max(math.Abs(x0-2*x1+x2), math.Abs(x1-2*x2+x3))
	ddy := max(math.Abs(y0-2*y1+y2), math.Abs(y1-2*y2+y3))
	if lim := tol * 8 / 6; ddx*ddx+ddy*ddy <= lim*lim {
		return 1 // casi recta: un solo segmento
	}
	if f := math.Sqrt(6 * math.Sqrt(ddx*ddx+ddy*ddy) / (8 * tol)); f > 1 {
		return int(math.Ceil(min(f, maxInmensa+1)))
	}
	return 1
}

// partirCubica añade a cur los puntos que parten una curva en n rectas, sin los de sus puntas.
func partirCubica(cur []float64, x0, y0, x1, y1, x2, y2, x3, y3 float64, n int) []float64 {
	dt := 1 / float64(n)
	for k := 1; k < n; k++ {
		t := float64(k) * dt
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		// Hacia fuera, dos tercios de la flecha del tramo.
		e, f := u*dt*dt/2, t*dt*dt/2
		cur = append(cur, a*x0+b*x1+c*x2+d*x3-e*(x0-2*x1+x2)-f*(x1-2*x2+x3), a*y0+b*y1+c*y2+d*y3-e*(y0-2*y1+y2)-f*(y1-2*y2+y3))
	}
	return cur
}

// cubica es aplanarCubica para un trazo.
func (tz *paraTrazo) cubica(cur []float64, x0, y0, x1, y1, x2, y2, x3, y3, tol float64) []float64 {
	n := piezasCubica(x0, y0, x1, y1, x2, y2, x3, y3, tol)
	if n > maxPiezas && n <= maxInmensa && tz.ver != nil {
		for i, c := range partirEnDos(x0, y0, x1, y1, x2, y2, x3, y3) {
			if c.toca(tz.ver) {
				cur = tz.cubica(cur, c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7], tol)
			} else {
				cur = append(cur, math.Float64frombits(math.Float64bits(c[6])&^1), c[7])
			}
			if i == 0 { // el corte no es una esquina
				k := len(cur) - 2
				cur[k] = math.Float64frombits(math.Float64bits(cur[k]) | 1)
			}
		}
		return cur
	}
	n = min(n, maxPiezas)
	if tz.giro > 0 {
		giro := anguloEntre(x1-x0, y1-y0, x2-x1, y2-y1) + anguloEntre(x2-x1, y2-y1, x3-x2, y3-y2)
		largo := math.Hypot(x1-x0, y1-y0) + math.Hypot(x2-x1, y2-y1) + math.Hypot(x3-x2, y3-y2)
		n = max(n, int(min(math.Ceil(giro/tz.giro), largo/tol, maxPiezas)))
	}
	p0 := len(cur)
	if tz.hw > 0 {
		// Con una pluma ancha para la curva se ve hacia dónde van la primera recta y la última, en el remate o en la unión
		// que haya ahí: llevan un punto más, tan cerca de la punta que salen como la tangente.
		dt, lim := 1/float64(n), tol/tz.hw
		if lim < 1.0/8 {
			lim /= 16 // y la punta de una unión en inglete se mueve mucho más que las rectas que la forman
		}
		ta := puntaCubica(x0, y0, x1, y1, x2, y2, x3, y3, dt, lim)
		tb := puntaCubica(x3, y3, x2, y2, x1, y1, x0, y0, dt, lim)
		if ta < dt {
			cur = append(cur, enCubica(x0, x1, x2, x3, ta), enCubica(y0, y1, y2, y3, ta))
		}
		if n > 1 {
			cur = partirCubica(cur, x0, y0, x1, y1, x2, y2, x3, y3, n)
		}
		if tb < dt {
			cur = append(cur, enCubica(x3, x2, x1, x0, tb), enCubica(y3, y2, y1, y0, tb))
		}
	} else if n > 1 {
		cur = partirCubica(cur, x0, y0, x1, y1, x2, y2, x3, y3, n)
	}
	for k := p0; k < len(cur); k += 2 {
		cur[k] = math.Float64frombits(math.Float64bits(cur[k]) | 1)
	}
	return append(cur, math.Float64frombits(math.Float64bits(x3)&^1), y3)
}

// anguloEntre da lo que se gira al pasar de una dirección a otra.
func anguloEntre(ax, ay, bx, by float64) float64 {
	return math.Atan2(math.Abs(ax*by-ay*bx), ax*bx+ay*by)
}

// enCubica da una coordenada de una curva en t.
func enCubica(p0, p1, p2, p3, t float64) float64 {
	u := 1 - t
	return u*u*u*p0 + 3*u*u*t*p1 + 3*u*t*t*p2 + t*t*t*p3
}

// puntaCubica da hasta dónde, sin pasar de t, puede llegar la recta que sale del principio de una curva sin desviarse de su
// tangente más de lim (un seno).
func puntaCubica(x0, y0, x1, y1, x2, y2, x3, y3, t, lim float64) float64 {
	tx, ty := x1-x0, y1-y0
	if tx == 0 && ty == 0 {
		tx, ty = x2-x0, y2-y0
	}
	for range 12 {
		cx, cy := enCubica(x0, x1, x2, x3, t)-x0, enCubica(y0, y1, y2, y3, t)-y0
		cruz, punto := math.Abs(tx*cy-ty*cx), tx*cx+ty*cy
		tope := lim * math.Sqrt((tx*tx+ty*ty)*(cx*cx+cy*cy))
		if punto > 0 && cruz <= tope || !(cruz > 0) {
			break
		}
		// Cerca de la punta la desviación crece con t.
		t *= max(1.0/16, min(0.5, 0.9*tope/cruz))
	}
	return t
}

// LineasRelleno convierte polilíneas (ya en dispositivo) en segmentos para rellenar: cada subtrazado
// se cierra.
func LineasRelleno(ps []Polilinea, l *Lineas) {
	if len(ps) > 0 && ps[0].Sueltas {
		for _, p := range ps {
			for q := p.P; len(q) >= 4; q = q[4:] {
				l.Add(q[0], q[1], q[2], q[3])
			}
		}
		return
	}
	invertir := orientarDisjuntos(ps)
	total := 0
	for _, p := range ps {
		total += len(p.P)
	}
	l.S = slices.Grow(l.S, 2*total)
	for i, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		if invertir != nil && invertir[i] {
			// El mismo contorno al revés: cada segmento con los extremos cambiados.
			for k := 0; k+1 < n; k++ {
				l.Add(p.P[2*k+2], p.P[2*k+3], p.P[2*k], p.P[2*k+1])
			}
			l.Add(p.P[0], p.P[1], p.P[2*n-2], p.P[2*n-1])
			continue
		}
		l.contorno(p.P[:2*n])
	}
}

// contorno añade los segmentos del polígono p (cerrado), como Add uno a uno.
func (l *Lineas) contorno(p []float64) {
	s := slices.Grow(l.S, 2*len(p))
	n := len(s)
	s = s[:n+2*len(p)]
	x0, y0 := p[0], p[1]
	mx, my, Mx, My := l.MinX, l.MinY, l.MaxX, l.MaxY
	mal := 0.0 // NaN en cuanto un punto no es finito
	for k := 2; k <= len(p); k += 2 {
		x1, y1 := p[0], p[1]
		if k < len(p) {
			x1, y1 = p[k], p[k+1]
		}
		mal += (x1 + y1) * 0
		if y0 != y1 {
			q := s[n : n+4 : n+4]
			q[0], q[1], q[2], q[3] = x0, y0, x1, y1
			n += 4
			mx, Mx = min(mx, x0, x1), max(Mx, x0, x1)
			my, My = min(my, y0, y1), max(My, y0, y1)
		} else if len(l.planas) < 4*maxApart {
			l.planas = append(l.planas, x0, y0, x1, y1)
		}
		x0, y0 = x1, y1
	}
	if mal != 0 { // con algo que no es finito, segmento a segmento
		for k, m := 0, len(p); k < m; k += 2 {
			j := (k + 2) % m
			l.Add(p[k], p[k+1], p[j], p[j+1])
		}
		return
	}
	l.S, l.MinX, l.MinY, l.MaxX, l.MaxY = s[:n], mx, my, Mx, My
}

// maxOrientar: subtrayectos a partir de los cuales no se mira la orientación (ver orientarDisjuntos).
const maxOrientar = 1 << 16

// orientarDisjuntos dice qué subtrayectos de ps dar la vuelta para que todos giren en el mismo sentido, o nil
// si no hace falta. La cobertura de cada píxel se calcula acumulando el área con signo de los segmentos: es
// exacta con un solo sentido o con contornos anidados (un agujero resta), pero dos piezas que no se solapan y
// giran en sentidos contrarios se restan en los píxeles que comparten (el borde común de dos piezas contiguas,
// o dos rasgos de una letra más pequeña que un píxel). Los subtrayectos se agrupan con los que tocan, cortan o
// contienen, menos las piezas convexas que solo comparten el borde (ver separados): los interiores de grupos distintos no se tocan, así que cada punto está dentro de uno a lo sumo, y
// dar la vuelta a un grupo entero no cambia el valor absoluto de su número de vueltas, ni por tanto lo que
// pinta con ninguna de las dos reglas. Se ponen todos los grupos en el mismo sentido.
func orientarDisjuntos(ps []Polilinea) []bool {
	if len(ps) < 2 || len(ps) > maxOrientar {
		return nil
	}
	type caja struct {
		x0, y0, x1, y1 float64
		i              int
	}
	cajas := make([]caja, 0, len(ps))
	pos, neg := 0, 0
	areas := make([]float64, len(ps))
	for i, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		c := caja{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1), i}
		area := 0.0
		x0, y0 := p.P[2*n-2], p.P[2*n-1]
		for k := 0; k < n; k++ {
			x, y := p.P[2*k], p.P[2*k+1]
			area += x0*y - x*y0
			x0, y0 = x, y
			c.x0, c.x1 = min(c.x0, x), max(c.x1, x)
			c.y0, c.y1 = min(c.y0, y), max(c.y1, y)
		}
		cajas = append(cajas, c)
		if tam := (c.x1 - c.x0) * (c.y1 - c.y0); math.Abs(area) > 1e-9*tam && tam > 0 {
			areas[i] = area
			if area > 0 {
				pos++
			} else {
				neg++
			}
		}
	}
	if pos == 0 || neg == 0 {
		return nil
	}
	// Grupos: conjuntos disjuntos sobre los pares que se pisan. Las cajas se reparten en franjas horizontales, y cada una se
	// barre por x: así miles de piezas pegadas cuestan casi lo que son. Con un tope de comparaciones, por si se pisan todas.
	padre := make([]int32, len(ps))
	for i := range padre {
		padre[i] = int32(i)
	}
	raiz := func(i int) int {
		for int(padre[i]) != i {
			padre[i] = padre[padre[i]]
			i = int(padre[i])
		}
		return i
	}
	slices.SortFunc(cajas, func(a, b caja) int { return cmp.Compare(a.x0, b.x0) })
	arriba, abajo, altos := math.Inf(1), math.Inf(-1), 0.0
	for i := range cajas {
		c := &cajas[i]
		arriba, abajo = min(arriba, c.y0), max(abajo, c.y1)
		altos += c.y1 - c.y0
	}
	nf := 1
	if n := float64(len(cajas)); abajo > arriba && altos > 0 && altos < math.Inf(1) {
		nf = int(recortar((abajo-arriba)*n/(2*altos), 1, n))
	}
	porFranja := float64(nf) / (abajo - arriba)
	franja := func(y float64) int {
		if nf == 1 {
			return 0
		}
		return min(int((y-arriba)*porFranja), nf-1)
	}
	// Las franjas, seguidas en una sola lista. Las cajas suman como mucho 2·nf·(altura media)/(alto de franja) + n lugares.
	ini := make([]int32, nf+1)
	for i := range cajas {
		for f, u := franja(cajas[i].y0), franja(cajas[i].y1); f <= u; f++ {
			ini[f+1]++
		}
	}
	for f := range nf {
		ini[f+1] += ini[f]
	}
	lugar := make([]int32, ini[nf])
	pon := slices.Clone(ini[:nf])
	for i := range cajas {
		for f, u := franja(cajas[i].y0), franja(cajas[i].y1); f <= u; f++ {
			lugar[pon[f]] = int32(i)
			pon[f]++
		}
	}
	pruebas, cortes := 1<<16+32*len(cajas), 1<<18
	for f := range nf {
		en := lugar[ini[f]:ini[f+1]]
		for a, ia := range en {
			ca := &cajas[ia]
			for _, ib := range en[a+1:] {
				cb := &cajas[ib]
				if cb.x0 >= ca.x1 {
					break
				}
				if pruebas--; pruebas < 0 {
					return nil
				}
				r := Rect{cb.x0, max(ca.y0, cb.y0), min(ca.x1, cb.x1), min(ca.y1, cb.y1)}
				if r.Y1 <= r.Y0 || franja(r.Y0) != f { // o ya se han visto en otra franja
					continue
				}
				ra, rb := raiz(ca.i), raiz(cb.i)
				if ra != rb && !separados(ps[ca.i].P, ps[cb.i].P) && seTocan(ps[ca.i].P, ps[cb.i].P, r, &cortes) {
					padre[ra] = int32(rb)
				}
			}
		}
	}
	// Sentido de cada grupo: el de la suma de sus áreas (el contorno de fuera manda sobre sus agujeros).
	suma := make([]float64, len(ps))
	for i, a := range areas {
		suma[raiz(i)] += a
	}
	pos, neg = 0, 0
	for _, a := range suma {
		if a > 0 {
			pos++
		} else if a < 0 {
			neg++
		}
	}
	if pos == 0 || neg == 0 {
		return nil
	}
	inv := make([]bool, len(ps))
	for i := range ps {
		a := suma[raiz(i)]
		inv[i] = a != 0 && (a > 0) != (pos >= neg)
	}
	return inv
}

// maxLadosPieza: vértices de una pieza para la que se mira si es convexa.
const maxLadosPieza = 8

// separados dice si a y b son dos piezas convexas cuyos interiores no se pisan, aunque compartan un borde: alguno de sus
// lados deja a la otra fuera. Con holgura para lo que redondean las coordenadas del fichero, mucho menos que un píxel.
func separados(a, b []float64) bool {
	const holgura = 1e-3
	if len(a) > 2*maxLadosPieza+2 || len(b) > 2*maxLadosPieza+2 {
		return false
	}
	ga, gb := giroConvexo(a), giroConvexo(b)
	return ga != 0 && gb != 0 && (ladoSepara(a, b, ga, holgura) || ladoSepara(b, a, gb, holgura))
}

// giroConvexo: 1 o -1 según el sentido en que gira un contorno convexo, y 0 si no lo es.
func giroConvexo(p []float64) float64 {
	n := len(p) / 2
	giro, vuelta := 0.0, 0.0
	ax, ay := 0.0, 0.0
	for k := n - 1; k >= 0 && ax == 0 && ay == 0; k-- { // el último lado que no sea un punto
		j := (k + 1) % n
		ax, ay = p[2*j]-p[2*k], p[2*j+1]-p[2*k+1]
	}
	for k := range n {
		j := (k + 1) % n
		bx, by := p[2*j]-p[2*k], p[2*j+1]-p[2*k+1]
		if bx == 0 && by == 0 {
			continue
		}
		c := ax*by - ay*bx
		if c*giro < 0 || c == 0 && ax*bx+ay*by < 0 {
			return 0
		}
		if c != 0 {
			giro = math.Copysign(1, c)
		}
		vuelta += math.Atan2(c, ax*bx+ay*by)
		ax, ay = bx, by
	}
	if math.Abs(vuelta) > 3*math.Pi { // da más de una vuelta
		return 0
	}
	return giro
}

// ladoSepara: todo b queda por fuera de algún lado de a, que es convexo y gira hacia giro.
func ladoSepara(a, b []float64, giro, holgura float64) bool {
	n := len(a) / 2
	for k := range n {
		j := (k + 1) % n
		dx, dy := a[2*j]-a[2*k], a[2*j+1]-a[2*k+1]
		l := math.Hypot(dx, dy)
		if l == 0 {
			continue
		}
		fuera := true
		for q := 0; q+1 < len(b) && fuera; q += 2 {
			fuera = (dx*(b[q+1]-a[2*k+1])-dy*(b[q]-a[2*k]))*giro <= holgura*l
		}
		if fuera {
			return true
		}
	}
	return false
}

// seTocan dice si dos contornos cerrados se tocan, se cortan o uno contiene al otro. r es el corte de sus cajas.
// cortes: pares de aristas que quedan por mirar; si se acaban, se supone que sí.
func seTocan(a, b []float64, r Rect, cortes *int) bool {
	// Lo más común, un agujero: basta un vértice.
	if dentroDe(a, b[0], b[1]) || dentroDe(b, a[0], a[1]) {
		return true
	}
	// Si no se corta ninguna arista, ninguno está ni en parte dentro del otro.
	fuera := func(x0, y0, x1, y1 float64) bool {
		return max(x0, x1) < r.X0 || min(x0, x1) > r.X1 || max(y0, y1) < r.Y0 || min(y0, y1) > r.Y1
	}
	lado := func(x0, y0, x1, y1, x, y float64) float64 { return (x1-x0)*(y-y0) - (x-x0)*(y1-y0) }
	na, nb := len(a)/2, len(b)/2
	x0, y0 := a[2*na-2], a[2*na-1]
	for i := 0; i < na; i++ {
		x1, y1 := a[2*i], a[2*i+1]
		if !fuera(x0, y0, x1, y1) {
			if *cortes -= nb; *cortes < 0 {
				return true
			}
			u0, v0 := b[2*nb-2], b[2*nb-1]
			for j := 0; j < nb; j++ {
				u1, v1 := b[2*j], b[2*j+1]
				if max(u0, u1) >= min(x0, x1) && min(u0, u1) <= max(x0, x1) && max(v0, v1) >= min(y0, y1) && min(v0, v1) <= max(y0, y1) &&
					lado(x0, y0, x1, y1, u0, v0)*lado(x0, y0, x1, y1, u1, v1) <= 0 && lado(u0, v0, u1, v1, x0, y0)*lado(u0, v0, u1, v1, x1, y1) <= 0 {
					return true
				}
				u0, v0 = u1, v1
			}
		}
		x0, y0 = x1, y1
	}
	return false
}

// dentroDe: el punto está dentro del contorno cerrado p (paridad).
func dentroDe(p []float64, x, y float64) bool {
	n := len(p) / 2
	d := false
	x0, y0 := p[2*n-2], p[2*n-1]
	for k := 0; k < n; k++ {
		x1, y1 := p[2*k], p[2*k+1]
		if (y0 <= y) != (y1 <= y) && x < x0+(x1-x0)*(y-y0)/(y1-y0) {
			d = !d
		}
		x0, y0 = x1, y1
	}
	return d
}

// CajaUsuario devuelve la caja del trazado (con los puntos de control) transformada por m.
func (t *Trazado) Caja(m Matriz) Rect {
	r := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for k := 0; k+1 < len(t.P); k += 2 {
		x, y := m.Aplicar(t.P[k], t.P[k+1])
		r.X0 = min(r.X0, x)
		r.X1 = max(r.X1, x)
		r.Y0 = min(r.Y0, y)
		r.Y1 = max(r.Y1, y)
	}
	return r
}
