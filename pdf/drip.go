package pdf

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/bits"
)

// A dripper gives decoded data little by little, in memory that it uses again: what inflates to gigabytes is never whole.
// next returns what follows, valid until the next call, and how many more bytes come after it, all like its last one, that
// are not written anywhere. Without any bytes, it is over.
type dripper interface {
	next() (b []byte, more int)
}

const dripSize = 1 << 20

// dripper gives the data of s with its filters applied. Only what its last filter reads is whole, up to Tope.
func (d *Doc) dripper(s *Stream) (dripper, error) {
	s = d.soloFlate(s)
	if d.flateRapido(s) {
		return newFlateDrip(s.Raw), nil
	}
	fs, ps := d.filtros(s)
	if k := len(fs) - 1; k >= 0 && (fs[k] == "RunLengthDecode" || fs[k] == "RL") {
		b, err := DecodificarAcotado(primeros(s, fs, ps, k), d)
		return &runDrip{in: b}, err
	}
	r, err := d.Lector(s)
	return &readDrip{r, make([]byte, dripSize)}, err
}

type readDrip struct {
	r io.Reader
	b []byte
}

func (g *readDrip) next() ([]byte, int) {
	n, _ := io.ReadFull(g.r, g.b)
	return g.b[:n], 0
}

// runDrip undoes a RunLengthDecode.
type runDrip struct{ in, out []byte }

func (g *runDrip) next() ([]byte, int) {
	out := g.out[:0]
	more := 0
	for more == 0 && len(out) < dripSize && len(g.in) > 1 && g.in[0] != 128 {
		n := int(g.in[0]) + 1
		if n <= 128 {
			n = min(n, len(g.in)-1)
			out = append(out, g.in[1:1+n]...)
			g.in = g.in[1+n:]
			continue
		}
		n = 258 - n
		for range n {
			out = append(out, g.in[1])
		}
		again := samePrefix(g.in, g.in[2:]) / 2 // the same run again and again
		g.in = g.in[2:]
		if again > 100 {
			more = again * n
			g.in = g.in[2*again:]
		}
	}
	g.out = out
	return out, more
}

// flateDrip inflates with the own inflater. Where all there is in the window is one byte, and all that comes out of it, the
// output repeats as long as the input does, and is not even made: gigabytes of blanks cost what their few input bytes.
type flateDrip struct {
	f     *inflador
	buf   []byte
	n     int // of buf, in use: at first, what may be copied from
	half  bool
	last  bool // in the last block
	total int64
	flat  int64 // how many bytes like the last one there are at the end
	marks []dripMark
}

// dripMark is the start of a block since everything is flat, and the output before it.
type dripMark struct{ bit, total int64 }

func newFlateDrip(data []byte) *flateDrip {
	g := &flateDrip{f: new(inflador), buf: make([]byte, ventana+dripSize)}
	g.f.empezar(data, inicioDeflate(data))
	return g
}

func (g *flateDrip) next() ([]byte, int) {
	f := g.f
	for f != nil {
		if g.n > ventana {
			copy(g.buf, g.buf[g.n-ventana:g.n])
			g.n = ventana
		}
		limit := ventana + dripSize
		if g.flat >= ventana {
			limit = ventana + dripSize/16
		}
		f.tope = limit - 1024 // it stops when the 300 bytes it wants free are not there
		before := byte(0)
		if g.n > 0 {
			before = g.buf[g.n-1]
		}
		out := g.buf[:g.n:limit]
		var err error
		if g.half {
			out, err = cuerpo(f, out, true)
		} else {
			var kind int
			if kind, g.last, err = f.cabecera(); err == nil {
				out, err = bloque(f, kind, out, 0, true)
			}
		}
		g.half = err == errMucho
		if err != nil && !g.half || g.last && !g.half {
			f, g.f = nil, nil
		}
		if cap(out) > limit { // it did not fit
			g.buf = out[:cap(out)]
		}
		b := out[g.n:]
		g.n = len(out)
		if len(b) == 0 {
			continue
		}
		end := b[len(b)-1]
		if !bytes.Equal(b[1:], b[:len(b)-1]) {
			g.flat = 0
		} else if g.flat += int64(len(b)); end != before {
			g.flat = int64(len(b))
		}
		g.total += int64(len(b))
		more := int64(0)
		if f == nil || g.flat < ventana {
			g.marks = g.marks[:0]
		} else if g.half {
			more = f.sameAgain(end)
		} else {
			more = g.sameBlocks()
		}
		g.total += more
		return b, int(more)
	}
	return nil, 0
}

