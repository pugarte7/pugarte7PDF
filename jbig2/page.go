package jbig2

import "encoding/binary"

// bandRows is how many rows of a page are kept together.
const bandRows = 64

// page is the bitmap of the page. It keeps only the bands where something is painted: a few bytes can ask for any size.
type page struct {
	w, h  int
	blank *mapa // a row of the background
	bands []*mapa
}

// paint paints m on the page, and q pays for the bands that it adds.
func (p *page) paint(q *deco, m *mapa, r region) {
	if r.x >= p.w || r.x+m.w <= 0 {
		return
	}
	for y := max(r.y, 0) / bandRows * bandRows; y < min(r.y+m.h, p.h); y += bandRows {
		k := y / bandRows
		for len(p.bands) <= k {
			p.bands = append(p.bands, nil)
		}
		if p.bands[k] == nil {
			q.cabe(p.w, bandRows)
			q.quedan += costeMapa(p.w, bandRows)
			b := nuevoMapa(p.w, bandRows)
			for i := range bandRows {
				copy(b.fila(i), p.blank.b)
			}
			p.bands[k] = b
		}
		p.bands[k].componer(m, r.x, r.y-y, r.op)
	}
}

func (p *page) row(y int) []uint64 {
	if k := y / bandRows; k < len(p.bands) && p.bands[k] != nil {
		return p.bands[k].fila(y % bandRows)
	}
	return p.blank.b
}

// cut gives the w by h pixels from (x, y). There are zeros out of the page.
func (p *page) cut(x, y, w, h int) *mapa {
	o := nuevoMapa(w, h)
	for j := max(0, -y); j < min(h, p.h-y); j++ {
		f, g := p.row(y+j), o.fila(j)
		for k := range g {
			g[k] = trozo(f, x+64*k)
		}
	}
	o.recortar()
	return o
}

// image passes the page to bytes, and leaves it empty.
func (p *page) image() *Imagen {
	bytes := func(m *mapa) []byte {
		o := make([]byte, 8*len(m.b))
		for i, v := range m.b {
			binary.BigEndian.PutUint64(o[8*i:], v)
		}
		return o
	}
	im := &Imagen{W: p.w, H: p.h, Paso: 8 * p.blank.paso, fondo: bytes(p.blank), bandas: make([][]byte, (p.h+bandRows-1)/bandRows)}
	for k, m := range p.bands {
		if m != nil {
			im.bandas[k], p.bands[k] = bytes(m), nil
			im.Octetos += len(im.bandas[k])
		}
	}
	return im
}
