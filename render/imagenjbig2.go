package render

import (
	"encoding/binary"
	"gopdf/jbig2"
	"gopdf/pdf"
	"io"
)

// leerJBIG2 decodifica una imagen JBIG2Decode (ISO 32000 7.4.7) de w x h muestras. Da solo lo que ocupa su página, que
// /Width y /Height pueden decir lo que quieran, con el negro a 1: así lo que la página no cubre, blanco, son ceros.
func leerJBIG2(d *pdf.Doc, s *pdf.Stream, w, h int) *filasBits {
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
	im, err := jbig2.Decodificar(raw, comunes, h)
	if err != nil {
		return nil
	}
	f := &filasBits{w: min(w, im.W), h: min(h, im.H), ceros: true}
	n := (f.w + 63) / 64
	f.paso = 8 * n
	f.datos = make([]byte, f.paso*f.h)
	for y := range f.h {
		o := f.datos[y*f.paso:]
		for i, v := range im.B[y*im.Paso:][:n] {
			binary.BigEndian.PutUint64(o[8*i:], v)
		}
	}
	return f
}

// asomar deja solo lo que cae en v.
func (f *filasBits) asomar(v ventana) {
	de, paso := f.datos, f.paso
	f.w, f.h = min(max(f.w-v.x0, 0), v.x1-v.x0), min(max(f.h-v.y0, 0), v.y1-v.y0)
	f.paso = (f.w + 7) / 8
	f.datos = make([]byte, f.paso*f.h)
	for y := 0; y < f.h && f.w > 0; y++ {
		copy(f.datos[y*f.paso:(y+1)*f.paso], de[(y+v.y0)*paso+v.x0/8:])
	}
}

// crudas da las filas enteras, de paso octetos, como en una imagen sin comprimir: con el negro a 0.
func (f *filasBits) crudas(paso int) *filasImagen {
	return &filasImagen{n: 1, paso: paso, nueva: func() func(int, []byte) {
		return func(y int, dst []byte) {
			clear(dst)
			if y < f.h {
				copy(dst, f.datos[y*f.paso:(y+1)*f.paso])
			}
			for i := range dst {
				dst[i] = ^dst[i]
			}
		}
	}}
}
