package render

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"slices"
	"testing"
)

// Un trazado enorme sin guiones, trazado por tramos (aplanando y haciendo contornos a la vez), deja los
// mismos segmentos, en el mismo orden y con la misma caja, que aplanándolo entero primero.
func TestTrazarPorTramos(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	viejo := sinTramos
	defer func() { sinTramos = viejo }()
	for caso := 0; caso < 12; caso++ {
		var tr Trazado
		n := 1<<17 + r.Intn(1<<16)
		// Pocos subtrazados largos o muchos cortos (en Trazar, por debajo de 4096 polilíneas se traza en
		// secuencia).
		largo := []int{3, 40, 100000}[caso%3]
		x, y := 500.0, 500.0
		for k := 0; len(tr.Ops) < n; k++ {
			if k%largo == 0 || r.Intn(200) == 0 {
				x, y = r.Float64()*1000, r.Float64()*1000
				tr.Mover(x, y)
				if r.Intn(50) == 0 {
					continue // subtrazado de un punto
				}
			}
			switch r.Intn(10) {
			case 0:
				tr.Curva(x+r.Float64()*20-10, y+r.Float64()*20-10, x+r.Float64()*20-10, y+r.Float64()*20-10, x+r.Float64()*20-10, y+r.Float64()*20-10)
			case 1:
				tr.Cerrar()
			case 2:
				tr.Linea(x, y) // punto repetido
			case 3:
				tr.Rect(x, y, r.Float64()*5, r.Float64()*5)
			default:
				x, y = x+r.Float64()*10-5, y+r.Float64()*10-5
				tr.Linea(x, y)
			}
		}
		e := Estilo{Ancho: []float64{0, 0.1, 1, 3}[caso%4], Cap: r.Intn(3), Join: r.Intn(3), Inglete: 10}
		if caso%5 == 4 {
			e.Guiones = []float64{0.001, 0.001} // mucho más fino que un píxel: línea continua con menos tinta
		}
		ctm := Matriz{1, 0, 0, -1, 0, 1000}
		if caso%2 == 1 {
			ctm = Matriz{0.6, 0.3, -0.2, 0.8, 10, 20}
		}
		trazar := func(tramos bool) (*Lineas, float64) {
			sinTramos = !tramos
			l := NuevasLineas()
			l.Add(1, 2, 3, 4) // algo de antes
			c := tr           // cada uno con su propia memoria de aplanar
			c.bufOut, c.bufP, c.bufPPar = nil, nil, nil
			tinta := Trazar(&c, ctm, e, l)
			return l, tinta
		}
		a, ta := trazar(true)
		b, tb := trazar(false)
		sa, sb := slices.Concat(a.listas()...), slices.Concat(b.listas()...)
		if len(sa) == 0 || ta != tb || !slices.Equal(sa, sb) || a.MinX != b.MinX || a.MinY != b.MinY ||
			a.MaxX != b.MaxX || a.MaxY != b.MaxY {
			t.Fatalf("caso %d (%+v): por tramos %d floats, tinta %v, caja %v %v %v %v; entero %d, tinta %v, caja %v %v %v %v",
				caso, e, len(sa), ta, a.MinX, a.MinY, a.MaxX, a.MaxY, len(sb), tb, b.MinX, b.MinY, b.MaxX, b.MaxY)
		}
		if math.IsInf(a.MinX, 0) {
			t.Fatal("sin caja")
		}
	}
}

// Trazos de longitud cero (8.5.3.2): solo pintan con remates redondos; un moveto suelto, nunca. Un guion de
// longitud cero sí pinta con remates cuadrados, orientado como la línea.
func TestTrazoLongitudCero(t *testing.T) {
	area := func(tr *Trazado, e Estilo) float64 {
		l := NuevasLineas()
		Trazar(tr, Identidad, e, l)
		c := Rasterizar(l, IRect{0, 0, 100, 100}, false)
		if c == nil {
			return 0
		}
		s := 0.0
		for _, v := range c.A {
			s += float64(v)
		}
		return s
	}
	for _, ancho := range []float64{0.2, 1, 10} {
		circ := math.Pi * ancho * ancho / 4
		for cap, quiero := range []float64{0, circ, 0} {
			punto := &Trazado{}
			punto.Mover(50.3, 50.6)
			punto.Linea(50.3, 50.6)
			if a := area(punto, Estilo{Ancho: ancho, Cap: cap}); math.Abs(a-quiero) > 0.12*circ {
				t.Errorf("punto de ancho %g con remate %d: área %g, se esperaba %g", ancho, cap, a, quiero)
			}
			suelto := &Trazado{}
			suelto.Mover(50.3, 50.6)
			if a := area(suelto, Estilo{Ancho: ancho, Cap: cap}); a != 0 {
				t.Errorf("moveto suelto con remate %d: área %g", cap, a)
			}
		}
	}
	linea := &Trazado{}
	linea.Mover(10, 10)
	linea.Linea(70, 70)
	// Cuadrados de 4x4 cada 20 unidades: a 0, 20, 40, 60 y 80 de una línea de 84,85.
	if a := area(linea, Estilo{Ancho: 4, Cap: 2, Guiones: []float64{0, 20}}); math.Abs(a-5*16) > 17 {
		t.Errorf("guiones de longitud cero con remate cuadrado: área %g, se esperaba 80", a)
	}
}

