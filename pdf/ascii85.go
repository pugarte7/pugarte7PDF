package pdf

import (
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
		case c == '~':
			t[c] = end85
		}
	}
	return
}()

const (
	digit85 = iota + 1 // anything else is skipped
	zeros85            // a whole group of zeros; inside a group it is skipped
	end85
)

// decode85 decodes the data of an ASCII85Decode filter, up to its end mark. The result is the same as reading an a85Reader.
func decode85(b []byte) []byte {
	n := runtime.NumCPU()
	if len(b) < minParallel85 {
		n = 1
	}
	type piece struct {
		digits, zeros [5]int // for each phase at the start: characters of groups, and groups of zeros
		end           int    // where the end mark is, or -1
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
		p := &ps[k]
		p.end = -1
		// A z only counts between groups, and whether it does depends on the characters before: they are counted for the five phases.
		digits, zeros := 0, [5]int{}
		for i, c := range b[from[k]:from[k+1]] {
			switch class85[c] {
			case digit85:
				digits++
			case zeros85:
				zeros[(5-digits%5)%5]++ // the phase at the start with which this one is between groups
			case end85:
				p.end = from[k] + i
			}
			if p.end >= 0 {
				break
			}
		}
		for f := range 5 {
			p.digits[f], p.zeros[f] = digits, zeros[f]
		}
	})
	// Where each piece starts: phase, and groups before.
	phase, groups, tail := make([]int, n+1), make([]int, n+1), 0
	last := len(b)
	for k := range ps {
		f := phase[k]
		d := f + ps[k].digits[f]
		phase[k+1], groups[k+1] = d%5, groups[k]+d/5+ps[k].zeros[f]
		if ps[k].end >= 0 {
			last = ps[k].end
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
