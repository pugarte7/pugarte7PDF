package pdf

import (
	"bytes"
	"fmt"
	"testing"
	"time"
)

// The data of a stream end where its /Length says if endstream or endobj come next, or else before the first of the two.
func TestStreamEnd(t *testing.T) {
	const next = "5 0 obj\n<< /Length 7 >>\nstream\n1 0 0 rg\nendstream\nendobj\n"
	long := len(contentInClear)
	for name, c := range map[string]struct {
		length int
		data   string // as it is in the file, with its end
		want   string
	}{
		"without endstream":              {long, contentInClear + "\nendobj\n" + next, contentInClear},
		"nor length":                     {3, contentInClear + "\nendobj\n" + next, contentInClear},
		"nor length, glued":              {3, contentInClear + " endobj " + next, contentInClear + " "},
		"nor endobj":                     {long, contentInClear + "\n" + next, contentInClear},
		"the word in the data":           {3, "(endobj) Tj (\nendobj 5) Tj\nendstream\nendobj\n" + next, "(endobj) Tj (\nendobj 5) Tj"},
		"length without the last blanks": {2, "ab\x00\x00 \nendstream\nendobj\n", "ab\x00\x00 "},
		"length without the end":         {2, "ab%de\nendstream\nendobj\n", "ab%de"},
		"length with the end of line":    {4, "ab\r\nendstream\nendobj\n", "ab\r\n"},
		"no length, blanks at the end":   {1, "ab\n\r\n\nendstream\nendobj\n", "ab\n\r\n"},
	} {
		f := newFile().page(200, "/Contents 4 0 R")
		f.at[4] = f.Len()
		fmt.Fprintf(f, "4 0 obj\n<< /Length %d >>\nstream\n%s", c.length, c.data)
		if got := contentOf(t, f.end(f.table("", 1, 2, 3, 4))); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// With no endstream in the whole file, each stream is read up to its own endobj and not up to the end of the file.
func TestThousandsWithoutEndstream(t *testing.T) {
	const n = 60000
	var f bytes.Buffer
	var at []int
	for i := range n {
		at = append(at, f.Len())
		fmt.Fprintf(&f, "%d 0 obj << /Length 9 >> stream\nabc\nendobj\n", i+1)
	}
	f.WriteString("trailer")
	b, start := f.Bytes(), time.Now()
	for i, k := range at {
		k += bytes.Index(b[k:], []byte("abc"))
		if fin, next := finStream(b, k); fin != k+4 || next != fin {
			t.Fatalf("stream %d ends at %d and goes on at %d, want %d", i, fin, next, k+4)
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("%d streams took %v", n, d)
	}
}
