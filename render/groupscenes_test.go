package render

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Like TestGroupFormulas, with things in their place: groups with their boxes and matrices, clips, masks that are drawings, forms used twice,
// states that are inherited. What is expected at a point comes from running the scene for that point alone, with the formulas of 11.4.8.

type point [2]float64

// figure is a region of user space: a rectangle (x, y, width, height), an ellipse (centre and radii), a triangle or the frame that a stroke of
// width w leaves around a rectangle.
type figure struct {
	kind string
	v    [6]float64
	w    float64
}

func (f figure) has(x, y float64) bool {
	v := f.v
	rect := func(d float64) bool { return x >= v[0]-d && x < v[0]+v[2]+d && y >= v[1]-d && y < v[1]+v[3]+d }
	switch f.kind {
	case "rect":
		return rect(0)
	case "frame":
		return rect(f.w/2) && !rect(-f.w/2)
	case "ellipse":
		a, b := (x-v[0])/v[2], (y-v[1])/v[3]
		return a*a+b*b <= 1
	}
	s := func(a, b, c, d float64) bool { return (c-a)*(y-b)-(d-b)*(x-a) >= 0 }
	p, q, r := s(v[0], v[1], v[2], v[3]), s(v[2], v[3], v[4], v[5]), s(v[4], v[5], v[0], v[1])
	return p == q && q == r
}

func (f figure) path() string {
	v := f.v
	switch f.kind {
	case "rect", "frame":
		return fmt.Sprintf("%g %g %g %g re", v[0], v[1], v[2], v[3])
	case "ellipse":
		const q = .5522847
		s := fmt.Sprintf("%g %g m", v[0]+v[2], v[1])
		for _, a := range [][4]float64{{1, 0, 0, 1}, {0, 1, -1, 0}, {-1, 0, 0, -1}, {0, -1, 1, 0}} {
			at := func(x, y float64) string { return fmt.Sprintf(" %.3f %.3f", v[0]+v[2]*x, v[1]+v[3]*y) }
			s += at(a[0]+q*a[2], a[1]+q*a[3]) + at(a[2]+q*a[0], a[3]+q*a[1]) + at(a[2], a[3]) + " c"
		}
		return s + " h"
	}
	return fmt.Sprintf("%g %g m %g %g l %g %g l h", v[0], v[1], v[2], v[3], v[4], v[5])
}

// sceneStep is an operator of a content with what it uses.
type sceneStep struct {
	op      string
	m       Matriz
	col     [3]float64
	fig     figure
	state   *sceneState
	form    *sceneForm
	image   *sceneImage
	pattern *scenePattern
	glyph   *sceneGlyph
}

type sceneForm struct {
	m        Matriz
	box      [4]float64
	group    bool
	isolated bool
	ko       bool
	steps    []sceneStep
}

// sceneState is an ExtGState: what is nil or empty is not in it.
type sceneState struct {
	ca, CA      *float64
	mode        string
	ais         *bool
	mask        *sceneMask
	withoutMask bool
}

type sceneMask struct {
	alpha bool
	form  *sceneForm
	bc    *[3]float64
	tr    int
}

var sceneTransfers = []struct {
	code string
	f    func(v float64) float64
}{
	{"", func(v float64) float64 { return v }},
	{"{1 exch sub}", func(v float64) float64 { return 1 - v }},
	{"{2 mul}", func(v float64) float64 { return 2 * v }},
	{"{.25 add}", func(v float64) float64 { return v + .25 }},
	{"{.5 mul .1 sub}", func(v float64) float64 { return v*.5 - .1 }},
}

// sceneImage has two halves: what is seen of the right one depends on its kind.
type sceneImage struct {
	kind string // plain, stencil, smask, mask
	fig  figure
	col  [3]float64
	soft [2]float64
}

// scenePattern is an axial shading of one colour without /Extend, or a tiling of cells with those steps.
type scenePattern struct {
	m         Matriz
	from, to  float64
	col       [3]float64
	side      float64
	uncolored bool
	steps     []sceneStep
}

type sceneGlyph struct {
	m     Matriz
	steps []sceneStep // nil: a square of the colour of the text
}

// ---------------------------------------------------------------- what is expected

// eye looks at a point of the page. Near an edge there is nothing to compare.
type eye struct {
	x, y, r float64
	edge    bool
}

func (e *eye) in(m Matriz, has func(x, y float64) bool) float64 {
	inv, ok := m.Inversa()
	if !ok {
		e.edge = true
		return 0
	}
	n := 0
	for i := range 25 {
		x, y := inv.Aplicar(e.x+float64(i%5-2)*e.r/2, e.y+float64(i/5-2)*e.r/2)
		if has(x, y) {
			n++
		}
	}
	if n != 0 && n != 25 {
		e.edge = true
	}
	return float64(n / 25)
}

type layer struct {
	c0, c     [3]float64
	a0, a     float64
	fg, ag    float64
	ko        bool
	untouched bool
}

func newLayer(c0 [3]float64, a0 float64, isolated, ko bool) *layer {
	if isolated {
		c0, a0 = [3]float64{}, 0
	}
	return &layer{c0: c0, c: c0, a0: a0, a: a0, ko: ko}
}

