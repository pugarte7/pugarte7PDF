package render

import (
	"math"

	"gopdf/pdf"
)

// EspacioColor convierte componentes de un espacio de color a RGB.
type EspacioColor interface {
	N() int
	RGB(c []float64) (float32, float32, float32)
	Inicial() []float64
}

type esGray struct{}
type esRGB struct{}
type esCMYK struct {
	deICC bool // está en lugar de un ICCBased
}

func (esGray) N() int { return 1 }
func (esGray) RGB(c []float64) (float32, float32, float32) {
	v := float32(recortar(c[0], 0, 1))
	return v, v, v
}
func (esGray) Inicial() []float64 { return []float64{0} }

func (esRGB) N() int { return 3 }
func (esRGB) RGB(c []float64) (float32, float32, float32) {
	return float32(recortar(c[0], 0, 1)), float32(recortar(c[1], 0, 1)), float32(recortar(c[2], 0, 1))
}
func (esRGB) Inicial() []float64 { return []float64{0, 0, 0} }

func (esCMYK) N() int { return 4 }
func (esCMYK) RGB(c []float64) (float32, float32, float32) {
	c0, c1, c2, c3 := cubierto(0, c[0]), cubierto(1, c[1]), cubierto(2, c[2]), cubierto(3, c[3])
	return fundirTintas(&c0, &c1, &c2, &c3)
}

// cubierto: qué parte del papel cubre la tinta j cuando se pide v, por canal. El punto impreso ocupa más que el pedido
// (ganancia de punto).
func cubierto(j int, v float64) (a [3]float32) {
	t := float32(recortar(v, 0, 1))
	for q := range a {
		g := &gananciaPunto[q][j]
		a[q] = t + t*(1-t)*(g[0]+g[1]*(1-2*t))
	}
	return
}

// fundirTintas: ecuaciones de Neugebauer, la media, en luz lineal, de los colores de las 16 combinaciones de tintas
// llenas, cada una con el peso de la parte del papel que cubre.
func fundirTintas(c, m, y, k *[3]float32) (float32, float32, float32) {
	var rgb [3]float32
	for q := range rgb {
		t := &mezclaTintas[q] // C M Y K en binario: se funde de la última a la primera
		var s [4]float32
		for i := range s {
			a := t[4*i] + (t[4*i+1]-t[4*i])*k[q]
			b := t[4*i+2] + (t[4*i+3]-t[4*i+2])*k[q]
			s[i] = a + (b-a)*y[q]
		}
		a, b := s[0]+(s[1]-s[0])*m[q], s[2]+(s[3]-s[2])*m[q]
		rgb[q] = luzASRGB(a + (b-a)*c[q])
	}
	return rgb[0], rgb[1], rgb[2]
}

// mezclaTintas: por canal, la luz lineal que devuelve cada combinación de tintas al 100% en offset sobre papel estucado
// (SWOP); el índice es C M Y K en binario. Las negativas son colores que sRGB no alcanza: el cian agota el rojo antes de
// llegar al 100%. gananciaPunto: por canal y tinta, cuánto más cubre un tono que su valor. Ajustadas por mínimos
// cuadrados a cómo se ven los tonos de imprenta en los lectores que usan un perfil.
var mezclaTintas = [3][16]float32{
	{1, 0.0163, 1.0134, 0.0109, 0.8439, 0.0122, 0.8672, 0.0109, -0.1925, -0.0155, -0.0911, -0.0160, 0.0291, -0.0034, 0.0397, -0.0057},
	{1, 0.0135, 0.8704, 0.0095, 0.0002, -0.0130, 0.0114, -0.0071, 0.4232, 0.0032, 0.3994, 0.0040, 0.0290, -0.0091, 0.0372, -0.0065},
	{1, 0.0136, 0.0001, -0.0070, 0.2601, -0.0045, 0.0199, -0.0077, 0.8575, 0.0152, 0.0841, -0.0042, 0.2916, 0, 0.0432, -0.0073},
}

var gananciaPunto = [3][4][2]float32{
	{{0.7327, 0.1939}, {0.5078, 0.1062}, {0.3701, 0.7212}, {0.7979, 0.1801}},
	{{0.5559, 0.2329}, {0.6465, 0.1462}, {0.7020, -0.1692}, {0.7479, 0.1417}},
	{{0.5163, -0.1211}, {0.5048, 0.1311}, {0.6715, 0.0362}, {0.7174, 0.1132}},
}

