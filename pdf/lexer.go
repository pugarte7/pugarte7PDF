package pdf

import (
	"bytes"
	"errors"
	"math"
	"strconv"
)

// Clases de carácter de la especificación (7.2.2).
var (
	esBlanco  [256]bool
	esDelim   [256]bool
	esRegular [256]bool
)

func init() {
	for _, c := range []byte{0, 9, 10, 12, 13, 32} {
		esBlanco[c] = true
	}
	for _, c := range []byte("()<>[]{}/%") {
		esDelim[c] = true
	}
	for c := range esRegular {
		esRegular[c] = !esBlanco[c] && !esDelim[c]
	}
}

// EsBlanco y EsDelim se exportan para el lector de contenidos.
func EsBlanco(c byte) bool  { return esBlanco[c] }
func EsDelim(c byte) bool   { return esDelim[c] }
func EsRegular(c byte) bool { return esRegular[c] }

// SaltarBlancos avanza sobre blancos y comentarios.
func SaltarBlancos(b []byte, i int) int {
	for i < len(b) {
		c := b[i]
		if esBlanco[c] {
			i++
		} else if c == '%' {
			for i < len(b) && b[i] != '\n' && b[i] != '\r' {
				i++
			}
		} else {
			break
		}
	}
	return i
}

// Exponente lee en b[i:] el de un número como 1e-05: no vale en PDF (7.3.3), pero así los escriben algunos programas, y sin él
// un cero de una matriz sería un 1. Devuelve la potencia de 10 y la posición siguiente, que es i si no lo hay.
func Exponente(b []byte, i int) (float64, int) {
	if i >= len(b) || b[i]|0x20 != 'e' {
		return 1, i
	}
	j, neg := i+1, false
	if j < len(b) && (b[j] == '+' || b[j] == '-') {
		neg = b[j] == '-'
		j++
	}
	ini, e := j, 0
	for ; j < len(b) && b[j] >= '0' && b[j] <= '9'; j++ {
		e = min(10*e+int(b[j]-'0'), 38) // no hay reales mayores (anexo C)
	}
	if j == ini || j < len(b) && EsRegular(b[j]) {
		return 1, i
	}
	if neg {
		e = -e
	}
	return math.Pow10(e), j
}

// LeerNumero lee un número PDF en b[i:]. Devuelve el valor (int o float64) y la posición siguiente.
func LeerNumero(b []byte, i int) (any, int, bool) {
	j := i
	neg := false
	if j < len(b) && (b[j] == '+' || b[j] == '-') {
		neg = b[j] == '-'
		j++
	}
	ent := int64(0)
	dig := 0
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		if dig < 18 {
			ent = ent*10 + int64(b[j]-'0')
		}
		dig++
		j++
	}
	if j < len(b) && b[j] == '.' {
		j++
		fdig := 0
		for j < len(b) && b[j] >= '0' && b[j] <= '9' {
			j++
			fdig++
		}
		if dig+fdig == 0 {
			return nil, i, false
		}
		// Los reales se convierten con strconv para no perder precisión (hay matrices con 17 cifras significativas).
		s := b[i:j]
		if s[0] == '+' {
			s = s[1:]
		}
		if n := len(s); n > 0 && s[n-1] == '.' {
			s = s[:n-1]
		}
		if len(s) == 0 || (len(s) == 1 && s[0] == '-') {
			return 0.0, j, true
		}
		f, err := strconv.ParseFloat(string(s), 64)
		if err != nil {
			f = 0
		}
		e, j := Exponente(b, j)
		return f * e, j, true
	}
	if dig == 0 {
		return nil, i, false
	}
	if e, k := Exponente(b, j); k > j {
		if neg {
			ent = -ent
		}
		return float64(ent) * e, k, true
	}
	if dig >= 18 {
		f, err := strconv.ParseFloat(string(b[i:j]), 64)
		if err != nil {
			f = 0
		}
		return f, j, true
	}
	if neg {
		ent = -ent
	}
	return int(ent), j, true
}

