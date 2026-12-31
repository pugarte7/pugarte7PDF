package render

import "pugarte7pdf/pdf"

// Grupos dentro de un grupo de exclusión (knockout), ISO 32000-1 11.4.6.
//
// Un grupo de dentro sustituye a lo anterior en la medida de su forma, no de su opacidad, y si no es aislado se funde con
// el fondo inicial del de fuera. La forma no se puede sacar del dibujo del grupo si dentro hay algo que no sea opaco: se dibuja
// otra vez con todo opaco (soloForma), y su alfa es la forma.

// opacidades: los alfas y la máscara que ha puesto el contenido. Con soloForma están aparte mientras no sean forma.
type opacidades struct {
	r, t float32
	masc *Cobertura
}

func (gs *Estado) ponerOpacidades() {
	if o := gs.apartadas; o != nil {
		gs.AlfaR, gs.AlfaT, gs.Mascara, gs.apartadas = o.r, o.t, o.masc, nil
	}
}

func (gs *Estado) apartarOpacidades() {
	if !gs.alfaForma {
		gs.apartadas = &opacidades{gs.AlfaR, gs.AlfaT, gs.Mascara}
		gs.AlfaR, gs.AlfaT, gs.Mascara = 1, 1, nil
	}
}

// alfaDe da el alfa del estado para lo que se pinta con ese color suyo.
func (it *Interprete) alfaDe(col *Color) float32 {
	if col == &it.gs.Trazo {
		return it.gs.AlfaT
	}
	return it.gs.AlfaR
}

// formaPatron da en el alfa la forma de lo que se pinta con ese color y esa cobertura, si es de un mosaico con algo dentro que no es
// opaco (11.6.7); si no, nil: es la cobertura por el alfa de lo que pinta.
func (it *Interprete) formaPatron(cov *Cobertura, col *Color) *Lienzo {
	if col.Patron == nil || it.c.usos(it.doc, col.Patron.Recursos)&usoOpacidad == 0 {
		return nil
	}
	return it.pintadoOpaco(cov, col)
}

// pintadoOpaco pinta un color con esa cobertura en un lienzo aparte, todo opaco.
func (it *Interprete) pintadoOpaco(cov *Cobertura, col *Color) *Lienzo {
	if !cov.retenida { // con ella se pinta después otra vez
		cov.retenida = true
		defer func() { cov.retenida = false }()
	}
	l, gs := NuevoLienzo(cov.R), it.gs
	gs.AlfaR, gs.AlfaT, gs.Modo, gs.Mascara = 1, 1, FNormal, nil
	h := it.subinterprete(l, gs, it.recursos)
	h.soloForma = true
	h.pintar(cov, col, 1)
	l.vaciarCola()
	return l
}

// sinHuecos da la parte de cov que se pinta de verdad con ese color: un patrón puede no pintarlo todo.
func (it *Interprete) sinHuecos(cov *Cobertura, col *Color) *Cobertura {
	if cov == nil || col.Patron == nil {
		return cov
	}
	l, c := it.pintadoOpaco(cov, col), &Cobertura{R: cov.R, A: make([]float32, len(cov.A))}
	for i := range c.A {
		c.A[i] = l.P[4*i+3]
	}
	l.Liberar()
	return c
}

// grupoEnExclusion dibuja el grupo en it.dest, que es de exclusión. opaco: dentro todo es opaco. fondo: lo de dentro se funde con el
// fondo.
func (it *Interprete) grupoEnExclusion(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye, opaco, fondo bool) {
	if lim = lim.Interseca(it.dest.R); lim.Vacio() {
		return
	}
	preparar := func() *Interprete {
		h := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
		h.borde, h.baseFija = it.borde, &ctm
		return h
	}
	h, hf, ha := preparar(), preparar(), preparar()
	hf.soloForma, ha.soloAlfa = true, true
	alfa, modo, masc, alfaForma := it.gs.AlfaR, it.gs.Modo, it.gs.Mascara.entera(), it.gs.alfaForma
	masc.retener()
	it.dest.directo(func(d *Lienzo) {
		w := lim.W()
		dibujar := func(h *Interprete, ko bool, base, forma []float32) *Lienzo {
			g := NuevoLienzo(lim)
			copy(g.P, base)
			g.ko, g.baseKO, g.forma = ko, base, forma
			h.pintarEn(g, 3)
			h.recortarCaja(caja)
			h.Ejecutar(contenido)
			h.vaciarPend()
			g.vaciarCola()
			g.baseKO, g.forma = nil, nil
			return g
		}
		var base []float32
		if fondo && d.baseKO != nil {
			base = tomarPix(4*w*lim.H(), false)
			for y := lim.Y0; y < lim.Y1; y++ {
				copy(base[4*(y-lim.Y0)*w:][:4*w], d.baseKO[4*((y-d.R.Y0)*d.R.W()+lim.X0-d.R.X0):])
			}
		}
		aparte := !opaco || base != nil // la forma no es el alfa de lo que se ha dibujado
		var formas []float32            // si también es de exclusión, se saca a la vez
		if aparte && excluye {
			formas = tomarPix(w*lim.H(), true)
		}
		g := dibujar(h, excluye, base, formas)
		f, a := g, g // en su alfa, la forma y la opacidad por la forma
		if aparte && !excluye {
			f = dibujar(hf, false, nil, nil)
		}
		if base != nil && modo != FNormal {
			a = dibujar(ha, excluye, nil, nil)
		}
		paralelo(lim.Y0, lim.Y1, 2*w*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				dst := d.P[4*((y-d.R.Y0)*d.R.W()+lim.X0-d.R.X0):]
				for x := range w {
					i := 4 * ((y-lim.Y0)*w + x)
					forma, k := min(f.P[i+3], 1), alfa*masc.en(x+lim.X0, y)
					if formas != nil {
						forma = formas[i/4]
					}
					if forma <= 0 {
						continue
					}
					fs := forma
					if alfaForma {
						fs *= k
					}
					s := g.P[i : i+4 : i+4]
					if base != nil && modo == FNormal {
						d.sumarForma((y-d.R.Y0)*d.R.W()+lim.X0-d.R.X0+x, fs)
						for c, b := range base[i:][:4] {
							dst[4*x+c] = dst[4*x+c]*(1-fs) + b*fs + (s[c]-b)*k
						}
						continue
					}
					q, cs := min(a.P[i+3]/forma, 1), [3]float32{}
					if !alfaForma {
						q *= k
					}
					if base != nil {
						cs = sinFondo(s, base[i:][:4], a.P[i+3])
					} else if s[3] > 0 {
						cs = [3]float32{s[0] / s[3], s[1] / s[3], s[2] / s[3]}
					}
					d.excluir(x+lim.X0, y, cs, fs, q, modo)
				}
			}
		})
		poolPix.guardar(base)
		poolPix.guardar(formas)
		for _, l := range [...]*Lienzo{f, a} {
			if l != g {
				l.Liberar()
			}
		}
		g.Liberar()
	})
}

// sinFondo da el color de un grupo de opacidad ag que ha dejado s sobre el fondo b, sin lo que hay en él del fondo (11.4.8).
func sinFondo(s, b []float32, ag float32) (cs [3]float32) {
	if s[3] <= 0 || ag <= 0 {
		return cs
	}
	for c := range cs {
		cs[c] = s[c] / s[3]
		if b[3] > 0 {
			cs[c] += (cs[c] - b[c]/b[3]) * (b[3]/ag - b[3])
		}
		cs[c] = min(max(cs[c], 0), 1)
	}
	return cs
}
