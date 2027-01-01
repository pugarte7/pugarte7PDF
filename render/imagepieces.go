package render

import "math"

// Scans and slides are often split into overlapping images with separate, abutting
// rectangular clips. An opaque strip may even have its own background. On a shared
// edge the two image samples tile the pixel, so the background must contribute zero.
// Keep only the samples on the cut, never the source image or its coverage.
type pieceEdge struct {
	pixels    IRect // one row or column, excluding corners
	at        float64
	row, high bool // high means the image ends here, otherwise it begins here
	colors    []float32
}

const (
	maxPieceEdges  = 32
	maxPieceLength = 4096 // at most 64 KiB of RGBA samples per edge
)

// outside reports whether every endpoint of a queued path lies on the other
// side. In particular a backing rectangle for the next strip can touch the cut.
func (e *pieceEdge) outside(s []float64) bool {
	start := 0
	if e.row {
		start = 1
	}
	for k := start; k < len(s); k += 2 {
		if e.high && s[k] < e.at || !e.high && s[k] > e.at {
			return false
		}
	}
	return true
}

// forgetPieces discards a side as soon as something may cover any part of it.
func (c *Lienzo) forgetPieces(r IRect, path []float64) {
	keep := c.pieces[:0]
	for _, e := range c.pieces {
		if e.pixels.Interseca(r).Vacio() || len(path) > 0 && e.outside(path) {
			keep = append(keep, e)
		}
	}
	clear(c.pieces[len(keep):])
	c.pieces = keep
}

func (c *Lienzo) queuedOverPieces(q *colaFranjas) {
	for i := range q.elems {
		if len(c.pieces) == 0 {
			return
		}
		e := &q.elems[i]
		var path []float64
		if e.tipo == elemSegs && e.s1-e.s0 <= 4*maxPuntosJunta {
			path = q.segs[e.s0:e.s1]
		}
		c.forgetPieces(e.r.rect(), path)
	}
}

// beforePiece is called after all earlier marks have landed and before painting
// an opaque image. Restore the first strip as the backdrop for the second one:
// painting with the second clip's coverage now gives the area-weighted colour.
func (c *Lienzo) beforePiece(f *fuenteImagen, cov *Cobertura, r IRect) {
	b := f.crop.box
	var edges [4]pieceEdge
	n := 0
	side := func(row, high bool, at, a, z float64) {
		if !(at > math.Floor(at) && a < z) {
			return
		}
		// The opposite edge must not cut the very same pixel as this one.
		lo, hi := b.X0, b.X1
		if row {
			lo, hi = b.Y0, b.Y1
		}
		if high && lo > math.Floor(at) || !high && hi < math.Ceil(at) {
			return
		}
		i, j, k := int(math.Ceil(a)), int(math.Floor(z)), int(math.Floor(at))
		pixels := IRect{k, i, k + 1, j}
		if row {
			pixels = IRect{i, k, j, k + 1}
		}
		pixels = pixels.Interseca(r)
		length := pixels.W() * pixels.H()
		if pixels.Vacio() || length > maxPieceLength {
			return
		}
		covered := at - math.Floor(at)
		if !high {
			covered = 1 - covered
		}
		for y := pixels.Y0; y < pixels.Y1; y++ {
			off := (y-cov.R.Y0)*cov.R.W() + pixels.X0 - cov.R.X0
			for _, v := range cov.A[off:][:pixels.W()] {
				if math.Abs(float64(v)-covered) > 1e-5 {
					return
				}
			}
		}
		for _, old := range c.pieces {
			if old.row == row && old.high != high && old.at == at && old.pixels == pixels {
				for y := pixels.Y0; y < pixels.Y1; y++ {
					off := 4 * ((y-c.R.Y0)*c.R.W() + pixels.X0 - c.R.X0)
					copy(c.P[off:][:4*pixels.W()], old.colors[4*(y-pixels.Y0):])
				}
				c.ultimo = nil // already joined here, don't join a second time in antesDePegado
				return
			}
		}
		s := make([]float32, 4*length)
		for y := pixels.Y0; y < pixels.Y1; y++ {
			f.Fila(y, pixels.X0, pixels.X1, s[4*(y-pixels.Y0):][:4*pixels.W()])
		}
		edges[n] = pieceEdge{pixels, at, row, high, s}
		n++
	}
	side(true, false, b.Y0, b.X0, b.X1)
	side(true, true, b.Y1, b.X0, b.X1)
	side(false, false, b.X0, b.Y0, b.Y1)
	side(false, true, b.X1, b.Y0, b.Y1)
	c.forgetPieces(r, nil)
	if excess := len(c.pieces) + n - maxPieceEdges; excess > 0 {
		c.pieces = c.pieces[:copy(c.pieces, c.pieces[excess:])]
	}
	c.pieces = append(c.pieces, edges[:n]...)
}
