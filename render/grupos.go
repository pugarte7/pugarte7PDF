package render

import (
	"reflect"

	"pugarte7pdf/pdf"
)

// Grupos de transparencia no aislados y de exclusión (knockout), ISO 32000-1 11.4.

// formaYOpacidad da las de un píxel de lo que se pinta: a, el alfa de la fuente.
func (p *Pintura) formaYOpacidad(cov *Cobertura, x, y int, a float32) (f, q float32) {
	f, q = min(cov.en(x, y), 1), 1
	k := p.Alfa * p.Mascara.en(x, y) // las del estado
	if l := p.Forma; l != nil {
		a *= f
		if f = l.P[4*((y-l.R.Y0)*l.R.W()+x-l.R.X0)+3]; f > 0 {
			q = min(a/f, 1)
		}
	} else if p.Blanda {
		k *= a
	} else {
		f *= a
	}
	if p.AlfaForma {
		return f * k, q
	}
	return f, q * k
}

// componerExcluyente es Componer en un lienzo de un grupo de exclusión: cada elemento se compone con el fondo
// inicial del grupo (c.baseKO, o transparente si es nil), no con los elementos anteriores, y sustituye a lo
// que hubiera en la medida de su forma. La opacidad no es forma: un elemento a medio transparente también borra
// los de debajo.
func (c *Lienzo) componerExcluyente(cov *Cobertura, r IRect, p Pintura) {
	filas := func(ya, yb int) {
		src := make([]float32, 4*r.W())
		for y := ya; y < yb; y++ {
			p.Fuente.Fila(y, r.X0, r.X1, src)
			for x := r.X0; x < r.X1; x++ {
				s := src[4*(x-r.X0) : 4*(x-r.X0)+4]
				f, q := p.formaYOpacidad(cov, x, y, s[3])
				c.excluir(x, y, [3]float32{s[0], s[1], s[2]}, f, q, p.Modo)
			}
		}
	}
	if c.serie {
		filas(r.Y0, r.Y1)
		return
	}
	paralelo(r.Y0, r.Y1, 4*r.W()*r.H(), filas)
}

// en da el valor de una máscara en un píxel: 1 si no hay máscara, y 0 fuera de su caja.
func (c *Cobertura) en(x, y int) float32 {
	if c == nil {
		return 1
	}
	if x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
		return 0
	}
	return c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0]
}

// aclarar multiplica una cobertura por t.
func (c *Cobertura) aclarar(t float32) {
	for i := range c.A {
		c.A[i] *= t
	}
}

// sumarForma apunta que en el píxel i se ha pintado algo con esa forma.
func (c *Lienzo) sumarForma(i int, f float32) {
	if c.forma != nil {
		c.forma[i] += (1 - c.forma[i]) * f
	}
}

// excluir pone en el píxel (x, y) el color cs con forma f y opacidad q sobre el fondo inicial del grupo.
func (c *Lienzo) excluir(x, y int, cs [3]float32, f, q float32, modo Fusion) {
	if f <= 0 {
		return
	}
	i := 4 * ((y-c.R.Y0)*c.R.W() + (x - c.R.X0))
	c.sumarForma(i/4, f)
	var t [4]float32
	if c.baseKO != nil {
		copy(t[:], c.baseKO[i:i+4])
	}
	if q > 0 {
		mezclar(t[:], cs, min(q, 1), modo)
	}
	d := c.P[i : i+4 : i+4]
	for k := range d {
		d[k] = d[k]*(1-f) + t[k]*f
	}
}

// lienzoSobre da un lienzo para pintar en r encima de una copia de lo que hay en c. Si excluye, eso es también el fondo inicial del grupo.
func (it *Interprete) lienzoSobre(c *Lienzo, r IRect, excluye bool) *Lienzo {
	g := it.fittedCanvas(r, func(g *Lienzo) {
		w := 4 * g.R.W()
		paralelo(g.R.Y0, g.R.Y1, g.R.W()*g.R.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				copy(g.P[(y-g.R.Y0)*w:][:w], c.P[4*((y-c.R.Y0)*c.R.W()+g.R.X0-c.R.X0):])
			}
		})
		if excluye {
			g.baseKO = tomarPix(len(g.P), false)
			copy(g.baseKO, g.P)
		}
	})
	g.ko = excluye
	return g
}