func (l *layer) backdrop() ([3]float64, float64) {
	if l.ko {
		return l.c0, l.a0
	}
	return l.c, l.a
}

// add composites an element with that colour, shape and alpha.
func (l *layer) add(cs [3]float64, fs, as float64, mode string) {
	cb, ab := l.backdrop()
	agb := l.ag
	if l.ko {
		agb = 0
	}
	f32 := func(c [3]float64) [3]float32 { return [3]float32{float32(c[0]), float32(c[1]), float32(c[2])} }
	b := fundir(f32(cb), f32(cs), nombresFusion[mode])
	was := l.a
	l.fg += fs - l.fg*fs
	l.ag = (1-fs)*l.ag + (fs-as)*agb + as
	l.a = l.a0 + l.ag - l.a0*l.ag
	for k := range cs {
		v := (1-fs)*was*l.c[k] + (fs-as)*ab*cb[k] + as*((1-ab)*cs[k]+ab*float64(b[k]))
		if l.c[k] = 0; l.a > 0 {
			l.c[k] = v / l.a
		}
	}
}

func (l *layer) result() (c [3]float64, f, a float64) {
	c = l.c
	if l.ag > 0 {
		for k := range c {
			c[k] = recortar(c[k]+(c[k]-l.c0[k])*(l.a0/l.ag-l.a0), 0, 1)
		}
	}
	return c, l.fg, l.ag
}

type sceneGS struct {
	ctm        Matriz
	clip, mask float64
	ca, CA     float64
	mode       string
	ais        bool
	fill, line paintOf
}

// paintOf is a colour, or a pattern and the state with which the content where it was set began.
type paintOf struct {
	col   [3]float64
	pat   *scenePattern
	start *sceneGS
}

func (e *eye) paint(l *layer, gs *sceneGS, c [3]float64, f, a, constant, mask float64) {
	f, a, k := f*gs.clip, a*gs.clip, constant*mask
	if gs.ais {
		f *= k
	}
	l.add(c, f, a*k, gs.mode)
}

// source gives the colour, the shape and the alpha of what is painted with p on a shape.
func (e *eye) source(p paintOf, f float64, l *layer) ([3]float64, float64, float64) {
	t := p.pat
	if t == nil {
		return p.col, f, f
	}
	m := t.m.Mul(p.start.ctm)
	if t.steps == nil {
		f *= e.in(m, func(x, y float64) bool { return x >= t.from && x < t.to })
		return t.col, f, f
	}
	// The cell that has the point, as a non-isolated group (11.6.7).
	inv, _ := m.Inversa()
	x, y := inv.Aplicar(e.x, e.y)
	i, j := math.Floor(x/t.side), math.Floor(y/t.side)
	cell := Matriz{1, 0, 0, 1, i * t.side, j * t.side}.Mul(m)
	c0, a0 := l.backdrop()
	g := newLayer(c0, a0, false, false)
	gs := &sceneGS{ctm: cell, clip: e.in(cell, figure{kind: "rect", v: [6]float64{0, 0, t.side, t.side}}.has), mask: 1, ca: 1, CA: 1,
		fill: p.start.fill, line: p.start.line, ais: p.start.ais}
	if t.uncolored {
		gs.fill, gs.line = paintOf{col: p.col}, paintOf{col: p.col}
	}
	e.run(t.steps, gs, g)
	c, fg, ag := g.result()
	return c, f * fg, f * ag
}

