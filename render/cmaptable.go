package render

import (
	"bytes"
	"compress/flate"
	_ "embed"
	"encoding/binary"
	"io"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
)

// The predefined CMaps (9.7.5.2), from Adobe's cmap-resources. herramientas/cmaps.py writes the file and explains its format.
//
//go:embed cmaps.bin
var cmapsBin []byte

// adobeCMaps has them by name. Each one is inflated when a font asks for it, and all the fonts share it.
var adobeCMaps = sync.OnceValue(func() map[string]func() *cmap {
	b := cmapsBin
	num := func() int {
		v, n := binary.Uvarint(b)
		b = b[n:]
		return int(v)
	}
	text := func() []byte {
		n := num()
		s := b[:n]
		b = b[n:]
		return s
	}
	sets := make([][]rangoCID, num())
	for i := range sets {
		sets[i] = make([]rangoCID, num())
		for k := range sets[i] {
			sets[i][k] = rangoCID{num(), uint32(num()), uint32(num()), num()}
		}
	}
	tables := make([]func() *cmap, num())
	for i := range tables {
		base, data := num(), text()
		tables[i] = sync.OnceValue(func() *cmap {
			t := &cmap{rangos: tableRanges(data)}
			if base > 0 {
				t.padre = tables[base-1]()
			}
			return t
		})
	}
	names := make(map[string]func() *cmap)
	for range num() {
		name, collection, table := string(text()), string(text()), tables[num()]
		form, wmode, spaces, notdef := num(), num(), sets[num()], sets[num()]
		names[name] = sync.OnceValue(func() *cmap {
			c := &cmap{padre: table(), notdef: notdef, forma: form, coleccion: collection, vertical: wmode == 1}
			for _, r := range spaces {
				c.espacios = append(c.espacios, espacioCod{r.n, r.lo, r.hi})
			}
			c.porLargo = indexarEspacios(c.espacios)
			return c
		})
	}
	return names
})

// predefinedCMap gives the CMap of that name, or nil if it is not one of Adobe's.
func predefinedCMap(name string) *cmap {
	if c := adobeCMaps()[name]; c != nil {
		return c()
	}
	return nil
}

// tableRanges reads the ranges of a table of the file.
func tableRanges(data []byte) []rangoCID {
	b, _ := io.ReadAll(flate.NewReader(bytes.NewReader(data)))
	num := func() uint32 {
		v, n := binary.Uvarint(b)
		b = b[n:]
		return uint32(v)
	}
	var many [4]int
	total := 0
	for i := range many {
		many[i] = int(num())
		total += many[i]
	}
	l := make([]rangoCID, 0, total)
	for i, m := range many {
		for range m {
			l = append(l, rangoCID{n: i + 1})
		}
	}
	for i := range l {
		l[i].lo = num()
	}
	for i := range l {
		if i > 0 && l[i-1].n == l[i].n {
			l[i].lo += l[i-1].hi + 1
		}
		l[i].hi = l[i].lo + num()
	}
	next := 0
	for i := range l {
		r := &l[i]
		v := int(num())
		if v == 0 {
			r.cid = -1
			continue
		}
		v--
		r.cid = next + (v>>1 ^ -(v & 1))
		next = r.cid + int(r.hi-r.lo) + 1
	}
	return l
}

// character gives the character of a code of n bytes: form 1 is UTF-16 (and UCS-2), 2 UTF-8, 3 UTF-32.
func character(form, n int, code uint32) (r uint32, ok bool) {
	switch {
	case form == 1 && n == 2:
		return code, true
	case form == 1 && n == 4:
		c := utf16.DecodeRune(rune(code>>16), rune(code&0xFFFF))
		return uint32(c), c != utf8.RuneError
	case form == 2:
		s := binary.BigEndian.AppendUint32(nil, code)[4-n:]
		c, k := utf8.DecodeRune(s)
		return uint32(c), k == n && (c != utf8.RuneError || n == 3)
	}
	return code, form == 3 && n == 4
}

// For each collection, the CMaps that tell the character of its CIDs, the best one first: by character the horizontal and then the
// vertical forms, and one with the ASCII of half the width.
var collectionCMaps = map[string][]string{
	"Japan1": {"UniJIS-UTF16-H", "UniJIS-UTF16-V", "90ms-RKSJ-H"},
	"GB1":    {"UniGB-UTF16-H", "UniGB-UTF16-V", "GBK-EUC-H"},
	"CNS1":   {"UniCNS-UTF16-H", "UniCNS-UTF16-V", "ETen-B5-H"},
	"Korea1": {"UniKS-UTF16-H", "UniKS-UTF16-V", "KSC-EUC-H"},
	"KR":     {"UniAKR-UTF16-H"},
	"Manga1": {"UniManga-UTF16-H"},
	"Japan2": {"UniHojo-UTF16-H"},
}

var collectionRunes sync.Map // collection -> func() []rune

// cidRunes gives the character of each CID of a collection, 0 if it has none; nil if the collection is not one of Adobe's.
func cidRunes(collection string) []rune {
	names := collectionCMaps[collection]
	if names == nil {
		return nil
	}
	f, _ := collectionRunes.LoadOrStore(collection, sync.OnceValue(func() []rune {
		t := make([]rune, maxCID+1)
		// The radicals (2E80 to 2FDF) go last: they share the CID of an ideograph, which is the one that fonts have.
		for _, radicals := range []bool{false, true} {
			for _, name := range names {
				for c := predefinedCMap(name); c != nil; c = c.padre {
					for _, r := range c.rangos {
						if r.cid < 0 || r.n != 4 && (r.n != 1 || r.lo < ' ' || r.hi > '~') {
							continue
						}
						for v := r.lo; v <= r.hi; v++ {
							if k := r.cid + int(v-r.lo); t[k] == 0 && (v >= 0x2E80 && v <= 0x2FDF) == radicals {
								t[k] = rune(v)
							}
						}
					}
				}
			}
		}
		return t
	}))
	return f.(func() []rune)()
}
