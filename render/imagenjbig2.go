package render

import (
	"io"
	"pugarte7pdf/jbig2"
	"pugarte7pdf/pdf"
)

// leerJBIG2 decodifica una imagen JBIG2Decode (ISO 32000 7.4.7) de w x h muestras.
func leerJBIG2(d *pdf.Doc, s *pdf.Stream, w, h int) *jbig2.Imagen {
	r, err := d.Lector(s)
	if err != nil {
		return nil
	}
	raw, _ := io.ReadAll(r)
	var comunes []byte
	if _, prm := d.UltimoFiltro(s); prm != nil {
		if g := d.Str(prm["JBIG2Globals"]); g != nil {
			if r, err := d.Lector(g); err == nil {
				comunes, _ = io.ReadAll(io.LimitReader(r, int64(g.Tope())))
			}
		}
	}
	im, _ := jbig2.Decodificar(raw, comunes, w, h)
	return im
}

// filasJBIG2 da las filas de una imagen de w x h muestras. Son solo las de su página, que /Width y /Height pueden decir lo que
// quieran, con el negro a 1: así lo que la página no cubre, blanco, son ceros.
func filasJBIG2(im *jbig2.Imagen, w, h int) *filasBits {
	return &filasBits{w: min(w, im.W), h: min(h, im.H), ceros: true, de: im.Fila, ocupa: im.Octetos}
}

// otra da otro lector de las mismas filas: lo que se cambie de él no lo nota nadie más.
func (f *filasBits) otra() *filasBits {
	return &filasBits{w: f.w, h: f.h, ceros: f.ceros, de: f.de, ocupa: f.ocupa}
}

// asomar deja solo lo que cae en v.
func (f *filasBits) asomar(v ventana) {
	de := f.de
	f.w, f.h = min(max(f.w-v.x0, 0), v.x1-v.x0), min(max(f.h-v.y0, 0), v.y1-v.y0)
	if f.w == 0 {
		f.h = 0
	}
	f.de = func(y int) []byte { return de(y + v.y0)[v.x0/8:] }
}

// crudas da las filas enteras, de paso octetos, como en una imagen sin comprimir: con el negro a 0.
func (f *filasBits) crudas(paso int) *filasImagen {
	return &filasImagen{n: 1, paso: paso, nueva: func() func(int, []byte) {
		return func(y int, dst []byte) {
			clear(dst)
			if y < f.h {
				copy(dst, f.fila(y))
			}
			for i := range dst {
				dst[i] = ^dst[i]
			}
		}
	}}
}
