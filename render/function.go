package render

import (
	"cmp"
	"math"
	"slices"

	"pugarte7pdf/pdf"
)

// Funcion es una función PDF de m entradas y n salidas.
type Funcion interface {
	Eval(in []float64, out []float64)
	NumSalidas() int
}

// funcionLeida es una función ya leída (nil si no vale) con lo que cuenta para los topes.
type funcionLeida struct {
	usada
	f       Funcion
	juntas  int // funciones que junta, ella incluida
	niveles int
	datos   int // octetos de sus muestras
}

func (v *funcionLeida) uso() usada   { return v.usada }
func (v *funcionLeida) octetos() int { return v.datos }

const (
	// maxFunciones: las que puede juntar una, sumando todos los niveles. Una cosida o una lista puede contenerse a sí misma,
	// o repetir la misma muchas veces en cada nivel.
	maxFunciones = 1 << 14
	// maxNivelesFuncion: unas dentro de otras.
	maxNivelesFuncion = 17
	// maxNumerosFuncion: los que se leen de cada lista que describe sus entradas o sus salidas.
	maxNumerosFuncion = 1 << 12
)

// lectorFuncion lee una función (diccionario, stream o array de funciones) y las que lleva dentro, cada una una sola vez.
type lectorFuncion struct {
	c        *Caches
	d        *pdf.Doc
	abiertas []any // las que se están leyendo, de fuera adentro
	hondo    bool  // se ha pasado de maxNivelesFuncion
}

func (l *lectorFuncion) leer(o any) *funcionLeida {
	nada := &funcionLeida{juntas: 1, niveles: 1}
	o = l.d.Resolver(o)
	k, ok := claveObj(o)
	if !ok {
		return nada
	}
	v := l.deDatos(o, k)
	if v == nil {
		v = l.compuesta(o, k)
	}
	if v != nil && len(l.abiertas)+v.niveles > maxNivelesFuncion {
		l.hondo = true
		return nada
	}
	return v
}

// deDatos lee una de muestras o un programa, que no llevan otras dentro. Pueden ser grandes: las lee un solo hilo. nil si es
// de otro tipo.
func (l *lectorFuncion) deDatos(o, k any) *funcionLeida {
	d, c := l.d, l.c
	st, ok := o.(*pdf.Stream)
	if !ok {
		return nil
	}
	tipo, _ := pdf.Int(d.Resolver(st.Dict["FunctionType"]))
	if tipo != 0 && tipo != 4 {
		return nil
	}
	return unaVez(c, c.funciones, k, func() *funcionLeida {
		v := &funcionLeida{juntas: 1, niveles: 1}
		dom, rng := numsHasta(d, st.Dict["Domain"], maxNumerosFuncion), numsHasta(d, st.Dict["Range"], maxNumerosFuncion)
		if tipo == 4 {
			if b, err := c.inflar(d, st, st.Tope()); err == nil {
				v.f = CompilarPS(b, dom, rng)
			}
			return v
		}
		v.f = c.leerMuestreada(d, st, dom, rng)
		if m, ok := v.f.(*funcMuestreada); ok {
			v.datos = len(m.datos)
		}
		return v
	}, func(v *funcionLeida) { c.marcar(&v.usada) })
}