// grupoSobreFondo dibuja un grupo no aislado: sus elementos se funden con lo que ya hay debajo. Se pinta sobre
// una copia del fondo y el resultado se mezcla con él según el alfa y la máscara del grupo, que en modo
// Normal equivale a componer el grupo sin su fondo.
func (it *Interprete) grupoSobreFondo(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye bool) {
	lim = lim.Interseca(it.dest.R)
	if lim.Vacio() {
		return
	}
	h := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	h.borde = it.borde
	h.baseFija = &ctm
	alfa, masc := it.gs.AlfaR, it.gs.Mascara.entera()
	masc.retener()
	it.directo(lim, func(d *Lienzo) {
		g := it.lienzoSobre(d, lim, excluye)
		h.pintarEn(g, 2)
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		h.vaciarPend()
		g.fit()
		lim, w := g.R, 4*g.R.W()
		paralelo(lim.Y0, lim.Y1, 2*lim.W()*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				dst := d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):][:w]
				src := g.P[(y-lim.Y0)*w:][:w]
				if masc == nil {
					hacia(dst, src, alfa)
					continue
				}
				if y < masc.R.Y0 || y >= masc.R.Y1 {
					continue
				}
				for x := max(lim.X0, masc.R.X0); x < min(lim.X1, masc.R.X1); x++ {
					k := alfa * masc.A[(y-masc.R.Y0)*masc.R.W()+(x-masc.R.X0)]
					i := 4 * (x - lim.X0)
					for c := i; c < i+4; c++ {
						dst[c] += (src[c] - dst[c]) * k
					}
				}
			}
		})
		g.Liberar()
		poolPix.guardar(g.baseKO)
	})
}

// grupoFundido dibuja un grupo no aislado que se compone en un modo que no es Normal y que dentro también tiene modos. Se
// pinta sobre una copia del fondo, se le quita luego el fondo al color (11.4.8) y lo que queda se funde con él. Para quitarlo
// hace falta la opacidad del grupo solo: se dibuja otra vez aparte sin modos, que no la cambian (soloAlfa).
func (it *Interprete) grupoFundido(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye bool) {
	lim = lim.Interseca(it.dest.R)
	if lim.Vacio() {
		return
	}
	h, ha := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos), it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	ha.soloAlfa = true
	alfa, modo, masc := it.gs.AlfaR, it.gs.Modo, it.gs.Mascara.entera()
	masc.retener()
	it.directo(lim, func(d *Lienzo) {
		g, a := it.lienzoSobre(d, lim, excluye), it.fittedCanvas(lim, nil)
		a.ko = excluye
		for i, h := range [2]*Interprete{h, ha} {
			h.pintarEn([2]*Lienzo{g, a}[i], 3)
			h.borde, h.baseFija = it.borde, &ctm
			h.recortarCaja(caja)
			h.Ejecutar(contenido)
			h.vaciarPend()
		}
		lim := g.reach().Une(a.reach())
		w := 4 * lim.W()
		g.fitTo(lim)
		a.fitTo(lim)
		paralelo(lim.Y0, lim.Y1, 2*lim.W()*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				dst := d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):][:w]
				for x := range lim.W() {
					i := (y-lim.Y0)*w + 4*x
					ag := min(a.P[i+3], 1)
					if ag <= 0 {
						continue
					}
					k := alfa * ag
					if masc != nil {
						mx := x + lim.X0
						if mx < masc.R.X0 || mx >= masc.R.X1 || y < masc.R.Y0 || y >= masc.R.Y1 {
							continue
						}
						k *= masc.A[(y-masc.R.Y0)*masc.R.W()+mx-masc.R.X0]
					}
					s, t := g.P[i:i+4:i+4], dst[4*x:4*x+4:4*x+4]
					if k <= 0 || s[3] <= 0 {
						continue
					}
					mezclar(t, sinFondo(s, t, ag), k, modo)
				}
			}
		})
		poolPix.guardar(g.baseKO)
		g.baseKO = nil
		g.Liberar()
		a.Liberar()
	})
}