// sameBlocks skips, at the start of a block, the blocks that repeat those since a former one, and returns what they give.
func (g *flateDrip) sameBlocks() (more int64) {
	l := &g.f.l
	at := l.bitActual()
	for k := len(g.marks) - 1; k >= 0 && more == 0; k-- {
		m := g.marks[k]
		if times := repeats(l.b, m.bit, at); times > 0 {
			more = times * (g.total - m.total)
			at += times * (at - m.bit)
			l.ponerEn(at)
		}
	}
	if len(g.marks) == 32 {
		g.marks = append(g.marks[:0], g.marks[1:]...)
	}
	g.marks = append(g.marks, dripMark{at, g.total + more})
	return more
}

// repeats returns how many times the input between the bits from and to comes again after to.
func repeats(b []byte, from, to int64) int64 {
	if to <= from || (to-from)&7 != 0 {
		return 0
	}
	same := int64(samePrefix(b[from>>3:], b[to>>3:]))
	return max(0, (to>>3+same)*8-to) / (to - from)
}

// sameAgain skips, in the middle of a block, what repeats the next few codes, if they only give c. All that they can copy
// is c. It returns how much what it skips gives.
func (f *inflador) sameAgain(c byte) int64 {
	l := f.l
	from := l.bitActual()
	n := 0
	for range 64 {
		l.cargar()
		e, ok := l.entrada(&f.lit)
		if !ok {
			return 0
		}
		switch s := int(e >> 8); {
		case int32(e) < 0:
			k := int(e >> 24 & 3)
			if byte(e>>8) != c || k == 2 && byte(e>>16) != c {
				return 0
			}
			n += k
		case s == int(c):
			n++
		case s < 512:
			return 0
		default:
			s -= 512
			n += s>>4 + int(l.bits(uint(s&15)))
			l.cargar()
			if e, ok = l.entrada(&f.dis); !ok || e>>8 == 0 {
				return 0
			}
			l.bits(uint(e >> 8 & 15))
		}
		if l.agotado() {
			return 0
		}
		if at := l.bitActual(); (at-from)&7 == 0 {
			times := 1 + repeats(l.b, from, at)
			f.l.ponerEn(from + times*(at-from))
			return times * int64(n)
		}
	}
	return 0
}

