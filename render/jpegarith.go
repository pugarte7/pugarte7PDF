package render

// Arithmetic coding of JPEG (T.81, annexes D, F.1.4 and G.1.3). The coefficients go where those of the progressive files do, whatever
// the kind.

// qmStates: for each state of the estimation of probabilities, the size of the interval of the less probable decision and the states
// that come after a less and a more probable one (table D.3). The last one is that of the bits with no estimation.
var qmStates = [114]struct {
	size       uint16
	less, more byte
}{
	{0x5a1d, 1 | exchange, 1}, {0x2586, 14, 2}, {0x1114, 16, 3}, {0x080b, 18, 4}, {0x03d8, 20, 5}, {0x01da, 23, 6},
	{0x00e5, 25, 7}, {0x006f, 28, 8}, {0x0036, 30, 9}, {0x001a, 33, 10}, {0x000d, 35, 11}, {0x0006, 9, 12}, {0x0003, 10, 13},
	{0x0001, 12, 13}, {0x5a7f, 15 | exchange, 15}, {0x3f25, 36, 16}, {0x2cf2, 38, 17}, {0x207c, 39, 18}, {0x17b9, 40, 19},
	{0x1182, 42, 20}, {0x0cef, 43, 21}, {0x09a1, 45, 22}, {0x072f, 46, 23}, {0x055c, 48, 24}, {0x0406, 49, 25}, {0x0303, 51, 26},
	{0x0240, 52, 27}, {0x01b1, 54, 28}, {0x0144, 56, 29}, {0x00f5, 57, 30}, {0x00b7, 59, 31}, {0x008a, 60, 32}, {0x0068, 62, 33},
	{0x004e, 63, 34}, {0x003b, 32, 35}, {0x002c, 33, 9}, {0x5ae1, 37 | exchange, 37}, {0x484c, 64, 38}, {0x3a0d, 65, 39},
	{0x2ef1, 67, 40}, {0x261f, 68, 41}, {0x1f33, 69, 42}, {0x19a8, 70, 43}, {0x1518, 72, 44}, {0x1177, 73, 45}, {0x0e74, 74, 46},
	{0x0bfb, 75, 47}, {0x09f8, 77, 48}, {0x0861, 78, 49}, {0x0706, 79, 50}, {0x05cd, 48, 51}, {0x04de, 50, 52}, {0x040f, 50, 53},
	{0x0363, 51, 54}, {0x02d4, 52, 55}, {0x025c, 53, 56}, {0x01f8, 54, 57}, {0x01a4, 55, 58}, {0x0160, 56, 59}, {0x0125, 57, 60},
	{0x00f6, 58, 61}, {0x00cb, 59, 62}, {0x00ab, 61, 63}, {0x008f, 61, 32}, {0x5b12, 65 | exchange, 65}, {0x4d04, 80, 66},
	{0x412c, 81, 67}, {0x37d8, 82, 68}, {0x2fe8, 83, 69}, {0x293c, 84, 70}, {0x2379, 86, 71}, {0x1edf, 87, 72}, {0x1aa9, 87, 73},
	{0x174e, 72, 74}, {0x1424, 72, 75}, {0x119c, 74, 76}, {0x0f6b, 74, 77}, {0x0d51, 75, 78}, {0x0bb6, 77, 79}, {0x0a40, 77, 48},
	{0x5832, 80 | exchange, 81}, {0x4d1c, 88, 82}, {0x438e, 89, 83}, {0x3bdd, 90, 84}, {0x34ee, 91, 85}, {0x2eae, 92, 86},
	{0x299a, 93, 87}, {0x2516, 86, 71}, {0x5570, 88 | exchange, 89}, {0x4ca9, 95, 90}, {0x44d9, 96, 91}, {0x3e22, 97, 92},
	{0x3824, 99, 93}, {0x32b4, 99, 94}, {0x2e17, 93, 86}, {0x56a8, 95 | exchange, 96}, {0x4f46, 101, 97}, {0x47e5, 102, 98},
	{0x41cf, 103, 99}, {0x3c3d, 104, 100}, {0x375e, 99, 93}, {0x5231, 105, 102}, {0x4c0f, 106, 103}, {0x4639, 107, 104},
	{0x415e, 103, 99}, {0x5627, 105 | exchange, 106}, {0x50e7, 108, 107}, {0x4b85, 109, 103}, {0x5597, 110, 109},
	{0x504f, 111, 107}, {0x5a10, 110 | exchange, 111}, {0x5522, 112, 109}, {0x59eb, 112 | exchange, 111}, {0x5a1d, 113, 113},
}

const (
	exchange = 0x80 // the more probable decision becomes the other
	even     = 113
)

// qmDecoder gives the decisions of the data up to a marker. Behind them it reads zeros: the encoder leaves them out.
type qmDecoder struct {
	b     []byte
	p     int
	c, a  uint32 // the code, in the upper half, and the size of the interval
	n     int    // bits of the last octet still in the lower half
	dc    [4][64]byte
	ac    [4][256]byte // a state each, with the more probable decision in the upper bit
	fixed byte
	bad   bool // the data make no sense
}

func newQM(b []byte) *qmDecoder {
	d := &qmDecoder{b: b, a: 0x10000, fixed: even}
	for range 2 {
		d.octet()
		d.c <<= 8
	}
	return d
}

func (d *qmDecoder) octet() {
	if d.p >= len(d.b) {
		return
	}
	v := d.b[d.p]
	if d.p++; v == 0xFF { // see finTramo
		for d.p < len(d.b) && d.b[d.p] == 0xFF {
			d.p++
		}
		d.p++
	}
	d.c |= uint32(v) << 8
}

