package pdf

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
)

// faxRows gives the bits of each row, as 0s and 1s, with its EOL (and its tag, if k > 0).
func faxRows(rows [][]byte, k int) (out []string) {
	last := make([]byte, len(rows[0]))
	for i, f := range rows {
		w, tag := &escritorBits{}, ""
		if k > 0 && i%k != 0 {
			tag = "0"
			codificar2D(w, f, last)
		} else {
			codificar1D(w, f)
			if k > 0 {
				tag = "1"
			}
		}
		s := []byte(eolBits + tag)
		for b := range w.n {
			s = append(s, '0'+w.b[b/8]>>(7-b%8)&1)
		}
		out = append(out, string(s))
		last = f
	}
	return out
}

func faxBytes(rows ...string) []byte {
	w := &escritorBits{}
	for _, r := range rows {
		w.poner(r)
	}
	return w.b
}

// A damaged row is as the one before, or white if that one is damaged too, and the ones after it are right (Table 11,
// DamagedRowsBeforeError).
func TestDamagedFaxRows(t *testing.T) {
	const w, h = 96, 40
	rows := make([][]byte, h)
	for y := range rows {
		rows[y] = make([]byte, w)
		for x := range rows[y] {
			if (x/6+y/6)%5 == 0 || x+y < 24 {
				rows[y][x] = 1
			}
		}
	}
	white := make([]byte, w)
	const bad = "0000000011111110000" // there is no such code
	for _, k := range []int{0, 4} {
		tag, first, end := len(eolBits), 8, eolBits // first: the bits of the first code of row 23
		if k > 0 {
			tag, first, end = tag+1, 1, eolBits+"1"
		}
		for _, c := range []struct {
			name   string
			k      int // only with this one, unless it is -1
			damage func(s []string)
			want   map[int][]byte // the rows that change; nil if they can be anything
		}{
			{"none", -1, func(s []string) {}, nil},
			{"bad code", -1, func(s []string) { s[23] = s[23][:tag] + bad }, map[int][]byte{23: rows[22]}},
			{"nothing but zeros", -1, func(s []string) { s[23] = s[23][:tag] + "0000000000000000000000" }, map[int][]byte{23: rows[22]}},
			{"bad code half way", -1, func(s []string) { s[23] = s[23][:tag+first] + bad }, map[int][]byte{23: rows[22]}},
			{"cut", -1, func(s []string) { s[23] = s[23][:tag+first] }, map[int][]byte{23: rows[22]}},
			{"two rows", 0, func(s []string) { s[32], s[33] = s[32][:tag]+bad, s[33][:tag]+bad }, map[int][]byte{32: rows[31], 33: white}},
			{"the first", 0, func(s []string) { s[0] = s[0][:tag] + bad }, map[int][]byte{0: white}},
			{"the last", -1, func(s []string) { s[h-1] = s[h-1][:tag] + bad }, map[int][]byte{h - 1: rows[h-2]}},
			{"others depend on it", 4, func(s []string) { s[20] = s[20][:tag] + bad }, map[int][]byte{20: rows[19], 21: nil, 22: nil, 23: nil}},
			{"more pixels than columns", -1, func(s []string) { s[23] += "00111" + "11" + "00111" + "10" }, nil},
		} {
			if c.k >= 0 && c.k != k {
				continue
			}
			s := faxRows(rows, k)
			c.damage(s)
			got := decodificarCCITT(t, faxBytes(append(s, end, end, end, end, end, end)...), Dict{"K": k, "Columns": w, "EndOfLine": true}, w, h+3)
			for y := range h + 3 {
				want := white
				if y < h {
					want = rows[y]
				}
				if r, ok := c.want[y]; ok && r == nil {
					continue
				} else if ok {
					want = r
				}
				if !bytes.Equal(got[w/8*y:w/8*(y+1)], empaquetarFilas([][]byte{want}, false)) {
					t.Errorf("K %d, %s: row %d is wrong", k, c.name, y)
				}
			}
		}
	}
}

// Rows on byte boundaries, with their EOL or without it, whatever /EndOfLine says.
func TestAlignedFaxRows(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for _, w := range []int{50, 2480} {
		rows := dibujoAleatorio(r, w, 60)
		for y := 10; y < 40; y++ {
			rows[y] = make([]byte, w) // the code of a white row of 2480 begins as an EOL ends
		}
		for _, k := range []int{-1, 0, 4} {
			for _, eol := range []bool{false, true} {
				data := codificar(rows, k, eol, true)
				for _, said := range []bool{false, true} {
					if eol != said && eol == (k < 0) {
						continue // not to be told from the filler before a code
					}
					p := Dict{"K": k, "Columns": w, "EndOfLine": said, "EncodedByteAlign": true}
					if !bytes.Equal(decodificarCCITT(t, data, p, w, len(rows)), empaquetarFilas(rows, false)) {
						t.Errorf("%d wide, K %d, EOL %v, /EndOfLine %v: wrong", w, k, eol, said)
					}
				}
			}
		}
	}
	// The end of the block can be aligned as the rows are, and what is missing after it is white.
	rows := [][]byte{make([]byte, 50), bytes.Repeat([]byte{1}, 50)}
	var bits strings.Builder
	for _, s := range append(faxRows(rows, 0), eolBits, eolBits, eolBits, eolBits, eolBits, eolBits) {
		bits.WriteString(strings.Repeat("0", (-(bits.Len()+len(eolBits))&7)) + s)
	}
	p := Dict{"K": 0, "Columns": 50, "EncodedByteAlign": true}
	got := decodificarCCITT(t, faxBytes(bits.String()), p, 50, 4)
	if !bytes.Equal(got, empaquetarFilas(append(rows, rows[0], rows[0]), false)) {
		t.Error("aligned end of block: wrong")
	}
}
