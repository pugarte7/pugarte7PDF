package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// stmFile makes a file whose objects 10, 11... are each in an object stream of its own (110, 111...), with this content.
func stmFile(contents ...string) []byte {
	f := newFile().page(10, "")
	var table bytes.Buffer
	table.Write(make([]byte, 7*200))
	put := func(n int, kind, a, b int) {
		copy(table.Bytes()[7*n:], []byte{byte(kind), byte(a >> 24), byte(a >> 16), byte(a >> 8), byte(a), byte(b >> 8), byte(b)})
	}
	for i, c := range contents {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		w.Write([]byte(c))
		w.Close()
		f.obj(110+i, streamOf("/Type /ObjStm /N 1 /First 5 /Filter /FlateDecode", z.String()))
		put(10+i, 2, 110+i, 0)
	}
	x := f.Len()
	f.at[199] = x
	for n, at := range f.at {
		put(n, 1, at, 0)
	}
	fmt.Fprintf(f, "199 0 obj\n%s\nendobj\n", streamOf("/Type /XRef /Size 200 /W [1 4 2] /Root 1 0 R", table.String()))
	return f.end(x)
}

// Object streams that inflate a lot do not stay in memory, neither what comes after their last object nor, if that is
// big too, more than some of them.
func TestObjStmMemory(t *testing.T) {
	defer func(n int) { maxEnStms = n }(maxEnStms)
	maxEnStms = 8 << 20
	const n = 8
	for name, end := range map[string]string{
		"blanks after": ">>" + strings.Repeat(" ", 4<<20),
		"big objects":  "/A (" + strings.Repeat("a", 4<<20) + ") >>",
	} {
		var all []string
		for i := range n {
			all = append(all, fmt.Sprintf("%d 0  << /N %d ", 10+i, 10+i)+end)
		}
		d, err := AbrirDatos(stmFile(all...))
		if err != nil {
			t.Fatal(err)
		}
		live := func() uint64 {
			d.mu.Lock()
			d.olvidar() // the objects themselves are not what is measured
			d.mu.Unlock()
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			runtime.KeepAlive(d)
			return m.HeapAlloc
		}
		all = nil
		before := live()
		for i := range n {
			if o, _ := d.Obj(10 + i).(Dict); o["N"] != 10+i {
				t.Fatalf("%s: object %d is %v", name, 10+i, o["N"])
			}
		}
		if after := live(); after > before+12<<20 {
			t.Errorf("%s: %d MB more", name, (after-before)>>20)
		}
	}
}

// The last object of a big stream is read whole, also when it is a reference or it is not the last of the header.
func TestObjStmCut(t *testing.T) {
	blanks := strings.Repeat(" ", 3<<20)
	for body, want := range map[string]string{
		"10 0 << /A (x) >>" + blanks:                  "map[A:x]",
		"10 0 3 0 R" + blanks:                         "3 0 R",
		"10 0 [ " + blanks + " 1 2 ]":                 "[1 2]",
		"10 0 (" + blanks + ")" + blanks + blanks:     blanks,
		"10 0 1234" + blanks + strings.Repeat("%", 9): "1234",
	} {
		d, err := AbrirDatos(stmFile(body))
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(d.Obj(10)); got != want {
			t.Errorf("%.20q: %.40q", body, got)
		}
	}
}
