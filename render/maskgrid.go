package render

import "sync/atomic"

// maskGrid is the mask of an image whose samples do not match those of the image: both only have to cover the same square (11.6.5.3). Each one
// is enlarged on its own, and they meet at the pixels.
type maskGrid struct {
	w, h   int
	a      []byte
	smooth bool    // it asks for /Interpolate
	ven    ventana // when it is not the whole mask
}

// newMaskGrid takes the opacities of m, the mask of an image, read along the axes tx and ty; nil if it hides nothing.
func newMaskGrid(m *imagenDec, tx, ty ejeMascara, stencil bool) *maskGrid {
	g := &maskGrid{w: m.w, h: m.h, a: make([]byte, m.w*m.h), smooth: m.suave, ven: m.ven}
	if m.exacta {
		g.ven = ventana{w: tx.total, h: ty.total, x0: tx.x0, y0: ty.x0, x1: tx.x1, y1: ty.x1}
	}
	c := 0 // gray
	if stencil {
		c = 3 // 1 where it paints
	}
	var hides atomic.Bool
	paralelo(0, g.h, g.w*g.h, func(ya, yb int) {
		var rows *filaDeBits
		if m.bits != nil {
			rows = m.bits.coger(m)
			defer m.bits.libres.Put(rows)
		}
		least := byte(255)
		for y := ya; y < yb; y++ {
			var px []float32
			if rows != nil {
				px = rows.fila(m, y)
			} else {
				px = m.px[4*y*g.w:][:4*g.w]
			}
			for x := range g.w {
				k := aByteSinSaltos(px[4*x+c])
				g.a[y*g.w+x] = k
				least = min(least, k)
			}
		}
		if least < 255 {
			hides.Store(true)
		}
	})
	poolPix.guardar(m.px) // nobody else has it
	if !hides.Load() {
		return nil
	}
	return g
}

// withMask is the source of an image with its mask apart.
type withMask struct {
	img    Fuente
	m      *maskGrid
	inv    Matriz
	kx, ky float64 // see fuenteImagen
}

// over gives img, which ctm takes to the page, with the mask g. If ctm flattens it there is nothing to see.
func (g *maskGrid) over(img Fuente, ctm Matriz) Fuente {
	if !g.ven.entera() {
		ctm = g.ven.matriz().Mul(ctm)
	}
	inv, ok := ctm.Inversa()
	if !ok {
		return fuenteVacia{}
	}
	f := &withMask{img: img, m: g, inv: inv}
	f.kx, f.ky = nitidez(ctm, g.w, g.h, g.smooth)
	return f
}

func (f *withMask) Fila(y, x0, x1 int, out []float32) {
	f.img.Fila(y, x0, x1, out)
	m, straight := f.m, f.inv[1] == 0 // the whole row is at the same height of the mask
	var a, b []byte
	var q float32
	for x := x0; x < x1; x++ {
		u, v := f.inv.Aplicar(float64(x)+.5, float64(y)+.5)
		if !straight || x == x0 {
			var j0, j1 int
			j0, j1, q = vecinas((1-v)*float64(m.h)-.5, f.ky, m.h)
			a, b = m.a[j0*m.w:][:m.w], m.a[j1*m.w:][:m.w]
		}
		i0, i1, p := vecinas(u*float64(m.w)-.5, f.kx, m.w)
		k := float32(a[i0])*(1-p) + float32(a[i1])*p
		if q > 0 {
			k += (float32(b[i0])*(1-p) + float32(b[i1])*p - k) * q
		}
		out[4*(x-x0)+3] *= k / 255
	}
}