func hexval(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// LeerNombre lee un nombre a partir de la barra.
func LeerNombre(b []byte, i int) (Name, int) {
	i++ // '/'
	j := i
	hayAlmohadilla := false
	for j < len(b) && EsRegular(b[j]) {
		if b[j] == '#' {
			hayAlmohadilla = true
		}
		j++
	}
	if !hayAlmohadilla {
		return Name(b[i:j]), j
	}
	out := make([]byte, 0, j-i)
	for k := i; k < j; k++ {
		if b[k] == '#' && k+2 < j {
			h, l := hexval(b[k+1]), hexval(b[k+2])
			if h >= 0 && l >= 0 {
				out = append(out, byte(h<<4|l))
				k += 2
				continue
			}
		}
		out = append(out, b[k])
	}
	return Name(out), j
}

// LeerLiteral lee una cadena entre paréntesis.
func LeerLiteral(b []byte, i int) (String, int) {
	i++ // '('
	nivel := 1
	j := i
	simple := true
	for j < len(b) {
		c := b[j]
		if c == '\\' {
			simple = false
			j += 2
			continue
		}
		if c == '(' {
			nivel++
		} else if c == ')' {
			nivel--
			if nivel == 0 {
				break
			}
		} else if c == '\r' {
			simple = false
		}
		j++
	}
	if j > len(b) {
		j = len(b)
	}
	if simple {
		return String(b[i:j]), j + 1
	}
	out := make([]byte, 0, j-i)
	for k := i; k < j && k < len(b); k++ {
		c := b[k]
		if c == '\r' {
			out = append(out, '\n')
			if k+1 < j && b[k+1] == '\n' {
				k++
			}
			continue
		}
		if c != '\\' {
			out = append(out, c)
			continue
		}
		k++
		if k >= len(b) {
			break
		}
		c = b[k]
		switch c {
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case '\r':
			if k+1 < len(b) && b[k+1] == '\n' {
				k++
			}
		case '\n':
		default:
			if c >= '0' && c <= '7' {
				v := int(c - '0')
				for n := 0; n < 2 && k+1 < len(b) && b[k+1] >= '0' && b[k+1] <= '7'; n++ {
					k++
					v = v*8 + int(b[k]-'0')
				}
				out = append(out, byte(v))
			} else {
				out = append(out, c)
			}
		}
	}
	return String(out), j + 1
}

// LeerHex lee una cadena hexadecimal <...>.
func LeerHex(b []byte, i int) (String, int) {
	i++
	out := []byte{}
	alto := -1
	for i < len(b) && b[i] != '>' {
		v := hexval(b[i])
		i++
		if v < 0 {
			continue
		}
		if alto < 0 {
			alto = v
		} else {
			out = append(out, byte(alto<<4|v))
			alto = -1
		}
	}
	if alto >= 0 {
		out = append(out, byte(alto<<4))
	}
	return String(out), i + 1
}

var errSintaxis = errors.New("pdf: error de sintaxis")

// Analizador de objetos sobre un trozo de bytes. doc se usa para resolver /Length indirectos de streams.
// Un objeto de unos kilobytes comprimidos puede llevar dentro cientos de millones de diccionarios vacíos. Los objetos de más de
// elemsGrande cosas gastan de un cupo común a todo el documento, maxElems; el que lo pasa no se lee.
const (
	elemsGrande = 1 << 20
	maxElems    = 32 << 20
)

type parser struct {
	b   []byte
	i   int
	doc *Doc
	// sinStms: se está leyendo un object stream; un /Length que esté dentro de otro (o de él mismo) se da por
	// desconocido, y el final se busca. Cargarlo podría acabar esperando a este.
	sinStms bool
	suelto  bool // es de un contenido, no del documento
	elems   int  // los objetos leídos (ver maxElems)
	saltado int  // octetos de stream que se han pasado de largo por su /Length, sin mirarlos
}

// palabra devuelve la palabra clave (o el número) que empieza en p.i sin consumirla.
func (p *parser) palabra() []byte {
	j := p.i
	for j < len(p.b) && EsRegular(p.b[j]) {
		j++
	}
	return p.b[p.i:j]
}

// maxProf: cuántos diccionarios y arrays van unos dentro de otros, como mucho. Con más, lo de dentro no se lee.
const maxProf = 500

// objeto lee un objeto directo. Las referencias "n g R" se reconocen mirando hacia delante.
func (p *parser) objeto(prof int) (any, error) {
	if prof > maxProf {
		p.i++ // siempre se avanza: un diccionario sigue leyendo tras un error, y no acabaría
		return nil, errSintaxis
	}
	if p.elems++; p.elems%elemsGrande == 0 && p.doc != nil && p.doc.grandes.Add(elemsGrande) > maxElems {
		p.i = len(p.b)
		return nil, errSintaxis
	}
	p.i = SaltarBlancos(p.b, p.i)
	if p.i >= len(p.b) {
		return nil, errSintaxis
	}
	c := p.b[p.i]
	switch c {
	case '/':
		n, j := LeerNombre(p.b, p.i)
		p.i = j
		return n, nil
	case '(':
		s, j := LeerLiteral(p.b, p.i)
		p.i = j
		return s, nil
	case '<':
		if p.i+1 < len(p.b) && p.b[p.i+1] == '<' {
			p.i += 2
			return p.dic(prof)
		}
		s, j := LeerHex(p.b, p.i)
		p.i = j
		return s, nil
	case '[':
		ini, cerrada := p.i, false
		p.i++
		arr := Array{}
		for {
			p.i = SaltarBlancos(p.b, p.i)
			if p.i >= len(p.b) {
				return arr, nil
			}
			if p.b[p.i] == ']' {
				p.i++
				return arr, nil
			}
			if p.suelto && p.espaciado() {
				// Un Tc o un Tw dentro de la lista de un TJ: ni él ni su número son de la lista.
				p.i += 2
				if n := len(arr); n > 0 {
					if _, esNum := Num(arr[n-1]); esNum {
						arr = arr[:n-1]
					}
				}
				continue
			}
			lista := p.b[p.i] == '['
			o, err := p.objeto(prof + 1)
			if err != nil {
				// En un contenido, lo que no se entiende se salta; pero si la lista no se cierra, lo que sigue ya no es suyo.
				if cerrada = cerrada || p.suelto && !lista && p.seCierra(ini+maxListaRota); cerrada {
					continue
				}
				return arr, err
			}
			arr = append(arr, o)
		}
	case ']', '>', ')', '{', '}':
		p.i++
		return nil, errSintaxis
	}
	if c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9') {
		v, j, ok := LeerNumero(p.b, p.i)
		if !ok {
			p.i++
			return 0, nil // un signo o un punto sueltos: como los demás lectores, cero
		}
		p.i = j
		// ¿Referencia indirecta?
		if n, esInt := v.(int); esInt && n >= 0 {
			k := SaltarBlancos(p.b, j)
			if k < len(p.b) && p.b[k] >= '0' && p.b[k] <= '9' {
				g, k2, ok2 := LeerNumero(p.b, k)
				if gi, ok3 := g.(int); ok2 && ok3 {
					k3 := SaltarBlancos(p.b, k2)
					if k3 < len(p.b) && p.b[k3] == 'R' && (k3+1 >= len(p.b) || !EsRegular(p.b[k3+1])) {
						p.i = k3 + 1
						return Ref{n, gi}, nil
					}
				}
			}
		}
		return v, nil
	}
	w := p.palabra()
	p.i += len(w)
	switch string(w) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}
	if len(w) == 0 {
		p.i++
	}
	return nil, errSintaxis
}

