package pdf

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"testing"
)

func zlibLevel(b []byte, level int) []byte {
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, level)
	w.Write(b)
	w.Close()
	return z.Bytes()
}

// blankPieces deflates mb MB of blanks between head and tail, each MB being the same few bytes.
func blankPieces(head string, blank byte, mb int, tail string) []byte {
	var z bytes.Buffer
	w, _ := flate.NewWriter(&z, 9)
	w.Write([]byte(head))
	w.Flush()
	mega := bytes.Repeat([]byte{blank}, 1<<20)
	w.Write(mega)
	w.Flush()
	at := z.Len()
	w.Write(mega)
	w.Flush()
	again := bytes.Clone(z.Bytes()[at:])
	for range mb - 2 {
		z.Write(again)
	}
	last, _ := flate.NewWriter(&z, 9)
	last.Write([]byte(tail))
	last.Close()
	return z.Bytes()
}

func runLength(b []byte) (out []byte) {
	for len(b) > 0 {
		n := 1
		for n < 128 && n < len(b) && b[n] == b[0] {
			n++
		}
		if n == 1 {
			out = append(out, 0, b[0])
		} else {
			out = append(out, byte(257-n), b[0])
		}
		b = b[n:]
	}
	return append(out, 128)
}

// squeeze leaves one blank of every run of them that is not in a string or an inline image, for contents where these are
// written simply: an end of line if it has one.
func squeeze(b []byte) string {
	var out []byte
	in := byte(0)
	for i, c := range b {
		switch {
		case in == 0 && c == '(':
			in = c
		case in == 0 && i > 1 && string(b[i-2:i]) == "ID":
			in = 'I'
		case in == '(' && c == ')', in == 'I' && string(b[max(0, i-3):i]) == "\nEI":
			in = 0
		}
		if in == 0 && esBlanco[c] {
			if c = ' '; b[i] == '\r' || b[i] == '\n' {
				c = '\n'
			}
			if k := len(out) - 1; k >= 0 && esBlanco[out[k]] {
				if c == '\n' {
					out[k] = c
				}
				continue
			}
		}
		out = append(out, c)
	}
	return string(out)
}

// Contents that inflate a lot lose blanks between their tokens and nothing else, whatever deflates them.
func TestContentsBlanks(t *testing.T) {
	long := func(blank string, n int) string { return strings.Repeat(blank, n) }
	drawing := func(n int) string {
		r := rand.New(rand.NewSource(int64(n)))
		var b strings.Builder
		for range n {
			fmt.Fprintf(&b, "%d %d m %d %d l S\n", r.Intn(999), r.Intn(999), r.Intn(999), r.Intn(999))
		}
		return b.String()
	}
	for name, content := range map[string]string{
		"blanks between":      "1 0 0 rg" + long(" ", 5<<17) + "0 0 9 9 re" + long("\n", 5<<17) + "f",
		"blanks last":         "1 0 0 rg 0 0 9 9 re f" + long("\x00", 9<<17),
		"blanks first":        long("\r", 9<<17) + "1 0 0 rg 0 0 9 9 re f",
		"two blanks in turns": "1 0 0 rg" + long("\r\n", 4<<17) + "0 0 9 9 re f",
		"in a string":         "BT (a (b\\)" + long(" ", 5<<17) + ") c)" + long(" ", 5<<17) + "Tj ET",
		"in a comment":        "q %" + long(" ", 5<<17) + "1 0 0 rg\n" + long(" ", 5<<17) + "Q",
		"comment that ends":   "q %" + long(" ", 5<<17) + "\n" + long(" ", 5<<17) + "1 0 0 rg",
		"in an image":         "BI /W 1 /H 1 /IDX 1 ID " + long(" ", 5<<17) + "\nEI" + long(" ", 5<<17) + "Q",
		"not blanks":          "q " + long("0", 5<<17) + " w" + long(" ", 5<<17) + "Q",
		"drawing then blanks": drawing(3000) + long(" ", 9<<17) + drawing(100),
		"no blanks":           drawing(9000),
	} {
		for _, level := range []int{0, 1, 6, 9, zlib.HuffmanOnly} {
			s := &Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Raw: zlibLevel([]byte(content), level)}
			g, err := (*Doc)(nil).dripper(s)
			if err != nil {
				t.Fatal(err)
			}
			f := nuevoFlujo(0)
			n := f.drip(0, g, 1<<30)
			if got, want := squeeze(f.b[:n]), squeeze([]byte(content)); got != want {
				t.Errorf("%s, level %d: %d bytes, want %d", name, level, len(got), len(want))
			}
		}
	}
}

// Gigabytes of blanks are never kept, behind whichever filters.
func TestContentsMemory(t *testing.T) {
	const mb = 128
	before, after := "0 1 0 rg", "0 0 9 9 re f"
	once := blankPieces(before, ' ', mb, after)
	run := []byte("\x07" + before + strings.Repeat("\x81 ", mb<<13) + "\x0B" + after + "\x80")
	for name, s := range map[string]*Stream{
		"flate":            {Dict: Dict{"Filter": Name("FlateDecode")}, Raw: once},
		"flate twice":      {Dict: Dict{"Filter": Array{Name("FlateDecode"), Name("FlateDecode")}}, Raw: zlibLevel(once, 9)},
		"flate, runlength": {Dict: Dict{"Filter": Array{Name("FlateDecode"), Name("RunLengthDecode")}}, Raw: zlibLevel(run, 9)},
		"runlength, flate": {Dict: Dict{"Filter": Array{Name("RunLengthDecode"), Name("FlateDecode")}}, Raw: runLength(once)},
	} {
		d := &Doc{}
		p := &Pagina{Dict: Dict{"Contents": s}}
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		c, err := d.Contenido(p)
		runtime.ReadMemStats(&b)
		if err != nil || squeeze(c) != before+" "+after {
			t.Errorf("%s: %d bytes, %v", name, len(c), err)
		}
		if used := (b.TotalAlloc - a.TotalAlloc) >> 20; used > mb/4 {
			t.Errorf("%s: %d MB for %d MB of blanks", name, used, mb)
		}
	}
}
