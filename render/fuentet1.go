package render

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
)

// Lector de fuentes Type 1 (Adobe Type 1 Font Format): el programa de FontFile, en claro hasta "eexec" y
// cifrado después (en binario o en hexadecimal), con las Subrs y los CharStrings cifrados otra vez.

var errT1 = errors.New("type1: programa no válido")

// descifrarT1 deshace el cifrado de eexec (r = 55665) o de los charstrings (r = 4330).
func descifrarT1(b []byte, r uint16) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = c ^ byte(r>>8)
		r = (uint16(c)+r)*52845 + 22719
	}
	return out
}

func esHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func valorHex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// segmentosPFB junta los segmentos de un PFB (0x80 tipo longitud datos...).
func segmentosPFB(b []byte) []byte {
	var out []byte
	for i := 0; i+6 <= len(b) && b[i] == 0x80; {
		if b[i+1] == 3 {
			break
		}
		n := int(b[i+2]) | int(b[i+3])<<8 | int(b[i+4])<<16 | int(b[i+5])<<24
		i += 6
		if n < 0 || i+n > len(b) {
			n = len(b) - i
		}
		out = append(out, b[i:i+n]...)
		i += n
	}
	return out
}

// lexT1 recorre fichas PostScript sencillas (sin interpretar nada).
type lexT1 struct {
	b       []byte
	i       int
	abierta bool // hay una cadena que no se cierra
}

func blancoT1(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func delimT1(c byte) bool {
	return c == '/' || c == '[' || c == ']' || c == '{' || c == '}' || c == '(' || c == ')' || c == '<' || c == '>' || c == '%'
}

// ficha devuelve la siguiente ficha ("" al final). Los nombres llevan su '/'.
func (l *lexT1) ficha() string {
	for l.i < len(l.b) {
		c := l.b[l.i]
		if blancoT1(c) {
			l.i++
			continue
		}
		if c == '%' {
			for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
				l.i++
			}
			continue
		}
		break
	}
	if l.i >= len(l.b) {
		return ""
	}
	ini := l.i
	c := l.b[l.i]
	if c == '/' {
		l.i++
	} else if delimT1(c) {
		l.i++
		return string(l.b[ini:l.i])
	}
	for l.i < len(l.b) && !blancoT1(l.b[l.i]) && !delimT1(l.b[l.i]) {
		l.i++
	}
	return string(l.b[ini:l.i])
}

// enteroT1 lee un entero, que puede ir en otra base: 8#101.
func enteroT1(f string) (int, error) {
	if base, n, ok := strings.Cut(f, "#"); ok {
		if b, err := strconv.Atoi(base); err == nil && b >= 2 && b <= 36 {
			v, err := strconv.ParseInt(n, b, 32)
			return int(v), err
		}
	}
	return strconv.Atoi(f)
}

// codificacionLatin1 da los nombres de ISOLatin1Encoding: los de los caracteres de ISO 8859-1, salvo unos pocos.
func codificacionLatin1() (c [256]string) {
	for k := range c {
		if k >= 32 && k < 127 || k > 160 {
			c[k] = nombreDeRuna(rune(k))
		}
	}
	for k, n := range map[int]string{39: "quoteright", 45: "minus", 96: "quoteleft", 144: "dotlessi", 145: "grave", 146: "acute", 147: "circumflex",
		148: "tilde", 149: "macron", 150: "breve", 151: "dotaccent", 152: "dieresis", 154: "ring", 155: "cedilla", 157: "hungarumlaut", 158: "ogonek",
		159: "caron", 160: "space", 173: "hyphen", 175: "macron"} {
		c[k] = n
	}
	return c
}

// binario lee n bytes tras el RD y su espacio.
func (l *lexT1) binario(n int) []byte {
	l.i++ // un solo espacio tras RD
	if n < 0 || l.i+n > len(l.b) {
		l.i = len(l.b)
		return nil
	}
	d := l.b[l.i : l.i+n]
	l.i += n
	return d
}

// cadena salta lo que queda de una cadena tras su paréntesis. La que no se cierra no se lleva el resto del programa: desde ahí
// ya no se salta ninguna.
func (l *lexT1) cadena() {
	ini := l.i
	for hondo := 1; hondo > 0 && !l.abierta; l.i++ {
		if l.i >= len(l.b) {
			l.i, l.abierta = ini, true
			return
		}
		switch l.b[l.i] {
		case '\\':
			l.i++
		case '(':
			hondo++
		case ')':
			hondo--
		}
	}
}

// buscarEexec da el sitio de la palabra eexec que se ejecuta, que no es la de un comentario, una cadena o un procedimiento. Si no
// aparece así, la primera que haya; -1 si no hay ninguna.
func buscarEexec(b []byte) int {
	primera := bytes.Index(b, []byte("eexec"))
	if primera < 0 {
		return -1
	}
	l, hondo := &lexT1{b: b}, 0
	for f := l.ficha(); f != ""; f = l.ficha() {
		switch f {
		case "(":
			l.cadena()
		case "{":
			hondo++
		case "}":
			hondo--
		case "eexec":
			if hondo <= 0 {
				return l.i - len(f)
			}
		}
	}
	return primera
}

