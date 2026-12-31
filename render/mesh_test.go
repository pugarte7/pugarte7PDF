package render

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"pugarte7pdf/pdf"
)

// bitWriter builds the data of a mesh.
type bitWriter struct {
	b []byte
	n int
}

func (w *bitWriter) put(v uint64, bits int) {
	for k := bits - 1; k >= 0; k-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		w.b[w.n/8] |= byte(v>>k&1) << (7 - w.n%8)
		w.n++
	}
}

func (w *bitWriter) pad() { w.n = (w.n + 7) &^ 7 }

// outline gives the 12 points of a straight Coons patch, side x side, and the four inner ones of a tensor patch.
func outline(x, y, side float64) [][2]float64 {
	var p [][2]float64
	for _, q := range [16][2]float64{{0, 0}, {0, 1}, {0, 2}, {0, 3}, {1, 3}, {2, 3}, {3, 3}, {3, 2}, {3, 1}, {3, 0}, {2, 0}, {1, 0}, {1, 1}, {1, 2}, {2, 2}, {2, 1}} {
		p = append(p, [2]float64{x + q[0]*side/3, y + q[1]*side/3})
	}
	return p
}

func TestMeshData(t *testing.T) {
	const coord, comp = 12, 4 // 24 bits for a point and 12 for a colour: nothing ends at an octet
	red, green := []uint64{15, 0, 0}, []uint64{0, 15, 0}
	// Ten units are 1000 steps, so that no point is rounded.
	const decode = "/Decode [0 40.95 0 40.95 0 1 0 1 0 1]"
	point := func(w *bitWriter, x, y float64) { w.put(uint64(x*100+.5), coord); w.put(uint64(y*100+.5), coord) }
	colour := func(w *bitWriter, c []uint64) {
		for _, v := range c {
			w.put(v, comp)
		}
	}
	stream := func(kind int, extra string, w *bitWriter) string {
		return fmt.Sprintf("<< /ShadingType %d /BitsPerCoordinate %d /BitsPerComponent %d %s /Length %d >>\nstream\n%s\nendstream", kind, coord, comp, extra, len(w.b), w.b)
	}
	lattice := func(pad bool) string {
		var w bitWriter
		for y := range 3 {
			for x := range 3 {
				point(&w, float64(x)*20, float64(y)*20)
				if colour(&w, red); pad {
					w.pad()
				}
			}
		}
		return stream(5, "/ColorSpace /DeviceRGB /VerticesPerRow 3 "+decode, &w)
	}
	patches := func(kind int, pad bool) string {
		var w bitWriter
		for k := range 16 {
			w.put(0, 2)
			for _, p := range outline(float64(k%4)*10, float64(k/4)*10, 10)[:12+4*(kind-6)] {
				point(&w, p[0], p[1])
			}
			for range 4 {
				colour(&w, red)
			}
			if pad {
				w.pad()
			}
		}
		return stream(kind, "/BitsPerFlag 2 /ColorSpace /DeviceRGB "+decode, &w)
	}
	// Two triangles, or two patches, the second one on an edge of the first: the high bits of its flag mean nothing. With
	// components of one bit, the patches end at the same octet whether they are padded or not.
	flags := func(kind, comp int) string {
		var w bitWriter
		colour := func(w *bitWriter, c []uint64) {
			for _, v := range c {
				w.put(v>>(4-comp), comp)
			}
		}
		if kind == 4 {
			for _, v := range [][3]float64{{0xFC, 0, 0}, {0xF8, 40, 0}, {4, 0, 40}, {0xFD, 40, 40}} {
				w.put(uint64(v[0]), 8)
				point(&w, v[1], v[2])
				colour(&w, red)
				w.pad()
			}
		} else {
			w.put(0xFC, 8)
			for _, p := range outline(0, 0, 20)[:12] {
				point(&w, p[0], p[1])
			}
			for range 4 {
				colour(&w, green)
			}
			w.put(0xFE, 8) // shares the edge from (20, 20) to (20, 0)
			for _, p := range [][2]float64{{26.67, 0}, {33.33, 0}, {40, 0}, {40, 6}, {40, 13}, {40, 20}, {33.33, 20}, {26.67, 20}} {
				point(&w, p[0], p[1])
			}
			colour(&w, red)
			colour(&w, red)
		}
		return strings.Replace(stream(kind, "/BitsPerFlag 8 /ColorSpace /DeviceRGB "+decode, &w), "Component 4", fmt.Sprint("Component ", comp), 1)
	}
	// From palette entry 0 on the left, red, to entry 15 on the right, blue. The ones between are green.
	palette := func() string {
		var w bitWriter
		for _, v := range [][3]float64{{0, 0, 0}, {40, 0, 15}, {0, 40, 0}, {40, 40, 15}} {
			point(&w, v[0], v[1])
			w.put(uint64(v[2]), comp)
			w.pad()
		}
		return stream(5, "/VerticesPerRow 2 /ColorSpace [/Indexed /DeviceRGB 15 <FF0000"+strings.Repeat("00FF00", 14)+"0000FF>] /Decode [0 40.95 0 40.95 0 15]", &w)
	}
	names := func(n int) string { return "[" + strings.Repeat("/A ", n) + "]" }
	const tint = "<< /FunctionType 4 /Domain [%s] /Range [0 1 0 1 0 1] /Length %d >>\nstream\n%s\nendstream"
	inks := func(n int, function bool) string {
		var w bitWriter
		values := make([]uint64, n)
		values[n-1] = 15
		if function {
			values = values[:1]
		}
		for _, v := range [][2]float64{{0, 0}, {40, 0}, {0, 40}, {40, 40}} {
			point(&w, v[0], v[1])
			colour(&w, values)
			w.pad()
		}
		extra := ""
		if function {
			extra = "/Function << /FunctionType 2 /Domain [0 1] /N 1 /C0 [" + strings.Repeat("0 ", n-1) + "1] /C1 [" + strings.Repeat("1 ", n) + "] >>"
		}
		return stream(5, fmt.Sprintf("/VerticesPerRow 2 %s /ColorSpace [/DeviceN %s /DeviceRGB 8 0 R] /Decode [0 40.95 0 40.95 %s]", extra, names(n), strings.Repeat("0 1 ", len(values))), &w)
	}
	// The last ink gives the red; the others, green.
	last := func(n int) string {
		c := "{ " + fmt.Sprintf("%d 1 roll ", n) + strings.Repeat("pop ", n-2) + "0 }"
		return fmt.Sprintf(tint, strings.Repeat("0 1 ", n), len(c), c)
	}
	many := "<< /ShadingType 1 /ColorSpace [/DeviceN " + names(20) + " /DeviceRGB 8 0 R] /Domain [0 40 0 40] /Function 9 0 R >>"
	manyF := func() string {
		c := "{ pop pop 0 " + strings.Repeat("0 ", 18) + "1 }"
		return fmt.Sprintf("<< /FunctionType 4 /Domain [0 40 0 40] /Range [%s] /Length %d >>\nstream\n%s\nendstream", strings.Repeat("0 1 ", 20), len(c), c)
	}()
	for _, c := range []struct {
		name string
		x, y int
		want [3]int
		objs []string
	}{
		{"lattice, whole octets", 30, 30, [3]int{255, 0, 0}, []string{lattice(true)}},
		{"lattice, without them", 30, 30, [3]int{255, 0, 0}, []string{lattice(false)}},
		{"Coons, whole octets", 34, 36, [3]int{255, 0, 0}, []string{patches(6, true)}},
		{"Coons, without them", 34, 36, [3]int{255, 0, 0}, []string{patches(6, false)}},
		{"tensor, whole octets", 34, 36, [3]int{255, 0, 0}, []string{patches(7, true)}},
		{"tensor, without them", 34, 36, [3]int{255, 0, 0}, []string{patches(7, false)}},
		{"high bits of the flag, triangles", 30, 30, [3]int{255, 0, 0}, []string{flags(4, comp)}},
		{"high bits of the flag, patches", 22, 17, [3]int{32, 223, 0}, []string{flags(6, comp)}},
		{"Coons, without whole octets but as if with them", 22, 17, [3]int{32, 223, 0}, []string{flags(6, 1)}},
		{"palette", 20, 20, [3]int{124, 0, 131}, []string{palette()}},
		{"9 inks", 20, 20, [3]int{255, 0, 0}, []string{inks(9, false), last(9)}},
		{"32 inks", 20, 20, [3]int{255, 0, 0}, []string{inks(32, false), last(32)}},
		{"9 inks from a function", 20, 20, [3]int{255, 0, 0}, []string{inks(9, true), last(9)}},
		{"20 inks from a function of the place", 20, 20, [3]int{255, 0, 0}, []string{many, last(20), manyF}},
	} {
		if v := puntoDe(t, c.x, c.y, "/Shading << /S 7 0 R >>", "/S sh", c.objs...); !pareceA(v, c.want) {
			t.Errorf("%s: %v instead of %v", c.name, v, c.want)
		}
	}
}

