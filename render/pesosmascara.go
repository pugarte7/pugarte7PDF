package render

import (
	"bytes"
	"io"

	"gopdf/pdf"
)

// Al reducir una imagen con transparencia, cada muestra cuenta en el color de su píxel por lo opaca que es. Lo que hay
// debajo de lo transparente (casi siempre negro) no se ve, y sin esto dejaría un cerco alrededor de lo que sí.

// pesosMascara: la opacidad de cada muestra, a la resolución de la máscara.
type pesosMascara struct {
	w, h int
	a    []byte
}

// maxPesosMascara: muestras de una máscara que se leen enteras para esto como mucho.
const maxPesosMascara = 1 << 28

// leerPesos lee las opacidades de la /SMask o la /Mask de una imagen; nil si no tiene, si es opaca o si no hay que
// contar con ella.
func (it *Interprete) leerPesos(dic, recursos pdf.Dict) *pesosMascara {
	d := it.doc
	s, explicita := d.Str(dic["SMask"]), false
	if s == nil {
		s, explicita = d.Str(dic["Mask"]), true
	} else if s.Dict["Matte"] != nil {
		return nil // los colores ya vienen multiplicados por su opacidad
	}
	if s == nil {
		return nil
	}
	w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
	h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
	if w <= 0 || h <= 0 || w > 1<<20 || h > 1<<20 || w*h > maxPesosMascara {
		return nil
	}
	bpc, valor := it.opacidades(s, explicita, recursos)
	if valor == nil {
		return nil
	}
	p := &pesosMascara{w: w, h: h}
	r, err := d.Lector(s)
	if err != nil {
		return nil
	}
	switch f, _ := d.UltimoFiltro(s); f {
	case "DCTDecode", "DCT":
		b, _ := io.ReadAll(r)
		if m, err := leerJPEGPropio(b); err == nil {
			if m.nc != 1 {
				return nil
			}
			p.a, p.w, p.h = m.pixeles(), m.w, m.h
			break
		}
		im, err := leerJPEG(b)
		if err != nil {
			return nil
		}
		var nc int
		if p.a, nc, p.w, p.h = pixelesJPEG(im); nc != 1 {
			return nil
		}
	case "JPXDecode", "JBIG2Decode", "CCITTFaxDecode", "CCF":
		return nil
	default:
		paso := (w*bpc + 7) / 8
		todo := d.ImagenEntera(s, h*paso)
		if bpc == 8 && todo != nil {
			p.a = todo
			break
		}
		if todo != nil {
			r = bytes.NewReader(todo)
		}
		fila := make([]byte, paso)
		p.a = make([]byte, w*h)
		for y := 0; y < h; y++ {
			o := p.a[y*w : (y+1)*w]
			if _, err := io.ReadFull(r, fila); err != nil {
				return nil
			}
			if bpc == 8 {
				copy(o, fila)
				continue
			}
			for x := range o {
				if bpc == 16 {
					o[x] = fila[2*x]
				} else {
					o[x] = byte(leerMuestra(fila, x, bpc))
				}
			}
		}
	}
	opaca, tal := byte(255), true
	for v, a := range valor {
		tal = tal && v == int(a)
	}
	for i, v := range p.a {
		if !tal {
			v = valor[v]
			p.a[i] = v
		}
		opaca &= v
	}
	if opaca == 255 {
		return nil
	}
	return p
}