func leerType1(b []byte) (*programaFuente, error) {
	if len(b) > 0 && b[0] == 0x80 {
		b = segmentosPFB(b)
	}
	k := buscarEexec(b)
	if k < 0 {
		return nil, errT1
	}
	claro := b[:k]
	// Lo cifrado no empieza por un espacio, un tabulador ni un fin de línea; por un 0 o un salto de página, sí puede.
	cif := bytes.TrimLeft(b[k+5:], " \t\r\n")
	if len(cif) >= 4 && esHex(cif[0]) && esHex(cif[1]) && esHex(cif[2]) && esHex(cif[3]) {
		h := make([]byte, 0, len(cif)/2)
		alto, hay := byte(0), false
		for _, c := range cif {
			if !esHex(c) {
				if blancoT1(c) {
					continue
				}
				break
			}
			if hay {
				h = append(h, alto<<4|valorHex(c))
			} else {
				alto = valorHex(c)
			}
			hay = !hay
		}
		cif = h
	}
	if len(cif) < 4 {
		return nil, errT1
	}
	dec := descifrarT1(cif, 55665)[4:]
	p := &programaFuente{tipo1: true, lenIV: 4, nombres: map[string]int{}, matriz: milesimas}

	// Parte en claro: FontMatrix y Encoding.
	var codif [256]string
	l := &lexT1{b: claro}
	for f := l.ficha(); f != ""; f = l.ficha() {
		switch f {
		case "(":
			l.cadena()
		case "/FontMatrix":
			var v []float64
			for g := l.ficha(); g != "" && g != "]" && g != "}" && len(v) < 6; g = l.ficha() {
				if x, err := strconv.ParseFloat(g, 64); err == nil {
					v = append(v, x)
				}
			}
			if len(v) == 6 {
				p.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
			}
		case "/Encoding":
			g := l.ficha()
			switch g {
			case "StandardEncoding":
				for c := range codif {
					codif[c] = nombreEstandar(c)
				}
				continue
			case "ISOLatin1Encoding":
				codif = codificacionLatin1()
				continue
			case "[": // los nombres de todos los códigos
				for c := 0; g != "" && g != "]"; c++ {
					if g = l.ficha(); c < 256 && len(g) > 1 && g[0] == '/' {
						codif[c] = g[1:]
					}
				}
				continue
			}
			// dup código /nombre put ... hasta def
			for g != "" && g != "def" {
				if g == "dup" {
					c, err := enteroT1(l.ficha())
					if n := l.ficha(); err == nil && c >= 0 && c < 256 && len(n) > 1 && n[0] == '/' {
						codif[c] = n[1:]
					}
				}
				g = l.ficha()
			}
		}
	}

	// Parte cifrada: lenIV, Subrs y CharStrings.
	l = &lexT1{b: dec}
	var cs [][]byte
	descifrarCS := func(d []byte) []byte {
		if p.lenIV < 0 {
			return d
		}
		if len(d) < p.lenIV {
			return nil
		}
		return descifrarT1(d, 4330)[p.lenIV:]
	}
	for f := l.ficha(); f != ""; f = l.ficha() {
		switch f {
		case "/lenIV":
			if v, err := enteroT1(l.ficha()); err == nil && v >= -1 && v < 256 {
				p.lenIV = v
			}
		case "/Subrs":
			n, err := enteroT1(l.ficha())
			if err != nil || n < 0 {
				continue
			}
			// Hay fuentes con dos juegos (según la resolución): vale el primero.
			repetida := p.subrs != nil
			if !repetida {
				p.subrs = make([][]byte, min(n, 1<<16))
			}
			// dup i n RD <bytes> NP ... La fuente llama a RD, NP y ND como quiere.
			for {
				ant := l.i
				g := l.ficha()
				if g == "" || g == "def" || g == "ND" || g == "|-" || g[0] == '/' {
					l.i = ant
					break
				}
				if g != "dup" {
					continue
				}
				ant = l.i
				i, e1 := enteroT1(l.ficha())
				if e1 != nil { // ya es otra cosa: dup /CharStrings
					l.i = ant
					break
				}
				m, e2 := enteroT1(l.ficha())
				l.ficha() // RD o -|
				d := l.binario(m)
				if !repetida && e2 == nil && i >= 0 && i < len(p.subrs) {
					p.subrs[i] = descifrarCS(d)
				}
			}
		case "/CharStrings":
			// n dict dup begin /nombre n RD <bytes> ND ... end
			for {
				g := l.ficha()
				if g == "" || g == "end" {
					break
				}
				if len(g) < 2 || g[0] != '/' {
					continue
				}
				m, err := enteroT1(l.ficha())
				if err != nil {
					continue
				}
				l.ficha() // RD o -|
				d := l.binario(m)
				if _, ya := p.nombres[g[1:]]; !ya && len(cs) < 1<<16 {
					p.nombres[g[1:]] = len(cs)
					cs = append(cs, descifrarCS(d))
				}
			}
		}
	}
	if len(cs) == 0 {
		return nil, errT1
	}
	// .notdef en el glifo 0, como en CFF.
	if g, ok := p.nombres[".notdef"]; ok && g != 0 {
		otro := cs[0]
		for n, v := range p.nombres {
			if v == 0 {
				p.nombres[n] = g
			}
		}
		cs[0], cs[g] = cs[g], otro
		p.nombres[".notdef"] = 0
	} else if !ok {
		for n, v := range p.nombres {
			p.nombres[n] = v + 1
		}
		cs = append([][]byte{nil}, cs...)
		p.nombres[".notdef"] = 0
	}
	p.cs = cs
	for c, n := range codif {
		p.codif[c] = p.glifoNombre(n)
	}
	return p, nil
}
