package pdf

import (
	"bufio"
	"encoding/binary"
	"io"
	"runtime"
	"sync"
)

// ASCII85 of a big stream, decoded by all the cores.
//
// Where a byte goes depends on how many characters come before it, so there are two passes over equal pieces: the first one only counts,
// and says at which character of a group, and at which byte of the output, each piece starts; the second one decodes, each piece from the
// first group that starts in it to the end of the last one, even if that is in the next piece.

// minParallel85 is the size from which it is worth sharing out.
var minParallel85 = 1 << 20

// class85 tells apart what a byte of the data is.
var class85 = func() (t [256]uint8) {
	for c := range t {
		switch {
		case c >= '!' && c <= 'u':
			t[c] = digit85
		case c == 'z':
			t[c] = zeros85
		case c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' ':
			t[c] = blank85
		}
	}
	return
}()

const (
	end85 = iota // the end mark, or what cannot be in the data: that is an error (7.4.3), and what comes before is kept
	digit85
	zeros85 // a whole group of zeros; inside a group it cannot be
	blank85
)

// decode85 decodes the data of an ASCII85Decode filter, up to their end. The result is the same as reading an a85Reader.
func decode85(b []byte) []byte {
	n := runtime.NumCPU()
	if len(b) < minParallel85 {
		n = 1
	}
	type piece struct { // for each phase at the start
		digits, zeros [5]int // characters of groups, and groups of zeros
		end           [5]int // where the data end, or the piece
	}
	from := make([]int, n+1)
	for k := range from {
		from[k] = k * len(b) / n
	}
	ps := make([]piece, n)
	each := func(f func(k int)) {
		var wg sync.WaitGroup
		for k := 1; k < n; k++ {
			wg.Go(func() { f(k) })
		}
		f(0)
		wg.Wait()
	}
	each(func(k int) {
		p, b := &ps[k], b[from[k]:from[k+1]]
		digits, open := 0, uint8(31) // a bit for each phase with which the data go on
		end := func(i int, which uint8) {
			for f := range 5 {
				if open&which>>f&1 != 0 {
					p.digits[f], p.end[f] = digits, from[k]+i
				}
			}
			open &^= which
		}
		i := 0
		for ; i < len(b) && open != 0; i++ {
			switch class85[b[i]] {
			case digit85:
				digits++
			case zeros85:
				f := (5 - digits%5) % 5 // the phase with which this one is between groups; with the others, the data end here
				if open != 1<<f {
					end(i, 31&^(1<<f))
				}
				p.zeros[f] += int(open >> f & 1)
			case end85:
				end(i, 31)
			}
		}
		end(i, 31)
	})
	// Where each piece starts: phase, and groups before.
	phase, groups, tail := make([]int, n+1), make([]int, n+1), 0
	last := len(b)
	for k := range ps {
		f := phase[k]
		d := f + ps[k].digits[f]
		phase[k+1], groups[k+1] = d%5, groups[k]+d/5+ps[k].zeros[f]
		if last = ps[k].end[f]; last < from[k+1] {
			for j := k + 1; j < n; j++ {
				phase[j+1], groups[j+1] = phase[k+1], groups[k+1]
			}
			break
		}
	}
	tail = phase[n]
	size := 4 * groups[n]
	if tail > 0 {
		size += tail - 1
	}
	out := make([]byte, size)
	each(func(k int) {
		i, to := from[k], min(from[k+1], last)
		// The rest of the group that started before belongs to that piece.
		o := groups[k] * 4
		for skip := (5 - phase[k]) % 5; skip > 0 && i < to; i++ {
			if class85[b[i]] == digit85 {
				if skip--; skip == 0 {
					o += 4
				}
			}
		}
		if phase[k] > 0 && i >= to && o == groups[k]*4 {
			return // no group starts here
		}
		for i < to {
			// Five digits in a row: almost always.
			if i+5 <= last {
				g := b[i : i+5 : i+5]
				if a, b, c, d, e := g[0]-'!', g[1]-'!', g[2]-'!', g[3]-'!', g[4]-'!'; a < 85 && b < 85 && c < 85 && d < 85 && e < 85 {
					v := ((uint32(a)*85+uint32(b))*85+uint32(c))*(85*85) + uint32(d)*85 + uint32(e)
					q := out[o : o+4 : o+4]
					q[0], q[1], q[2], q[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
					i, o = i+5, o+4
					continue
				}
			}
			switch class85[b[i]] {
			case zeros85:
				o += 4
				i++
			case digit85:
				v, m := uint32(0), 0
				for ; m < 5 && i < last; i++ {
					if class85[b[i]] == digit85 {
						v = v*85 + uint32(b[i]-'!')
						m++
					}
				}
				q := 4
				if m < 5 { // the last group
					q = m - 1
					for range 5 - m {
						v = v*85 + 84
					}
				}
				for j := range q {
					out[o] = byte(v >> (24 - 8*j))
					o++
				}
			default:
				i++
			}
		}
	})
	return out
}

// a85Reader undoes an ASCII85Decode little by little. It reads nothing past the group that completes what it is asked for: see
// FilterEnd.
type a85Reader struct {
	r    *bufio.Reader
	v    uint32 // the group being read
	k    int    // and how many characters of it there are
	pend []byte // what did not fit
	end  bool
}

func (a *a85Reader) Read(out []byte) (int, error) {
	n := copy(out, a.pend)
	a.pend = a.pend[n:]
	for n < len(out) && !a.end {
		if a.k == 0 {
			b, _ := a.r.Peek(max(1, a.r.Buffered()))
			i, o := groups85(out[n:], b)
			a.r.Discard(i)
			if n += o; i > 0 {
				continue
			}
		}
		c, err := a.r.ReadByte()
		t := class85[c]
		switch {
		case err != nil || t == end85 || t == zeros85 && a.k > 0:
			a.end = true
		case t == zeros85:
			a.pend = make([]byte, 4)
		case t == digit85:
			a.v = a.v*85 + uint32(c-'!')
			a.k++
		}
		if a.k == 5 || a.end && a.k > 1 {
			for k := a.k; k < 5; k++ {
				a.v = a.v*85 + 84
			}
			a.pend = binary.BigEndian.AppendUint32(nil, a.v)[:a.k-1]
			a.v, a.k = 0, 0
		}
		m := copy(out[n:], a.pend)
		a.pend = a.pend[m:]
		n += m
	}
	if n == 0 && len(out) > 0 {
		return 0, io.EOF
	}
	return n, nil
}

// groups85 decodes the groups b starts with that are whole, with nothing in between, and fit in out: nearly all of them. It
// returns how much it reads and how much it writes.
func groups85(out, b []byte) (i, o int) {
	for i < len(b) && o+4 <= len(out) {
		q := out[o : o+4 : o+4]
		if b[i] == 'z' {
			q[0], q[1], q[2], q[3] = 0, 0, 0, 0
			i, o = i+1, o+4
			continue
		}
		if i+5 > len(b) {
			break
		}
		g := b[i : i+5 : i+5]
		a, b, c, d, e := g[0]-'!', g[1]-'!', g[2]-'!', g[3]-'!', g[4]-'!'
		if a >= 85 || b >= 85 || c >= 85 || d >= 85 || e >= 85 {
			break
		}
		binary.BigEndian.PutUint32(q, ((uint32(a)*85+uint32(b))*85+uint32(c))*(85*85)+uint32(d)*85+uint32(e))
		i, o = i+5, o+4
	}
	return
}
