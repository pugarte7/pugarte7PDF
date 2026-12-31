package pdf

import (
	"bufio"
	"bytes"
	"compress/lzw"
	"io"
)

// FilterEnd looks for the end of the data that s.Raw begins with, those of an inline image of size bytes (negative if not
// known), by what its first filter says. It tries the byte that completes them and the one after the end-of-data mark, and
// returns whether ends liked one of the two.
func (d *Doc) FilterEnd(s *Stream, size int, ends func(k int) bool) bool {
	fs, ps := d.filtros(s)
	if len(fs) == 0 {
		return size >= 0 && size <= len(s.Raw) && ends(size)
	}
	const margin = 1 << 16 // for the filters that follow, and for data that go on
	var decode func(r *bufio.Reader) io.Reader
	switch fs[0] {
	case "FlateDecode", "Fl":
		k := FinFlate(s.Raw, 2*max(size, 0)+margin)
		return k > 0 && ends(k)
	case "LZWDecode", "LZW":
		decode = func(r *bufio.Reader) io.Reader { return lzwDe(r, ps[0], d) }
	case "ASCIIHexDecode", "AHx":
		decode = func(r *bufio.Reader) io.Reader { return &hexReader{r: r} }
	case "ASCII85Decode", "A85":
		decode = func(r *bufio.Reader) io.Reader { return &a85Reader{r: r} }
	case "RunLengthDecode", "RL":
		decode = func(r *bufio.Reader) io.Reader { return &rlReader{r: r} }
	default:
		return false
	}
	src := bytes.NewReader(s.Raw)
	in := bufio.NewReader(src)
	out := decode(in)
	// They read byte by byte, so what is left tells where they are.
	at := func() int { return len(s.Raw) - src.Len() - in.Buffered() }
	if len(fs) == 1 && size >= 0 {
		if io.CopyN(io.Discard, out, int64(size)); ends(at()) {
			return true
		}
	}
	io.CopyN(io.Discard, out, int64(max(size, 0)+margin))
	k := at()
	if _, ok := out.(*a85Reader); ok { // it stops at the ~
		if j := SaltarBlancos(s.Raw, k); j < len(s.Raw) && s.Raw[j] == '>' {
			k = j + 1
		}
	}
	return ends(k)
}

func lzwDe(r *bufio.Reader, p Dict, d *Doc) io.Reader {
	early := p["EarlyChange"]
	if d != nil {
		early = d.Resolver(early)
	}
	if v, ok := Int(early); ok && v == 0 {
		return lzw.NewReader(r, lzw.MSB, 8)
	}
	return newLZW(r)
}
