package render

import "gopdf/pdf"

// transferFunction is what /TR or /TR2 do to the red, the green and the blue of what is painted (10.4), in 256 steps.
type transferFunction [3][256]float32

// transfer reads the value of /TR or /TR2. It gives nil if nothing changes: the names say so, as a screen has no function of
// its own.
func (c *Caches) transfer(d *pdf.Doc, o any) *transferFunction {
	o = d.Resolver(o)
	if _, name := o.(pdf.Name); name {
		return nil
	}
	k, ok := claveObj(o)
	if !ok {
		return nil
	}
	c.mu.Lock()
	t, ok := c.transfers[k]
	c.mu.Unlock()
	if ok {
		return t
	}
	fs := [3]any{o, o, o}
	if a, ok := o.(pdf.Array); ok {
		if len(a) < 3 {
			return nil
		}
		copy(fs[:], a) // the fourth one is for devices with a gray or a black
	}
	t = new(transferFunction)
	same := true
	for i := range fs {
		f := c.funcion(d, fs[i])
		in, out := make([]float64, 1), make([]float64, 1)
		if f != nil {
			out = make([]float64, max(1, f.NumSalidas()))
		}
		for v := range t[i] {
			x := float64(v) / 255
			if in[0], out[0] = x, x; f != nil {
				f.Eval(in, out)
			}
			t[i][v] = float32(recortar(out[0], 0, 1))
			same = same && t[i][v] == float32(x)
		}
	}
	if same {
		t = nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.transfers) >= maxEspacios {
		clear(c.transfers)
	}
	c.transfers[k] = t
	return t
}

func (t *transferFunction) apply(r, g, b float32) (float32, float32, float32) {
	return at(&t[0], r), at(&t[1], g), at(&t[2], b)
}

func at(t *[256]float32, v float32) float32 {
	v = min(max(v, 0), 1) * 255
	k := min(int(v), 254)
	return t[k] + (t[k+1]-t[k])*(v-float32(k))
}

// transfers says whether what is painted now with c, the colour of filling or the one of stroking, goes through the function
// of the state: only what is fully opaque does (11.7.5.2).
func (it *Interprete) transfers(c *Color) bool {
	alpha := it.gs.AlfaR
	if c == &it.gs.Trazo {
		alpha = it.gs.AlfaT
	}
	return it.gs.transfer != nil && !it.velado && alpha >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil
}

// solid gives c as it reaches the page.
func (it *Interprete) solid(c *Color) Solida {
	if it.gs.transfer == nil {
		return Solida{c.r, c.g, c.b}
	}
	return it.transferredSolid(c)
}

func (it *Interprete) transferredSolid(c *Color) Solida {
	s := Solida{c.r, c.g, c.b}
	if it.transfers(c) {
		s.R, s.G, s.B = it.gs.transfer.apply(s.R, s.G, s.B)
	}
	return s
}

// transferredPattern gives f, that paints with the pattern of c, as it reaches the page. All that is in a cell has to be opaque too.
func (it *Interprete) transferredPattern(f Fuente, c *Color) Fuente {
	if !it.transfers(c) || usaOpacidad(it.doc, c.Patron.Recursos) || usaFusion(it.doc, c.Patron.Recursos, map[*pdf.Stream]bool{}) {
		return f
	}
	return &transferred{f, it.gs.transfer}
}

// transferred is a source whose colours go through t.
type transferred struct {
	f Fuente
	t *transferFunction
}

func (s *transferred) Fila(y, x0, x1 int, out []float32) {
	s.f.Fila(y, x0, x1, out)
	for i := 0; i+3 < len(out); i += 4 {
		if o := out[i : i+4 : i+4]; o[3] > 0 {
			o[0], o[1], o[2] = s.t.apply(o[0], o[1], o[2])
		}
	}
}