// El trazo enorme que acumula sin guardar segmentos da la misma cobertura que el camino normal si no mira dónde se pisa, menos
// lo poquísimo que ponen y quitan las esquinas de los más finos.
func TestTrazarDirecto(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	lim := IRect{0, 0, 400, 300}
	for caso := range 6 {
		var tr Trazado
		x, y := 200.0, 150.0
		for k := 0; len(tr.Ops) < 1<<19+1000; k++ {
			if k%[]int{5, 5000}[caso%2] == 0 {
				x, y = r.Float64()*440-20, r.Float64()*340-20
				tr.Mover(x, y)
			}
			if r.Intn(20) == 0 {
				tr.Curva(x+1, y+2, x+3, y-1, x+2, y+1)
			} else {
				x, y = x+r.Float64()*2-1, y+r.Float64()*2-1
				tr.Linea(x, y)
			}
		}
		e := Estilo{Ancho: []float64{0.02, 0.6, 0.01}[caso/2], Cap: caso % 3, Join: caso % 3, Inglete: 10}
		ctm := Matriz{1, 0, 0, -1, 0, 300}
		a, ok := trazarDirecto(&tr, ctm, e, lim)
		if !ok {
			if runtime.NumCPU() == 1 {
				t.Skip("un núcleo")
			}
			t.Fatal("no lo ha aprovechado")
		}
		l := NuevasLineas()
		if tinta := Trazar(&tr, ctm, e, l); tinta != 1 {
			t.Fatal("tinta", tinta)
		}
		l.mirar = false
		b := Rasterizar(l, lim, false)
		en := func(c *Cobertura, x, y int) float32 {
			if x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
				return 0
			}
			f := y - c.R.Y0
			if c.Fil != nil && (int32(x-c.R.X0) < c.Fil[2*f] || int32(x-c.R.X0) > c.Fil[2*f+1]) {
				return 0
			}
			return c.A[f*c.R.W()+x-c.R.X0]
		}
		for y := range 300 {
			for x := range 400 {
				if p, q := en(a, x, y), en(b, x, y); absF(p-q) > 0.015 {
					t.Fatalf("caso %d: en %d,%d da %v y debe ser %v", caso, x, y, p, q)
				}
			}
		}
	}
	// Los que no le tocan, se los deja a los demás.
	var tr Trazado
	tr.Mover(0, 0)
	tr.Linea(9, 9)
	if _, ok := trazarDirecto(&tr, Identidad, Estilo{Ancho: 1}, lim); ok {
		t.Fatal("un trazo pequeño no va por aquí")
	}
}

// Un trazo de cientos de miles de piezas que pasan dos veces por el mismo sitio no pinta más que una vez.
func TestTrazoEnormeQueSePisa(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("0.5 w ")
	for k := range 1<<19/3 + 1000 {
		x, y := 2*(k%50), k/50%100
		fmt.Fprintf(&b, "%d %d.5 m %d %d.5 l %d %d.5 l ", x, y, x+1, y, x, y)
	}
	b.WriteString("S")
	l := pintar30(b.Bytes(), nil)
	for _, p := range [][2]int{{0, 0}, {20, 50}, {98, 99}, {50, 3}} {
		if a, hueco := alfa30(l, p[0], p[1]), alfa30(l, p[0]+1, p[1]); a < 0.49 || a > 0.51 || hueco > 0.01 {
			t.Errorf("en %d, %d: %.3f y al lado %.3f, tenía que ser 0.5 y 0", p[0], p[1], a, hueco)
		}
	}
}

// Un trazado grande crece sin perder nada de lo que llevaba.
func TestTrazadoCrece(t *testing.T) {
	var tr Trazado
	for k := range 200000 {
		if k%7 == 0 {
			tr.Mover(float64(k), -float64(k))
		} else {
			tr.Linea(float64(k), -float64(k))
		}
	}
	if len(tr.Ops) != 200000 || len(tr.P) != 400000 {
		t.Fatal(len(tr.Ops), len(tr.P))
	}
	for k, op := range tr.Ops {
		if (op == opMover) != (k%7 == 0) || tr.P[2*k] != float64(k) || tr.P[2*k+1] != -float64(k) {
			t.Fatal("cambia en", k)
		}
	}
}