// luzASRGB es gammaSRGB con una tabla. Va por la raíz cuadrada: la curva es muy empinada cerca de cero.
func luzASRGB(v float32) float32 {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 1
	}
	x := float32(math.Sqrt(float64(v))) * pasosSRGB
	i := int(x)
	f := x - float32(i)
	return tablaSRGB[i] + (tablaSRGB[i+1]-tablaSRGB[i])*f
}

const pasosSRGB = 1024

var tablaSRGB = func() (t [pasosSRGB + 2]float32) {
	for i := range t {
		x := float64(i) / pasosSRGB
		t[i] = gammaSRGB(x * x)
	}
	return
}()

// claveCal: los parámetros de un espacio calibrado, para no volver a hacer sus tablas.
type claveCal struct {
	n     int
	gamma [3]float64
	m     [9]float64
	w     [3]float64
}

// leerCal: gris y RGB calibrados (8.6.5.2 y 8.6.5.3). Son como un perfil ICC de curvas y matriz; si dan lo mismo que sRGB,
// se quedan en él.
func leerCal(d *pdf.Doc, o any, n int) EspacioColor {
	var plano EspacioColor = esRGB{}
	if n == 1 {
		plano = esGray{}
	}
	p := d.Dic(o)
	if len(p) == 0 {
		return plano
	}
	k := claveCal{n: n, gamma: [3]float64{1, 1, 1}, m: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}, w: blancoSRGB}
	if n == 1 {
		if g, ok := pdf.Num(d.Resolver(p["Gamma"])); ok {
			k.gamma[0] = g
		}
	} else {
		if g := d.Nums(p["Gamma"]); len(g) >= 3 {
			copy(k.gamma[:], g)
		}
		if a := d.Nums(p["Matrix"]); len(a) >= 9 {
			copy(k.m[:], a)
		}
		k.w = leerBlanco(d, p)
	}
	for _, g := range k.gamma {
		if !(g > 0) {
			return plano
		}
	}
	if v, ok := d.Aparte.Load(k); ok {
		return v.(EspacioColor)
	}
	e := &esICC{n: n}
	for i := range n {
		c := new(curvaICC)
		for x := range c {
			c[x] = float32(math.Pow(float64(x)/pasosICC, k.gamma[i]))
		}
		e.curvas[i] = c
	}
	x := xyzASRGB(k.w)
	for i := range 3 {
		for j := range 3 { // las columnas de la matriz de A, B y C a XYZ son filas en /Matrix
			e.matriz[3*i+j] = float32(x[3*i]*k.m[3*j] + x[3*i+1]*k.m[3*j+1] + x[3*i+2]*k.m[3*j+2])
		}
	}
	r := e.simple()
	d.Aparte.Store(k, r)
	return r
}

// limites: entre qué valores va la componente i de e, que es lo que da una imagen sin /Decode (tabla 90).
func limites(e EspacioColor, i int) (float64, float64) {
	switch e := e.(type) {
	case esLab:
		if i > 0 {
			return e.rango[2*i-2], e.rango[2*i-1]
		}
		return 0, 100
	case *esICC:
		if e.lab {
			return [...]float64{0, -128, -128}[i], [...]float64{100, 127, 127}[i]
		}
	case *esAcotado:
		return e.rango[2*i], e.rango[2*i+1]
	}
	return 0, 1
}

// blancoSRGB: D65.
var blancoSRGB = [3]float64{0.9505, 1, 1.089}

// blancoD50: el de los perfiles ICC y el de un CIELab que no diga otro en un JPX.
var blancoD50 = [3]float64{0.9642, 1, 0.8249}

// bradford lleva de XYZ a la respuesta de los conos, donde se adapta un blanco a otro.
var bradford = [9]float64{0.8951, 0.2664, -0.1614, -0.7502, 1.7135, 0.0367, 0.0389, -0.0685, 1.0296}