// compuesta lee una de las demás.
func (l *lectorFuncion) compuesta(o, k any) *funcionLeida {
	c := l.c
	c.mu.Lock()
	v := c.funciones[k]
	if v != nil {
		c.marcar(&v.usada)
	}
	c.mu.Unlock()
	if v != nil {
		return v
	}
	v = &funcionLeida{juntas: 1, niveles: 1}
	if len(l.abiertas) >= maxNivelesFuncion || slices.Contains(l.abiertas, k) {
		return v
	}
	l.abiertas = append(l.abiertas, k)
	v = l.leerCompuesta(o)
	l.abiertas = l.abiertas[:len(l.abiertas)-1]
	if l.hondo {
		return v // puede que valga con menos niveles por encima
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if otra := c.funciones[k]; otra != nil {
		return otra // la ha leído a la vez otro hilo: que todos usen la misma
	}
	c.marcar(&v.usada)
	c.funciones[k] = v
	return v
}

func (l *lectorFuncion) leerCompuesta(o any) *funcionLeida {
	d := l.d
	v := &funcionLeida{juntas: 1, niveles: 1}
	dentro := func(os pdf.Array) []Funcion {
		fs := make([]Funcion, 0, min(len(os), maxFunciones))
		for _, x := range os {
			g := l.leer(x)
			v.juntas += g.juntas
			v.niveles = max(v.niveles, 1+g.niveles)
			if g.f == nil || v.juntas > maxFunciones {
				return nil
			}
			fs = append(fs, g.f)
		}
		return fs
	}
	if a, ok := o.(pdf.Array); ok {
		if fs := dentro(a); len(fs) == 1 {
			v.f = fs[0] // con todas sus salidas
		} else if len(fs) > 1 {
			v.f = &funcArray{fs}
		}
		return v
	}
	dic := d.Dic(o)
	dom, rng := numsHasta(d, dic["Domain"], 2), numsHasta(d, dic["Range"], maxNumerosFuncion)
	switch tipo, _ := pdf.Int(d.Resolver(dic["FunctionType"])); tipo {
	case 2:
		c0 := numsHasta(d, dic["C0"], maxNumerosFuncion)
		c1 := numsHasta(d, dic["C1"], maxNumerosFuncion)
		if len(c0) == 0 {
			c0 = []float64{0}
		}
		if len(c1) == 0 {
			c1 = []float64{1}
		}
		n, _ := d.Num(dic["N"])
		v.f = &funcExp{dom: dom, rng: rng, c0: c0, c1: c1, n: n}
	case 3:
		fs := dentro(d.Arr(dic["Functions"]))
		if limites := numsHasta(d, dic["Bounds"], max(len(fs)-1, 0)); len(fs) > 0 && len(limites) == len(fs)-1 {
			v.f = nuevaCosida(dom, rng, fs, limites, numsHasta(d, dic["Encode"], 2*len(fs)))
		}
	}
	return v
}

// numsHasta da los n primeros números de una lista. Puede tener un millón, y ser la misma en miles de objetos.
func numsHasta(d *pdf.Doc, o any, n int) []float64 {
	a := d.Arr(o)
	return d.Nums(a[:min(len(a), n)])
}

type funcArray struct{ fs []Funcion }

func (f *funcArray) NumSalidas() int { return len(f.fs) }
func (f *funcArray) Eval(in, out []float64) {
	var buf [8]float64
	for k, g := range f.fs {
		tmp := buf[:]
		if n := g.NumSalidas(); n > len(tmp) {
			tmp = make([]float64, n)
		}
		g.Eval(in, tmp[:g.NumSalidas()])
		if k < len(out) {
			out[k] = tmp[0]
		}
	}
}

func recortar(x, a, b float64) float64 {
	if x < a {
		return a
	}
	if x > b {
		return b
	}
	return x
}

type funcExp struct {
	dom, rng []float64
	c0, c1   []float64
	n        float64
}

func (f *funcExp) NumSalidas() int { return len(f.c0) }
func (f *funcExp) Eval(in, out []float64) {
	x := in[0]
	if len(f.dom) >= 2 {
		x = recortar(x, f.dom[0], f.dom[1])
	}
	var p float64
	switch f.n {
	case 1:
		p = x
	default:
		p = math.Pow(x, f.n)
	}
	for k := range f.c0 {
		if k >= len(out) {
			break
		}
		c1 := 1.0
		if k < len(f.c1) {
			c1 = f.c1[k]
		}
		v := f.c0[k] + p*(c1-f.c0[k])
		if 2*k+1 < len(f.rng) {
			v = recortar(v, f.rng[2*k], f.rng[2*k+1])
		}
		out[k] = v
	}
}

type funcCosida struct {
	dom, rng     []float64
	fs           []Funcion
	limites, enc []float64
	topes        []float64 // el mayor de los límites hasta cada uno: los mismos, si van en orden como manda la norma
}

func nuevaCosida(dom, rng []float64, fs []Funcion, limites, enc []float64) *funcCosida {
	topes := limites
	if !slices.IsSorted(limites) {
		topes = slices.Clone(limites)
		for k := 1; k < len(topes); k++ {
			topes[k] = max(topes[k], topes[k-1])
		}
	}
	return &funcCosida{dom: dom, rng: rng, fs: fs, limites: limites, enc: enc, topes: topes}
}

func (f *funcCosida) NumSalidas() int { return f.fs[0].NumSalidas() }
func (f *funcCosida) Eval(in, out []float64) {
	x := in[0]
	d0, d1 := 0.0, 1.0
	if len(f.dom) >= 2 {
		d0, d1 = f.dom[0], f.dom[1]
	}
	x = recortar(x, d0, d1)
	// El primero cuyo límite no se alcanza.
	k, _ := slices.BinarySearchFunc(f.topes, x, func(tope, x float64) int {
		if tope <= x {
			return -1
		}
		return 1
	})
	a, b := d0, d1
	if k > 0 && k-1 < len(f.limites) {
		a = f.limites[k-1]
	}
	if k < len(f.limites) {
		b = f.limites[k]
	}
	e0, e1 := 0.0, 1.0
	if 2*k+1 < len(f.enc) {
		e0, e1 = f.enc[2*k], f.enc[2*k+1]
	}
	t := e0
	if b != a {
		t = e0 + (x-a)*(e1-e0)/(b-a)
	}
	f.fs[k].Eval([]float64{t}, out)
	for i := range out {
		if 2*i+1 < len(f.rng) {
			out[i] = recortar(out[i], f.rng[2*i], f.rng[2*i+1])
		}
	}
}

// maxQuiebres: los que se cuentan, como mucho, en un trozo de función.
const maxQuiebres = 1 << 16

// quiebres añade a xs los puntos entre a y b donde puede saltar o doblarse f, de una entrada. false si no se saben: en un programa
// pueden estar en cualquier sitio.
func quiebres(f Funcion, a, b float64, xs []float64) ([]float64, bool) {
	switch f := f.(type) {
	case *funcExp:
		return xs, true
	case *funcArray:
		sabidos := true
		for _, g := range f.fs {
			if xs, sabidos = quiebres(g, a, b, xs); !sabidos {
				break
			}
		}
		return xs, sabidos
	case *funcMuestreada:
		if len(f.tam) != 1 {
			return xs, false
		}
		// Las muestras, menos la primera y la última.
		x0, e0 := f.dom[0], f.enc[0]
		k := (f.enc[1] - e0) / (f.dom[1] - x0)
		if k == 0 || k != k {
			return xs, true
		}
		p, q := e0+(a-x0)*k, e0+(b-x0)*k
		p, q = math.Ceil(max(min(p, q), 1)), math.Floor(min(max(p, q), float64(f.tam[0]-2)))
		if q-p > float64(maxQuiebres-len(xs)) {
			return xs, false
		}
		for ; p <= q; p++ {
			xs = append(xs, x0+(p-e0)/k)
		}
		return xs, true
	case *funcCosida:
		ini, fin := 0.0, 1.0
		if len(f.dom) >= 2 {
			ini, fin = f.dom[0], f.dom[1]
		}
		desde, tope := ini, ini // de dónde a dónde valdría la función k, y desde dónde vale
		for k, g := range f.fs {
			hasta, corte := fin, fin
			if k < len(f.limites) {
				hasta, corte = f.limites[k], f.topes[k]
				if corte >= a && corte <= b {
					xs = append(xs, corte)
				}
			}
			e0, e1 := 0.0, 1.0
			if 2*k+1 < len(f.enc) {
				e0, e1 = f.enc[2*k], f.enc[2*k+1]
			}
			p, q := max(a, tope), min(b, corte)
			if m := (e1 - e0) / (hasta - desde); p < q && m != 0 && !math.IsInf(m, 0) && m == m {
				p, q = e0+(p-desde)*m, e0+(q-desde)*m
				n, sabidos := len(xs), false
				if xs, sabidos = quiebres(g, min(p, q), max(p, q), xs); !sabidos {
					return xs, false
				}
				for i := range xs[n:] {
					xs[n+i] = desde + (xs[n+i]-e0)/m
				}
			}
			if len(xs) > maxQuiebres {
				return xs, false
			}
			desde, tope = hasta, corte
		}
		return xs, true
	}
	return xs, false
}

type funcMuestreada struct {
	dom, rng, enc, dec []float64
	tam                []int
	bps                int
	n                  int
	datos              []byte // tal cual: pueden ser unos cuantos megas
	maxv               float64
}

// maxMuestras: valores de la tabla de una función.
const maxMuestras = 1 << 26

func (c *Caches) leerMuestreada(d *pdf.Doc, st *pdf.Stream, dom, rng []float64) Funcion {
	dic := st.Dict
	m := len(dom) / 2
	n := len(rng) / 2
	tam := []int{}
	for _, v := range numsHasta(d, dic["Size"], m) {
		tam = append(tam, int(v))
	}
	if m == 0 || n == 0 || len(tam) < m {
		return nil
	}
	bps, _ := pdf.Int(d.Resolver(dic["BitsPerSample"]))
	switch bps {
	case 1, 2, 4, 8, 12, 16, 24, 32:
	default:
		return nil
	}
	enc := numsHasta(d, dic["Encode"], 2*m)
	if len(enc) < 2*m {
		enc = nil
		for _, t := range tam {
			enc = append(enc, 0, float64(t-1))
		}
	}
	dec := numsHasta(d, dic["Decode"], 2*n)
	if len(dec) < 2*n {
		dec = rng
	}
	total := n
	for _, t := range tam {
		if t <= 0 || t > maxMuestras/total {
			return nil
		}
		total *= t
	}
	largo := (total*bps + 7) / 8
	datos, err := c.inflar(d, st, min(largo, st.Tope()))
	if err != nil || len(datos) < largo {
		return nil
	}
	return &funcMuestreada{dom: dom, rng: rng, enc: enc, dec: dec, tam: tam, bps: bps, n: n,
		datos: datos[:largo], maxv: float64(uint64(1)<<bps - 1)}
}

// muestra da la i, de 0 a 1.
func (f *funcMuestreada) muestra(i int) float64 {
	if f.bps == 8 {
		return deOcteto[f.datos[i]]
	}
	return f.muestraBits(i)
}

func (f *funcMuestreada) muestraBits(i int) float64 {
	pos, fin := i*f.bps, (i+1)*f.bps
	var v uint64
	for k := pos >> 3; k < (fin+7)>>3; k++ {
		v = v<<8 | uint64(f.datos[k])
	}
	return float64(v>>(-fin&7)&(1<<f.bps-1)) / f.maxv
}

var deOcteto = func() (t [256]float64) {
	for i := range t {
		t[i] = float64(i) / 255
	}
	return
}()

func (f *funcMuestreada) NumSalidas() int { return f.n }
func (f *funcMuestreada) Eval(in, out []float64) {
	m := len(f.tam)
	if m > maxMultilineal {
		f.evalSimplex(in, out)
		return
	}
	// Interpolación multilineal.
	var idx [maxMultilineal]int
	var frac [maxMultilineal]float64
	for i := 0; i < m; i++ {
		e := f.lugar(i, in)
		fl := math.Floor(e)
		idx[i] = int(fl)
		frac[i] = e - fl
		if idx[i] >= f.tam[i]-1 {
			idx[i] = f.tam[i] - 1
			frac[i] = 0
		}
	}
	for j := 0; j < f.n && j < len(out); j++ {
		out[j] = 0
	}
	esquinas := 1 << m
	for c := 0; c < esquinas; c++ {
		peso := 1.0
		off := 0
		mult := 1
		for i := 0; i < m; i++ {
			k := idx[i]
			if c>>i&1 == 1 {
				if frac[i] == 0 {
					peso = 0
					break
				}
				peso *= frac[i]
				k++
			} else {
				peso *= 1 - frac[i]
			}
			off += k * mult
			mult *= f.tam[i]
		}
		if peso == 0 {
			continue
		}
		for j := 0; j < f.n && j < len(out); j++ {
			out[j] += peso * f.muestra(off*f.n+j)
		}
	}
	for j := 0; j < f.n && j < len(out); j++ {
		v := f.dec[2*j] + out[j]*(f.dec[2*j+1]-f.dec[2*j])
		out[j] = recortar(v, f.rng[2*j], f.rng[2*j+1])
	}
}

// maxMultilineal: con más entradas, las esquinas del cubo son demasiadas para sumarlas todas en cada punto.
const maxMultilineal = 8

// lugar da por dónde cae la entrada i entre las muestras de su eje.
func (f *funcMuestreada) lugar(i int, in []float64) float64 {
	x := 0.0
	if i < len(in) {
		x = in[i]
	}
	x = recortar(x, f.dom[2*i], f.dom[2*i+1])
	e := f.enc[2*i]
	if f.dom[2*i+1] != f.dom[2*i] {
		e += (x - f.dom[2*i]) * (f.enc[2*i+1] - f.enc[2*i]) / (f.dom[2*i+1] - f.dom[2*i])
	}
	return recortar(e, 0, float64(f.tam[i]-1))
}

// evalSimplex interpola en el tetraedro (de m dimensiones) donde cae el punto, que solo tiene m+1 esquinas: se va de la
// primera a la última del cubo por los ejes de mayor a menor parte decimal.
func (f *funcMuestreada) evalSimplex(in, out []float64) {
	type eje struct {
		frac float64
		paso int
	}
	ejes := make([]eje, 0, len(f.tam))
	off, mult := 0, 1
	for i, t := range f.tam {
		e := f.lugar(i, in)
		k := min(int(e), max(t-2, 0))
		off += k * mult
		if r := e - float64(k); r > 0 {
			ejes = append(ejes, eje{r, mult})
		}
		mult *= t
	}
	slices.SortStableFunc(ejes, func(a, b eje) int { return cmp.Compare(b.frac, a.frac) })
	n := min(f.n, len(out))
	clear(out[:n])
	ant := 1.0
	for k := 0; k <= len(ejes); k++ {
		sig := 0.0
		if k < len(ejes) {
			sig = ejes[k].frac
		}
		for j := range n {
			out[j] += (ant - sig) * f.muestra(off*f.n+j)
		}
		if k < len(ejes) {
			off += ejes[k].paso
		}
		ant = sig
	}
	for j := range n {
		out[j] = recortar(f.dec[2*j]+out[j]*(f.dec[2*j+1]-f.dec[2*j]), f.rng[2*j], f.rng[2*j+1])
	}
}
