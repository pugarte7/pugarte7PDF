package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// filePDF is a file made by hand: it knows where each object starts.
type filePDF struct {
	bytes.Buffer
	at map[int]int
}

func newFile() *filePDF {
	f := &filePDF{at: map[int]int{}}
	f.WriteString("%PDF-1.7\n")
	return f
}

func (f *filePDF) obj(n int, body string) *filePDF {
	f.at[n] = f.Len()
	fmt.Fprintf(f, "%d 0 obj\n%s\nendobj\n", n, body)
	return f
}

// page adds the catalog, the tree and a page as wide as told, with whatever else it has.
func (f *filePDF) page(width int, more string) *filePDF {
	f.obj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	f.obj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	return f.obj(3, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d 50] %s >>", width, more))
}

// table writes a cross-reference section with the objects nums and returns where it starts.
func (f *filePDF) table(trailer string, nums ...int) int {
	x := f.Len()
	f.WriteString("xref\n0 1\n0000000000 65535 f \n")
	for _, n := range nums {
		fmt.Fprintf(f, "%d 1\n%010d 00000 n \n", n, f.at[n])
	}
	fmt.Fprintf(f, "trailer\n<< /Size 200 /Root 1 0 R %s >>\n", trailer)
	return x
}

func (f *filePDF) end(xref int) []byte {
	fmt.Fprintf(f, "startxref\n%d\n%%%%EOF\n", xref)
	return f.Bytes()
}

func streamOf(dic, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(data), data)
}