// xyzASRGB da la matriz de XYZ, con ese blanco, a sRGB lineal.
func xyzASRGB(blanco [3]float64) [9]float64 {
	aSRGB := [9]float64{3.2406, -1.5372, -0.4986, -0.9689, 1.8758, 0.0415, 0.0557, -0.2040, 1.0570}
	inversa := [9]float64{0.9869929, -0.1470543, 0.1599627, 0.4323053, 0.5183603, 0.0492912, -0.0085287, 0.0400428, 0.9684867}
	de, a := por3x3(bradford, blanco), por3x3(bradford, blancoSRGB)
	if min(de[0], de[1], de[2]) <= 0 {
		return aSRGB // no es un blanco
	}
	var m [9]float64
	for j := range 3 {
		// La columna j: qué da cada eje de XYZ.
		var x [3]float64
		for i := range x {
			x[i] = bradford[3*i+j] * a[i] / de[i]
		}
		x = por3x3(aSRGB, por3x3(inversa, x))
		m[j], m[3+j], m[6+j] = x[0], x[1], x[2]
	}
	return m
}

func por3x3(m [9]float64, v [3]float64) (r [3]float64) {
	for i := range r {
		r[i] = m[3*i]*v[0] + m[3*i+1]*v[1] + m[3*i+2]*v[2]
	}
	return
}

func gammaSRGB(v float64) float32 {
	v = recortar(v, 0, 1)
	if v <= 0.0031308 {
		return float32(12.92 * v)
	}
	return float32(1.055*math.Pow(v, 1/2.4) - 0.055)
}
func (e esCMYK) Inicial() []float64 {
	if e.deICC {
		return make([]float64, 4)
	}
	return []float64{0, 0, 0, 1}
}

type esLab struct {
	rango  [4]float64 // el de a* y el de b*
	matriz [9]float64 // de X, Y y Z, cada uno respecto al del blanco, a sRGB lineal
}

func leerLab(d *pdf.Doc, o any) EspacioColor {
	p := d.Dic(o)
	e := esLab{rango: [4]float64{-100, 100, -100, 100}}
	if r := numsHasta(d, p["Range"], 4); len(r) == 4 {
		copy(e.rango[:], r)
	}
	return e.con(leerBlanco(d, p))
}

// con da el espacio con ese blanco.
func (e esLab) con(blanco [3]float64) esLab {
	e.matriz = xyzASRGB(blanco)
	for i := range e.matriz {
		e.matriz[i] *= blanco[i%3]
	}
	return e
}

// leerBlanco da el /WhitePoint de un espacio calibrado; si no vale, el de sRGB.
func leerBlanco(d *pdf.Doc, p pdf.Dict) [3]float64 {
	if w := numsHasta(d, p["WhitePoint"], 3); len(w) == 3 && min(w[0], w[1], w[2]) > 0 {
		return [3]float64(w)
	}
	return blancoSRGB
}

func (esLab) N() int { return 3 }
func (e esLab) RGB(c []float64) (float32, float32, float32) {
	l, a, b := recortar(c[0], 0, 100), recortar(c[1], e.rango[0], e.rango[1]), recortar(c[2], e.rango[2], e.rango[3])
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	g := func(t float64) float64 {
		if t > 6.0/29 {
			return t * t * t
		}
		return 3 * (6.0 / 29) * (6.0 / 29) * (t - 4.0/29)
	}
	v := por3x3(e.matriz, [3]float64{g(fx), g(fy), g(fz)})
	return gammaSRGB(v[0]), gammaSRGB(v[1]), gammaSRGB(v[2])
}
func (e esLab) Inicial() []float64 {
	return []float64{0, recortar(0, e.rango[0], e.rango[1]), recortar(0, e.rango[2], e.rango[3])}
}

type esIndexado struct {
	base  EspacioColor
	hival int
	tabla []byte
}

func (esIndexado) N() int { return 1 }
func (e *esIndexado) RGB(c []float64) (float32, float32, float32) {
	var mem [maxTintas]float64
	comp := mem[:]
	if n := e.base.N(); n > len(comp) {
		comp = make([]float64, n)
	}
	comp = comp[:e.base.N()]
	e.enBase(c[0], comp)
	return e.base.RGB(comp)
}

// maxTintas: las componentes de un color, como mucho (anexo C). Con más se reserva aparte.
const maxTintas = 32

