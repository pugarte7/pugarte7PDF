package pdf

import "testing"

// The keys of a page can be written with codes too.
func TestPageKeysWithCodes(t *testing.T) {
	f := newFile()
	f.obj(1, "<< /Type /Catalog /P#61ges 2 0 R >>")
	f.obj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	f.obj(3, "<< /Type /Page /Parent 2 0 R /Medi#61Box [0 0 200 50] >>")
	if w := widthOf(t, f.end(f.table("", 1, 2, 3))); w != 200 {
		t.Errorf("a page %v wide, want 200", w)
	}
}
