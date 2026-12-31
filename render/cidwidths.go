package render

import "pugarte7pdf/pdf"

// byCID has what a font says of some of its CIDs, by ranges: a few bytes of /W or /W2 can give the same to all of them.
type byCID[V comparable] struct {
	ranges []rangoCID // its cid is the place in values
	values []V
}

// set gives v to the CIDs from first to last.
func (t *byCID[V]) set(first, last int, v V) {
	if first, last = max(first, 0), min(last, maxCID); first > last {
		return
	}
	k := len(t.values) - 1
	if k < 0 || t.values[k] != v {
		t.values = append(t.values, v)
		k++
	} else if e := &t.ranges[len(t.ranges)-1]; int(e.hi)+1 == first {
		e.hi = uint32(last)
		return
	}
	t.ranges = append(t.ranges, rangoCID{0, uint32(first), uint32(last), k})
}

func (t *byCID[V]) get(cid int) (v V, ok bool) {
	if t != nil {
		if e := rangoCon(t.ranges, 0, uint32(cid)); e != nil {
			return t.values[e.cid], true
		}
	}
	return v, false
}

// cidWidths reads /W (9.7.4.3): first [w ...] or first last w, in thousandths.
func cidWidths(d *pdf.Doc, o any) *byCID[float64] {
	return cidMetrics(d, o, 1, func(v []float64) float64 { return v[0] })
}

// cidVertical reads /W2, the vertical advance and the position vector: first [w1 vx vy ...] or first last w1 vx vy.
func cidVertical(d *pdf.Doc, o any) *byCID[[3]float64] {
	return cidMetrics(d, o, 3, func(v []float64) [3]float64 { return [3]float64(v) })
}

func cidMetrics[V comparable](d *pdf.Doc, o any, n int, value func([]float64) V) *byCID[V] {
	a := d.Arr(o)
	if len(a) == 0 {
		return nil
	}
	type key struct{ array *any } // many fonts can share it
	return porDocumento(d, key{&a[0]}, func() *byCID[V] {
		t := &byCID[V]{}
		for len(a) >= 2 {
			first, ok := pdf.Int(d.Resolver(a[0]))
			if !ok {
				break
			}
			if list, ok := d.Resolver(a[1]).(pdf.Array); ok {
				for v := d.Nums(list); len(v) >= n; v = v[n:] {
					t.set(first, first, value(v[:n]))
					first++
				}
				a = a[2:]
				continue
			}
			if len(a) < 2+n {
				break
			}
			last, _ := pdf.Int(d.Resolver(a[1]))
			t.set(first, last, value(d.Nums(a[2:2+n])))
			a = a[2+n:]
		}
		t.ranges = sinSolapes(t.ranges, false)
		return t
	})
}