// enBase deja en comp el color que dice ese índice, en el espacio de base.
func (e *esIndexado) enBase(indice float64, comp []float64) {
	// Con decimales se redondea; fuera de la tabla, el más cercano (8.6.6.3).
	i := 0
	if indice > 0 {
		i = int(min(math.Floor(indice+0.5), float64(max(e.hival, 0))))
	}
	for k := range comp {
		a, b := limites(e.base, k)
		comp[k] = a
		if p := i*len(comp) + k; p < len(e.tabla) {
			comp[k] = a + float64(e.tabla[p])/255*(b-a)
		}
	}
}
func (esIndexado) Inicial() []float64 { return []float64{0} }

type esSeparacion struct {
	n       int
	alt     EspacioColor
	f       Funcion
	ninguno bool
}

// sinColor dice si pintar con el espacio e no deja nada: una separación /None (8.6.6.4), o /Pattern sin patrón.
func sinColor(e EspacioColor) bool {
	switch e := e.(type) {
	case esPatron:
		return true
	case *esIndexado:
		return sinColor(e.base)
	case *esSeparacion:
		return e.ninguno
	}
	return false
}

func (e *esSeparacion) N() int { return e.n }
func (e *esSeparacion) RGB(c []float64) (float32, float32, float32) {
	if e.ninguno {
		return 1, 1, 1
	}
	if e.f == nil || e.alt == nil {
		v := float32(1 - recortar(c[0], 0, 1))
		return v, v, v
	}
	var buf [16]float64
	n := max(e.alt.N(), e.f.NumSalidas())
	out := buf[:]
	if n > len(out) {
		out = make([]float64, n)
	}
	e.f.Eval(c, out[:n])
	return e.alt.RGB(out[:e.alt.N()])
}
func (e *esSeparacion) Inicial() []float64 {
	r := make([]float64, e.n)
	for i := range r {
		r[i] = 1
	}
	return r
}

// esPatron marca el espacio /Pattern (con espacio base opcional para patrones sin color).
type esPatron struct{ base EspacioColor }

func (esPatron) N() int                                      { return 0 }
func (esPatron) RGB(c []float64) (float32, float32, float32) { return 0, 0, 0 }
func (esPatron) Inicial() []float64                          { return nil }

// lectorEspacio lee un espacio de color y los que lleva dentro.
type lectorEspacio struct {
	c *Caches
	d *pdf.Doc
	// recursos: los espacios con nombre del contenido que lo usa, y entre ellos los que van en lugar de los de dispositivo.
	recursos pdf.Dict
	// nombres: dentro del array había nombres de los recursos.
	nombres bool
}

// porOmision: los que unos recursos pueden poner en lugar de los de dispositivo (8.6.5.6).
var porOmision = [...]pdf.Name{"DefaultGray", "DefaultRGB", "DefaultCMYK"}

// dispositivo da el espacio de dispositivo e, o el que ponen en su lugar los recursos si vale para eso.
func (l *lectorEspacio) dispositivo(e EspacioColor, nombre pdf.Name) EspacioColor {
	o, ok := l.recursos[nombre]
	if !ok {
		return e
	}
	s := l.c.espacio(l.d, o, nil)
	switch s.(type) {
	case nil, esLab, *esIndexado, esPatron:
		return e
	}
	if s.N() != e.N() {
		return e
	}
	return s
}

// nombrado busca el espacio que se llama n en los recursos. G, RGB y CMYK solo son abreviaturas en las imágenes en línea: si
// los recursos tienen un espacio que se llame así, es ese.
func (l *lectorEspacio) nombrado(n pdf.Name) (any, bool) {
	switch n {
	case "DeviceGray", "DeviceRGB", "DeviceCMYK", "Pattern":
		return nil, false
	}
	o, ok := l.recursos[n]
	return o, ok
}