func (e *eye) run(steps []sceneStep, gs *sceneGS, l *layer) {
	start := *gs
	var saved []sceneGS
	for _, s := range steps {
		switch s.op {
		case "q":
			saved = append(saved, *gs)
		case "Q":
			*gs = saved[len(saved)-1]
			saved = saved[:len(saved)-1]
		case "cm":
			gs.ctm = s.m.Mul(gs.ctm)
		case "rg":
			gs.fill = paintOf{col: s.col}
		case "RG":
			gs.line = paintOf{col: s.col}
		case "scn":
			gs.fill = paintOf{s.col, s.pattern, &start}
		case "SCN":
			gs.line = paintOf{s.col, s.pattern, &start}
		case "gs":
			d := s.state
			if d.ca != nil {
				gs.ca = *d.ca
			}
			if d.CA != nil {
				gs.CA = *d.CA
			}
			if d.mode != "" {
				gs.mode = d.mode
			}
			if d.ais != nil {
				gs.ais = *d.ais
			}
			if d.withoutMask {
				gs.mask = 1
			} else if d.mask != nil {
				gs.mask = e.mask(d.mask, gs.ctm)
			}
		case "W":
			gs.clip *= e.in(gs.ctm, s.fig.has)
		case "f":
			c, f, a := e.source(gs.fill, e.in(gs.ctm, s.fig.has), l)
			e.paint(l, gs, c, f, a, gs.ca, gs.mask)
		case "S":
			c, f, a := e.source(gs.line, e.in(gs.ctm, s.fig.has), l)
			e.paint(l, gs, c, f, a, gs.CA, gs.mask)
		case "B": // a non-isolated knockout group, put back with Normal and alpha 1 (11.7.4.4)
			c0, a0 := l.backdrop()
			g := newLayer(c0, a0, false, true)
			c, f, a := e.source(gs.fill, e.in(gs.ctm, figure{kind: "rect", v: s.fig.v}.has), g)
			e.paint(g, gs, c, f, a, gs.ca, gs.mask)
			c, f, a = e.source(gs.line, e.in(gs.ctm, s.fig.has), g)
			e.paint(g, gs, c, f, a, gs.CA, gs.mask)
			c, f, a = g.result()
			l.add(c, f, a, "")
		case "image":
			d := s.image
			v := d.fig.v
			f, left := e.in(gs.ctm, d.fig.has), e.in(gs.ctm, func(x, y float64) bool { return x < v[0]+v[2]/2 })
			c, mask := d.col, gs.mask
			switch d.kind {
			case "stencil":
				f *= left
				c, f, a := e.source(gs.fill, f, l)
				e.paint(l, gs, c, f, a, gs.ca, gs.mask)
				continue
			case "mask":
				f *= left
				mask = 1
			case "smask": // it takes the place of the one in the graphics state (11.6.4.3)
				mask = d.soft[1] + left*(d.soft[0]-d.soft[1])
			}
			e.paint(l, gs, c, f, f, gs.ca, mask)
		case "sh":
			p := s.pattern
			f := e.in(gs.ctm, func(x, y float64) bool { return x >= p.from && x < p.to })
			e.paint(l, gs, p.col, f, f, gs.ca, gs.mask)
		case "glyph":
			g := *gs
			g.ctm = s.glyph.m.Mul(gs.ctm)
			if s.glyph.steps != nil {
				e.run(s.glyph.steps, &g, l)
				continue
			}
			c, f, a := e.source(gs.fill, e.in(g.ctm, figure{kind: "rect", v: [6]float64{0, 0, 75, 75}}.has), l)
			e.paint(l, gs, c, f, a, gs.ca, gs.mask)
		case "Do":
			e.do(s.form, gs, l)
		}
	}
}

func (e *eye) do(f *sceneForm, gs *sceneGS, l *layer) {
	g := *gs
	g.ctm = f.m.Mul(gs.ctm)
	g.clip *= e.in(g.ctm, f.has)
	if !f.group {
		e.run(f.steps, &g, l)
		return
	}
	g.ca, g.CA, g.mode, g.mask = 1, 1, "", 1
	c0, a0 := l.backdrop()
	in := newLayer(c0, a0, f.isolated, f.ko)
	e.run(f.steps, &g, in)
	c, fg, ag := in.result()
	k := gs.ca * gs.mask
	if gs.ais {
		fg *= k
	}
	l.add(c, fg, ag*k, gs.mode)
}

func (f *sceneForm) has(x, y float64) bool {
	return x >= f.box[0] && y >= f.box[1] && x < f.box[2] && y < f.box[3]
}

func (e *eye) mask(m *sceneMask, ctm Matriz) float64 {
	f := m.form
	var bc [3]float64
	if m.bc != nil {
		bc = *m.bc
	}
	in := newLayer(bc, 1, f.isolated, f.ko)
	if m.alpha {
		in = newLayer(bc, 0, true, f.ko)
	}
	g := &sceneGS{ctm: f.m.Mul(ctm), mask: 1, ca: 1, CA: 1}
	g.clip = e.in(g.ctm, f.has)
	e.run(f.steps, g, in)
	c, _, v := in.result()
	if !m.alpha {
		a := v
		v = 0
		for k, w := range [3]float64{.3, .59, .11} {
			v += w * ((1-a)*bc[k] + a*c[k])
		}
	}
	return recortar(sceneTransfers[m.tr].f(v), 0, 1)
}

// ---------------------------------------------------------------- the same, in a PDF

type sceneWriter struct {
	scene
	done map[any]int
}

func (w *sceneWriter) once(k any, make func() int) int {
	if w.done == nil {
		w.done = map[any]int{}
	}
	n, ok := w.done[k]
	if !ok {
		n = make()
		w.done[k] = n
	}
	return n
}

func nums(v ...float64) string {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = strconv.FormatFloat(math.Round(x*1e5)/1e5+0, 'f', -1, 64)
	}
	return strings.Join(s, " ")
}