// Two contents draw the same mesh in the same place, and only the resources of the first one replace DeviceGray.
func TestMeshDefaultSpaces(t *testing.T) {
	var w bitWriter
	for _, p := range [3][2]uint64{{0, 0}, {0, 255}, {255, 0}} {
		w.put(0, 8)
		w.put(p[0], 8)
		w.put(p[1], 8)
		w.put(0, 8)
	}
	const box = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Resources << /Shading << /S 7 0 R >> "
	const red = "[/Separation /X /DeviceRGB << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >>]"
	for _, c := range []struct {
		order string
		want  [3]byte
	}{{"/A Do", [3]byte{255, 0, 0}}, {"/A Do /B Do", [3]byte{}}, {"/B Do /A Do", [3]byte{255, 0, 0}}} {
		d, p := docOf(t, "/XObject << /A 5 0 R /B 6 0 R >>",
			[2]string{"", c.order},
			[2]string{box + "/ColorSpace << /DefaultGray " + red + " >> >>", "/S sh"},
			[2]string{box + ">>", "/S sh"},
			[2]string{"/ShadingType 4 /ColorSpace /DeviceGray /BitsPerCoordinate 8 /BitsPerComponent 8 /BitsPerFlag 8 /Decode [0 1000 0 1000 0 1]", string(w.b)})
		b := DibujarPagina(d, p, 100, 100, NuevasCaches())
		if i := 3 * (80*100 + 20); [3]byte(b[i:i+3]) != c.want {
			t.Errorf("%s: %v, want %v", c.order, b[i:i+3], c.want)
		}
	}
}

