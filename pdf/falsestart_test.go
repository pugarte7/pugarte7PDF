package pdf

import (
	"bytes"
	"compress/zlib"
	"math/rand"
	"sync"
	"testing"
)

// Stopping at a bit where no block starts is not possible: it goes on to the end, and says so.
func TestStopAtFalseStart(t *testing.T) {
	r := rand.New(rand.NewSource(6))
	orig := make([]byte, 3<<20)
	for i := range orig {
		orig[i] = "0123456789 .\nlmre"[r.Intn(17)]
	}
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(orig)
	w.Close()
	z := b.Bytes()
	bueno := buscarBloque(z, int64(len(z)/2)*8, int64(len(z))*8-64)
	for _, c := range []struct {
		fin   int64
		final bool
	}{{-1, true}, {bueno + 1, true}, {bueno, false}} {
		parar := func(bit int64) bool { return bit == c.fin }
		var mu sync.Mutex
		out := make([]byte, len(orig))
		n, cola, final, err := inflarSeguido(z, 16, parar, nil, 0, 4, func(off int64, p []byte) {
			mu.Lock()
			copy(out[off:], p)
			mu.Unlock()
		})
		if err != nil || final != c.final || !bytes.Equal(out[:n], orig[:n]) || !bytes.Equal(cola, orig[n-ventana:n]) || final != (n == int64(len(orig))) {
			t.Errorf("end %d (good %d): n %d of %d, final %v, %v", c.fin, bueno, n, len(orig), final, err)
		}
	}
}
