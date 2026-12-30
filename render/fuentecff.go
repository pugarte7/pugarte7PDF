package render

import (
	"encoding/binary"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Lector de CFF (Compact Font Format, Adobe TN 5176): el programa de fuente de FontFile3 /Type1C y
// /CIDFontType0C, y la tabla CFF de una OpenType.

var errCFF = errors.New("cff: programa no válido")

// indiceCFF lee un INDEX en b[off:]; devuelve sus elementos y dónde acaba.
func indiceCFF(b []byte, off int) ([][]byte, int, error) {
	if off < 0 || off+2 > len(b) {
		return nil, 0, errCFF
	}
	n := int(b[off])<<8 | int(b[off+1])
	if n == 0 {
		return nil, off + 2, nil
	}
	if off+3 > len(b) {
		return nil, 0, errCFF
	}
	tam := int(b[off+2])
	if tam < 1 || tam > 4 {
		return nil, 0, errCFF
	}
	tabla := off + 3
	datos := tabla + (n+1)*tam - 1 // los desplazamientos empiezan en 1
	if datos >= len(b)+1 || tabla+(n+1)*tam > len(b) {
		return nil, 0, errCFF
	}
	leer := func(k int) int {
		v := 0
		for j := 0; j < tam; j++ {
			v = v<<8 | int(b[tabla+k*tam+j])
		}
		return v
	}
	out := make([][]byte, n)
	ant := leer(0)
	for k := 0; k < n; k++ {
		sig := leer(k + 1)
		if ant < 1 || sig < ant || datos+sig > len(b) {
			return nil, 0, errCFF
		}
		out[k] = b[datos+ant : datos+sig]
		ant = sig
	}
	return out, datos + ant, nil
}

// maxOperandosCFF: los que puede llevar un operador de un DICT.
const maxOperandosCFF = 48

// dicCFF lee un DICT: operador (12 x se guarda como 1200+x) -> operandos.
func dicCFF(b []byte) map[int][]float64 {
	d := map[int][]float64{}
	var ops []float64
	for i := 0; i < len(b); {
		ops = ops[:min(len(ops), maxOperandosCFF)]
		c := b[i]
		switch {
		case c == 28:
			if i+2 >= len(b) {
				return d
			}
			ops = append(ops, float64(int16(uint16(b[i+1])<<8|uint16(b[i+2]))))
			i += 3
		case c == 29:
			if i+4 >= len(b) {
				return d
			}
			ops = append(ops, float64(int32(uint32(b[i+1])<<24|uint32(b[i+2])<<16|uint32(b[i+3])<<8|uint32(b[i+4]))))
			i += 5
		case c == 30:
			var sb strings.Builder
			i++
		real:
			for ; i < len(b); i++ {
				for _, nib := range [2]byte{b[i] >> 4, b[i] & 15} {
					switch {
					case nib <= 9:
						sb.WriteByte('0' + nib)
					case nib == 0xa:
						sb.WriteByte('.')
					case nib == 0xb:
						sb.WriteByte('E')
					case nib == 0xc:
						sb.WriteString("E-")
					case nib == 0xe:
						sb.WriteByte('-')
					case nib == 0xf:
						i++
						break real
					}
				}
			}
			v, _ := strconv.ParseFloat(sb.String(), 64)
			ops = append(ops, v)
		case c >= 32 && c <= 246:
			ops = append(ops, float64(int(c)-139))
			i++
		case c >= 247 && c <= 250:
			if i+1 >= len(b) {
				return d
			}
			ops = append(ops, float64((int(c)-247)*256+int(b[i+1])+108))
			i += 2
		case c >= 251 && c <= 254:
			if i+1 >= len(b) {
				return d
			}
			ops = append(ops, float64(-(int(c)-251)*256-int(b[i+1])-108))
			i += 2
		case c <= 21:
			op := int(c)
			i++
			if c == 12 {
				if i >= len(b) {
					return d
				}
				op = 1200 + int(b[i])
				i++
			}
			d[op] = ops
			ops = nil
		default:
			i++
		}
	}
	return d
}

func entero(d map[int][]float64, op, k int, def int) int {
	if v := d[op]; k < len(v) {
		return int(v[k])
	}
	return def
}

// privadoCFF lee un Private DICT (tamaño y desplazamiento en el Top DICT o en un FD): anchos y subrutinas. leidas son las
// subrutinas de los anteriores, por su sitio.
func privadoCFF(b []byte, d map[int][]float64, leidas map[int][][]byte) (defW, nomW float64, subrs [][]byte) {
	v := d[18]
	if len(v) < 2 {
		return
	}
	tam, off := int(v[0]), int(v[1])
	if tam < 0 || off < 0 || off+tam > len(b) {
		return
	}
	p := dicCFF(b[off : off+tam])
	if w := p[20]; len(w) > 0 {
		defW = w[0]
	}
	if w := p[21]; len(w) > 0 {
		nomW = w[0]
	}
	if s := p[19]; len(s) > 0 {
		o := off + int(s[0])
		if _, ya := leidas[o]; !ya {
			leidas[o], _, _ = indiceCFF(b, o)
		}
		subrs = leidas[o]
	}
	return
}

func leerCFF(b []byte) (*programaFuente, error) {
	if len(b) < 4 || b[0] != 1 {
		return nil, errCFF
	}
	_, off, err := indiceCFF(b, int(b[2])) // nombres
	if err != nil {
		return nil, err
	}
	tops, off, err := indiceCFF(b, off)
	if err != nil || len(tops) == 0 {
		return nil, errCFF
	}
	cadenas, off, err := indiceCFF(b, off)
	if err != nil {
		return nil, err
	}
	gsubrs, _, err := indiceCFF(b, off)
	if err != nil {
		return nil, err
	}
	top := dicCFF(tops[0])
	p := &programaFuente{gsubrs: gsubrs, nombres: map[string]int{}, matriz: milesimas}
	if v := top[1207]; len(v) == 6 {
		p.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
	}
	if entero(top, 1206, 0, 2) == 1 {
		p.tipo1 = true
		p.lenIV = -1
	}
	cs, _, err := indiceCFF(b, entero(top, 17, 0, -1))
	if err != nil || len(cs) == 0 {
		return nil, errCFF
	}
	p.cs = cs
	ng := len(cs)
	nombre := func(sid int) string {
		std := cadenasCFF()
		switch {
		case sid < len(std):
			return std[sid]
		case sid-len(std) < len(cadenas) && len(cadenas[sid-len(std)]) < 1<<10: // todos los glifos pueden llamarse igual
			return string(cadenas[sid-len(std)])
		}
		return ""
	}
	// charset: el SID (o el CID) de cada glifo.
	sids := make([]int32, ng)
	switch cso := entero(top, 15, 0, 0); {
	case cso == 0: // ISOAdobe
		for g := range sids {
			if g <= 228 {
				sids[g] = int32(g)
			}
		}
	case cso == 1 || cso == 2: // Expert, ExpertSubset
		g := 1
		for _, r := range charsetsExpertos[cso-1] {
			for sid := r[0]; sid <= r[1] && g < ng; sid++ {
				sids[g] = sid
				g++
			}
		}
	case cso > 2 && cso < len(b):
		formato := b[cso]
		i := cso + 1
		g := 1
		switch formato {
		case 0:
			for ; g < ng && i+1 < len(b); g++ {
				sids[g] = int32(b[i])<<8 | int32(b[i+1])
				i += 2
			}
		case 1, 2:
			for g < ng && i+2 < len(b) {
				primero := int32(b[i])<<8 | int32(b[i+1])
				quedan := int32(b[i+2])
				i += 3
				if formato == 2 {
					if i >= len(b) {
						break
					}
					quedan = quedan<<8 | int32(b[i])
					i++
				}
				for k := int32(0); k <= quedan && g < ng; k++ {
					sids[g] = primero + k
					g++
				}
			}
		}
	}
	if top[1230] != nil { // ROS: CFF con CID
		p.esCID = true
		p.cids = sids
		if !slices.IsSorted(sids) {
			p.deCID = make(map[int32]int, ng)
			for g := ng - 1; g >= 0; g-- {
				p.deCID[sids[g]] = g
			}
		}
		fds, _, err := indiceCFF(b, entero(top, 1236, 0, -1))
		if err != nil || len(fds) == 0 {
			return nil, errCFF
		}
		if len(fds) > 256 {
			fds = fds[:256]
		}
		leidas := map[int][][]byte{}
		for _, f := range fds {
			df := dicCFF(f)
			dw, nw, subrs := privadoCFF(b, df, leidas)
			// La matriz puede ir en cada FD, en el Top o repartida entre los dos.
			m := Identidad
			if v := df[1207]; len(v) == 6 {
				m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
				if len(top[1207]) == 6 {
					m = m.Mul(p.matriz)
				}
			} else {
				m = p.matriz
			}
			p.fdMat = append(p.fdMat, m)
			p.defW = append(p.defW, dw)
			p.nomW = append(p.nomW, nw)
			p.fdSubrs = append(p.fdSubrs, subrs)
		}
		p.fdSel = make([]uint8, ng)
		if so := entero(top, 1237, 0, -1); so >= 0 && so < len(b) {
			switch b[so] {
			case 0:
				for g := 0; g < ng && so+1+g < len(b); g++ {
					p.fdSel[g] = b[so+1+g]
				}
			case 3:
				if so+3 <= len(b) {
					nr := int(b[so+1])<<8 | int(b[so+2])
					i := so + 3
					g := 0 // los tramos van en orden: ninguno vuelve atrás
					for r := 0; r < nr && i+5 <= len(b); r++ {
						fin := min(int(b[i+3])<<8|int(b[i+4]), ng)
						for g = max(g, int(b[i])<<8|int(b[i+1])); g < fin; g++ {
							p.fdSel[g] = b[i+2]
						}
						i += 3
					}
				}
			}
		}
		return p, nil
	}
	dw, nw, subrs := privadoCFF(b, top, map[int][][]byte{})
	p.defW, p.nomW, p.subrs = []float64{dw}, []float64{nw}, subrs
	for g := ng - 1; g >= 0; g-- {
		if n := nombre(int(sids[g])); n != "" {
			p.nombres[n] = g
		}
	}
	// Codificación propia: las predefinidas van por nombres; las demás dan el código de cada glifo, y varios pueden llamarse igual.
	switch eo := entero(top, 16, 0, 0); {
	case eo == 0:
		for c := range p.codif {
			p.codif[c] = p.glifoNombre(nombreEstandar(c))
		}
	case eo == 1:
		for c, sid := range codificacionExperta() {
			p.codif[c] = p.glifoNombre(nombre(sid))
		}
	case eo > 1 && eo < len(b):
		formato := b[eo]
		i := eo + 1
		switch formato & 0x7f {
		case 0:
			if i < len(b) {
				n := int(b[i])
				i++
				for g := 1; g <= n && i < len(b); g++ {
					if g < ng {
						p.codif[b[i]] = g
					}
					i++
				}
			}
		case 1:
			if i < len(b) {
				nr := int(b[i])
				i++
				g := 1
				for r := 0; r < nr && i+1 < len(b); r++ {
					c, quedan := int(b[i]), int(b[i+1])
					i += 2
					for k := 0; k <= quedan && c+k < 256; k++ {
						if g < ng {
							p.codif[c+k] = g
						}
						g++
					}
				}
			}
		}
		if formato&0x80 != 0 && i < len(b) {
			n := int(b[i])
			i++
			for k := 0; k < n && i+2 < len(b); k++ {
				p.codif[b[i]] = p.glifoNombre(nombre(int(b[i+1])<<8 | int(b[i+2])))
				i += 3
			}
		}
	}
	return p, nil
}

// abrirOpenTypeCFF lee una OpenType que trae sus contornos en la tabla CFF, con sus cmap; nil si no es una de ellas. Si los
// trae de las dos clases, manda la marca del principio.
func abrirOpenTypeCFF(b []byte) (*programaFuente, *cmapsTT) {
	t := leerTablasTT(b)
	if t["CFF "] == nil || t["glyf"] != nil && string(b[:4]) != "OTTO" {
		return nil, nil
	}
	p, err := leerCFF(t["CFF "])
	if err != nil {
		return nil, nil
	}
	// El tamaño es el de FontMatrix. La de por defecto no dice nada: vale entonces el de la tabla head.
	if h := t["head"]; len(h) >= 20 {
		if u := float64(binary.BigEndian.Uint16(h[18:])); u >= 16 && u <= 16384 {
			em := Matriz{1 / u, 0, 0, 1 / u, 0, 0}
			if p.matriz == milesimas {
				p.matriz = em
			}
			for i, m := range p.fdMat {
				if m == milesimas {
					p.fdMat[i] = em
				}
			}
		}
	}
	return p, leerCmapsTT(t["cmap"])
}

// gidPorCmap da el glifo de un código como en una TrueType (9.6.6.4): por la cmap y, lo que no esté en ella, por los nombres
// del CFF, que hacen de tabla post. r es el carácter de nombre; dicho, si lo da /Encoding; marcada, si la fuente es simbólica
// según /Flags, y simbolica, si además no trae /Encoding.
func (f *Tipo) gidPorCmap(code int, nombre string, r rune, dicho, simbolica, marcada bool) (g int) {
	if simbolica {
		g = f.cmaps.simbolo(code)
	}
	if g == 0 && r != 0 {
		g = f.cmaps.runa(r)
	}
	if g == 0 {
		g = f.prog.glifoNombre(nombre)
	}
	if g == 0 && (marcada || r == 0 || f.cmaps.unicode == nil) {
		g = f.cmaps.simbolo(code)
	}
	if g == 0 && dicho {
		g = glifoNumerado(nombre, len(f.prog.cs))
	}
	if g == 0 && f.cmaps.vacia() && code < len(f.prog.cs) {
		g = code // sin cmap ni nombres: los códigos son los glifos
	}
	return g
}