// Patches read by several threads, in batches, are the ones that reading them in a row gives.
func TestSharedPatchEdges(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for kind := 6; kind <= 7; kind++ {
		npts := 12 + 4*(kind-6)
		var w bitWriter
		var want []parche
		n := maxLoteParches + 3000
		for k := range n {
			f := uint64(r.Intn(4))
			if k == 0 {
				f = 0
			}
			if k > n/2 {
				f = uint64(1 + 2*(k%2)) // a fan: all of them share a corner
			}
			w.put(f, 8)
			q := parche{col: make([]float64, 4)}
			ini, ncol := 0, 0
			if f != 0 {
				prev := &want[k-1]
				for i, j := range [4][4]int{1: {3, 4, 5, 6}, 2: {6, 7, 8, 9}, 3: {9, 10, 11, 0}}[f] {
					q.p[i] = prev.p[j]
				}
				for i, j := range [4][2]int{1: {1, 2}, 2: {2, 3}, 3: {3, 0}}[f] {
					q.col[i] = prev.col[j]
				}
				ini, ncol = 4, 2
			}
			for i := ini; i < npts; i++ {
				x, y := uint64(r.Intn(1<<16)), uint64(r.Intn(1<<16))
				w.put(x, 16)
				w.put(y, 16)
				q.p[i] = vertice2{float64(x), float64(y)}
			}
			for i := ncol; i < 4; i++ {
				v := uint64(r.Intn(256))
				w.put(v, 8)
				q.col[i] = float64(v)
			}
			want = append(want, q)
		}
		if kind == 6 {
			for k := range want {
				interiores(&want[k].p)
			}
		}
		sh := &Sombreado{Tipo: kind, Esp: esGray{}, Dict: pdf.Dict{"BitsPerFlag": 8, "BitsPerCoordinate": 16, "BitsPerComponent": 8, "Decode": pdf.Array{0, 65535, 0, 65535, 0, 255}}}
		l, _ := nuevoLectorMalla(nil, sh, w.b, Identidad)
		if l == nil {
			t.Fatal("no reader")
		}
		k := 0
		ult := parche{col: make([]float64, 4)}
		var sites []sitioParche
		check := func() {
			for i := range sites {
				q := parche{col: make([]float64, 4)}
				l.parche(sites, i, npts, &ult, &q)
				if q.p != want[k].p || !slices.Equal(q.col, want[k].col) {
					t.Fatalf("type %d, patch %d (%d of its batch) is not the one expected", kind, k, i)
				}
				if k++; i == len(sites)-1 {
					ult = q
				}
			}
			sites = sites[:0]
		}
		for pos := 0; pos < len(w.b); {
			s, points, colours := sitioParche{pos: 8*pos + 8, borde: w.b[pos]}, npts, 4
			if s.borde != 0 {
				points, colours = npts-4, 2
			}
			if sites = append(sites, s); len(sites) == maxLoteParches {
				check()
			}
			pos += 1 + 4*points + colours
		}
		if check(); k != n {
			t.Errorf("type %d: %d patches of %d", kind, k, n)
		}
	}
}

