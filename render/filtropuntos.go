package render

import (
	"math"
	"slices"
	"sync"
)

// filtroPuntos: what each point of something composed point by point has to go through: the soft mask and the clip. They are
// worked out one row at a time, as the rows are composed. A coverage of the whole tile for each group, one for the mask, one
// for the clip and one for both, cost more than the blending itself.
type filtroPuntos struct {
	masc *Cobertura // the soft mask, nil if none
	tr   *tramos    // the clip as intervals, or
	rec  *Cobertura // as coverage. Both nil: none, or a rectangle of whole pixels, which is already in the zone
	zona IRect
}

// filtroPuntos gives the current soft mask and clip.
func (it *Interprete) filtroPuntos() filtroPuntos {
	f := filtroPuntos{masc: it.gs.Mascara}
	switch rc := it.gs.Rec; {
	case rc.esRect():
	case rc.tr != nil && rc.lista.Load() == nil && rc.marco == nil:
		f.tr = rc.tramos()
	default:
		f.rec = rc.cobertura()
	}
	return f
}

// en limits f to zona and returns what is left of it.
func (f *filtroPuntos) en(zona IRect) IRect {
	if f.masc != nil {
		zona = zona.Interseca(f.masc.R)
	}
	if f.rec != nil {
		zona = zona.Interseca(f.rec.R)
	}
	f.zona = zona
	return zona
}

// filaFiltro: the row of a filtroPuntos being composed. Each worker has its own.
type filaFiltro struct {
	*filtroPuntos
	masc []float32 // the mask's row, expanded, and which one it is
	y    int
	buf  []float32
}

var poolFiltro = sync.Pool{New: func() any { return new(filaFiltro) }}

func (f *filtroPuntos) filas() *filaFiltro {
	w := f.zona.W()
	g := poolFiltro.Get().(*filaFiltro)
	g.filtroPuntos, g.y = f, math.MinInt
	g.buf, g.masc = slices.Grow(g.buf[:0], w)[:w], slices.Grow(g.masc[:0], w)[:w]
	if f.masc == nil {
		for i := range g.masc {
			g.masc[i] = 1
		}
	}
	return g
}

func (g *filaFiltro) soltar() {
	g.filtroPuntos = nil
	poolFiltro.Put(g)
}

// deMascara gives the mask's opacity at each point of row y.
func (g *filaFiltro) deMascara(y int) []float32 {
	m := g.filtroPuntos.masc
	if m == nil {
		return g.masc
	}
	if m.poca == nil {
		return m.A[(y-m.R.Y0)*m.R.W()+g.zona.X0-m.R.X0:][:g.zona.W()]
	}
	p := m.poca
	yp := (y - m.R.Y0) / puntosMascara
	if yp != g.y {
		g.y = yp
		fila := p.A[yp*p.R.W():][:p.R.W()]
		x, o := g.zona.X0-m.R.X0, g.masc
		for len(o) > 0 && x%puntosMascara != 0 {
			o[0] = fila[x/puntosMascara]
			x, o = x+1, o[1:]
		}
		for _, v := range fila[x/puntosMascara:] {
			if len(o) < puntosMascara {
				for i := range o {
					o[i] = v
				}
				break
			}
			*(*[puntosMascara]float32)(o) = [puntosMascara]float32{v, v, v, v}
			o = o[puntosMascara:]
		}
	}
	return g.masc
}

// fila gives what gets through at each point of row y of the zone, right between a and b; outside, nothing does.
func (g *filaFiltro) fila(y int) (mk []float32, a, b int) {
	w := g.zona.W()
	m := g.deMascara(y)
	if g.rec != nil {
		for i, v := range g.rec.A[(y-g.rec.R.Y0)*g.rec.R.W()+g.zona.X0-g.rec.R.X0:][:w] {
			g.buf[i] = v * m[i]
		}
		return g.buf, 0, w
	}
	if g.tr == nil {
		return m, 0, w
	}
	// [a, b): from the first point the clip touches to the last. [da, db): those it covers whole, when each subrow is a single
	// interval.
	x0, x1 := float64(g.zona.X0), float64(g.zona.X1)
	a, b = w, 0
	da, db := 0, w
	for sy := y * SUB; sy < (y+1)*SUB; sy++ {
		f := g.tr.fila(sy)
		if len(f) == 0 || f[0] >= x1 || f[len(f)-1] <= x0 {
			db = 0
			continue
		}
		l, r := max(f[0], x0), min(f[len(f)-1], x1)
		a, b = min(a, int(math.Floor(l))-g.zona.X0), max(b, int(math.Ceil(r))-g.zona.X0)
		if len(f) == 2 && g.tr.weight(sy) == 1.0/SUB {
			da, db = max(da, int(math.Ceil(l))-g.zona.X0), min(db, int(math.Floor(r))-g.zona.X0)
		} else {
			db = 0
		}
	}
	if a >= b {
		return nil, 0, 0
	}
	if da == a && db == b {
		return m, a, b
	}
	if da >= db {
		da, db = b, b
	}
	clear(g.buf[a:da])
	clear(g.buf[db:b])
	xa, xb := float64(da+g.zona.X0), float64(db+g.zona.X0)
	for sy := y * SUB; sy < (y+1)*SUB; sy++ {
		f, w := g.tr.fila(sy), g.tr.weight(sy)
		for i := 0; i+1 < len(f); i += 2 {
			sumarSubfila(g.buf, g.zona.X0, max(f[i], x0), min(f[i+1], x1, xa), w)
			sumarSubfila(g.buf, g.zona.X0, max(f[i], x0, xb), min(f[i+1], x1), w)
		}
	}
	for x := a; x < da; x++ {
		g.buf[x] *= m[x]
	}
	copy(g.buf[da:db], m[da:db])
	for x := db; x < b; x++ {
		g.buf[x] *= m[x]
	}
	return g.buf, a, b
}
