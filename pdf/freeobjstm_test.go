package pdf

import "testing"

// The objects of an object stream that the table gives as free are still there.
func TestFreeObjectStream(t *testing.T) {
	f := newFile()
	f.obj(1, "<< /Type /Catalog /Pages 2 0 R >>").obj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	f.obj(8, streamOf("/Type /ObjStm /N 1 /First 4", "3 0 << /Type /Page /Parent 2 0 R /MediaBox [0 0 10 50] >>"))
	for name, entry := range map[string][3]int{"free": {0, 0, 65535}, "unknown": {3, 0, 0}, "compressed": {2, 8, 0}, "in the first": {1, 0, 0}} {
		x := f.xrefStream(9, "/Size 10 /Index [1 3 8 1]", f.entry(1), f.entry(2), [3]int{2, 8, 0}, entry)
		if w := widthOf(t, f.end(x)); w != 10 {
			t.Errorf("%s: width %v", name, w)
		}
	}
}
