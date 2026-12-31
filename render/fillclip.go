package render

// A path may be filled and become the clip at once (W f). What the fill paints is then all inside the clip: in the pixels that the clip
// covers in part, the rest is still what there was before the fill. Whatever covers it later in the clip has to leave that there (see
// bordes.go), and not a mixture with the fill, which would show around it. So the clip is made first, and what there is in its edge noted.

// fillPath does f and f*, and the W or W* that may come before.
func (it *Interprete) fillPath(evenOdd bool) {
	gs, before := &it.gs, it.gs.Rec
	if it.recPend == 0 || (it.recPend == 2) != evenOdd || it.soloEstado || it.recorder != nil || !it.dest.bordes && it.dest.grab == nil || it.dest.ko ||
		gs.Modo != FNormal || it.tr.Vacio() && it.prefijo == nil {
		it.rellenar(evenOdd)
		it.finTrazado()
		return
	}
	it.materializar()
	plain := it.liso
	alone := before != nil && !before.compartido
	if alone {
		before.compartido = true // the fill still needs it: the new one is another
	}
	it.recortar(evenOdd)
	if alone {
		before.compartido = false
	}
	it.recPend, it.liso = 0, plain
	after := gs.Rec
	gs.Rec = before
	if after != before && !after.esRect() {
		it.pintarFondo()
		it.vaciarPend()
		it.dest.encolarBorde(after.cobertura())
	}
	it.rellenar(evenOdd)
	it.finTrazado()
	gs.Rec, it.liso.vale = after, false
}

// encolarBorde notes what there is now in the edge of rec, if nothing has been painted in it.
func (c *Lienzo) encolarBorde(rec *Cobertura) {
	r := rec.R.Interseca(c.R)
	if r.Vacio() {
		return
	}
	if sinCola {
		c.directo(r, func(d *Lienzo) { d.noteEdge(rec, r.Y0, r.Y1) })
		return
	}
	q := c.cola()
	nr := c.recorteCola(q, rec)
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), tipo: elemEdge, grupo: -1, rec: nr})
	q.coste += r.W() + r.H()
}

// noteEdge does it in the rows [y0, y1).
func (c *Lienzo) noteEdge(rec *Cobertura, y0, y1 int) {
	if !c.bordes {
		return
	}
	for y := y0; y < y1; y++ {
		f, i, z := rec.bordeEnFila(y, c.R.X0, c.R.X1)
		for ; i < z; i++ {
			if f.visto[i] {
				continue
			}
			x := int(f.x[i]) + rec.R.X0
			p := (*[4]float32)(c.P[4*((y-c.R.Y0)*c.R.W()+x-c.R.X0):])
			f.visto[i] = true
			f.b[i] = f.fondoInicial(*p, rec.A[(y-rec.R.Y0)*rec.R.W()+x-rec.R.X0], x, y)
		}
	}
}
