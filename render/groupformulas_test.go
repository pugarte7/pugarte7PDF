package render

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// part is an element of a group at one point, with the values of 11.4.4: an object or, with parts, a group.
type part struct {
	kind         string
	shape, alpha float64 // of the object
	col          [3]float64
	constant     float64 // ca
	mask         float64 // of the graphics state or of the image
	alphaIsShape bool
	mode         string
	parts        []part
	isolated, ko bool
}

// composite is the group compositing function of 11.4.8, as it is written there.
func composite(c0 [3]float64, a0 float64, parts []part, isolated, ko bool) (c [3]float64, f, a float64) {
	union := func(a, b float64) float64 { return a + b - a*b }
	if isolated {
		a0 = 0
	}
	ci, ai, fg, ag := c0, a0, 0., 0.
	for _, e := range parts {
		cb, ab, agb := ci, ai, ag
		if ko {
			cb, ab, agb = c0, a0, 0
		}
		cs, fj, aj := e.col, e.shape, e.shape*e.alpha
		if e.parts != nil {
			cs, fj, aj = composite(cb, ab, e.parts, e.isolated, e.ko)
		}
		mask := e.mask
		if e.kind == "masked image" || e.kind == "keyed image" {
			mask = 1 // its own mask takes the place of the one in the graphics state (11.6.4.3)
		}
		fs, as := fj, aj*e.constant*mask
		if e.alphaIsShape {
			fs *= e.constant * mask
		}
		b32 := fundir([3]float32{float32(cb[0]), float32(cb[1]), float32(cb[2])}, [3]float32{float32(cs[0]), float32(cs[1]), float32(cs[2])}, nombresFusion[e.mode])
		before, was := ci, ai
		fg, ag = union(fg, fs), (1-fs)*ag+(fs-as)*agb+as
		ai = union(a0, ag)
		for k := range ci {
			if ci[k] = 0; ai > 0 {
				ct := (fs-as)*ab*cb[k] + as*((1-ab)*cs[k]+ab*float64(b32[k]))
				ci[k] = ((1-fs)*was*before[k] + ct) / ai
			}
		}
	}
	c = ci
	if ag > 0 {
		for k := range c {
			c[k] += (ci[k] - c0[k]) * (a0/ag - a0)
		}
	}
	return c, fg, ag
}

// scene writes parts that cover the whole page.
type scene struct {
	objs [][2]string // from number 5 on
}

func (s *scene) add(dic, data string) int {
	s.objs = append(s.objs, [2]string{dic, data})
	return len(s.objs) + 4
}