// uso: lo que puede hacer un contenido por los recursos que tiene, él o los formularios, patrones y glifos que use.
type uso uint8

const (
	usoFusion    uso = 1 << iota // pintar en un modo de fusión que no es Normal
	usoVeElFondo                 // pintar en uno que no es Normal ni Multiply (ver paginaAislada)
	usoOpacidad                  // pintar algo que no es opaco, además de por su cobertura
	usoGrupos                    // dibujar grupos aislados
	usoDesigual                  // pintar en un modo que no es de los de evenBlend
)

// claveUso: un diccionario de recursos o, con lista, uno de los que lleva dentro (/XObject, /Pattern o /Font).
type claveUso struct {
	dic   uintptr
	lista bool
}

type nodoUso struct {
	dic         pdf.Dict // para que su dirección no pase a ser la de otro
	usos        uso
	orden, bajo int
	abierto     bool
}

// usos dice lo que puede hacer un contenido con esos recursos. Los formularios se nombran unos a otros de cualquier manera, también en
// círculo: se recorren una vez por página, y los de un mismo círculo (Tarjan) hacen todos lo mismo.
func (c *Caches) usos(d *pdf.Doc, recursos pdf.Dict) uso {
	k := claveUso{reflect.ValueOf(recursos).Pointer(), false}
	c.muUsos.RLock()
	n := c.usosDe[k]
	c.muUsos.RUnlock()
	if n == nil {
		c.muUsos.Lock()
		defer c.muUsos.Unlock()
		if c.usosDe == nil {
			c.usosDe = map[claveUso]*nodoUso{}
		}
		n = (&miradaUsos{c: c, d: d, hechos: c.usosDe}).mirar(recursos, false)
	}
	return n.usos
}

type miradaUsos struct {
	c      *Caches
	d      *pdf.Doc
	hechos map[claveUso]*nodoUso
	pila   []*nodoUso
	n      int
}

func (m *miradaUsos) mirar(dic pdf.Dict, lista bool) *nodoUso {
	d, k := m.d, claveUso{reflect.ValueOf(dic).Pointer(), lista}
	if n := m.hechos[k]; n != nil {
		return n
	}
	m.n++
	n := &nodoUso{dic: dic, orden: m.n, bajo: m.n, abierto: true}
	m.hechos[k] = n
	m.pila = append(m.pila, n)
	seguir := func(o any, lista bool) {
		if h := d.Dic(o); h != nil {
			x := m.mirar(h, lista)
			n.usos |= x.usos
			if x.abierto {
				n.bajo = min(n.bajo, x.bajo)
			}
		}
	}
	if lista {
		for _, v := range dic {
			o := d.Dic(v)
			if e, _ := d.Num(o["SMaskInData"]); e > 0 || d.Dic(o["SMask"]) != nil {
				n.usos |= usoOpacidad // una imagen
			}
			if g := d.Dic(o["Group"]); d.Nombre(g["S"]) == "Transparency" {
				if aislado, _ := d.Resolver(g["I"]).(bool); aislado {
					n.usos |= usoGrupos
				}
			}
			r := d.Dic(o["Resources"])
			if t := d.Nombre(o["Subtype"]); r == nil && (t == "Form" || t == "Type3") {
				r = m.c.inherited.page // lo demás que hereda es de quien lo usa, que ya cuenta (ver inheritedResources)
			}
			seguir(r, false)
		}
	} else {
		for _, v := range d.Dic(dic["ExtGState"]) {
			n.usos |= m.c.usoEstado(d, d.Dic(v))
		}
		seguir(dic["XObject"], true)
		seguir(dic["Pattern"], true)
		seguir(dic["Font"], true)
	}
	for n.bajo == n.orden && n.abierto {
		x := m.pila[len(m.pila)-1]
		m.pila = m.pila[:len(m.pila)-1]
		x.usos, x.abierto = n.usos, false
	}
	return n
}