// opacidades da los bits de una muestra de la máscara s y la opacidad de cada valor (de 16 bits, según los 8 de arriba). Una
// máscara suave se lee como cualquier imagen, con su /Decode y su espacio de color. nil si no es de un componente.
func (it *Interprete) opacidades(s *pdf.Stream, explicita bool, recursos pdf.Dict) (bpc int, t *[256]byte) {
	d := it.doc
	dec := d.Nums(s.Dict["Decode"])
	f, _ := d.UltimoFiltro(s)
	foto := f == "DCTDecode" || f == "DCT"
	if explicita {
		if foto {
			return 0, nil
		}
		pinta := 0
		if len(dec) >= 2 && dec[0] > dec[1] {
			pinta = 1
		}
		t = new([256]byte)
		t[pinta] = 255
		return 1, t
	}
	var esp EspacioColor = esGray{}
	if cs := d.Resolver(s.Dict["ColorSpace"]); cs != nil {
		esp = it.c.espacio(d, cs, recursos)
	}
	bpc, _ = pdf.Int(d.Resolver(s.Dict["BitsPerComponent"]))
	if foto || bpc <= 0 {
		bpc = 8
	}
	if foto && esp.N() != 1 {
		esp = esGray{} // como en decodificar
	}
	if esp.N() != 1 || bpc != 1 && bpc != 2 && bpc != 4 && bpc != 8 && bpc != 16 {
		return 0, nil
	}
	pasos := 1<<min(bpc, 8) - 1
	dmin, dmax := rangosMuestra(esp, dec, 1, float64(int(1)<<bpc-1))
	t = new([256]byte)
	for v := range pasos + 1 {
		r, _, _ := esp.RGB([]float64{dmin[0] + float64(v)*(dmax[0]-dmin[0])/float64(pasos)})
		t[v] = aByte(r)
	}
	return bpc, t
}

// lector da las opacidades de cada fila de una imagen de w x h.
func (p *pesosMascara) lector(w, h int) func(y int) []byte {
	var buf []byte
	if p.w != w {
		buf = make([]byte, w)
	}
	hecha := -1
	return func(y int) []byte {
		ym := y * p.h / h
		m := p.a[ym*p.w:][:p.w]
		if p.w == w {
			return m
		}
		if ym != hecha {
			hecha = ym
			for x := range buf {
				buf[x] = m[x*p.w/w]
			}
		}
		return buf
	}
}

// pesar: las filas de f, de w x h, multiplicadas por las opacidades.
func (p *pesosMascara) pesar(f *filasImagen, w, h int) *filasImagen {
	return &filasImagen{n: f.n, nueva: func() func(int, []byte) {
		fila, opacidad := f.nueva(), p.lector(w, h)
		return func(y int, dst []byte) {
			fila(y, dst)
			pesarFila(dst, opacidad(y), f.n)
		}
	}}
}

// pesarFila escribe en b (n octetos por muestra) su producto por las opacidades a.
func pesarFila(b, a []byte, n int) {
	if n == 3 {
		for x, v := range a {
			q := b[3*x : 3*x+3 : 3*x+3]
			if v == 255 {
				continue
			}
			if v == 0 {
				q[0], q[1], q[2] = 0, 0, 0
				continue
			}
			w := uint32(v)
			q[0], q[1], q[2] = byte((uint32(q[0])*w+127)/255), byte((uint32(q[1])*w+127)/255), byte((uint32(q[2])*w+127)/255)
		}
		return
	}
	for i := range b[:len(a)*n] {
		b[i] = byte((uint32(b[i])*uint32(a[i/n]) + 127) / 255)
	}
}

// dividir deshace en los colores de img, ya reducida desde w x h, el producto por las opacidades.
func (p *pesosMascara) dividir(img *imagenDec, w, h int) {
	cx, cy := img.cx, img.cy
	f := &filasImagen{n: 1, nueva: func() func(int, []byte) {
		fila := p.lector(w, h)
		return func(y int, dst []byte) { copy(dst, fila(y)) }
	}}
	f.sumar(cx, cy, w, h, func(y int, tot []uint64, _ int64) {
		for x, v := range tot {
			if v == 0 {
				continue
			}
			k := float32(cx.peso(x)*cy.peso(y)) * 255 / float32(v)
			q := img.px[4*(y*img.w+x):][:3]
			q[0], q[1], q[2] = min(q[0]*k, 1), min(q[1]*k, 1), min(q[2]*k, 1)
		}
	})
}