func (w *sceneWriter) content(steps []sceneStep) (resources, content string) {
	res := map[string][]string{}
	var b strings.Builder
	name := func(kind, letter, what string) string {
		l := res[kind]
		for i, v := range l {
			if v == what {
				return letter + strconv.Itoa(i)
			}
		}
		res[kind] = append(l, what)
		return letter + strconv.Itoa(len(l))
	}
	ref := func(n int) string { return fmt.Sprintf("%d 0 R", n) }
	for _, s := range steps {
		switch s.op {
		case "q", "Q":
			b.WriteString(s.op)
		case "cm":
			b.WriteString(nums(s.m[:]...) + " cm")
		case "rg", "RG":
			b.WriteString(nums(s.col[:]...) + " " + s.op)
		case "scn", "SCN":
			cs := map[string]string{"scn": "cs", "SCN": "CS"}[s.op]
			n := name("Pattern", "P", ref(w.pattern(s.pattern)))
			if s.pattern.uncolored {
				fmt.Fprintf(&b, "/%s %s %s /%s %s", name("ColorSpace", "C", "[/Pattern /DeviceRGB]"), cs, nums(s.col[:]...), n, s.op)
			} else {
				fmt.Fprintf(&b, "/Pattern %s /%s %s", cs, n, s.op)
			}
		case "gs":
			fmt.Fprintf(&b, "/%s gs", name("ExtGState", "G", w.state(s.state)))
		case "W":
			b.WriteString(s.fig.path() + " W n")
		case "f":
			b.WriteString(s.fig.path() + " f")
		case "S", "B":
			fmt.Fprintf(&b, "%g w %s %s", s.fig.w, s.fig.path(), s.op)
		case "image":
			v := s.image.fig.v
			fmt.Fprintf(&b, "q %g 0 0 %g %g %g cm /%s Do Q", v[2], v[3], v[0], v[1], name("XObject", "X", ref(w.image(s.image))))
		case "sh":
			fmt.Fprintf(&b, "/%s sh", name("Shading", "S", s.pattern.shading()))
		case "glyph":
			fmt.Fprintf(&b, "BT /%s 1 Tf %s Tm (a) Tj ET", name("Font", "F", ref(w.font(s.glyph))), nums(s.glyph.m[:]...))
		case "Do":
			fmt.Fprintf(&b, "/%s Do", name("XObject", "X", ref(w.form(s.form))))
		}
		b.WriteByte('\n')
	}
	for _, kind := range []string{"ExtGState", "XObject", "Pattern", "Shading", "Font", "ColorSpace"} {
		if l := res[kind]; len(l) > 0 {
			resources += "/" + kind + " <<"
			letter := map[string]string{"ExtGState": "G", "XObject": "X", "Pattern": "P", "Shading": "S", "Font": "F", "ColorSpace": "C"}[kind]
			for i, v := range l {
				resources += fmt.Sprintf(" /%s%d %s", letter, i, v)
			}
			resources += " >> "
		}
	}
	return resources, b.String() + " "
}