// write gives the resources and the content that draw the parts.
func (s *scene) write(parts []part) (resources, content string) {
	states, xobjects, patterns, shadings := "", "", "", ""
	var b strings.Builder
	for i, e := range parts {
		gs := fmt.Sprintf("/ca %.4f /AIS %v ", e.constant, e.alphaIsShape)
		if e.mode != "" {
			gs += "/BM /" + e.mode + " "
		}
		if e.mask < 1 && e.kind != "soft image" {
			// Where the mask is 0 its group does not even reach.
			box, group := "0 0 1000 1000", "/Group << /S /Transparency /CS /DeviceGray >>"
			if e.mask == 0 {
				box = "0 0 1 1"
			}
			n := s.add(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [%s] %s", box, group), fmt.Sprintf("%.4f g 0 0 1000 1000 re f", e.mask))
			gs += fmt.Sprintf("/SMask << /S /Luminosity /G %d 0 R >> ", n)
		}
		states += fmt.Sprintf("/G%d << %s>> ", i, gs)
		fmt.Fprintf(&b, "q /G%d gs ", i)
		x := 0
		rgb := fmt.Sprintf("%.4f %.4f %.4f", e.col[0], e.col[1], e.col[2])
		sample := string([]byte{byte(e.col[0]*255 + .5), byte(e.col[1]*255 + .5), byte(e.col[2]*255 + .5)})
		image := func(more, data string) int {
			return s.add("/Type /XObject /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB "+more, data)
		}
		ramp := func() int {
			from := 0
			if e.shape == 0 {
				from = 900
			}
			return s.add(fmt.Sprintf("<< /ShadingType 2 /ColorSpace /DeviceRGB /Coords [%d 0 1000 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [%s] /C1 [%[2]s] /N 1 >> >>", from, rgb), "")
		}
		mesh := func() int {
			d := "\x00\x00\x00\x00\x00" + sample + "\x00\xff\xff\x00\x00" + sample + "\x00\x00\x00\xff\xff" + sample
			side := 3000
			if e.shape == 0 {
				side = 300
			}
			return s.add(fmt.Sprintf("/ShadingType 4 /ColorSpace /DeviceRGB /BitsPerCoordinate 16 /BitsPerComponent 8 /BitsPerFlag 8 /Decode [0 %d 0 %[1]d 0 1 0 1 0 1]", side), d)
		}
		switch e.kind {
		case "group", "form":
			res, inside := s.write(e.parts)
			group := ""
			if e.kind == "group" {
				group = fmt.Sprintf("/Group << /S /Transparency /I %v /K %v >>", e.isolated, e.ko)
			}
			x = s.add(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] %s /Resources << %s >>", group, res), inside)
			fmt.Fprintf(&b, "/X%d Do Q\n", i)
		case "path":
			fmt.Fprintf(&b, "%s rg 0 0 1000 1000 re f Q\n", rgb)
		case "soft image":
			m := s.add("/Type /XObject /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", string([]byte{byte(e.mask*255 + .5)}))
			x = image(fmt.Sprintf("/SMask %d 0 R", m), sample)
		case "masked image":
			m := s.add("/Type /XObject /Subtype /Image /ImageMask true /Width 1 /Height 1 /BitsPerComponent 1", string([]byte{byte((1 - e.shape) * 255)}))
			x = image(fmt.Sprintf("/Mask %d 0 R", m), sample)
		case "keyed image":
			key := sample[0]
			if e.shape == 1 {
				key ^= 1
			}
			x = image(fmt.Sprintf("/Mask [%d %[1]d %d %[2]d %d %[3]d]", key, sample[1], sample[2]), sample)
		case "stencil":
			x = s.add("/Type /XObject /Subtype /Image /ImageMask true /Width 1 /Height 1 /BitsPerComponent 1", string([]byte{byte((1 - e.shape) * 255)}))
			fmt.Fprintf(&b, "%s rg ", rgb)
		case "tiling", "big tiling":
			step := 500
			if e.kind == "big tiling" { // too big for a tile
				step = 300000
			}
			box := fmt.Sprintf("-1 -1 %d %[1]d", step+2)
			if e.shape == 0 {
				box = fmt.Sprintf("%d 0 %d %[2]d", step/2, step/4)
			}
			n := s.add(fmt.Sprintf("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %d %[1]d] /XStep %[1]d /YStep %[1]d /Resources << /ExtGState << /A << /ca %.4f /AIS false >> >> >>", step, e.alpha),
				fmt.Sprintf("/A gs %s rg %s re f", rgb, box))
			patterns += fmt.Sprintf("/P%d %d 0 R ", i, n)
			fmt.Fprintf(&b, "/Pattern cs /P%d scn 0 0 1000 1000 re f Q\n", i)
		case "ramp", "mesh":
			n := 0
			if e.kind == "mesh" {
				n = mesh()
			} else {
				n = ramp()
			}
			patterns += fmt.Sprintf("/P%d << /PatternType 2 /Shading %d 0 R >> ", i, n)
			fmt.Fprintf(&b, "/Pattern cs /P%d scn 0 0 1000 1000 re f Q\n", i)
		case "sh ramp", "sh mesh":
			n := 0
			if e.kind == "sh mesh" {
				n = mesh()
			} else {
				n = ramp()
			}
			shadings += fmt.Sprintf("/S%d %d 0 R ", i, n)
			fmt.Fprintf(&b, "/S%d sh Q\n", i)
		}
		if x > 0 {
			xobjects += fmt.Sprintf("/X%d %d 0 R ", i, x)
		}
		if strings.Contains(e.kind, "image") || e.kind == "stencil" {
			fmt.Fprintf(&b, "1000 0 0 1000 0 0 cm /X%d Do Q\n", i)
		}
	}
	return fmt.Sprintf("/ExtGState << %s>> /XObject << %s>> /Pattern << %s>> /Shading << %s>>", states, xobjects, patterns, shadings), b.String()
}

func randomParts(r *rand.Rand, depth int) []part {
	kinds := []string{"path", "path", "path", "soft image", "masked image", "keyed image", "stencil", "tiling", "big tiling", "ramp", "mesh", "sh ramp", "sh mesh"}
	modes := []string{"", "", "", "Multiply", "Screen", "Difference", "Luminosity", "Darken", "ColorBurn"}
	parts := make([]part, 1+r.Intn(4))
	for i := range parts {
		p := part{shape: 1, alpha: 1, constant: 1, mask: 1, mode: modes[r.Intn(len(modes))], alphaIsShape: r.Intn(3) == 0}
		for k := range p.col {
			p.col[k] = float64(r.Intn(6)) / 5
		}
		if r.Intn(3) == 0 {
			p.constant = []float64{0, .25, .5, .75}[r.Intn(4)]
		}
		if r.Intn(4) == 0 {
			p.mask = []float64{0, .2, .6}[r.Intn(3)]
		}
		if depth > 0 && r.Intn(5) < 2 {
			p.kind, p.parts, p.isolated, p.ko = "group", randomParts(r, depth-1), r.Intn(2) == 0, r.Intn(2) == 0
		} else if p.kind = kinds[r.Intn(len(kinds))]; p.kind != "path" && p.kind != "soft image" && r.Intn(2) == 0 {
			p.shape = 0
		} else if strings.HasSuffix(p.kind, "tiling") && r.Intn(2) == 0 {
			p.alpha = .5
		}
		parts[i] = p
	}
	return parts
}

// simpler gives the scenes that have one thing less.
func simpler(parts []part) (l [][]part) {
	for i, p := range parts {
		with := func(p ...part) { l = append(l, append(append(append([]part{}, parts[:i]...), p...), parts[i+1:]...)) }
		with()
		with(p.parts...)
		for _, change := range []func(*part){
			func(p *part) { p.constant = 1 }, func(p *part) { p.mask = 1 }, func(p *part) { p.mode = "" }, func(p *part) { p.alphaIsShape = false },
			func(p *part) { p.isolated = true }, func(p *part) { p.ko = false }, func(p *part) { p.alpha = 1 },
		} {
			q := p
			if change(&q); !reflect.DeepEqual(p, q) {
				with(q)
			}
		}
		for _, inside := range simpler(p.parts) {
			if q := p; len(inside) > 0 {
				q.parts = inside
				with(q)
			}
		}
	}
	return l
}

// Groups inside groups, isolated or not, knockout or not, with everything that has shape or opacity: what is drawn is what the formulas give.
func TestGroupFormulas(t *testing.T) {
	defer func(v int) { minPixCopias = v }(minPixCopias)
	minPixCopias = 0 // the pages of 64 pixels, by bands
	draw := func(parts []part, side int, ko bool) (got, want [3]int) {
		c, _, a := composite([3]float64{}, 0, parts, true, ko)
		for k := range want {
			want[k] = int(255*(1-a+a*c[k]) + .5)
		}
		s := &scene{}
		res, content := s.write(parts)
		if ko {
			res += " >> /Group << /S /Transparency /K true"
		}
		return drawnAt(t, side, res, content, s.objs...)(500, 500), want
	}
	failed := map[string]int{}
	for seed := range 1000 {
		r := rand.New(rand.NewSource(int64(seed)))
		parts, ko, side := randomParts(r, 3), r.Intn(4) == 0, []int{8, 8, 8, 64}[seed%4]
		got, want := draw(parts, side, ko)
		if pareceA(got, want) {
			continue
		}
		for again := true; again; {
			again = false
			for _, q := range simpler(parts) {
				if g, w := draw(q, side, ko); !pareceA(g, w) {
					parts, got, want, again = q, g, w, true
					break
				}
			}
		}
		failed[fmt.Sprintf("%d pixels, knockout page %v, %+v: %v, should be %v", side, ko, parts, got, want)]++
	}
	for s, n := range failed {
		t.Errorf("%d times: %s", n, s)
	}
}

// What a stroke with a pattern leaves unpainted shows the fill of the same object, however transparent both are (11.7.4.4).
func TestPatternedStrokeOverFill(t *testing.T) {
	const gaps = "/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 200 200] /XStep 200 /YStep 200 /Resources << /ExtGState << /C << /ca .5 >> >> >>"
	const res = "/ExtGState << /G << /ca .5 /CA .5 >> /A << /CA .5 /AIS true >> >> /Pattern << /P 5 0 R >> /Font << /F << /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >> >>"
	cell := [2]string{gaps, "1 0 0 rg 0 0 100 200 re f"}
	const start = "/Pattern CS /P SCN 0 0 1 rg "
	for _, c := range []struct {
		name, content string
		x, y          float64
		want          [3]int
	}{
		{"fill", "/G gs 300 w 200 200 600 600 re B", 500, 500, [3]int{128, 128, 255}},
		{"stroke", "/G gs 300 w 200 200 600 600 re B", 250, 250, [3]int{255, 128, 128}},
		{"gap of the stroke over the fill", "/G gs 300 w 200 200 600 600 re B", 330, 250, [3]int{128, 128, 255}},
		{"gap of the stroke outside", "/G gs 300 w 200 200 600 600 re B", 130, 250, [3]int{255, 255, 255}},
		{"alpha that is shape", "/A gs 300 w 200 200 600 600 re B", 250, 250, [3]int{128, 0, 128}},
		{"letter", "/G gs 100 w BT 2 Tr /F 1500 Tf 100 -100 Td (I) Tj ET", 385, 500, [3]int{128, 128, 255}},
	} {
		if v := drawnAt(t, 200, res, start+c.content, cell)(c.x, c.y); !pareceA(v, c.want) {
			t.Errorf("%s: %v, should be %v", c.name, v, c.want)
		}
	}
}

// A knockout page is one too when it is drawn point by point, for its many groups inside groups that blend.
func TestKnockoutPageByPoints(t *testing.T) {
	const group = "/Type /XObject /Subtype /Form /BBox [0 0 1000 1000] /Group << /S /Transparency /I true >> /Resources << /ExtGState << /D << /BM /Difference >> >> "
	objs := [][2]string{{"", "/H gs 1 0 0 rg 0 0 600 600 re f 0 0 1 rg 400 400 600 600 re f q .1 0 0 .1 900 0 cm /X Do Q"}}
	for i := range 5 {
		s := ""
		for j := range 4 {
			s += fmt.Sprintf("q .5 0 0 .5 %d %d cm /X Do Q ", j%2*500, j/2*500)
		}
		objs = append(objs, [2]string{group + fmt.Sprintf("/XObject << /X %d 0 R >> >>", 6+i), s})
	}
	objs = append(objs, [2]string{group + ">>", "/D gs .5 g 0 0 900 900 re f"})
	d, p := docOf(t, "/ExtGState << /H << /ca .5 >> >> /XObject << /X 5 0 R >> >> /Group << /S /Transparency /K true", objs...)
	c := NuevasCaches()
	b := DibujarPagina(d, p, 100, 100, c)
	byPoints := len(c.copias) > 0
	if i := 3 * (50*100 + 50); !byPoints || !pareceA([3]int{int(b[i]), int(b[i+1]), int(b[i+2])}, [3]int{128, 128, 255}) {
		t.Errorf("by points %v, where the squares overlap %v", byPoints, b[i:i+3])
	}
}
