package pdf

import "bytes"

// maxObject is the highest object number of a PDF (ISO 32000-1, table C.1).
const maxObject = 8388607

// scan is what one pass over the bytes of the file finds, whatever its table says.
type scan struct {
	objs     []entrada // the last place of each object, by number; idx says what stream it is
	trailers []int     // where each trailer starts, after the word
	lost     int64     // bytes read in vain, looking for the end of what has none
	most     int64     // how many may be lost before looking less far
}

// What a stream says it is, in the idx of its entry. Not a generation, which these entries do not have.
const (
	scanObjStm = -1 - iota
	scanXRef
)

// scanned scans the file the first time it is needed.
func (d *Doc) scanned() *scan {
	d.scanOnce.Do(func() { d.scan = scanFile(d.Datos) })
	return d.scan
}

// scanFile looks for "n g obj" all over the file. What reads like an object inside a string, a comment or the data of a
// stream is not one.
func scanFile(b []byte) *scan {
	s := &scan{most: int64(len(b)) + topeMirados}
	done := 0 // what comes before is read
	for i := 0; ; {
		k := bytes.Index(b[i:], []byte("obj"))
		if k < 0 {
			break
		}
		k += i
		i = k + 3
		num, at := numberBefore(b, done, k)
		if at < 0 {
			continue
		}
		if p := bytes.LastIndexAny(b[done:at], "\r\n%"); p >= 0 && b[done+p] == '%' {
			for i < len(b) && b[i] != '\r' && b[i] != '\n' {
				i++
			}
			done = i
			continue
		}
		s.addTrailers(b, done, at)
		var kind int32
		done, i, kind = s.skipObject(b, i)
		if num > 0 && num <= maxObject {
			s.objs = growTable(s.objs, num)
			s.objs[num] = entrada{off: int64(at), idx: kind, tipo: 1}
		}
	}
	s.addTrailers(b, done, len(b))
	return s
}

// numberBefore reads the "n g " that ends in b[k], from b[from] on: the number and where it starts, or -1.
func numberBefore(b []byte, from, k int) (num, at int) {
	blanks := func() (any bool) {
		for ; k > from && esBlanco[b[k-1]]; k-- {
			any = true
		}
		return
	}
	digits := func() []byte {
		end := k
		for k > from && b[k-1] >= '0' && b[k-1] <= '9' {
			k--
		}
		return b[k:end]
	}
	blanks()
	if len(digits()) == 0 || !blanks() {
		return 0, -1
	}
	t := digits()
	if len(t) == 0 {
		return 0, -1
	}
	for _, c := range t {
		num = min(num*10+int(c-'0'), maxObject+1)
	}
	return num, k
}

func growTable(t []entrada, num int) []entrada {
	if num < len(t) {
		return t
	}
	n := make([]entrada, max(2*len(t), num+1)+16)
	copy(n, t)
	return n
}

func (s *scan) addTrailers(b []byte, from, to int) {
	for {
		k := bytes.Index(b[from:to], []byte("trailer"))
		if k < 0 {
			return
		}
		from += k + 7
		s.trailers = append(s.trailers, from)
	}
}

// skipObject goes over the object whose value starts in b[i]: where it ends, where to look for the next one (further on if
// the value is not closed) and what stream it is.
func (s *scan) skipObject(b []byte, i int) (end, next int, kind int32) {
	v := SaltarBlancos(b, i)
	if v >= len(b) || b[v] != '<' && b[v] != '[' && b[v] != '(' {
		return i, i, 0 // nothing in it can look like an object
	}
	until := len(b)
	if s.lost > 2*s.most {
		return i, i, 0
	} else if s.lost > s.most {
		until = min(until, v+largoTrasTope)
	}
	end, ok := skipValue(b[:until], v)
	if !ok {
		if end == until {
			s.lost += int64(end - v)
			end = i
		}
		return i, end, 0
	}
	k := SaltarBlancos(b, end)
	if b[v] != '<' || !bytes.HasPrefix(b[k:], []byte("stream")) {
		return end, end, 0
	}
	dic := b[v:end]
	if bytes.Contains(dic, []byte("ObjStm")) {
		kind = scanObjStm
	} else if bytes.Contains(dic, []byte("XRef")) {
		kind = scanXRef
	}
	end = s.skipData(b, dic, k+6)
	return end, end, kind
}