func (w *sceneWriter) form(f *sceneForm) int {
	return w.once(f, func() int {
		res, content := w.content(f.steps)
		group := ""
		if f.group {
			group = fmt.Sprintf("/Group << /S /Transparency /CS /DeviceRGB /I %v /K %v >>", f.isolated, f.ko)
		}
		return w.add(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [%s] /Matrix [%s] %s /Resources << %s >>", nums(f.box[:]...), nums(f.m[:]...), group, res), content)
	})
}

func (w *sceneWriter) state(d *sceneState) string {
	s := "<<"
	if d.ca != nil {
		s += " /ca " + nums(*d.ca)
	}
	if d.CA != nil {
		s += " /CA " + nums(*d.CA)
	}
	if d.mode != "" {
		s += " /BM /" + d.mode
	}
	if d.ais != nil {
		s += fmt.Sprintf(" /AIS %v", *d.ais)
	}
	if d.withoutMask {
		s += " /SMask /None"
	} else if m := d.mask; m != nil {
		kind := "Luminosity"
		if m.alpha {
			kind = "Alpha"
		}
		s += fmt.Sprintf(" /SMask << /S /%s /G %d 0 R", kind, w.form(m.form))
		if m.bc != nil {
			s += " /BC [" + nums(m.bc[:]...) + "]"
		}
		if m.tr > 0 {
			s += fmt.Sprintf(" /TR %d 0 R", w.once(m.tr, func() int { return w.add("/FunctionType 4 /Domain [0 1] /Range [-1 2]", sceneTransfers[m.tr].code) }))
		}
		s += " >>"
	}
	return s + " >>"
}

func (w *sceneWriter) image(d *sceneImage) int {
	return w.once(d, func() int {
		octet := func(v float64) byte { return byte(v*255 + .5) }
		rgb := "/Type /XObject /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB "
		sample := string([]byte{octet(d.col[0]), octet(d.col[1]), octet(d.col[2])})
		const stencil = "/Type /XObject /Subtype /Image /ImageMask true /Width 2 /Height 1 /BitsPerComponent 1"
		switch d.kind {
		case "stencil":
			return w.add(stencil, "\x40")
		case "smask":
			m := w.add("/Type /XObject /Subtype /Image /Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", string([]byte{octet(d.soft[0]), octet(d.soft[1])}))
			rgb += fmt.Sprintf("/SMask %d 0 R", m)
		case "mask":
			rgb += fmt.Sprintf("/Mask %d 0 R", w.add(stencil, "\x40"))
		}
		return w.add(rgb, sample)
	})
}

func (p *scenePattern) shading() string {
	c := nums(p.col[:]...)
	return fmt.Sprintf("<< /ShadingType 2 /ColorSpace /DeviceRGB /Coords [%g 0 %g 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [%s] /C1 [%[3]s] /N 1 >> >>", p.from, p.to, c)
}

func (w *sceneWriter) pattern(p *scenePattern) int {
	return w.once(p, func() int {
		if p.steps == nil {
			return w.add(fmt.Sprintf("<< /Type /Pattern /PatternType 2 /Matrix [%s] /Shading %s >>", nums(p.m[:]...), p.shading()), "")
		}
		res, content := w.content(p.steps)
		kind := 1
		if p.uncolored {
			kind = 2
		}
		return w.add(fmt.Sprintf("/Type /Pattern /PatternType 1 /PaintType %d /TilingType 1 /BBox [0 0 %g %[2]g] /XStep %[2]g /YStep %[2]g /Matrix [%s] /Resources << %s >>",
			kind, p.side, nums(p.m[:]...), res), content)
	})
}

func (w *sceneWriter) font(g *sceneGlyph) int {
	return w.once(g, func() int {
		res, content := "", "100 0 0 0 100 100 d1 0 0 75 75 re f"
		if g.steps != nil {
			res, content = w.content(g.steps)
			content = "100 0 d0 " + content
		}
		n := w.add("", content)
		return w.add(fmt.Sprintf("<< /Type /Font /Subtype /Type3 /FontBBox [0 0 100 100] /FontMatrix [1 0 0 1 0 0] /CharProcs << /a %d 0 R >> /Encoding << /Differences [97 /a] >> "+
			"/FirstChar 97 /LastChar 97 /Widths [100] /Resources << %s >> >>", n, res), "")
	})
}

// ---------------------------------------------------------------- scenes at random

// sceneMaker makes scenes of a page of 1000 by 1000.
type sceneMaker struct {
	*rand.Rand
	masks, modes, ais, groups, ko, cells float64
	pool                                 []*sceneForm // by depth: a form can only use those made for less
	depths                               []int
	left                                 int
}

var sceneModes = strings.Fields("Normal Multiply Screen Overlay Darken Lighten ColorDodge ColorBurn HardLight SoftLight Difference Exclusion Hue Saturation Color Luminosity")

func (r *sceneMaker) odds(p float64) bool       { return r.Float64() < p }
func (r *sceneMaker) one(v ...float64) float64  { return v[r.Intn(len(v))] }
func (r *sceneMaker) grid(from, to int) float64 { return float64(25 * (from + r.Intn(to-from))) }
func (r *sceneMaker) colour() (c [3]float64)    { return [3]float64{r.fifth(), r.fifth(), r.fifth()} }
func (r *sceneMaker) fifth() float64            { return float64(r.Intn(6)) / 5 }
func (r *sceneMaker) rect() figure {
	return figure{kind: "rect", v: [6]float64{r.grid(0, 30), r.grid(0, 30), r.grid(8, 34), r.grid(8, 34)}}
}
func (r *sceneMaker) frame() figure {
	return figure{kind: "frame", w: r.one(80, 125), v: [6]float64{r.grid(2, 12), r.grid(2, 12), r.grid(13, 27), r.grid(13, 27)}}
}

func (r *sceneMaker) figure() figure {
	switch k := r.Float64(); {
	case k < .2:
		return figure{kind: "rect", v: [6]float64{r.one(-75, 0, 75), r.one(-75, 0, 75), r.one(675, 850, 1150), r.one(675, 850, 1150)}}
	case k < .7:
		return r.rect()
	case k < .85:
		return figure{kind: "ellipse", v: [6]float64{r.grid(8, 30), r.grid(8, 30), r.grid(5, 20), r.grid(5, 20)}}
	}
	for {
		f, v := figure{kind: "triangle"}, [6]float64{}
		for i := range v {
			v[i] = r.grid(-4, 44)
		}
		f.v = v
		area := math.Abs((v[2]-v[0])*(v[5]-v[1]) - (v[4]-v[0])*(v[3]-v[1]))
		if side := max(math.Hypot(v[2]-v[0], v[3]-v[1]), math.Hypot(v[4]-v[2], v[5]-v[3]), math.Hypot(v[0]-v[4], v[1]-v[5])); area > 400*side {
			return f // without points as thin as a pixel
		}
	}
}

func (r *sceneMaker) matrix() Matriz {
	switch k := r.Float64(); {
	case k < .4:
		return Identidad
	case k < .6:
		return Matriz{1, 0, 0, 1, r.grid(-10, 11), r.grid(-10, 11)}
	}
	s, a, f := r.one(.5, .75, 1, 1, 1.5), r.one(0, 0, 90, 180, 30, 45)*math.Pi/180, r.one(1, 1, -1)
	m := Matriz{f * s * math.Cos(a), f * s * math.Sin(a), -s * math.Sin(a), s * math.Cos(a)}
	m[4], m[5] = 500-(m[0]+m[2])*500+r.grid(-5, 6), 500-(m[1]+m[3])*500+r.grid(-5, 6)
	return m
}

func (r *sceneMaker) state(depth int) *sceneState {
	d := &sceneState{}
	alpha := func(v ...float64) *float64 { x := r.one(v...); return &x }
	if r.odds(.45) {
		d.ca = alpha(0, .25, .5, .5, .75, 1)
	}
	if r.odds(.3) {
		d.CA = alpha(0, .25, .5, .75, 1)
	}
	if r.odds(r.modes) {
		d.mode = sceneModes[r.Intn(len(sceneModes))]
	}
	if r.odds(r.ais) {
		v := r.odds(.7)
		d.ais = &v
	}
	if depth > 0 && r.odds(r.masks) {
		if r.odds(.2) {
			d.withoutMask = true
		} else {
			m := &sceneMask{alpha: r.odds(.3), form: r.form(depth-1, true)}
			if r.odds(.5) {
				m.tr = 1 + r.Intn(len(sceneTransfers)-1)
			}
			if !m.alpha && r.odds(.4) {
				c := r.colour()
				m.bc = &c
			}
			d.mask = m
		}
	}
	return d
}

func (r *sceneMaker) pattern(depth int) *scenePattern {
	p := &scenePattern{m: r.matrix(), from: 175, to: r.one(500, 825), col: r.colour()}
	if r.odds(.5) {
		p.side = r.one(300, 500, 700)
		p.uncolored = r.odds(.3)
		half := figure{kind: "rect", v: [6]float64{r.one(0, 50), r.one(0, 50), r.one(p.side, p.side/2), p.side / 2}}
		p.steps = []sceneStep{{op: "f", fig: half}}
		if !p.uncolored {
			p.steps = []sceneStep{{op: "rg", col: r.colour()}, {op: "f", fig: half}}
			if r.odds(r.cells) {
				p.steps = r.steps(min(depth, 2))
			}
		}
	}
	return p
}

func (r *sceneMaker) element(depth int) []sceneStep {
	if depth > 0 && r.left > 0 && r.odds(r.groups) {
		if n := len(r.pool); n > 0 && r.odds(.35) {
			if i := r.Intn(n); r.depths[i] < depth {
				return []sceneStep{{op: "Do", form: r.pool[i]}}
			}
		}
		f := r.form(depth-1, false)
		r.pool, r.depths = append(r.pool, f), append(r.depths, depth-1)
		return []sceneStep{{op: "Do", form: f}}
	}
	r.left--
	switch k := r.Float64(); {
	case k < .5:
		return []sceneStep{{op: "f", fig: r.figure()}}
	case k < .6:
		return []sceneStep{{op: []string{"S", "B"}[r.Intn(2)], fig: r.frame()}}
	case k < .75:
		return []sceneStep{{op: "image", image: &sceneImage{kind: []string{"plain", "stencil", "smask", "mask"}[r.Intn(4)], col: r.colour(),
			soft: [2]float64{r.one(0, .4, .8, 1), r.one(0, .4, .8, 1)}, fig: r.rect()}}}
	case k < .8:
		return []sceneStep{{op: "sh", pattern: &scenePattern{from: 175, to: r.one(500, 825), col: r.colour()}}}
	case k < .9:
		s := r.one(5, 8, 10)
		g := &sceneGlyph{m: Matriz{s, 0, 0, s, r.grid(0, 20), r.grid(0, 20)}}
		if r.odds(.5) {
			small := Matriz{.1, 0, 0, .1, 0, 0}
			g.steps = append([]sceneStep{{op: "cm", m: small}}, r.steps(min(depth, 1))...)
		}
		return []sceneStep{{op: "glyph", glyph: g}}
	case k < .97:
		return []sceneStep{{op: "scn", pattern: r.pattern(depth), col: r.colour()}, {op: "f", fig: r.figure()}}
	}
	return []sceneStep{{op: "SCN", pattern: r.pattern(depth), col: r.colour()}, {op: "S", fig: r.frame()}}
}

func (r *sceneMaker) steps(depth int) (l []sceneStep) {
	open := 0
	for range 1 + r.Intn(4) {
		if r.odds(.5) {
			l, open = append(l, sceneStep{op: "q"}), open+1
		}
		if r.odds(.6) {
			if s := r.state(depth); *s != (sceneState{}) {
				l = append(l, sceneStep{op: "gs", state: s})
			}
		}
		if r.odds(.25) {
			l = append(l, sceneStep{op: "cm", m: r.matrix()})
		}
		if r.odds(.15) {
			l = append(l, sceneStep{op: "W", fig: r.figure()})
		}
		if r.odds(.8) {
			l = append(l, sceneStep{op: "rg", col: r.colour()})
		}
		if r.odds(.3) {
			l = append(l, sceneStep{op: "RG", col: r.colour()})
		}
		l = append(l, r.element(depth)...)
		if open > 0 && r.odds(.7) {
			l, open = append(l, sceneStep{op: "Q"}), open-1
		}
	}
	for range open {
		l = append(l, sceneStep{op: "Q"})
	}
	return l
}

func (r *sceneMaker) form(depth int, group bool) *sceneForm {
	f := &sceneForm{m: Identidad, group: group || r.odds(.8), isolated: r.odds(.5), ko: r.odds(r.ko)}
	if r.odds(.4) {
		f.m = r.matrix()
	}
	f.box = [][4]float64{{0, 0, 1000, 1000}, {0, 0, 1000, 1000}, {-2000, -2000, 4000, 4000}, {75, 75, 925, 750}, {200, 0, 1000, 625}}[r.Intn(5)]
	f.steps = r.steps(depth)
	return f
}

// ---------------------------------------------------------------- to say what fails with as little as possible

func simplerScenes(l []sceneStep) (all [][]sceneStep) {
	closes := map[int]int{}
	var open []int
	for i, s := range l {
		if s.op == "q" {
			open = append(open, i)
		} else if s.op == "Q" {
			closes[open[len(open)-1]] = i
			open = open[:len(open)-1]
		}
	}
	join := func(p ...[]sceneStep) {
		var n []sceneStep
		for _, x := range p {
			n = append(n, x...)
		}
		all = append(all, n)
	}
	for i, s := range l {
		if s.op == "q" {
			join(l[:i], l[closes[i]+1:])
			join(l[:i], l[i+1:closes[i]], l[closes[i]+1:])
		}
		if s.op == "q" || s.op == "Q" {
			continue
		}
		with := func(n ...sceneStep) { join(l[:i], n, l[i+1:]) }
		with()
		page := figure{kind: "rect", v: [6]float64{0, 0, 1000, 1000}}
		switch s.op {
		case "Do":
			f := s.form
			box := figure{kind: "rect", v: [6]float64{f.box[0], f.box[1], f.box[2] - f.box[0], f.box[3] - f.box[1]}}
			with(append(append([]sceneStep{{op: "q"}, {op: "cm", m: f.m}, {op: "W", fig: box}}, f.steps...), sceneStep{op: "Q"})...)
			for _, g := range simplerForms(f) {
				with(sceneStep{op: "Do", form: g})
			}
		case "gs":
			for _, d := range simplerStates(s.state) {
				with(sceneStep{op: "gs", state: d})
			}
		case "f", "S", "B":
			if s.op == "f" && s.fig != page {
				with(sceneStep{op: "f", fig: page})
			} else if s.op != "f" {
				with(sceneStep{op: "f", fig: figure{kind: "rect", v: s.fig.v}})
			}
		case "image", "sh":
			with(sceneStep{op: "f", fig: page})
		case "glyph":
			with(sceneStep{op: "f", fig: page})
			for _, x := range simplerScenes(s.glyph.steps) {
				if len(x) > 0 {
					with(sceneStep{op: "glyph", glyph: &sceneGlyph{s.glyph.m, x}})
				}
			}
		case "scn", "SCN":
			with(sceneStep{op: map[string]string{"scn": "rg", "SCN": "RG"}[s.op], col: s.col})
			if s.pattern.m != Identidad {
				p := *s.pattern
				p.m = Identidad
				with(sceneStep{op: s.op, pattern: &p, col: s.col})
			}
			for _, x := range simplerScenes(s.pattern.steps) {
				if p := *s.pattern; len(x) > 0 {
					p.steps = x
					with(sceneStep{op: s.op, pattern: &p, col: s.col})
				}
			}
		}
	}
	return all
}

func simplerForms(f *sceneForm) (all []*sceneForm) {
	for _, change := range []func(*sceneForm){
		func(f *sceneForm) { f.m = Identidad }, func(f *sceneForm) { f.box = [4]float64{0, 0, 1000, 1000} }, func(f *sceneForm) { f.group = false },
		func(f *sceneForm) { f.ko = false }, func(f *sceneForm) { f.isolated = false },
	} {
		g := *f
		if change(&g); !reflect.DeepEqual(g, *f) {
			all = append(all, &g)
		}
	}
	for _, x := range simplerScenes(f.steps) {
		g := *f
		g.steps = x
		all = append(all, &g)
	}
	return all
}

func simplerStates(d *sceneState) (all []*sceneState) {
	for _, change := range []func(*sceneState){
		func(d *sceneState) { d.ca = nil }, func(d *sceneState) { d.CA = nil }, func(d *sceneState) { d.mode = "" }, func(d *sceneState) { d.ais = nil }, func(d *sceneState) { d.mask = nil },
	} {
		g := *d
		if change(&g); g != *d {
			all = append(all, &g)
		}
	}
	if m := d.mask; m != nil {
		with := func(m sceneMask) {
			g := *d
			g.mask = &m
			all = append(all, &g)
		}
		if m.tr > 0 {
			with(sceneMask{m.alpha, m.form, m.bc, 0})
		}
		if m.bc != nil {
			with(sceneMask{m.alpha, m.form, nil, m.tr})
		}
		for _, f := range simplerForms(m.form) {
			if f.group {
				with(sceneMask{m.alpha, f, m.bc, m.tr})
			}
		}
	}
	return all
}

// ---------------------------------------------------------------- the test

// sceneTry draws a scene and gives how many of the points that can be compared are wrong, and one of them.
func sceneTry(t *testing.T, steps []sceneStep, side int, ko bool, extra string) (wrong int, what string) {
	defer func() {
		if r := recover(); r != nil {
			wrong, what = 1000, fmt.Sprint(r)
		}
	}()
	w := &sceneWriter{}
	res, content := w.content(steps)
	if ko {
		extra += " /Group << /S /Transparency /K true >>"
	}
	if extra != "" {
		res += " >> " + extra + " /X << "
	}
	at := drawnAt(t, side, res, content, w.objs...)
	const n = 24
	for i := range n * n {
		// The centre of a pixel.
		px := 1000 / float64(side)
		x, y := (math.Floor((float64(i%n)+.5)/n*float64(side))+.5)*px, (math.Floor((float64(i/n)+.5)/n*float64(side))+.5)*px
		e := &eye{x: x, y: y, r: 1.6 * px}
		l := newLayer([3]float64{}, 0, true, ko)
		e.run(steps, &sceneGS{ctm: Identidad, clip: 1, mask: 1, ca: 1, CA: 1}, l)
		if e.edge {
			continue
		}
		c, _, a := l.result()
		var want [3]int
		for k := range want {
			want[k] = int(255*(1-a+a*c[k]) + .5)
		}
		got, far := at(x, y), 0
		for k := range got {
			far = max(far, got[k]-want[k], want[k]-got[k])
		}
		if far > 5 {
			if wrong++; what == "" || wrong == 4 {
				what = fmt.Sprintf("at %.0f %.0f %v, should be %v", x, y, got, want)
			}
		}
	}
	return wrong, what
}

func sceneText(steps []sceneStep) string {
	w := &sceneWriter{}
	res, content := w.content(steps)
	s := "resources " + res + "\ncontent " + strings.TrimSpace(content)
	for i, o := range w.objs {
		s += fmt.Sprintf("\n%d: %s | %q", i+5, o[0], o[1])
	}
	return s
}

var sceneKinds = []sceneMaker{
	{masks: .25, modes: .45, groups: .45, ko: .3},
	{masks: .7, modes: .3, groups: .4, ko: .2},
	{masks: .1, modes: .45, groups: .7, ko: .5},
	{masks: .1, modes: .6, groups: .3, ko: .2, cells: .8},
	{masks: .25, modes: 0, groups: .5, ko: .2, cells: .3},
	{masks: .2, modes: .4, groups: .5, ko: .5, ais: .3},
}

// sceneWays are the ways of drawing that are kept for pages that are bigger, longer or deeper.
var sceneWays = []struct {
	name string
	set  func()
}{
	{"as always", func() {}},
	{"by bands", func() { minPixCopias, bytesBanda, maxPocosBandas, maxEstimadoBandas = 0, 1<<16, time.Hour, time.Hour }},
	{"by pieces", func() { umbralLexPar, trozoMin, trozoMax = 1, 48, 48 }},
	{"by strips", func() { maxNido = 1 << 17 }},
	{"late canvases", func() { lateDepth = 1 }},
	{"from copies", func() { maxEnSitio = 0 }},
	{"fitted canvases", func() { minFitted = 0 }},
	{"fitted canvases by bands", func() {
		minPixCopias, bytesBanda, maxPocosBandas, maxEstimadoBandas, minFitted = 0, 1<<16, time.Hour, time.Hour, 0
	}},
	{"fitted canvases by pieces", func() { umbralLexPar, trozoMin, trozoMax, minFitted = 1, 48, 48, 0 }},
	{"fitted canvases by strips", func() { maxNido, minFitted = 1<<17, 0 }},
	{"fitted canvases that wake halfway", func() { minFitted, maxRecorded = 0, 1000 }},
}

func sceneWay(k int) (undo func()) {
	a, b, c, d, e, f, g, h, i, j, l, m := minPixCopias, bytesBanda, maxPocosBandas, maxEstimadoBandas, umbralLexPar, trozoMin, trozoMax, maxNido, lateDepth, maxEnSitio, minFitted, maxRecorded
	sceneWays[k].set()
	return func() {
		minPixCopias, bytesBanda, maxPocosBandas, maxEstimadoBandas, umbralLexPar, trozoMin, trozoMax, maxNido, lateDepth, maxEnSitio, minFitted, maxRecorded = a, b, c, d, e, f, g, h, i, j, l, m
	}
}

// TestGroupScenes draws scenes at random, one of each kind in each way. SCENES=FROM,COUNT[,KIND[,SIDE[,WAY]]] looks for others.
func TestGroupScenes(t *testing.T) {
	from, count, kind, side, way := 0, len(sceneKinds)*len(sceneWays), -1, 0, -1
	if v := os.Getenv("SCENES"); v != "" {
		fmt.Sscanf(v, "%d,%d,%d,%d,%d", &from, &count, &kind, &side, &way)
	}
	failed := 0
	for seed := from; seed < from+count && failed < 5; seed++ {
		r := sceneKinds[seed%len(sceneKinds)]
		if kind >= 0 {
			r = sceneKinds[kind]
		}
		r.Rand, r.left = rand.New(rand.NewSource(int64(seed))), 30
		steps, ko := r.steps(3+r.Intn(3)), r.Intn(6) == 0
		px := []int{64, 100, 100, 150}[r.Intn(4)]
		if side > 0 {
			px = side
		}
		w := way
		if w < 0 {
			w = seed / len(sceneKinds) % len(sceneWays)
		}
		undo := sceneWay(w)
		n, what := sceneTry(t, steps, px, ko, "")
		if n < 2 {
			undo()
			continue
		}
		failed++
		for again := true; again; {
			again = false
			for _, q := range simplerScenes(steps) {
				if m, w := sceneTry(t, q, px, ko, ""); m >= 2 {
					steps, what, again = q, w, true
					break
				}
			}
		}
		undo()
		t.Errorf("scene %d, %d pixels, %s, knockout page %v: %s\n%s", seed, px, sceneWays[w].name, ko, what, sceneText(steps))
	}
}
