package render

import "gopdf/pdf"

// Tilings whose cells blend with the page. All the cells of a tiling are one group that is not isolated (8.7.3.1, 11.6.7), so what a blend
// mode leaves in them depends on what is behind.
//
// The cell is still drawn once and repeated. With the modes of evenBlend, each colour that it leaves is a linear function of the colour and
// the opacity that were there, and three drawings of the cell say which one: over nothing, over black and over white. The mean of such
// functions is the function of the means, so the three are averaged for each pixel like any other tile.

// evenBlend says if what a mode leaves is a linear function of what is behind (11.3.5.2).
func evenBlend(n pdf.Name) bool {
	switch nombresFusion[string(n)] {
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
				shape, k := float32(1), p.Alfa
				if cov != nil {
					shape = cov.A[(y-cov.R.Y0)*cov.R.W()+r.X0-cov.R.X0+i/4]
				}
				if m := p.Mascara; m != nil {
					k *= m.A[(y-m.R.Y0)*m.R.W()+r.X0-m.R.X0+i/4]
				}
				if !c.ko {
					k, shape = k*shape, 1
				}
				if shape <= 0 || k <= 0 && !c.ko {
					continue
				}
				d, t := dst[i:i+4:i+4], back[i:i+4:i+4]
				overPixel(t, out[i:i+4:i+4], own[i+3], k, p.Modo)
				for q := range d {
					d[q] += (t[q] - d[q]) * shape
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

// overPixel paints on d with the opacity k a group that is not isolated: res is what it leaves over d, and own its opacity.
func overPixel(d, res []float32, own, k float32, mode Fusion) {
	if mode == FNormal {
		for q := range d {
			d[q] += (res[q] - d[q]) * k
		}
		return
	}
	if own <= 0 || res[3] <= 0 {
		return
	}
	// Its colour without what was behind (11.4.8).
	var cs [3]float32
	for q := range cs {
		cs[q] = res[q] / res[3]
		if d[3] > 0 {
			cs[q] += (cs[q] - d[q]/d[3]) * (d[3]/own - d[3])
		}
		cs[q] = min(max(cs[q], 0), 1)
	}
	mezclar(d, cs, k*own, mode)
}

// overBackdrop paints with the coverage cov a group that is not isolated, which draw draws on a copy of what is behind.
func (it *Interprete) overBackdrop(cov *Cobertura, alfa float32, draw func(it *Interprete)) {
	p := Pintura{Alfa: alfa, Modo: it.gs.Modo, Mascara: it.gs.Mascara.entera()}
	if it.dest.grab != nil { // it will be drawn later
		cov.retener()
		p.Mascara.retener()
	}
	h := it.subinterprete(it.dest, it.gs, it.recursos)
	h.prof = it.prof
	it.dest.directo(func(d *Lienzo) {
		r := d.R.Interseca(cov.R)
		if p.Mascara != nil {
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
		if p.Modo != FNormal {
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

// maxUnevenCells: of a tiling painted cell by cell because of its modes.
const maxUnevenCells = 1 << 12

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
	n = n/(b.w*b.h) + 1
	return n < maxUnevenCells && it.spare(int64(n)*int64(len(it.c.contenido(it.doc, p.St))+64))
}

// spare says if there is room for n of work, leaving as much for the rest of the page, and then counts it.
func (it *Interprete) spare(n int64) bool {
	return it.trabajo == nil || it.trabajo.gastado.Load()+2*n <= maxTrabajo && it.gastar(n)
}