// skipValue goes token by token over the value in b[i], well formed or not, and returns where it ends. If it is not closed
// it returns false, and where the next "obj" or "endobj" is, or len(b).
func skipValue(b []byte, i int) (int, bool) {
	open := 0
	for i < len(b) {
		j := i + 1
		switch c := b[i]; {
		case esBlanco[c]:
			i = j
			continue
		case c == '%':
			i = SaltarBlancos(b, i)
			continue
		case c == '(':
			if j = skipString(b, i); j < 0 {
				return len(b), false
			}
		case c == '[':
			open++
		case c == ']':
			open--
		case c == '<' && j < len(b) && b[j] == '<':
			open++
			j++
		case c == '>' && j < len(b) && b[j] == '>':
			open--
			j++
		case c == '<':
			k := bytes.IndexByte(b[j:], '>')
			if k < 0 {
				return len(b), false
			}
			j += k + 1
		case c == '/':
			j = saltarNombre(b, i)
		case esRegular[c]:
			for j < len(b) && esRegular[b[j]] {
				j++
			}
			if bytes.HasSuffix(b[i:j], []byte("obj")) {
				return i, false
			}
		}
		i = j
		if open <= 0 {
			return i, true
		}
	}
	return len(b), false
}

// skipString returns the place after the literal string in b[i], or -1 if it is not closed.
func skipString(b []byte, i int) int {
	open := 0
	for ; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// skipData returns where the stream whose data starts in b[k] ends: by its /Length if that is right, or else in the
// "endstream" that is its own. Without one, its data are not told apart from the rest of the file.
func (s *scan) skipData(b, dic []byte, k int) int {
	for at := 0; ; {
		p := bytes.Index(dic[at:], []byte("/Length"))
		if p < 0 {
			break
		}
		at += p + 7
		n, j, ok := leerEntero(dic, SaltarBlancos(dic, at))
		if !ok || n < 0 {
			continue // another key that starts the same, like Length1
		}
		if _, j, ok = leerEntero(dic, SaltarBlancos(dic, j)); ok && n < len(s.objs) && s.objs[n].tipo == 1 {
			if j = SaltarBlancos(dic, j); j < len(dic) && dic[j] == 'R' {
				_, h, _ := leerEntero(b, int(s.objs[n].off))
				_, h, _ = leerEntero(b, SaltarBlancos(b, h))
				n, _, _ = leerEntero(b, SaltarBlancos(b, SaltarBlancos(b, h)+3))
			}
		}
		for _, e := range []int{k, k + 1, inicioDatos(b, k)} { // some lengths count the end of line
			if n < 0 || n > len(b)-e {
				break
			}
			z := SaltarBlancos(b, e+n)
			if bytes.HasPrefix(b[z:], []byte("endstream")) || bytes.HasPrefix(b[z:], []byte("endobj")) {
				return z
			}
		}
	}
	// A file attached as it is has streams too: each "stream" takes an "endstream".
	open := 1
	for i := k; s.lost <= s.most; {
		p := bytes.Index(b[i:], []byte("stream"))
		if p < 0 {
			s.lost += int64(len(b) - k)
			break
		}
		p += i
		i = p + 6
		if bytes.HasSuffix(b[k:p], []byte("end")) {
			if open--; open == 0 {
				return p - 3
			}
		} else if inicioDatos(b, i) > i && bytes.HasSuffix(bytes.TrimRight(b[max(k, p-8):p], "\r\n "), []byte(">>")) {
			open++
		}
	}
	return k
}
