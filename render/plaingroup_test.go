package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A group whose contents are painted in Normal mode gives the same as the form without a group, however small it is and however many times it
// is used, and with whatever it inherits; half transparent, the same as a group that is not isolated.
func TestSmallIsolatedGroups(t *testing.T) {
	const res = "/Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >> >> /ExtGState << /Half << /ca .5 /CA .5 >> >> " +
		"/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 1000 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >> " +
		"/Pattern << /T 7 0 R /A << /PatternType 2 /Shading << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 1000 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >> >> "
	uses := func(states ...string) string {
		var b strings.Builder
		for i, s := range states {
			fmt.Fprintf(&b, "q %s 1 0 0 1 %d %d cm /X Do Q\n", s, 20+i%4*240, 700-i/4*240)
		}
		return b.String()
	}
	for _, c := range []struct{ name, page, form, res string }{
		{"hairlines", uses("", "q", ".7 .7 -.7 .7 0 -100 cm", "2 0 0 .5 0 0 cm"),
			"0 w 0 0 m 200 0 l 10 10 m 10 190 l 30 20 m 190 150 l S 20.3 40 1 100 re f 24.6 40 1 100 re f", ""},
		{"small text", uses("", "1 0 0 rg"), "BT /F1 9 Tf 10 100 Td (Hamburgefonts) Tj ET", res},
		{"stencil of one pixel", uses("", "0 1 0 rg"), "100 0 0 100 20 20 cm BI /W 8 /H 8 /IM true /BPC 1 ID \xAA\x55\xAA\x55\xAA\x55\xAA\x55 EI", ""},
		{"text state", "/F1 60 Tf " + uses("", "30 Tc", "50 Tz", "30 Ts", "1 Tr", "60 Tw", "70 TL"), "BT 10 100 Td (H I) Tj T* (H) Tj ET", res},
		{"inherited tiling", "/Pattern cs /T scn " + uses("", "", ".5 0 0 .5 0 0 cm"), "10 10 150 150 re f", res},
		{"inherited shading", "/Pattern CS /A SCN 20 w " + uses("", "", "3 w"), "10 10 150 150 re S", res},
		{"inherited dashes", uses("[10 5] 0 d", "[20 5] 0 d", "[10 5] 7 d", "[] 0 d 1 J"), "8 w 10 10 m 180 180 l S", ""},
	} {
		draw := func(group, half string) []byte {
			dict := "/Type /XObject /Subtype /Form /BBox [0 0 200 200] " + group
			if c.res != "" {
				dict += "/Resources << " + c.res + " >>"
			}
			d, p := docOf(t, res+"/XObject << /X 5 0 R >>", [2]string{"", "1 1 .8 rg 0 0 1000 500 re f 0 0 0 rg " + half + c.page}, [2]string{dict, c.form},
				[2]string{"<< >>", ""}, [2]string{"/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 40 40] /XStep 40 /YStep 40 /Resources << >>",
					"1 0 0 rg 0 0 20 40 re f 0 0 1 rg 20 0 20 40 re f"})
			return DibujarPagina(d, p, 1000, 1000, NuevasCaches())
		}
		for _, v := range []struct{ name, want, wantHalf, got, gotHalf string }{
			{"opaque", "", "", "/Group << /S /Transparency /I true >> ", ""},
			{"half", "/Group << /S /Transparency >> ", "/Half gs ", "/Group << /S /Transparency /I true >> ", "/Half gs "},
		} {
			want, got := draw(v.want, v.wantHalf), draw(v.got, v.gotHalf)
			if n, worst := differences(want, got); n > 0 {
				t.Errorf("%s, %s: %d values change, up to %d levels", c.name, v.name, n, worst)
			}
			if n, _ := differences(want, bytes.Repeat([]byte{255}, len(want))); n < 1000 {
				t.Errorf("%s, %s: nothing is drawn", c.name, v.name)
			}
		}
	}
}