// usoEstado dice lo que se puede hacer con un /ExtGState.
func (c *Caches) usoEstado(d *pdf.Doc, e pdf.Dict) (u uso) {
	if m := c.modoFusion(d, e["BM"]); m != FNormal {
		if u = usoFusion; m != FMultiply {
			u |= usoVeElFondo
		}
		if !evenBlend(m) {
			u |= usoDesigual
		}
	}
	for _, k := range []pdf.Name{"ca", "CA"} {
		if v, ok := d.Num(e[k]); ok && v < 1 {
			u |= usoOpacidad
		}
	}
	if d.Dic(e["SMask"]) != nil {
		u |= usoOpacidad
	}
	return u
}

// modoFusion da el modo de un /BM: un nombre o una lista, de la que vale el primero que se conoce (tabla 58). Las listas se leen una
// vez: pueden ser larguísimas y elegirse a cada paso.
func (c *Caches) modoFusion(d *pdf.Doc, bm any) Fusion {
	bm = d.Resolver(bm)
	a, _ := bm.(pdf.Array)
	if len(a) == 0 {
		n, _ := bm.(pdf.Name)
		return nombresFusion[string(n)]
	}
	v, _ := c.listas.Load(&a[0])
	if m, ok := v.(Fusion); ok {
		return m
	}
	modo := FNormal
	for _, x := range a {
		if m, ok := nombresFusion[string(d.Nombre(x))]; ok {
			modo = m
			break
		}
	}
	c.listas.Store(&a[0], modo)
	return modo
}

// guiones da la lista de un /D, que también se lee una vez.
func (c *Caches) guiones(d *pdf.Doc, a pdf.Array) []float64 {
	if len(a) == 0 {
		return nil
	}
	v, _ := c.listas.Load(&a[0])
	if g, ok := v.([]float64); ok {
		return g
	}
	g := d.Nums(a)
	c.listas.Store(&a[0], g)
	return g
}

// paginaAislada dice si hay que dibujar la página como lo que es, un grupo aislado que al final se pone sobre el papel
// (11.4.7): donde aún no hay nada, un objeto deja su color tal cual, sea cual sea su modo de fusión. Con Normal y con
// Multiply sale lo mismo pintando directamente sobre blanco, que es más rápido. Da
// igual que la página lo diga o no con /Group: lo es siempre (§11.4.7).
func (c *Caches) paginaAislada(d *pdf.Doc, recursos pdf.Dict) bool {
	return c.usos(d, recursos)&usoVeElFondo != 0
}

// paginaExcluye dice si la página es un grupo de exclusión (tabla 147) y se nota: lo opaco tapa lo que tiene debajo de todas formas.
func (c *Caches) paginaExcluye(d *pdf.Doc, p *pdf.Pagina, recursos pdf.Dict) bool {
	g := d.Dic(p.Dict["Group"])
	k, _ := d.Resolver(g["K"]).(bool)
	return k && d.Nombre(g["S"]) == "Transparency" && c.usos(d, recursos)&(usoFusion|usoOpacidad) != 0
}

// ponerPapel deja el lienzo de una página aislada ya sobre el blanco: las anotaciones se dibujan encima de eso.
func (c *Lienzo) ponerPapel() {
	c.vaciarCola()
	c.ko = false
	paralelo(0, len(c.P)/4, len(c.P)/4, func(a, b int) {
		p := c.P[4*a : 4*b]
		for i := 0; i+3 < len(p); i += 4 {
			if f := 1 - p[i+3]; f != 0 {
				p[i], p[i+1], p[i+2], p[i+3] = p[i]+f, p[i+1]+f, p[i+2]+f, 1
			}
		}
	})
}
