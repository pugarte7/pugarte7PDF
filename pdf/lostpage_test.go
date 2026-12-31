package pdf

import (
	"strings"
	"testing"
)

// A page that the table does not lead to is looked for in the file, once. If it is not there either, nothing changes.
func TestPageNotInTable(t *testing.T) {
	const good = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 10 50] >>"
	f := newFile().page(10, "").obj(4, good)
	data := string(f.end(f.table("", 1, 2, 4))) // without 3
	if w := widthOf(t, []byte(data)); w != 10 {
		t.Errorf("without its entry: width %v", w)
	}
	data = strings.Replace(data, "3 0 obj", "7 0 obj", 1) // it is nowhere
	d, err := AbrirDatos([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	before := len(d.xref)
	for range 2 {
		if p, err := d.Pagina(1); err == nil {
			t.Errorf("there is a page %v", p)
		}
	}
	if len(d.xref) != before || d.Dic(Ref{N: 2})["Count"] != 1 {
		t.Error("the table has changed")
	}
}
