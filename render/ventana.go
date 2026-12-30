package render

import (
	"io"

	"gopdf/pdf"
)

// Imágenes enormes de las que en la página solo cabe un trozo: ampliadas no se pueden reducir, y enteras no caben en memoria.
// Se leen seguidas y se guarda solo la parte que asoma.

// ventana es la parte [x0, x1) x [y0, y1) de una imagen de w x h muestras. La vacía es la imagen entera.
type ventana struct{ w, h, x0, y0, x1, y1 int }

func (v ventana) entera() bool { return v.x1 == 0 }

// Salidas (o muestras) a partir de las que se mira si basta con una parte de la imagen. Por debajo se guarda entera, que sirve
// para otra vez aunque cambie lo que se ve.
var (
	minVentana     = 1 << 25
	minVentanaBits = 8 * maxOctetosBits // las de un bit se guardan empaquetadas
)

// asomar deja en g la parte de una imagen de w x h muestras, y la de su máscara de mw x mh (0 si no tiene), que se ve en los
// píxeles vis, si enteras pasan de tope muestras. inv lleva del dispositivo al cuadrado unidad de la imagen.
func (g rejilla) asomar(w, h, mw, mh, tope int, inv Matriz, vis IRect) rejilla {
	if w <= 0 || h <= 0 || w > 1<<20 || h > 1<<20 || mw > 1<<20 || mh > 1<<20 || vis.Vacio() {
		return g
	}
	b := g
	if g.nx > 0 {
		b = rejillaBloques(w, h, float64(g.nx), float64(g.ny))
	}
	// Las muestras de la máscara que van juntas en un eje en que la imagen las junta de r en r, y las salidas que quedan.
	junta := func(r, n, m, lado int) (int, int) {
		switch {
		case r > 1 || m <= n || lado == 0:
			return max((r*m+n-1)/n, 1), n / r
		}
		r = max(m/lado, 1)
		return r, m / r
	}
	rx, ow := junta(b.rx, w, mw, b.mx)
	ry, oh := junta(b.ry, h, mh, b.my)
	if ow*oh <= tope || g.nx*g.ny > 0 && g.nx*g.ny <= minVentana {
		return g
	}
	c := Rect{float64(vis.X0), float64(vis.Y0), float64(vis.X1), float64(vis.Y1)}.Transformar(inv)
	if x, y := recortar(c.X1, 0, 1)-recortar(c.X0, 0, 1), recortar(c.Y1, 0, 1)-recortar(c.Y0, 0, 1); x*y > 0.5 {
		return g
	}
	// Con holgura para interpolar, en bloques enteros y desde un octeto justo.
	eje := func(n, r int, a, b float64) (int, int) {
		x0 := int(recortar(a, 0, 1)*float64(n)) - 3*r
		x1 := int(recortar(b, 0, 1)*float64(n)) + 4*r
		x0 = max(x0, 0) / (8 * r) * (8 * r)
		return x0, min((x1+r-1)/r*r, n)
	}
	parte := func(w, h, rx, ry int) ventana {
		v := ventana{w: w, h: h}
		v.x0, v.x1 = eje(w, rx, c.X0, c.X1)
		v.y0, v.y1 = eje(h, ry, 1-c.Y1, 1-c.Y0)
		return v
	}
	b.ven, b.porFilas, b.prestada = parte(w, h, b.rx, b.ry), g.porFilas, g.prestada
	if mw > 0 && mh > 0 {
		b.venMascara = parte(mw, mh, rx, ry)
	}
	return b
}

func esJPX(d *pdf.Doc, s *pdf.Stream) bool {
	f, _ := d.UltimoFiltro(s)
	return f == "JPXDecode"
}

// matriz lleva el cuadrado unidad de la ventana al de la imagen entera.
func (v ventana) matriz() Matriz {
	w, h := float64(v.w), float64(v.h)
	return Matriz{float64(v.x1-v.x0) / w, 0, 0, float64(v.y1-v.y0) / h, float64(v.x0) / w, float64(v.h-v.y1) / h}
}

// lectorVentana da los octetos [a, a+n) de cada fila de paso octetos de r, desde la fila salta y durante filas.
type lectorVentana struct {
	r            io.Reader
	paso, a, n   int
	salta, filas int
	fila, pend   []byte
}

func (l *lectorVentana) Read(p []byte) (int, error) {
	if len(l.pend) == 0 {
		if l.filas <= 0 {
			return 0, io.EOF
		}
		if l.fila == nil {
			l.fila = make([]byte, l.paso)
			if _, err := io.CopyN(io.Discard, l.r, int64(l.salta)*int64(l.paso)); err != nil {
				l.filas = 0
				return 0, err
			}
		}
		if _, err := io.ReadFull(l.r, l.fila); err != nil {
			l.filas = 0
			return 0, io.EOF
		}
		l.filas--
		l.pend = l.fila[l.a : l.a+l.n]
	}
	c := copy(p, l.pend)
	l.pend = l.pend[c:]
	return c, nil
}

// asomada da las filas de f que caen en v.
func (f *filasImagen) asomada(v ventana) *filasImagen {
	n := f.n
	return &filasImagen{n: n, nueva: func() func(int, []byte) {
		de, fila := f.nueva(), make([]byte, n*v.w)
		return func(y int, dst []byte) {
			de(y+v.y0, fila)
			copy(dst, fila[n*v.x0:n*v.x1])
		}
	}}
}
