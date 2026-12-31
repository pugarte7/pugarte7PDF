package pdf

import (
	"bufio"
	"bytes"
	"io"
	"math/rand"
	"testing"
	"time"
)

func read85(b []byte) []byte {
	out, _ := io.ReadAll(&a85Reader{r: bufio.NewReader(bytes.NewReader(b))})
	return out
}

// Shared out or not, with line breaks, zeros, junk, cut groups and end marks anywhere, the bytes are the ones of the plain reader.
func TestDecode85(t *testing.T) {
	old := minParallel85
	minParallel85 = 0
	defer func() { minParallel85 = old }()
	r := rand.New(rand.NewSource(1))
	for k := range 4000 {
		b := make([]byte, r.Intn(400))
		for i := range b {
			switch p := r.Intn(100); {
			case p < 80:
				b[i] = byte('!' + r.Intn(85))
			case p < 85:
				b[i] = 'z'
			case p < 95:
				b[i] = " \n\r\t"[r.Intn(4)]
			case p == 95 && k%2 == 0:
				b[i] = '~'
			default:
				b[i] = byte(r.Intn(256))
				if b[i] == '~' {
					b[i] = 'y'
				}
			}
		}
		if got, want := decode85(b), read85(b); !bytes.Equal(got, want) {
			t.Fatalf("case %d: %q gives %x instead of %x", k, b, got, want)
		}
	}
}

// What cannot be in the data ends them, and what comes before is kept: skipped, the rest would be read out of step.
func TestDecode85Illegal(t *testing.T) {
	old := minParallel85
	defer func() { minParallel85 = old }()
	for _, c := range []struct{ in, want string }{
		{"87c\x00U\fRD]i,\t\r\n\"Ebo80 ~>", "Hello World!"},
		{"87cUR\x01D]i,\"Ebo80~>", "Hell"},
		{"87cURD]\x80i,\"Ebo80~>", "Hello"},
		{"87cURD]zi,\"Ebo80~>", "Hello"}, // a z inside a group
		{"87cURz}D]i,\"Ebo80~>", "Hell\x00\x00\x00\x00"},
	} {
		for minParallel85 = range 2 * len(c.in) {
			got, _ := Decodificar(&Stream{Dict: Dict{"Filter": Name("ASCII85Decode")}, Raw: []byte(c.in)}, nil)
			if string(got) != c.want {
				t.Errorf("%q from %d: %q", c.in, minParallel85, got)
			}
		}
	}
}

func TestDecode85Speed(t *testing.T) {
	b := make([]byte, 64<<20)
	r := rand.New(rand.NewSource(1))
	for i := range b {
		b[i] = byte('!' + r.Intn(85))
		if i%76 == 75 {
			b[i] = '\n'
		}
	}
	t0 := time.Now()
	want := read85(b)
	t1 := time.Now()
	got := decode85(b)
	t2 := time.Now()
	if !bytes.Equal(got, want) {
		t.Fatal("different")
	}
	t.Logf("64 MB: %v one by one, %v shared out", t1.Sub(t0), t2.Sub(t1))
	if t2.Sub(t1) > t1.Sub(t0) {
		t.Error("slower than one by one")
	}
}