// differences counts the values of a drawing that change in the other by more than one level, and the largest change.
func differences(a, b []byte) (n, worst int) {
	for i := range a {
		if e := max(int(a[i])-int(b[i]), int(b[i])-int(a[i])); e > 1 {
			n, worst = n+1, max(worst, e)
		}
	}
	return n, worst
}

// A group without /Resources uses those of whoever calls it, and each caller may have its own.
func TestGroupWithoutResources(t *testing.T) {
	caller := func(res string) [2]string {
		return [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Resources << /XObject << /X 8 0 R >> " + res + " >>", "/X Do"}
	}
	at := drawnAt(t, 500, "/XObject << /A 5 0 R /B 6 0 R /C 7 0 R >>", "q /A Do Q q 1 0 0 1 300 0 cm /B Do Q q 1 0 0 1 600 0 cm /C Do Q",
		caller("/ColorSpace << /T /DeviceRGB >> /ExtGState << /G << /ca 1 >> >>"), caller("/ColorSpace << /T /DeviceRGB >> /ExtGState << /G << /ca .5 >> >>"),
		caller("/ColorSpace << /T [/Indexed /DeviceRGB 1 <0000FF00FF00>] >> /ExtGState << /G << /ca 1 >> >>"),
		[2]string{"/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Group << /S /Transparency /I true >>", "/T cs /G gs 1 0 0 scn 0 0 200 200 re f"})
	for i, want := range [][3]int{{255, 0, 0}, {255, 128, 128}, {0, 0, 255}} {
		if v := at(float64(100+300*i), 100); !pareceA(v, want) {
			t.Errorf("caller %d: %v, should be %v", i+1, v, want)
		}
	}
}

// Groups that hold others and repeat so many times that they could not be drawn one by one come from copies: a copy holds what the group
// inherits, and what is drawn with it is what would be drawn without it.
func TestGroupsFromCopies(t *testing.T) {
	defer func(v int) { maxEnSitio = v }(maxEnSitio)
	const res = "/Font << /F1 7 0 R >> /ColorSpace << /CS /DeviceRGB /IX 8 0 R >> " +
		"/Pattern << /A << /PatternType 2 /Shading << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 1000 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >> >> "
	const group = "/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Group << /S /Transparency /I true >> "
	states := []string{"", "30 Tc", "50 Tz", "30 Ts", "1 Tr", "1 0 0 rg", "0 0 1 RG", "20 w", "[20 20] 0 d", "[20 20] 20 d", "[20 20 20 20 5 5] 0 d", "/IX cs 1 scn", "/Pattern cs /A scn", ".5 g"}
	var page strings.Builder
	page.WriteString("/F1 60 Tf 10 w /CS cs ")
	for i, s := range states {
		fmt.Fprintf(&page, "q %s 1 0 0 1 %d %d cm .9 .1 -.1 .9 25 0 cm /X Do Q\n", s, i%4*240, 700-i/4*240)
	}
	draw := func(limit int) ([]byte, int) {
		maxEnSitio = limit
		d, p := docOf(t, res+"/XObject << /X 5 0 R >>", [2]string{"", page.String()}, [2]string{group + "/Resources << /XObject << /N 6 0 R >> >>", "/N Do BT 10 120 Td (H I) Tj ET 20 60 160 40 re f"},
			[2]string{group, "10 30 m 190 30 l S"}, [2]string{"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>"}, [2]string{"[/Indexed /DeviceRGB 1 <00FF000000FF>]"})
		c := NuevasCaches()
		return DibujarPagina(d, p, 1000, 1000, c), len(c.gruposRem)
	}
	want, none := draw(1 << 30)
	got, copies := draw(0)
	if none != 0 || copies != len(states)-1 { // not the one with a pattern
		t.Errorf("%d and %d copies for %d states", none, copies, len(states))
	}
	const n = 10
	for y := 0; y < 1000; y += n {
		for x := 0; x < 1000; x += n {
			for c := range 3 {
				e := 0
				for i := range n * n {
					k := 3*((y+i/n)*1000+x+i%n) + c
					e += int(want[k]) - int(got[k])
				}
				if e = max(e, -e) / (n * n); e > 12 {
					t.Fatalf("around %d,%d the copies are %d levels away", x, y, e)
				}
			}
		}
	}

	// Ten levels of four: 260,000 half transparent squares that fill a square.
	objs := [][2]string{{"", "/H gs /X Do"}}
	for i := range 9 {
		objs = append(objs, [2]string{fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true >> /Resources << /XObject << /X %d 0 R >> >>", 6+i),
			"q .5 0 0 .5 0 0 cm /X Do Q q .5 0 0 .5 500 0 cm /X Do Q q .5 0 0 .5 0 500 cm /X Do Q q .5 0 0 .5 500 500 cm /X Do Q"})
	}
	objs = append(objs, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true >>", "1 0 0 rg 0 0 1000 1000 re f"})
	maxEnSitio = 1 << 16
	d, p := docOf(t, "/ExtGState << /H << /ca .5 >> >> /XObject << /X 5 0 R >>", objs...)
	c := NuevasCaches()
	b := DibujarPagina(d, p, 200, 200, c)
	if len(c.gruposRem) == 0 {
		t.Error("no copies")
	}
	sum := 0
	for i := 0; i < len(b); i += 3 {
		if sum += int(b[i+1]); b[i] != 255 || b[i+1] < 126 || b[i+1] > 160 { // paler where squares meet
			t.Fatalf("pixel %d,%d: %v", i/3%200, i/3/200, b[i:i+3])
		}
	}
	if mean := float64(sum) / float64(len(b)/3); mean > 131 {
		t.Errorf("a mean of %.1f", mean)
	}
}

// Groups of several levels that may blend are drawn at twice the size: a line of width 0 is still one pixel wide.
func TestHairlinesInDoubledGroups(t *testing.T) {
	const blend = "/ExtGState << /D << /BM /Difference >> >> "
	group := func(next int) string {
		s := "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true >> /Resources << " + blend
		if next > 0 {
			s += fmt.Sprintf("/XObject << /X %d 0 R >> ", next)
		}
		return s + ">>"
	}
	const lines = "0 w 100 200.5 m 900 200.5 l 300.5 100 m 300.5 900 l S .5 g 400 400 200.5 200.5 re f"
	draw := func(content string) []byte {
		d, p := docOf(t, "/XObject << /X 5 0 R >>", [2]string{"", content}, [2]string{group(6), "/X Do"}, [2]string{group(7), "/X Do"}, [2]string{group(0), lines})
		return DibujarPagina(d, p, 1000, 1000, NuevasCaches())
	}
	if n, worst := differences(draw(lines), draw("/X Do")); n > 0 {
		t.Errorf("%d values change, up to %d levels", n, worst)
	}
}

// Two groups that call each other: whoever draws one of them cannot wait for the copy of the other, which may be waiting for the first.
func TestGroupsThatCallEachOther(t *testing.T) {
	const n = 4
	names := "/ExtGState << /D << /BM /Difference >> >> /XObject <<"
	for i := range n {
		names += fmt.Sprintf(" /X%d %d 0 R", i, 5+i)
	}
	names += " >>"
	objs := [][2]string{}
	var page strings.Builder
	for i := range n {
		body := "/D gs .2 g 0 0 900 900 re f "
		for j := range n {
			body += fmt.Sprintf("q .5 0 0 .5 %d %d cm /X%d Do Q ", j%2*500, j/2*500, (i+j)%n)
		}
		objs = append(objs, [2]string{"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true >> /Resources << " + names + " >>", body})
	}
	for i := range 100 {
		fmt.Fprintf(&page, "q .1 0 0 .1 %d %d cm /X%d Do Q ", i%10*100, i/10*100, i%n)
	}
	for range 20 {
		d, p := docOf(t, names, append([][2]string{{"", page.String()}}, objs...)...)
		done := make(chan bool)
		go func() {
			DibujarPagina(d, p, 200, 200, NuevasCaches())
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("it does not end")
		}
	}
}