// samePrefix returns how many bytes a and b start with that are the same.
func samePrefix(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for i+4096 <= n && bytes.Equal(a[i:i+4096], b[i:i+4096]) {
		i += 4096
	}
	for ; i+8 <= n; i += 8 {
		if x := binary.LittleEndian.Uint64(a[i:]) ^ binary.LittleEndian.Uint64(b[i:]); x != 0 {
			return i + bits.TrailingZeros64(x)/8
		}
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// Of the runs of at least minBlanks blanks, only keptBlanks stay in a content that is dripped.
const (
	minBlanks  = 4096
	keptBlanks = 64
)

// blankRun returns the place in b of its first run of minBlanks or more, or its end if it has none.
func blankRun(b []byte) (i, j int) {
	for k := minBlanks/2 - 1; k+8 <= len(b); k += minBlanks / 2 {
		if !esBlanco[b[k]] || !esBlanco[b[k+3]] || !esBlanco[b[k+7]] {
			continue
		}
		i, j = k, k+1+samePrefix(b[k:], b[k+1:])
		for j < len(b) && esBlanco[b[j]] {
			j++
		}
		for i > 0 && esBlanco[b[i-1]] {
			i--
		}
		if j-i >= minBlanks {
			return i, j
		}
	}
	return len(b), len(b)
}

// maxDripped is what is kept, at most, of a content that inflates over a hundred times.
const maxDripped = 1 << 30

// Contents decodes the contents of a page, a form, a cell or a glyph, up to most bytes. If they inflate a lot, the long runs
// of blanks between their tokens, which mean nothing, are left out: they can be gigabytes.
func (d *Doc) Contents(s *Stream, most int) ([]byte, error) {
	s = d.soloFlate(s)
	if fs, _ := d.filtros(s); len(fs) == 0 {
		if i, _ := blankRun(s.Raw); i == len(s.Raw) {
			return s.Raw, nil
		}
	} else if len(s.Raw) < 64<<10 || !d.flateRapido(s) || !muyComprimido(s.Raw) {
		usual := min(most, maxDripped, max(4<<20, 100*len(s.Raw)))
		if b, err := decodificar(s, d, usual); err != nil || len(b) < usual {
			return b, err
		}
	}
	g, err := d.dripper(s)
	if err != nil {
		return nil, err
	}
	f := nuevoFlujo(0)
	n := f.drip(0, g, min(most, maxDripped))
	return f.b[:n:n], nil
}

// drip puts what g gives in f, from base on, without the long runs of blanks between tokens and up to most bytes. What f
// already has from there on is the start of it, whole. It returns how many bytes it puts.
func (f *Flujo) drip(base int, g dripper, most int) int {
	var state contentState
	n, seen := 0, 0 // put, and gone over by state
	have := max(0, f.listo-base)
	put := func(b []byte) {
		b = b[:min(len(b), most-n)]
		if k := min(len(b), max(0, have-n)); k < len(b) {
			f.poner(base+n+k, b[k:])
		}
		n += len(b)
	}
	// blanks puts of a run of them what is needed, and says if they mean nothing where they are.
	blanks := func(b []byte) bool {
		k := min(len(b), max(0, have-n)+keptBlanks)
		put(b[:k])
		if b = b[k:]; len(b) == 0 {
			return false
		}
		state.read(f.b[base+seen : base+n])
		seen = n
		if state.in == '%' {
			k = bytes.IndexAny(b, "\r\n")
			put(b[max(0, k) : k+1])
		} else if state.in != 0 {
			put(b)
			return false
		}
		return true
	}
	var fill []byte
	for n < most {
		b, more := g.next()
		if len(b) == 0 {
			break
		}
		end := b[len(b)-1]
		for len(b) > 0 {
			i, j := blankRun(b)
			put(b[:i])
			blanks(b[i:j])
			b = b[j:]
		}
		if more > 0 && (len(fill) == 0 || fill[0] != end) {
			fill = bytes.Repeat([]byte{end}, 64<<10)
		}
		for more > 0 && n < most {
			b := fill[:min(more, len(fill))]
			if more -= len(b); !esBlanco[end] {
				put(b)
			} else if blanks(b) {
				break
			}
		}
	}
	return n
}

// contentState says what a content is in the middle of after reading some of it: a string, a comment, the data of an inline
// image ('I') or, if 0, none of them, and there blanks only separate.
type contentState struct {
	in   byte
	open int // parentheses of the string
}

func (s *contentState) read(b []byte) {
	for i := 0; i < len(b); {
		c := b[i]
		switch s.in {
		case '(':
			switch c {
			case '\\':
				i++
			case '(':
				s.open++
			case ')':
				if s.open--; s.open == 0 {
					s.in = 0
				}
			}
			i++
		case '%':
			if i++; c == '\r' || c == '\n' {
				s.in = 0
			}
		case 'I':
			k := bytes.Index(b[i:], []byte("EI"))
			if k < 0 {
				return
			}
			k += i
			i = k + 2
			if k > 0 && esBlanco[b[k-1]] && i < len(b) && esBlanco[b[i]] && looksLikeContent(b[i:]) {
				s.in = 0
			}
		default:
			j := i + 1
			if c == '(' {
				s.in, s.open = c, 1
			} else if c == '%' {
				s.in = c
			} else if esRegular[c] {
				for j < len(b) && esRegular[b[j]] {
					j++
				}
				if string(b[i:j]) == "ID" && (i == 0 || b[i-1] != '/') {
					s.in = 'I'
				}
			}
			i = j
		}
	}
}

// looksLikeContent: "EI" can also come up by chance in the data of an image.
func looksLikeContent(b []byte) bool {
	for _, c := range b[:min(len(b), 12)] {
		if c >= 0x7F || c < ' ' && !esBlanco[c] {
			return false
		}
	}
	return true
}
