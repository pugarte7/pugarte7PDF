package render

// Tilings whose cells blend with the page. All the cells of a tiling are one group that is not isolated (8.7.3.1, 11.6.7), so what a blend
// mode leaves in them depends on what is behind.
//
// The cell is still drawn once and repeated. With the modes of evenBlend, each colour that it leaves is a linear function of the colour and
// the opacity that were there, and three drawings of the cell say which one: over nothing, over black and over white. The mean of such
// functions is the function of the means, so the three are averaged for each pixel like any other tile.

// evenBlend says if what a mode leaves is a linear function of what is behind (11.3.5.2).
func evenBlend(m Fusion) bool {
	switch m {
	case FNormal, FMultiply, FScreen, FHardLight, FExclusion:
		return true
	}
	return false
}

// blendSource is the source of such a tiling. Alone it gives, as any other, the cells over nothing.
type blendSource struct {
	Fuente
	over   [2]Fuente // over black and over white
	uneven bool      // there are modes for which three drawings are not enough
	w, h   float64   // of a cell, in pixels
}

// groupRow gives what a group leaves over the pixels [x0, x1) of a row, which had back, and in the last of each four of own, its opacity.
type groupRow func(y, x0, x1 int, back, out, own []float32)

func (f *blendSource) rows() groupRow {
	var black, white []float32
	return func(y, x0, x1 int, back, out, own []float32) {
		if len(black) < len(back) {
			black, white = make([]float32, len(back)), make([]float32, len(back))
		}
		f.Fila(y, x0, x1, own)
		f.over[0].Fila(y, x0, x1, black[:len(back)])
		f.over[1].Fila(y, x0, x1, white[:len(back)])
		for i := 0; i+3 < len(back); i += 4 {
			a, b := own[i+3], back[i+3]
			for c := i; c < i+3; c++ {
				t := own[c] * a
				out[c] = t + b*(black[c]-t) + back[c]*(white[c]-black[c])
			}
			out[i+3] = b + a*(1-b)
		}
	}
}

// paintGroup paints in r a group that is not isolated. rows is called once for each thread.
func (c *Lienzo) paintGroup(rows func() groupRow, cov *Cobertura, r IRect, p Pintura) {
	c.ultimo = nil
	paint := func(ya, yb int) {
		row, w := rows(), 4*r.W()
		out, own, back := make([]float32, w), make([]float32, w), make([]float32, w)
		for y := ya; y < yb; y++ {
			o := 4 * ((y-c.R.Y0)*c.R.W() + r.X0 - c.R.X0)
			dst := c.P[o:][:w]
			if !c.ko {
				copy(back, dst)
			} else if c.baseKO != nil {
				copy(back, c.baseKO[o:][:w])
			}
			row(y, r.X0, r.X1, back, out, own)
			for i := 0; i < w; i += 4 {
				x := r.X0 + i/4
				d, res, a := dst[i:i+4:i+4], out[i:i+4:i+4], own[i+3]
				if c.ko {
					shape, opacity := p.formaYOpacidad(cov, x, y, a)
					c.excluir(x, y, ownColour(back[i:i+4:i+4], res, a), shape, opacity, p.Modo)
					continue
				}
				k := p.Alfa
				if cov != nil {
					k *= cov.A[(y-cov.R.Y0)*cov.R.W()+x-cov.R.X0]
				}
				if m := p.Mascara; m != nil {
					k *= m.A[(y-m.R.Y0)*m.R.W()+x-m.R.X0]
				}
				switch {
				case k <= 0:
				case p.Modo == FNormal:
					for q := range d {
						d[q] += (res[q] - d[q]) * k
					}
				case a > 0:
					mezclar(d, ownColour(d, res, a), k*a, p.Modo)
				}
			}
		}
	}
	if c.serie {
		paint(r.Y0, r.Y1)
		return
	}
	paralelo(r.Y0, r.Y1, 8*r.W()*r.H(), paint)
}

// ownColour is the colour of a group without what was behind (11.4.8), which was back: res is what it leaves over it, and own its opacity.
func ownColour(back, res []float32, own float32) (cs [3]float32) {
	if own <= 0 || res[3] <= 0 {
		return cs
	}
	for q := range cs {
		cs[q] = res[q] / res[3]
		if back[3] > 0 {
			cs[q] += (cs[q] - back[q]/back[3]) * (back[3]/own - back[3])
		}
		cs[q] = min(max(cs[q], 0), 1)
	}
	return cs
}

// overBackdrop paints in zone, with the coverage cov if there is one, a group that is not isolated, which draw draws on a copy of what is
// behind. shape: see Pintura.
func (it *Interprete) overBackdrop(cov *Cobertura, zone IRect, alfa float32, shape *Lienzo, draw func(it *Interprete)) {
	p := it.pintura(nil, alfa)
	p.Forma = shape
	if it.dest.grab != nil { // it will be drawn later
		cov.retener()
		p.Mascara.retener()
		compartirRecorte(it.gs.Rec)
	}
	h := it.subinterprete(it.dest, it.gs, it.recursos)
	h.prof = it.prof
	it.directo(zone, func(d *Lienzo) {
		r := d.R.Interseca(zone)
		if p.Mascara != nil && !d.ko {
			r = r.Interseca(p.Mascara.R)
		}
		if r.Vacio() {
			return
		}
		res, own := NuevoLienzo(r), (*Lienzo)(nil)
		if back := d.backdrop(); back != nil {
			for y := r.Y0; y < r.Y1; y++ {
				copy(res.P[4*(y-r.Y0)*r.W():][:4*r.W()], back[4*((y-d.R.Y0)*d.R.W()+r.X0-d.R.X0):])
			}
		}
		paint := func(l *Lienzo) {
			l.serie = d.serie
			h.dest = l
			draw(h)
			l.vaciarCola()
		}
		paint(res)
		if p.Modo != FNormal || d.ko {
			own = NuevoLienzo(r)
			paint(own)
		}
		d.paintGroup(func() groupRow {
			return func(y, x0, x1 int, _, out, alone []float32) {
				o := 4 * (y - r.Y0) * r.W()
				copy(out, res.P[o:])
				if own != nil {
					copy(alone, own.P[o:])
				}
			}
		}, cov, r, p)
		res.Liberar()
		if own != nil {
			own.Liberar()
		}
	})
}

// backdrop is what the next thing painted on c blends with: in a knockout group, what there was at its beginning (nil, nothing).
func (c *Lienzo) backdrop() []float32 {
	if c.ko {
		return c.baseKO
	}
	return c.P
}

// inPlace says if the cells have to be painted one by one over r because their modes do not fit in a tile.
func (it *Interprete) inPlace(f Fuente, p *Patron, r IRect) bool {
	b, ok := f.(*blendSource)
	if !ok || !b.uneven || min(b.w, b.h) < 4 { // smaller cells share too many of their pixels
		return false
	}
	n := float64(r.W()) * float64(r.H())
	if it.enBandas != nil {
		n = it.enBandas.pixeles // r is only what falls in the band, and all of them have to do the same
	}
	if n = n/(b.w*b.h) + 1; n >= maxEnSuSitio/2 {
		it.salirDeBandas() // on the whole page r may be a small part
	}
	return n < maxEnSuSitio/2 && it.spare(int64(n)*int64(len(it.c.contenido(it.doc, p.St))+64))
}

// spare says if there is room for n of work, leaving as much for the rest of the page, and then counts it.
func (it *Interprete) spare(n int64) bool {
	return it.trabajo == nil || it.trabajo.gastado.Load()+2*n <= maxTrabajo && it.gastar(n)
}