// A mesh keeps a canvas as big as itself, not as the clip it is drawn in, and it is the same drawing.
func TestSmallMeshCanvas(t *testing.T) {
	var w bitWriter
	for _, v := range [][2]uint64{{10, 10}, {60, 10}, {10, 70}} {
		w.put(0, 8)
		w.put(v[0], 8)
		w.put(v[1], 8)
		w.put(255, 8)
	}
	st := &pdf.Stream{Dict: pdf.Dict{}, Raw: w.b}
	dic := pdf.Dict{"BitsPerFlag": 8, "BitsPerCoordinate": 8, "BitsPerComponent": 8, "Decode": pdf.Array{0, 255, 0, 255, 0, 1}}
	d := pdfAnotaciones(t, "")
	it := &Interprete{doc: d, c: NuevasCaches()}
	for _, lim := range []IRect{{0, 0, 1000, 1000}, {20, 15, 30, 40}, {200, 200, 300, 300}} {
		l := it.mallaEnLienzoSin(&Sombreado{Tipo: 4, Esp: esGray{}, Dict: dic, St: st}, Identidad, lim)
		if lim.X0 == 200 {
			if l != nil {
				t.Errorf("nothing falls in %v and there is a canvas %v", lim, l.R)
			}
			continue
		}
		if want := (IRect{10, 10, 60, 70}).Interseca(lim); l == nil || l.R != want {
			t.Fatalf("in %v the canvas is %v and should be %v", lim, l.R, want)
		}
		if p := l.P[4*((20-l.R.Y0)*l.R.W()+25-l.R.X0):]; p[3] != 1 || p[0] != 1 {
			t.Errorf("in %v nothing is painted at (25, 20)", lim)
		}
	}
}

// countedGray counts how many colours it is asked for.
type countedGray struct {
	esGray
	n *atomic.Int64
}

func (e countedGray) RGB(c []float64) (float32, float32, float32) {
	e.n.Add(1)
	return e.esGray.RGB(c)
}

