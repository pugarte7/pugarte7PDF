package pdf

import (
	"bytes"
	"compress/zlib"
	"math/rand"
	"slices"
	"sync"
	"testing"
)

// A stretch that gives far too much for one piece, like a flat strip in an enormous image, is delivered as it comes out,
// and what follows it is still decompressed in pieces, not by one thread to the end.
func TestFlatStrip(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	dato := make([]byte, 24<<20)
	for i := range dato {
		dato[i] = "0123456789 .\nlmre"[r.Intn(17)]
	}
	const lisa = 150 << 20
	orig := slices.Concat(dato[:8<<20], make([]byte, lisa), dato)
	var b bytes.Buffer
	w, _ := zlib.NewWriterLevel(&b, 1)
	w.Write(orig)
	w.Close()
	out := make([]byte, len(orig))
	var mu sync.Mutex
	dados, mayor := 0, 0
	n, err := InflarParalelo(b.Bytes(), func(off int64, p []byte) {
		copy(out[off:], p)
		mu.Lock()
		if dados += len(p); off > 8<<20+lisa+4<<20 {
			mayor = max(mayor, len(p))
		}
		mu.Unlock()
	})
	if err != nil || n != int64(len(orig)) || dados != len(orig) || !bytes.Equal(out, orig) {
		t.Fatalf("n %d of %d, delivered %d, %v, same %v", n, len(orig), dados, err, bytes.Equal(out, orig))
	}
	if mayor == 0 || mayor > pasoResolver {
		t.Errorf("after the strip it comes in pieces of up to %d bytes: one thread", mayor)
	}
}