func (p *parser) dic(prof int) (any, error) {
	d := Dict{}
	for {
		p.i = SaltarBlancos(p.b, p.i)
		if p.i >= len(p.b) {
			return d, nil
		}
		if p.b[p.i] == '>' {
			p.i++
			if p.i < len(p.b) && p.b[p.i] == '>' {
				p.i++
			}
			break
		}
		if p.b[p.i] != '/' {
			// Basura: se salta un token.
			if _, err := p.objeto(prof + 1); err != nil && p.i >= len(p.b) {
				return d, nil
			}
			continue
		}
		k, j := LeerNombre(p.b, p.i)
		p.i = j
		v, err := p.objeto(prof + 1)
		if err != nil {
			// Valor ausente o roto: se ignora la clave.
			continue
		}
		if v != nil {
			d[k] = v
		}
	}
	// ¿Es un stream?
	k := SaltarBlancos(p.b, p.i)
	if k+6 <= len(p.b) && bytes.Equal(p.b[k:k+6], []byte("stream")) {
		k = inicioDatos(p.b, k+6)
		n := -1
		if p.doc != nil {
			if l, ok := Int(p.doc.longitud(d["Length"], p.sinStms)); ok {
				n = l
			}
		} else if l, ok := d["Length"].(int); ok {
			n = l
		}
		fin := -1
		if n >= 0 && n <= len(p.b)-k {
			if e, sigue := trasDatos(p.b, k+n); sigue >= 0 {
				fin = k + n
				if len(bytes.Trim(p.b[fin:e], "\r\n")) > 0 { // ceros o espacios: también son datos, y el /Length se queda corto
					fin = sinFinDeLinea(p.b, fin, e)
				}
				p.i = sigue
				p.saltado += n
			}
		}
		if fin < 0 {
			var e int
			e, p.i = finStream(p.b, k)
			fin = sinFinDeLinea(p.b, k, e)
		}
		return &Stream{Dict: d, Raw: p.b[k:fin]}, nil
	}
	return d, nil
}

// trasDatos mira lo que viene detrás de los blancos de b[i:]. Si es el endstream de un stream, o lo que seguiría si se lo han
// dejado (el endobj u otro objeto), da dónde está y dónde se sigue leyendo; si no, -1.
func trasDatos(b []byte, i int) (e, sigue int) {
	for i < len(b) && esBlanco[b[i]] {
		i++
	}
	if bytes.HasPrefix(b[i:], []byte("endstream")) {
		return i, i + 9
	}
	if bytes.HasPrefix(b[i:], []byte("endobj")) || empiezaObjeto(b, i) {
		return i, i
	}
	return i, -1
}

