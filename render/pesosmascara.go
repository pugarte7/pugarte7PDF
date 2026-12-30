package render

import (
	"io"

	"gopdf/pdf"
)

// Al reducir una imagen con transparencia, cada muestra cuenta en el color de su píxel por lo opaca que es. Lo que hay
// debajo de lo transparente (casi siempre negro) no se ve, y sin esto dejaría un cerco alrededor de lo que sí.

// pesosMascara: la opacidad de cada muestra de una imagen, a la resolución de su máscara si es menor.
type pesosMascara struct {
	w, h  int
	a     []byte
	igual bool // la máscara tiene las mismas muestras que la imagen
}

// maxPesosMascara: muestras de una máscara que se leen para esto como mucho.
const maxPesosMascara = 1 << 28

// leerPesos lee las opacidades de la máscara s (ver mascaraImagen) de una imagen de w x h muestras; nil si son todas opacas o si
// no se sabe leer.
func (it *Interprete) leerPesos(s *pdf.Stream, explicita bool, w, h int, recursos pdf.Dict) (p *pesosMascara, opaca bool) {
	d := it.doc
	mw, mh := medidas(d, s)
	if mw <= 0 || mh <= 0 || mw > 1<<20 || mh > 1<<20 || mw*mh > maxPesosMascara {
		return nil, false
	}
	bpc, valor := it.opacidades(s, explicita, recursos)
	if valor == nil {
		return nil, false
	}
	r, err := d.Lector(s)
	if err != nil {
		return nil, false
	}
	var todo []byte // las muestras
	paso := (mw*bpc + 7) / 8
	switch f, _ := d.UltimoFiltro(s); f {
	case "DCTDecode", "DCT":
		b, _ := io.ReadAll(r)
		nc := 0
		if m, err := leerJPEGPropio(b); err == nil {
			if nc = m.nc; nc == 1 {
				todo, mw, mh = m.pixeles(), m.w, m.h
			}
		} else if im, err := leerJPEG(b); err == nil {
			todo, nc, mw, mh = pixelesJPEG(im)
		}
		if nc != 1 {
			return nil, false
		}
	case "JPXDecode", "JBIG2Decode", "CCITTFaxDecode", "CCF":
		return nil, false
	default:
		if todo = d.ImagenEntera(s, mh*paso); todo == nil {
			if todo = leerHasta(r, mh*paso); len(todo) < mh*paso {
				return nil, false
			}
		}
	}
	p = &pesosMascara{w: min(mw, w), h: min(mh, h), igual: mw == w && mh == h}
	if bpc == 8 && p.w == mw && p.h == mh {
		tal := true
		for v, a := range valor {
			tal = tal && v == int(a)
		}
		if p.a = todo; !tal {
			for i, v := range todo {
				todo[i] = valor[v]
			}
		}
	} else {
		p.a = make([]byte, p.w*p.h)
		paralelo(0, p.h, mw*mh, func(ya, yb int) { p.promediar(todo, mw, mh, bpc, valor, ya, yb) })
	}
	todas := byte(255)
	for _, v := range p.a {
		todas &= v
	}
	if todas == 255 {
		return nil, true
	}
	return p, false
}

// promediar da a las filas [ya, yb) la media de las opacidades de la máscara, de mw x mh, que caen en cada muestra; no cero si
// alguna se ve.
func (p *pesosMascara) promediar(datos []byte, mw, mh, bpc int, valor *[256]byte, ya, yb int) {
	paso := (mw*bpc + 7) / 8
	fila, suma := make([]byte, mw), make([]uint64, p.w)
	for y := ya; y < yb; y++ {
		y0, y1 := y*mh/p.h, (y+1)*mh/p.h
		clear(suma)
		for j := y0; j < y1; j++ {
			switch b := datos[j*paso:][:paso]; bpc {
			case 8:
				for i, v := range b {
					fila[i] = valor[v]
				}
			case 16:
				for i := range fila {
					fila[i] = valor[b[2*i]]
				}
			default:
				for i := range fila {
					fila[i] = valor[leerMuestra(b, i, bpc)]
				}
			}
			if p.w == mw {
				for x, v := range fila {
					suma[x] += uint64(v)
				}
				continue
			}
			i := 0
			for x := range suma {
				for fin := (x + 1) * mw / p.w; i < fin; i++ {
					suma[x] += uint64(fila[i])
				}
			}
		}
		o := p.a[y*p.w:][:p.w]
		for x, v := range suma {
			n := uint64((x+1)*mw/p.w-x*mw/p.w) * uint64(y1-y0)
			o[x] = byte((v + n - 1) / n)
		}
	}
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

// dividir deshace en los colores de img, ya reducida desde w x h, el producto por las opacidades. Con ponerlas, multiplica además su
// alfa por la media de las de cada píxel.
func (p *pesosMascara) dividir(img *imagenDec, w, h int, ponerlas bool) {
	cx, cy := img.cx, img.cy
	f := &filasImagen{n: 1, nueva: func() func(int, []byte) {
		fila := p.lector(w, h)
		return func(y int, dst []byte) { copy(dst, fila(y)) }
	}}
	f.sumar(cx, cy, w, h, func(y int, tot []uint64, _ int64) {
		for x, v := range tot {
			peso := float32(cx.peso(x)*cy.peso(y)) * 255
			q := img.px[4*(y*img.w+x):][:4]
			if v != 0 {
				k := peso / float32(v)
				q[0], q[1], q[2] = min(q[0]*k, 1), min(q[1]*k, 1), min(q[2]*k, 1)
			}
			if ponerlas && peso > 0 {
				q[3] *= float32(v) / peso
			}
		}
	})
}
