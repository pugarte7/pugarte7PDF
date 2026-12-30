package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// The same stream forty times in /Contents is decoded once.
func TestRepeatedContents(t *testing.T) {
	const size, times = 4 << 20, 40
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write(bytes.Repeat([]byte("q Q\n"), size/4))
	w.Close()
	d, err := AbrirDatos([]byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 9 9] /Contents [" + strings.Repeat("4 0 R ", times) + "] >>\nendobj\n" +
		fmt.Sprintf("4 0 obj\n<< /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\ntrailer << /Root 1 0 R >>\n", z.Len(), z.String())))
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	c, err := d.Contenido(p)
	runtime.ReadMemStats(&b)
	if err != nil || len(c) != times*(size+1) {
		t.Fatalf("%d bytes, %v", len(c), err)
	}
	if used := b.TotalAlloc - a.TotalAlloc; used > uint64(len(c))*5/4 {
		t.Errorf("%d MB for %d MB of contents", used>>20, len(c)>>20)
	}
}

// The parts of /Contents are one stream: a comment goes on from one to the next, and a token does not.
func TestContentParts(t *testing.T) {
	f := newFile().page(200, "/Contents [4 0 R 5 0 R 4 0 R]").obj(4, streamOf("", "q % a comment")).obj(5, streamOf("", "1 0 0 rg\nQ"))
	if got, want := contentOf(t, f.end(f.table("", 1, 2, 3, 4, 5))), "q % a comment 1 0 0 rg\nQ q % a comment"; strings.TrimSpace(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
}