func coberturaEn(c *Cobertura, x, y int) float32 {
	if x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
		return 0
	}
	return c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0]
}

// Saltarse los guiones que no se ven no cambia los que se ven, y una línea larguísima no deja sin pintar las siguientes.
func TestGuionesLejanos(t *testing.T) {
	lim := IRect{0, 0, 200, 200}
	for caso, e := range []Estilo{
		{Ancho: 2, Guiones: []float64{3, 2}, Inglete: 10},
		{Ancho: 3, Guiones: []float64{5, 1, 0, 4}, Cap: 1, Fase: 2.5, Inglete: 10},
		{Ancho: 1, Guiones: []float64{4}, Cap: 2, Fase: 1, Inglete: 10},
	} {
		for _, p := range [][4]float64{{-30000, 20, 40000, 60}, {100, -9000, 90, 12000}, {10, 10, 50000, 45000}, {-9000, 500, 9000, 500}, {150, 100, -70000, 100}} {
			var tr Trazado
			tr.Mover(p[0], p[1])
			tr.Linea(p[2], p[3])
			tr.Linea(100, 150)
			a, b := NuevasLineas(), NuevasLineas()
			Trazar(&tr, Identidad, e, a, lim)
			Trazar(&tr, Identidad, e, b)
			ca, cb := Rasterizar(a, lim, false), Rasterizar(b, lim, false)
			for y := range lim.Y1 {
				for x := range lim.X1 {
					if va, vb := coberturaEn(ca, x, y), coberturaEn(cb, x, y); absF(va-vb) > 0.001 {
						t.Fatalf("caso %d %v: en %d, %d da %v y debe ser %v", caso, p, x, y, va, vb)
					}
				}
			}
		}
	}
	var tr Trazado
	for y := 10.0; y < 200; y += 40 {
		tr.Mover(20, y)
		tr.Linea(1e9, y)
	}
	l := NuevasLineas()
	Trazar(&tr, Identidad, Estilo{Ancho: 2, Guiones: []float64{3, 2}, Inglete: 10}, l, lim)
	c := Rasterizar(l, lim, false)
	if c == nil || c.R.Y1 < 170 || c.A[(170-c.R.Y0)*c.R.W()+21-c.R.X0] < 0.9 {
		t.Fatal("falta la última línea")
	}
}

// Por puntos, un trazo solo deja las piezas que se ven en su azulejo, y dentro queda la misma cobertura, a menos de un nivel: donde se
// cruzan bordes en un píxel, windings.go es aproximado.
func TestTrazoSoloLoVisible(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	var tr Trazado
	x, y := 500.0, 500.0
	tr.Mover(x, y)
	for k := 0; k < 20000; k++ {
		x, y = min(1000, max(0, x+r.Float64()*30-15)), min(1000, max(0, y+r.Float64()*30-15))
		tr.Linea(x, y)
	}
	for caso, e := range []Estilo{
		{Ancho: 3, Join: 1, Cap: 1, Inglete: 10},
		{Ancho: 6, Join: 0, Cap: 2, Inglete: 4},
		{Ancho: 2, Join: 2, Inglete: 10, Guiones: []float64{7, 3}},
	} {
		ctm := []Matriz{{1, 0, 0, -1, 0, 1000}, {2, .3, -.2, 1.5, 10, 20}, {.8, .5, -.5, .8, 200, 0}}[caso]
		px, py := ctm.Aplicar(x, y)
		lim := IRect{int(px) - 40, int(py) - 40, int(px) + 40, int(py) + 40}
		cubre := func(fino float64) (*Cobertura, int) {
			e.fino = fino
			l := NuevasLineas()
			Trazar(&tr, ctm, e, l, lim)
			return Rasterizar(l, lim, false).entera(), l.NSegs()
		}
		todo, _ := cubre(0)
		l := NuevasLineas()
		Trazar(&tr, ctm, e, l)
		n := l.NSegs()
		solo, m := cubre(16)
		if m == 0 || m*10 > n {
			t.Errorf("caso %d: quedan %d segmentos de %d", caso, m, n)
		}
		if todo.R != solo.R {
			t.Fatalf("caso %d: cajas %v y %v", caso, todo.R, solo.R)
		}
		pintado := 0
		for k, a := range todo.A {
			if a > 0 {
				pintado++
			}
			if d := math.Abs(float64(a - solo.A[k])); d > 1.0/255 {
				t.Fatalf("caso %d: en el píxel %d, %v con todo y %v con lo visible", caso, k, a, solo.A[k])
			}
		}
		if pintado == 0 {
			t.Errorf("caso %d: no se pinta nada", caso)
		}
	}
}
