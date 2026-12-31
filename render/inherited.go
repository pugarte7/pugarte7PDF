package render

import (
	"maps"
	"reflect"
	"sync/atomic"
	"unsafe"

	"pugarte7pdf/pdf"
)

// inheritedResources serves the forms and Type 3 fonts that have no /Resources: they find their names in those of the page (ISO 32000-1,
// 7.8.3).
type inheritedResources struct {
	page   pdf.Dict
	joined map[unsafe.Pointer]pdf.Dict // by the resources of who uses them (with Caches.mu held)
	names  int                         // joined so far
	copies atomic.Bool                 // a copy that is kept for other pages may have names of this one
}

// maxJoinedNames bounds the work of a page made of many forms with many names.
const maxJoinedNames = 1 << 20

// startPage takes the resources of the page that is going to be drawn.
func (c *Caches) startPage(resources pdf.Dict) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &c.inherited
	if r.copies.Swap(false) {
		c.cadaEntrada(func(v guardable, remove func()) {
			switch v.(type) {
			case *tesela, *Lienzo:
				remove()
			}
		})
	}
	r.page, r.joined, r.names = resources, nil, 0
}

// inheritedResources gives those for what has none and is used here: those of the page and, for the names it lacks, the ones in use,
// where other readers look.
func (it *Interprete) inheritedResources() pdf.Dict {
	c, used := it.c, it.recursos
	r := &c.inherited
	if it.enCopia {
		r.copies.Store(true)
	}
	at := reflect.ValueOf(used).UnsafePointer()
	if r.page == nil || at == reflect.ValueOf(r.page).UnsafePointer() {
		return used
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if j := r.joined[at]; j != nil {
		return j
	}
	j := maps.Clone(r.page)
	for kind, v := range used {
		other, own := it.doc.Dic(v), it.doc.Dic(j[kind])
		if len(other) == 0 {
			continue
		}
		if len(own) == 0 {
			j[kind] = other
			continue
		}
		if r.names += len(other) + len(own); r.names > maxJoinedNames {
			return r.page
		}
		both := make(pdf.Dict, len(other)+len(own))
		maps.Copy(both, other)
		maps.Copy(both, own)
		j[kind] = both
	}
	if r.joined == nil {
		r.joined = map[unsafe.Pointer]pdf.Dict{}
	}
	r.joined[at], r.joined[reflect.ValueOf(j).UnsafePointer()] = j, j
	return j
}