// Of the pieces of a mesh that lie one over another the last one is seen, and the colours of what is under it are not worked out.
func TestHiddenTriangles(t *testing.T) {
	const side, row = 100, 80
	type corner struct{ x, y, c float64 }
	r := rand.New(rand.NewSource(3))
	for _, c := range []struct {
		name    string
		kind, n int
		size    int // of the pieces, out of 65535
		batches int // that the pieces are painted in
	}{
		{"triangles", 4, 300, 65535, 1},
		{"small triangles", 4, 40000, 5000, 3},
		{"lattice", 5, 10, 65535, 1},
		{"patches", 6, 60, 65535, 1},
	} {
		var w bitWriter
		cx, cy := 32768, 32768
		point := func() (v corner) {
			x := min(65535, max(0, cx+r.Intn(c.size+1)-c.size/2))
			y := min(65535, max(0, cy+r.Intn(c.size+1)-c.size/2))
			w.put(uint64(x), 16)
			w.put(uint64(y), 16)
			return corner{x: float64(x) / 65535 * side, y: float64(y) / 65535 * side}
		}
		colour := func() float64 {
			v := 1 + r.Intn(255)
			w.put(uint64(v), 8)
			return float64(v) / 255
		}
		vertex := func(flag int) corner {
			if c.kind == 4 {
				w.put(uint64(flag), 8)
			}
			v := point()
			v.c = colour()
			return v
		}
		var tris [][3]corner
		switch c.kind {
		case 4:
			var p, q, s corner
			for k := range c.n {
				f := r.Intn(4)
				if k == 0 {
					f = 0
				}
				switch f {
				case 0:
					cx, cy = r.Intn(65536), r.Intn(65536)
					p, q, s = vertex(0), vertex(r.Intn(4)), vertex(r.Intn(4))
				case 1:
					p, q, s = q, s, vertex(1)
				case 2:
					q, s = s, vertex(2)
				case 3: // there is no such flag
					vertex(3)
					continue
				}
				tris = append(tris, [3]corner{p, q, s})
			}
		case 5:
			var above []corner
			for range c.n {
				var here []corner
				for range row {
					here = append(here, vertex(0))
				}
				for i := 0; i+1 < len(above); i++ {
					tris = append(tris, [3]corner{above[i], above[i+1], here[i]}, [3]corner{above[i+1], here[i+1], here[i]})
				}
				above = here
			}
		case 6:
			for range c.n {
				w.put(0, 8)
				for range 12 {
					point()
				}
				for range 4 {
					colour()
				}
			}
		}
		var want [side * side]float64
		for _, v := range tris {
			p, q, s := v[0], v[1], v[2]
			den := (q.y-s.y)*(p.x-s.x) + (s.x-q.x)*(p.y-s.y)
			for y := int(min(p.y, q.y, s.y)); y < side && y <= int(max(p.y, q.y, s.y)); y++ {
				for x := int(min(p.x, q.x, s.x)); x < side && x <= int(max(p.x, q.x, s.x)); x++ {
					px, py := float64(x)+.5-s.x, float64(y)+.5-s.y
					w0, w1 := ((q.y-s.y)*px+(s.x-q.x)*py)/den, ((s.y-p.y)*px+(p.x-s.x)*py)/den
					if w2 := 1 - w0 - w1; min(w0, w1, w2) >= -1e-9 {
						want[y*side+x] = w0*p.c + w1*q.c + w2*s.c
					}
				}
			}
		}
		n := new(atomic.Int64)
		sh := &Sombreado{Tipo: c.kind, Esp: countedGray{n: n}, St: &pdf.Stream{Dict: pdf.Dict{}, Raw: w.b}, Dict: pdf.Dict{"BitsPerFlag": 8,
			"BitsPerCoordinate": 16, "BitsPerComponent": 8, "VerticesPerRow": row, "Decode": pdf.Array{0, side, 0, side, 0, 1}}}
		l := (&Interprete{doc: pdfAnotaciones(t, ""), c: NuevasCaches()}).mallaEnLienzoSin(sh, Identidad, IRect{0, 0, side, side})
		if l == nil || l.R != (IRect{0, 0, side, side}) {
			t.Fatalf("%s: it is not drawn in the whole page", c.name)
		}
		for i := 0; i < len(want) && tris != nil; i++ {
			if d := float64(l.P[4*i]) - want[i]; d*d > 1e-10 || l.P[4*i+3] != float32(math.Ceil(want[i])) {
				t.Fatalf("%s: %v at (%d, %d) instead of %v", c.name, l.P[4*i:4*i+4], i%side, i/side, want[i])
			}
		}
		if got := n.Load(); got > int64(c.batches*len(want)) {
			t.Errorf("%s: %d colours worked out for %d pixels", c.name, got, len(want))
		}
	}
}
