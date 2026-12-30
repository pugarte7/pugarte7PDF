package pdf

import (
	"bytes"
	"compress/lzw"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// inFile returns the content of a page of which the object 4 is written like that.
func inFile(t *testing.T, object string) string {
	t.Helper()
	f := newFile().page(200, "/Contents 4 0 R").obj(4, object)
	return contentOf(t, f.end(f.table("", 1, 2, 3, 4)))
}

// The data of a stream start after the line of the keyword, even if there are blanks before its end.
func TestStreamKeywordLine(t *testing.T) {
	data := string(zlibLevel([]byte(contentInClear), 6))
	for _, line := range []string{"\n", "\r\n", "\r", "", " \n", " \r\n", "   \r", "\t\n", "\x00\f\n"} {
		for _, length := range []int{len(data), 3} {
			got := inFile(t, fmt.Sprintf("<< /Filter /FlateDecode /Length %d >>\nstream%s%s\nendstream", length, line, data))
			if got != contentInClear {
				t.Errorf("stream%q, length %d: %q", line, length, got)
			}
		}
	}
	// Without an end of line the blanks are data.
	if got := inFile(t, "<< /Length 6 >>\nstream  q\n Q\nendstream"); got != "  q\n Q" {
		t.Errorf("without an end of line: %q", got)
	}
}

// The last row of data with a predictor can be short.
func TestPredictorShortRow(t *testing.T) {
	const columns = 7
	png, tiff := []byte(nil), []byte(contentInClear)
	for y := 0; y < len(contentInClear); y += columns {
		row := contentInClear[y:min(len(contentInClear), y+columns)]
		png = append(png, 2)
		for x := range row {
			up, left := byte(0), byte(0)
			if y > 0 {
				up = contentInClear[y+x-columns]
			}
			if x > 0 {
				left = row[x-1]
			}
			png = append(png, row[x]-up)
			tiff[y+x] -= left
		}
	}
	for predictor, data := range map[int][]byte{12: png, 2: tiff} {
		dic := fmt.Sprintf("/Filter /FlateDecode /DecodeParms << /Predictor %d /Columns %d >>", predictor, columns)
		if got := inFile(t, streamOf(dic, string(zlibLevel(data, 6)))); got != contentInClear {
			t.Errorf("predictor %d: %q", predictor, got)
		}
	}
}

// A file can have been updated any number of times.
func TestThousandsOfUpdates(t *testing.T) {
	f := newFile().page(150, "")
	x := f.table("", 1, 2, 3)
	for range 3000 {
		x = f.table(fmt.Sprintf("/Prev %d", x))
	}
	if w := widthOf(t, f.end(x)); w != 150 {
		t.Errorf("a page %v wide, want 150", w)
	}
}

// Lengths that do not fit in the file, or in an integer.
func TestLengthTooLong(t *testing.T) {
	for _, length := range []string{"9223372036854775807", "99999999999999999999", "-9223372036854775808", "1e300", "2147483648", "123456789012345678"} {
		if got := inFile(t, "<< /Length "+length+" >>\nstream\n"+contentInClear+"\nendstream"); got != contentInClear {
			t.Errorf("length %s: %q", length, got)
		}
	}
}

// The offsets and numbers in the header of an object stream can be anything: what is outside its data is not an object.
func TestObjStmHeader(t *testing.T) {
	bodies := make([]string, 9) // with fewer they are not loaded ahead
	for i := range bodies {
		bodies[i] = fmt.Sprintf("%d 0 << /N %d >>", 10+i, i)
	}
	for _, header := range []string{"-300", "-5", "300", "2147483647", "3000000000", "4294967296", "9223372036854775807", "99999999999999999999"} {
		bodies[3] = "13 " + header + " << /N 3 >>"
		for _, ahead := range []bool{false, true} {
			d, err := AbrirDatos(stmFile(bodies...))
			if err != nil {
				t.Fatal(err)
			}
			if ahead {
				d.PrecargarObjStms()
			}
			if o, ok := d.Obj(13).(Dict); ok {
				t.Errorf("offset %s, ahead %v: there is an object %v", header, ahead, o)
			}
			if _, _, ok := d.bytesObj(13); ok {
				t.Errorf("offset %s, ahead %v: there are bytes of an object", header, ahead)
			}
			if o, _ := d.Obj(14).(Dict); o["N"] != 4 {
				t.Errorf("offset %s, ahead %v: the next object is %v", header, ahead, o)
			}
		}
	}
	// A number that is that of another object only in 32 bits.
	bodies[3] = "4294967307 0 << /N 3 >>"
	d, err := AbrirDatos(stmFile(bodies...))
	if err != nil {
		t.Fatal(err)
	}
	if st := d.objStream(113); st.nums[0] != 0 {
		t.Errorf("object %d", st.nums[0])
	}
}

// xrefStream writes a cross-reference stream, as the object n, with those entries, and returns where it is.
func (f *filePDF) xrefStream(n int, more string, entries ...[3]int) int {
	var rows []byte
	for _, e := range entries {
		rows = append(rows, byte(e[0]), byte(e[1]>>24), byte(e[1]>>16), byte(e[1]>>8), byte(e[1]), byte(e[2]>>8), byte(e[2]))
	}
	x := f.Len()
	f.obj(n, streamOf("/Type /XRef /W [1 4 2] /Root 1 0 R /Filter /FlateDecode "+more, string(zlibLevel(rows, 1))))
	return x
}

func (f *filePDF) entry(n int) [3]int { return [3]int{1, f.at[n], 0} }

// The numbers in a cross-reference stream can be anything.
func TestXrefStreamNumbers(t *testing.T) {
	free := [3]int{0, 0, 65535}
	for name, c := range map[string]struct {
		index string
		rows  func(f *filePDF) [][3]int
	}{
		"negative":       {"-5 8", func(f *filePDF) [][3]int { return [][3]int{free, free, free, free, free, free, f.entry(1), f.entry(2)} }},
		"negative apart": {"-5 3 1 2", func(f *filePDF) [][3]int { return [][3]int{free, free, free, f.entry(1), f.entry(2)} }},
		"the least":      {"-9223372036854775808 1 1 2", func(f *filePDF) [][3]int { return [][3]int{free, f.entry(1), f.entry(2)} }},
		"negative count": {"5 -3 1 2", func(f *filePDF) [][3]int { return [][3]int{f.entry(1), f.entry(2)} }},
		"huge counts":    {"1 2 9223372036854775807 9223372036854775807 9 99999999999", func(f *filePDF) [][3]int { return [][3]int{f.entry(1), f.entry(2)} }},
	} {
		f := newFile().page(150, "")
		old := f.xrefStream(8, "/Size 4 /Index [3 1]", f.entry(3))
		x := f.xrefStream(9, fmt.Sprintf("/Size 9 /Prev %d /Index [%s]", old, c.index), c.rows(f)...)
		if w := widthOf(t, f.end(x)); w != 150 {
			t.Errorf("%s: a page %v wide, want 150", name, w)
		}
	}
}

// The entries of a kind that is not known are the null object, whatever an older table says.
func TestXrefStreamKinds(t *testing.T) {
	for kind, want := range map[int]string{0: "<nil>", 1: "map[N:2]", 3: "<nil>", 9: "<nil>"} {
		f := newFile().page(150, "").obj(5, "<< /N 1 >>")
		old := f.xrefStream(8, "/Size 6 /Index [1 3 5 1]", f.entry(1), f.entry(2), f.entry(3), f.entry(5))
		f.obj(5, "<< /N 2 >>")
		e := f.entry(5)
		e[0] = kind
		d, err := AbrirDatos(f.end(f.xrefStream(9, fmt.Sprintf("/Size 9 /Prev %d /Index [5 1]", old), e)))
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(d.Obj(5)); got != want {
			t.Errorf("kind %d: %s, want %s", kind, got, want)
		}
	}
}

// Predictors whose rows do not fit in memory, or are nothing once multiplied.
func TestPredictorRowSize(t *testing.T) {
	data := make([]byte, 72)
	for i := range data {
		data[i] = byte(i)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for _, p := range [][3]string{
		{"1", "8", "2305843009213693952"}, {"1", "8", "9223372036854775807"}, {"1", "9223372036854775807", "8"}, {"4294967296", "4294967296", "1"},
		{"4294967296", "4", "1073741824"}, {"1", "8", "-1"}, {"-1", "8", "-8"}, {"0", "8", "8"}, {"1", "0", "8"}, {"1", "8", "0"}, {"1", "8", "268435456"},
	} {
		for _, predictor := range []int{2, 15} {
			f := newFile().page(200, "")
			f.obj(4, streamOf(fmt.Sprintf("/Filter /FlateDecode /DecodeParms << /Predictor %d /Colors %s /BitsPerComponent %s /Columns %s >>",
				predictor, p[0], p[1], p[2]), string(zlibLevel(data, 6))))
			d, err := AbrirDatos(f.end(f.table("", 1, 2, 3, 4)))
			if err != nil {
				t.Fatal(err)
			}
			s := d.Str(Ref{N: 4})
			if b := d.ImagenEntera(s, 64); b != nil {
				t.Errorf("predictor %d of %v: a whole image", predictor, p)
			}
			if b, err := Decodificar(s, d); err != nil || len(b) > len(data) {
				t.Errorf("predictor %d of %v: %d bytes, %v", predictor, p, len(b), err)
			}
		}
	}
	if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 64<<20 {
		t.Errorf("%d MB for some rows of %d bytes", (after.TotalAlloc-before.TotalAlloc)>>20, len(data))
	}
}

// One object with a huge number does not take a table as long as it.
func TestHighObjectNumbers(t *testing.T) {
	const high = 1 << 24
	inStm := newFile().page(150, "").obj(4, streamOf("/Type /ObjStm /N 1 /First 11", fmt.Sprintf("%d 0  << /N 1 >>", high)))
	inStm.WriteString("trailer << /Root 1 0 R >>\n")
	loose := newFile().page(150, "").obj(high, "<< /N 1 >>")
	loose.WriteString("trailer << /Root 1 0 R >>\n")
	table := newFile().page(150, "").obj(high, "<< /N 1 >>")
	stream := newFile().page(150, "").obj(high, "<< /N 1 >>")
	for name, data := range map[string][]byte{
		"in an object stream": inStm.Bytes(),
		"without a table":     loose.Bytes(),
		"in a table":          table.end(table.table("", 1, 2, 3, high)),
		"in an xref stream": stream.end(stream.xrefStream(9, fmt.Sprintf("/Size %d /Index [1 3 %d 1]", high+1, high),
			stream.entry(1), stream.entry(2), stream.entry(3), stream.entry(high))),
	} {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		w := widthOf(t, data)
		runtime.ReadMemStats(&b)
		if used := (b.TotalAlloc - a.TotalAlloc) >> 20; w != 150 || used > 8 {
			t.Errorf("%s: a page %v wide, %d MB", name, w, used)
		}
	}
}

// Streams of the table that inflate to more entries than there can be objects, once and again.
func TestXrefStreamInflated(t *testing.T) {
	defer func(n int) { maxFilas = n }(maxFilas)
	maxFilas = 200_000
	f := newFile().page(150, "")
	x := f.xrefStream(9, "/Size 4 /Index [1 3]", f.entry(1), f.entry(2), f.entry(3))
	many := make([][3]int, 100_000)
	for range 20 {
		x = f.xrefStream(9, fmt.Sprintf("/Size 9 /Prev %d /Index [1000 %d 8388608 %d]", x, len(many)/2, 50*len(many)), many...)
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	w := widthOf(t, f.end(x))
	runtime.ReadMemStats(&b)
	if used := (b.TotalAlloc - a.TotalAlloc) >> 20; w != 150 || used > 8 {
		t.Errorf("a page %v wide, %d MB", w, used)
	}
}

// The parameters of a filter can be references.
func TestFilterParametersByReference(t *testing.T) {
	var z bytes.Buffer
	w := lzw.NewWriter(&z, lzw.MSB, 8) // it changes the length of the codes late
	data := strings.Repeat(contentInClear+" ", 200)
	for i := range data {
		w.Write([]byte{data[i] + byte(i%7)}) // it needs codes of 10 bits
	}
	w.Close()
	f := newFile().page(200, "/Contents 4 0 R").obj(5, "0")
	f.obj(4, streamOf("/Filter /LZWDecode /DecodeParms << /EarlyChange 5 0 R >>", z.String()))
	got := []byte(contentOf(t, f.end(f.table("", 1, 2, 3, 4, 5))))
	for i := range got {
		got[i] -= byte(i % 7)
	}
	if string(got) != data {
		t.Errorf("%d bytes, want %d", len(got), len(data))
	}
}

// Each filter needs its memory: a stream with hundreds of them is refused.
func TestTooManyFilters(t *testing.T) {
	filters := func(n int) *Stream {
		all, data := Array{}, []byte(contentInClear)
		for range n {
			all = append(all, Name("Fl"))
			data = zlibLevel(data, 0)
		}
		return &Stream{Dict: Dict{"Filter": all}, Raw: data}
	}
	if b, err := Decodificar(filters(20), nil); string(b) != contentInClear {
		t.Errorf("20 filters: %q, %v", b, err)
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	data, err := Decodificar(filters(500), nil)
	runtime.ReadMemStats(&b)
	if used := (b.TotalAlloc - a.TotalAlloc) >> 20; err == nil {
		t.Errorf("500 filters: %d bytes, %d MB", len(data), used)
	}
}

// An object that was deleted, and its number used again with the next generation, is not the one of the old references.
func TestStaleGeneration(t *testing.T) {
	file := func(entry, header, ref int, stream bool) []byte {
		f := newFile().page(200, fmt.Sprintf("/Contents 5 %d R", ref))
		old := f.obj(5, streamOf("", "old")).table("", 1, 2, 3, 5)
		f.at[5] = f.Len()
		fmt.Fprintf(f, "5 %d obj\n%s\nendobj\n", header, streamOf("", "new"))
		if stream {
			e := f.entry(5)
			e[2] = entry
			return f.end(f.xrefStream(6, fmt.Sprintf("/Size 7 /Prev %d /Index [5 1]", old), e))
		}
		x := f.Len()
		fmt.Fprintf(f, "xref\n5 1\n%010d %05d n \ntrailer << /Size 6 /Root 1 0 R /Prev %d >>\n", f.at[5], entry, old)
		return f.end(x)
	}
	for _, c := range []struct {
		entry, header, ref int
		want               string
	}{
		{0, 0, 0, "new"}, {1, 1, 1, "new"}, {1, 1, 0, ""}, {7, 7, 3, ""},
		// Careless files, in which the numbers do not agree.
		{1, 0, 0, "new"}, {0, 1, 0, "new"}, {0, 0, 1, "new"}, {65535, 0, 0, "new"},
	} {
		for _, stream := range []bool{false, true} {
			if got := contentOf(t, file(c.entry, c.header, c.ref, stream)); got != c.want {
				t.Errorf("%d in the table, %d in the object, %d in the reference: %q, want %q", c.entry, c.header, c.ref, got, c.want)
			}
		}
	}
	// A page tree has to lead to pages: whatever the generation, there is one.
	f := newFile().page(200, "")
	old, at := f.table("", 1, 2, 3), f.Len()
	f.WriteString("3 1 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 150 50] >>\nendobj\n")
	x := f.Len()
	fmt.Fprintf(f, "xref\n3 1\n%010d 00001 n \ntrailer << /Size 4 /Root 1 0 R /Prev %d >>\n", at, old)
	d, err := AbrirDatos(f.end(x))
	if err != nil {
		t.Fatal(err)
	}
	fast, _ := d.paginaRapida(1)
	slow, _, _ := d.buscarPagina(0, true)
	if fast == nil || slow == nil || fast.MediaBox[2] != 150 || slow.MediaBox[2] != 150 {
		t.Errorf("a page of another generation: %v %v", fast, slow)
	}
}