// decide reads a decision (D.2).
func (d *qmDecoder) decide(s *byte) byte {
	e, v := &qmStates[*s&127], *s>>7
	size := uint32(e.size)
	d.a -= size
	less := d.a < size // the smaller interval is always the one of the less probable
	if d.c>>16 >= d.a {
		d.c -= d.a << 16
		d.a, less = size, !less
	} else if d.a >= 0x8000 {
		return v
	}
	if less {
		*s = v<<7 ^ e.less
		v ^= 1
	} else {
		*s = v<<7 | e.more
	}
	for d.a < 0x8000 {
		if d.n == 0 {
			d.octet()
			d.n = 8
		}
		d.a, d.c = d.a<<1, d.c<<1
		d.n--
	}
	return v
}

// size reads that of a value that is not zero: how many bits it has, less one, and those bits. The first two decisions have their own
// states and the others go on from rest. top is the upper bit.
func (d *qmDecoder) size(st []byte, first, second, rest int) (v, top int) {
	if d.decide(&st[first]) == 0 {
		return 1, 0
	}
	if d.decide(&st[second]) == 0 {
		return 2, 1
	}
	for top = 2; d.decide(&st[rest]) != 0; rest++ {
		if top <<= 1; top > 1<<14 {
			d.bad = true
			return 1, 0
		}
	}
	v = top
	for bit := top >> 1; bit > 0; bit >>= 1 {
		if d.decide(&st[rest+14]) != 0 {
			v |= bit
		}
	}
	return v + 1, top
}

// difference reads that of a first coefficient and the one before. like is the kind of the last one, and the limits in bounds say of
// which kind is this one: none, small or large, and of what sign (F.1.4.4.1).
func (d *qmDecoder) difference(st []byte, like *int, bounds byte) int {
	at := *like
	*like = 0
	if d.decide(&st[at]) == 0 {
		return 0
	}
	sign := int(d.decide(&st[at+1]))
	v, top := d.size(st, at+2+sign, 20, 21)
	if top > 1<<(bounds>>4)>>1 {
		*like = 12 + 4*sign
	} else if top >= 1<<(bounds&15)>>1 {
		*like = 4 + 4*sign
	}
	if sign != 0 {
		return -v
	}
	return v
}

// band reads for the first time the coefficients from to last of a block (F.1.4.4.2). Those up to low have states of their own.
func (d *qmDecoder) band(b *[64]int16, st []byte, low byte, from, last, al int) {
	for z := from; z <= last; z++ {
		at := 3 * (z - 1)
		if d.decide(&st[at]) != 0 {
			return
		}
		for d.decide(&st[at+1]) == 0 {
			if z++; z > last {
				d.bad = true
				return
			}
			at += 3
		}
		sign, rest := d.decide(&d.fixed), 189
		if z > int(low) {
			rest = 217
		}
		v, _ := d.size(st, at+2, at+2, rest)
		if sign != 0 {
			v = -v
		}
		b[zigzagJPEG[z]] = int16(v << al)
	}
}

// refine reads one more bit of the coefficients from to last of a block (G.1.3.3). There is no end before the last known one.
func (d *qmDecoder) refine(b *[64]int16, st []byte, from, last, al int) {
	known := last
	for known >= from && b[zigzagJPEG[known]] == 0 {
		known--
	}
	for z := from; z <= last; z++ {
		at := 3 * (z - 1)
		if z > known && d.decide(&st[at]) != 0 {
			return
		}
		for b[zigzagJPEG[z]] == 0 && d.decide(&st[at+1]) == 0 {
			if z++; z > last {
				d.bad = true
				return
			}
			at += 3
		}
		v := &b[zigzagJPEG[z]]
		up := *v > 0
		if *v == 0 {
			up = d.decide(&d.fixed) == 0
		} else if d.decide(&st[at+2]) == 0 {
			continue
		}
		if up {
			*v += 1 << al
		} else {
			*v -= 1 << al
		}
	}
}

// maxBeyond: blocks read, at most, once the data have run out. An even image may have most of them there, as they cost it nothing.
const maxBeyond = 1 << 24

// arithmetic reads the run k of a scan, up to the first thing that makes no sense.
func (l *lectorJPEG) arithmetic(s *pasadaJPEG, k int) {
	if len(s.tramos[k]) == 0 {
		return
	}
	d := newQM(s.tramos[k])
	var before, like [4]int
	for m := k * s.porTramo; m < min((k+1)*s.porTramo, s.total); m++ {
		if d.p >= len(d.b) && l.beyond.Add(int64(s.bloques)) > maxBeyond {
			return
		}
		for i := range s.comp {
			c := &s.comp[i]
			for j := range c.uh * c.uv {
				row := l.filaCoefs(c.compJPEG, m/s.ancho*c.uv+j/c.uh)[l.porBloque*(m%s.ancho*c.uh+j%c.uh):]
				if s.z0 == 0 && s.ah == 0 {
					before[i] += d.difference(d.dc[c.tdc][:], &like[i], s.cond[0][c.tdc])
					row[0] = int16(before[i] << s.al)
				} else if s.z0 == 0 {
					row[0] |= int16(d.decide(&d.fixed)) << s.al
				}
				if s.z1 == 0 {
					continue
				}
				b := &[64]int16{}
				if l.porBloque == 64 {
					b = (*[64]int16)(row)
				}
				if s.ah > 0 {
					d.refine(b, d.ac[c.tac][:], s.z0, s.z1, s.al)
				} else {
					d.band(b, d.ac[c.tac][:], s.cond[1][c.tac], max(s.z0, 1), s.z1, s.al)
				}
				if d.bad {
					return
				}
			}
		}
	}
}