// widthOf opens the file and returns the width of its first page.
func widthOf(t *testing.T, data []byte) float64 {
	t.Helper()
	d, err := AbrirDatos(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	return p.MediaBox[2]
}

// What reads like an object, or like a trailer, inside a stream, a string or a comment is not one.
func TestScanSkipsData(t *testing.T) {
	inner := newFile().page(99, "")
	inside := string(inner.end(inner.table("", 1, 2, 3)))
	for name, body := range map[string]string{
		"right length":   streamOf("", inside),
		"later length":   strings.Replace(streamOf("", "3 0 obj << /MediaBox [0 0 99 9] >> endobj"), "/Length 41", "/Length 7 0 R", 1),
		"earlier length": strings.Replace(streamOf("", inside), fmt.Sprintf("/Length %d", len(inside)), "/Length 4 0 R", 1),
		"wrong length":   strings.Replace(streamOf("", "3 0 obj << /MediaBox [0 0 99 9] >> endobj"), "/Length 41", "/Length 5", 1),
		"string":         "<< /Title (\\) (x) \n3 0 obj\n<< /MediaBox [0 0 99 9] >>\nendobj\n) >>",
		"hexadecimal":    "<< /Title <41> /T [(3 0 obj << >> endobj)] >>",
		"comment":        "<< >>\nendobj\n% 3 0 obj << /MediaBox [0 0 99 9] >> endobj",
		"comment inside": "<< % ( 3 0 obj << /MediaBox [0 0 99 9] >> endobj\n >>",
	} {
		f := newFile().obj(4, fmt.Sprint(len(inside))).page(10, "").obj(5, body)
		f.WriteString("trailer << /Root 1 0 R >>\n")
		t.Run(name, func(t *testing.T) {
			if w := widthOf(t, f.end(0)); w != 10 {
				t.Errorf("width %v", w)
			}
		})
	}
	// Without a trailer of its own, that of the file inside does not count either.
	f := newFile().obj(4, "<< /Type /Catalog /Pages 2 0 R >>").page(10, "").obj(5, streamOf("", strings.ReplaceAll(inside, "/Root 1", "/Root 5")))
	if w := widthOf(t, f.end(0)); w != 10 {
		t.Errorf("trailer inside: width %v", w)
	}
}

// However many offsets are wrong, every object is found, and what is not closed does not hide what comes after it.
func TestWrongOffsets(t *testing.T) {
	for _, shift := range []int{-7, 3, 5000, -1 << 20} {
		f := newFile().page(10, "")
		nums := []int{1, 2, 3}
		for n := 4; n < 160; n++ {
			nums = append(nums, n)
			if n%50 == 0 {
				f.obj(n, "<< /Title (unclosed ")
			} else {
				f.obj(n, fmt.Sprintf("<< /N %d /Next %d 0 R >>", n, n+1))
			}
		}
		for n := range f.at {
			f.at[n] += shift
		}
		x := f.Len()
		f.table("", nums...)
		s := strings.ReplaceAll(string(f.end(x)), "\n-", "\n0")
		d, err := AbrirDatos([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		for n := 4; n < 160; n++ {
			if o, _ := d.Obj(n).(Dict); n%50 != 0 && o["N"] != n {
				t.Fatalf("shift %d: object %d is %v", shift, n, o)
			}
		}
	}
}

// An offset that leads to another object is as wrong as one that leads nowhere.
func TestOffsetOfAnotherObject(t *testing.T) {
	const other = "<< /Type /Page /MediaBox [0 0 99 9] >>"
	for name, wrong := range map[string]map[int]int{
		"tree":    {2: 5},
		"page":    {3: 5},
		"swapped": {3: 5, 5: 3},
		"all":     {1: 2, 2: 3, 3: 5, 5: 1},
		"start":   {2: 0, 3: 0},
	} {
		f := newFile().page(10, "").obj(5, other)
		at := map[int]int{}
		for n, m := range wrong {
			at[n] = f.at[m]
		}
		for n, a := range at {
			f.at[n] = a
		}
		t.Run(name, func(t *testing.T) {
			if w := widthOf(t, f.end(f.table("", 1, 2, 3, 5))); w != 10 {
				t.Errorf("width %v", w)
			}
		})
	}
	// An object that is nowhere is null, whatever its entry leads to.
	f := newFile().page(10, "").obj(5, other)
	f.at[6] = f.at[5]
	d, err := AbrirDatos(f.end(f.table("", 1, 2, 3, 5, 6)))
	if err != nil {
		t.Fatal(err)
	}
	if o := d.Obj(6); o != nil {
		t.Errorf("object 6 is %v", o)
	}
}

// An object is found by its number, whatever its generation.
func TestHugeGeneration(t *testing.T) {
	data := newFile().page(120, "")
	b := bytes.Replace(data.end(data.table("", 1, 2, 3)), []byte("3 0 obj"), []byte("3 18446744073709551616 obj"), 1)
	if w := widthOf(t, b); w != 120 {
		t.Errorf("width %v", w)
	}
}

// When a section of the table cannot be read, the objects that only it had are looked for in the file. What the other
// sections say still counts.
func TestBrokenXrefChain(t *testing.T) {
	compressed := "6 0 obj\n" + streamOf("/Type /ObjStm /N 2 /First 10", "5 0 3 13  << /Old 5 >> << /MediaBox [0 0 77 7] >>") + "\nendobj\n"
	for name, old := range map[string]string{"plain": "5 0 obj\n<< /Old 5 >>\nendobj\n", "compressed": compressed} {
		for _, shift := range []int{1, -9, -1 << 20, 1 << 20, 0} {
			f := newFile().page(99, "")
			f.WriteString(old)
			f.at[7] = f.Len()
			f.WriteString("7 0 obj\n(freed)\nendobj\n")
			x := f.table("", 1, 2, 3, 7) // it lacks 5, so that only the scan can give it
			f.obj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 10 50] >>")
			y := f.Len()
			fmt.Fprintf(f, "xref\n3 1\n%010d 00000 n \n7 1\n0000000000 00001 f \ntrailer\n<< /Size 8 /Root 1 0 R /Prev %d >>\n", f.at[3], x+shift)
			data := f.end(y)
			t.Run(fmt.Sprint(name, shift), func(t *testing.T) {
				if w := widthOf(t, data); w != 10 {
					t.Errorf("width %v", w)
				}
				d, _ := AbrirDatos(data)
				o, _ := d.Obj(5).(Dict)
				if want := shift != 0; (o["Old"] == 5) != want {
					t.Errorf("object 5 is %v", o)
				}
				if o := d.Obj(7); o != nil {
					t.Errorf("object 7 is %v", o)
				}
			})
		}
	}
}

// In a hybrid file the objects of its /XRefStm are free in the table (7.5.8.4). If it cannot be read they are looked for.
func TestBrokenXRefStm(t *testing.T) {
	for _, at := range []string{"12", "0", "-20", "99999999999999999", "-9223372036854775808"} {
		f := newFile().page(10, "")
		f.obj(8, streamOf("/Type /ObjStm /N 1 /First 4", "6 0 << /Hidden 6 >>"))
		x := f.Len()
		f.WriteString("xref\n0 1\n0000000000 65535 f \n")
		for n := 1; n < 4; n++ {
			fmt.Fprintf(f, "%d 1\n%010d 00000 n \n", n, f.at[n])
		}
		fmt.Fprintf(f, "6 1\n0000000000 00001 f \ntrailer\n<< /Size 9 /Root 1 0 R /XRefStm %s >>\n", at)
		d, err := AbrirDatos(f.end(x))
		if err != nil {
			t.Fatal(err)
		}
		if o, _ := d.Obj(6).(Dict); o["Hidden"] != 6 {
			t.Errorf("at %s: object 6 is %v", at, d.Obj(6))
		}
	}
}