// finStream busca dónde acaban los datos de un stream que empiezan en b[k], sin fiarse de su /Length, y dónde se sigue
// leyendo: en su endstream, o si se lo han dejado en su endobj.
func finStream(b []byte, k int) (fin, sigue int) {
	// Los dos finales a la vez: buscar primero un endstream, si no hay ninguno, recorrería el fichero entero por cada stream.
	for i := k; ; {
		e := bytes.Index(b[i:], []byte("end"))
		if e < 0 {
			return len(b), len(b)
		}
		e += i
		i = e + 3
		if bytes.HasPrefix(b[i:], []byte("stream")) {
			return e, e + 9
		}
		if !bytes.HasPrefix(b[i:], []byte("obj")) {
			continue
		}
		i = e + 6
		// El que cierra un objeto va seguido de otro o de la tabla: si no, es parte de los datos.
		if j := SaltarBlancos(b, i); j > i && (empiezaObjeto(b, j) || bytes.HasPrefix(b[j:], []byte("xref")) || bytes.HasPrefix(b[j:], []byte("trailer")) ||
			bytes.HasPrefix(b[j:], []byte("startxref"))) {
			return e, e
		}
	}
}

// sinFinDeLinea quita de los datos b[k:fin] el fin de línea que va delante del endstream.
func sinFinDeLinea(b []byte, k, fin int) int {
	if fin > k && b[fin-1] == '\n' {
		fin--
	}
	if fin > k && b[fin-1] == '\r' {
		fin--
	}
	return fin
}

// empiezaObjeto: en b[i] hay un «n g obj».
func empiezaObjeto(b []byte, i int) bool {
	_, j, ok := leerEntero(b, i)
	if !ok {
		return false
	}
	if _, j, ok = leerEntero(b, SaltarBlancos(b, j)); !ok {
		return false
	}
	return bytes.HasPrefix(b[SaltarBlancos(b, j):], []byte("obj"))
}

// inicioDatos dice dónde empiezan los datos de un stream si su palabra clave acaba en k: tras el fin de línea, que puede
// llevar blancos delante.
func inicioDatos(b []byte, k int) int {
	i := k
	for i < len(b) && esBlanco[b[i]] && b[i] != '\r' && b[i] != '\n' {
		i++
	}
	if i == len(b) || !esBlanco[b[i]] {
		return k
	}
	if b[i] == '\r' {
		i++
	}
	if i < len(b) && b[i] == '\n' {
		i++
	}
	return i
}

// ObjetoDirecto lee un objeto directo (array, diccionario, número...) en b[i:], sin resolver referencias.
// Sirve para los operandos compuestos de los contenidos.
func ObjetoDirecto(b []byte, i int) (any, int) {
	p := &parser{b: b, i: i, suelto: true}
	o, err := p.objeto(0)
	if err != nil {
		return nil, p.i
	}
	return o, p.i
}

// maxListaRota: hasta dónde se busca, desde su comienzo, el final de una lista con algo que no se entiende. Menos que
// margenTrozo (en render), para que dé lo mismo cuando aún no ha llegado todo el contenido.
const maxListaRota = 64 << 10

// seCierra dice si desde p.i se llega a un ']' antes de lim y de que empiece otra lista.
func (p *parser) seCierra(lim int) bool {
	for i := p.i; i < min(lim, len(p.b)); i++ {
		switch p.b[i] {
		case ']':
			return true
		case '[':
			return false
		case '(':
			_, j := LeerLiteral(p.b, i)
			i = j - 1
		case '%':
			i = SaltarBlancos(p.b, i) - 1
		}
	}
	return false
}

// espaciado: si en p.i hay un operador Tc o Tw.
func (p *parser) espaciado() bool {
	b, i := p.b, p.i
	return i+1 < len(b) && b[i] == 'T' && (b[i+1] == 'c' || b[i+1] == 'w') && (i+2 == len(b) || !EsRegular(b[i+2]))
}

// leerEntero lee un entero sin signo de coma en b[i:], sin reservar memoria. ok=false si no hay uno o si
// sigue un punto (es un real: que lo lea LeerNumero).
func leerEntero(b []byte, i int) (int, int, bool) {
	j := i
	neg := false
	if j < len(b) && (b[j] == '+' || b[j] == '-') {
		neg = b[j] == '-'
		j++
	}
	v, dig := 0, 0
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		v = v*10 + int(b[j]-'0')
		dig++
		j++
	}
	if dig == 0 || dig >= 18 || (j < len(b) && b[j] == '.') {
		return 0, i, false
	}
	if neg {
		v = -v
	}
	return v, j, true
}