// leer da el espacio que describe o, o nil si no se entiende. Con uno así ningún lector pinta una imagen ni un sombreado, y cs y CS
// no hacen nada.
func (l *lectorEspacio) leer(o any, prof int) EspacioColor {
	if prof > 10 {
		return nil
	}
	d := l.d
	switch v := d.Resolver(o).(type) {
	case pdf.Name:
		if x, ok := l.nombrado(v); ok {
			l.nombres = true
			return l.leer(x, prof+1)
		}
		switch v {
		case "DeviceGray", "G":
			return l.dispositivo(esGray{}, "DefaultGray")
		case "DeviceRGB", "RGB":
			return l.dispositivo(esRGB{}, "DefaultRGB")
		case "DeviceCMYK", "CMYK", "CalCMYK":
			return l.dispositivo(esCMYK{}, "DefaultCMYK")
		case "CalGray":
			return esGray{}
		case "CalRGB":
			return esRGB{}
		case "Pattern":
			return esPatron{}
		}
	case pdf.Array:
		if len(v) == 0 {
			return nil
		}
		switch nombre := d.Nombre(v[0]); nombre {
		case "DeviceGray", "G":
			return l.dispositivo(esGray{}, "DefaultGray")
		case "CalGray":
			if len(v) > 1 {
				return leerCal(d, v[1], 1)
			}
			return esGray{}
		case "DeviceRGB", "RGB":
			return l.dispositivo(esRGB{}, "DefaultRGB")
		case "CalRGB":
			if len(v) > 1 {
				return leerCal(d, v[1], 3)
			}
			return esRGB{}
		case "DeviceCMYK", "CMYK", "CalCMYK": // el último se quedó a medias, y vale lo que el primero (8.6.5.1)
			return l.dispositivo(esCMYK{}, "DefaultCMYK")
		case "Lab":
			if len(v) > 1 {
				return leerLab(d, v[1])
			}
			return leerLab(d, nil)
		case "ICCBased":
			if len(v) > 1 {
				if s := d.Str(v[1]); s != nil {
					if e := l.conPerfil(s, prof); e != nil {
						return deICC(e, numsHasta(d, s.Dict["Range"], 2*e.N()))
					}
				}
			}
		case "Indexed", "I":
			if len(v) < 4 {
				return nil
			}
			base := l.leer(v[1], prof+1)
			switch base.(type) {
			case nil, *esIndexado, esPatron:
				return nil
			}
			hi, _ := pdf.Int(d.Resolver(v[2]))
			// La tabla se recuerda con el espacio: solo lo que se puede usar de ella.
			hi = min(max(hi, 0), 255)
			largo := (hi + 1) * base.N()
			var tabla []byte
			switch t := d.Resolver(v[3]).(type) {
			case pdf.String:
				tabla = []byte(t[:min(len(t), largo)])
			case *pdf.Stream:
				tabla, _ = pdf.DecodificarHasta(t, d, largo)
			}
			return &esIndexado{base: base, hival: hi, tabla: tabla}
		case "Separation", "DeviceN":
			if len(v) < 4 {
				return nil
			}
			tintas := []any{v[1]}
			if nombre == "DeviceN" {
				tintas = d.Arr(v[1])
			}
			alt := l.leer(v[2], prof+1)
			if _, ok := alt.(esPatron); ok || alt == nil || len(tintas) == 0 {
				return nil
			}
			e := &esSeparacion{n: len(tintas), alt: alt, f: l.c.funcion(d, v[3]), ninguno: true}
			for _, t := range tintas {
				e.ninguno = e.ninguno && d.Nombre(t) == "None"
			}
			if nombre == "Separation" && d.Nombre(v[1]) == "All" {
				e.alt = esGray{}
				e.f = &funcInversa{}
			}
			return e
		case "Pattern":
			if len(v) > 1 {
				return esPatron{base: l.leer(v[1], prof+1)}
			}
			return esPatron{}
		}
	}
	return nil
}

// conPerfil da el espacio con que se pinta un ICCBased: el del perfil s o, si no se entiende, el alternativo o el de dispositivo. nil
// si ni siquiera dice de cuántos componentes es.
func (l *lectorEspacio) conPerfil(s *pdf.Stream, prof int) EspacioColor {
	n, _ := pdf.Int(l.d.Resolver(s.Dict["N"]))
	if e := l.c.espacioICC(l.d, s, n); e != nil {
		return e
	}
	if alt := s.Dict["Alternate"]; alt != nil {
		// Si no cuadra con /N (o se refiere a sí mismo), manda /N.
		otro := lectorEspacio{c: l.c, d: l.d} // no es de los que cambian los recursos
		if e := otro.leer(alt, prof+1); e != nil && (e.N() == n || n != 1 && n != 3 && n != 4) {
			return e
		}
	}
	switch n {
	case 1:
		return esGray{}
	case 3:
		return esRGB{}
	case 4:
		return esCMYK{}
	}
	return nil
}

// funcInversa: 1 - x (para la separación /All).
type funcInversa struct{}

func (funcInversa) NumSalidas() int        { return 1 }
func (funcInversa) Eval(in, out []float64) { out[0] = 1 - in[0] }
