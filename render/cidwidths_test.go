package render

import (
	"math"
	"math/rand"
	"testing"

	"pugarte7pdf/pdf"
)

// cidFont is a font that is not embedded, with that /W and /W2.
func cidFont(d *pdf.Doc, encoding string, w, w2 pdf.Array) *Tipo {
	return leerFuente(d, pdf.Dict{"Subtype": pdf.Name("Type0"), "Encoding": pdf.Name(encoding),
		"DescendantFonts": pdf.Array{pdf.Dict{"Subtype": pdf.Name("CIDFontType2"), "DW": 300, "W": w, "W2": w2}}})
}

// A few bytes give a width to every CID, and many fonts can do it, or share a long list of them.
func TestManyFontWidths(t *testing.T) {
	d := &pdf.Doc{}
	var long, long2 pdf.Array
	for i := range maxCID + 1 {
		long = append(long, 400+i%7)
		long2 = append(long2, -1000, i%5, 800)
	}
	shared, shared2 := pdf.Array{0, long}, pdf.Array{0, long2}
	cidFont(d, "Identity-V", nil, nil)
	for _, c := range []struct {
		name  string
		lists func() (w, w2 pdf.Array)
	}{
		{"ranges", func() (w, w2 pdf.Array) { return pdf.Array{0, maxCID, 500}, pdf.Array{0, maxCID, -900, 250, 800} }},
		{"shared", func() (w, w2 pdf.Array) { return shared, shared2 }},
	} {
		if mb := asked(func() {
			for range 40 {
				w, w2 := c.lists()
				cidFont(d, "Identity-V", w, w2)
			}
		}); mb > 100 {
			t.Errorf("%s: 40 fonts ask for %d MB", c.name, mb)
		}
	}
}

// For each CID counts the last thing said of it, and what is out of 0 to 65535 is nothing.
func TestCIDMetrics(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for n := range 300 {
		var w, w2 pdf.Array
		width, vertical := map[int]float64{}, map[int][3]float64{}
		for range r.Intn(12) {
			first := r.Intn(60) - 5
			if r.Intn(10) == 0 {
				first += maxCID - 20
			}
			if r.Intn(2) == 0 {
				last, v := first+r.Intn(20)-2, r.Intn(3)
				w = append(w, first, last, 100*v)
				w2 = append(w2, first, last, v, v+1, v+2)
				for cid := first; cid <= last; cid++ {
					width[cid], vertical[cid] = float64(100*v), [3]float64{float64(v), float64(v + 1), float64(v + 2)}
				}
				continue
			}
			var l, l2 pdf.Array
			for k := range r.Intn(9) {
				v := r.Intn(3)
				l, l2 = append(l, 100*v), append(l2, v, v+1, v+2)
				width[first+k], vertical[first+k] = float64(100*v), [3]float64{float64(v), float64(v + 1), float64(v + 2)}
			}
			w, w2 = append(w, first, l), append(w2, first, l2)
		}
		f := cidFont(&pdf.Doc{}, "Identity-V", w, w2)
		check := func(cid int) {
			want, ok := width[cid]
			if !ok {
				want = 300
			}
			if got := f.ancho(cid); got != want {
				t.Fatalf("case %d, %v: width of %d: %v, want %v", n, w, cid, got, want)
			}
			v, ok := vertical[cid]
			if !ok {
				v = [3]float64{-1000, want / 2, 880}
			}
			if a, b, c := f.vertical(cid); [3]float64{a, b, c} != v {
				t.Fatalf("case %d, %v: vertical of %d: %v, want %v", n, w2, cid, [3]float64{a, b, c}, v)
			}
		}
		for i := range 90 {
			check(i)
			check(maxCID - i)
		}
	}
}

// The letters of a font that takes the place of another are drawn as wide as /W says.
func TestSubstituteWidths(t *testing.T) {
	f := cidFont(&pdf.Doc{}, "Identity-H", pdf.Array{65, pdf.Array{400}, 66, 66, 800, 97, pdf.Array{400}}, nil)
	g := cidFont(&pdf.Doc{}, "Identity-H", pdf.Array{65, pdf.Array{800}, 66, 66, 400, 97, pdf.Array{400}}, nil)
	wide := func(f *Tipo, code int) float64 {
		b := f.glifoDe(code).caja
		return b.X1 - b.X0
	}
	for _, c := range []struct {
		code int
		want float64
	}{{65, 2}, {66, 0.5}, {97, 1}} {
		if got := wide(g, c.code) / wide(f, c.code); math.Abs(got-c.want) > 0.01 {
			t.Errorf("glyph of %d: %.3f times as wide, want %v", c.code, got, c.want)
		}
	}
}
