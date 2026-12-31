package render

import (
	"cmp"
	"math/bits"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"pugarte7pdf/pdf"
)

// cmap: de los bytes de una cadena a los CID de una fuente Type0 (9.7.5).
type cmap struct {
	espacios  []espacioCod
	porLargo  *indiceEspacios
	rangos    []rangoCID // ordenados por (n, lo)
	notdef    []rangoCID // también, pero todos los códigos de cada uno van al mismo CID
	padre     *cmap      // de dónde salen los códigos que no están en rangos ni en notdef
	forma     int        // si no es 0, los códigos son caracteres (ver character) y van a padre en UTF-32
	coleccion string     // de Adobe, la de sus CID, si se sabe
	vertical  bool
	identico  bool // códigos de dos bytes que ya son el CID
}

type espacioCod struct {
	n      int
	lo, hi uint32
}

type rangoCID struct {
	n      int
	lo, hi uint32
	cid    int // -1: sin CID, aunque padre lo tenga
}

// baseUni: los códigos de una fuente Type0 a partir de este son caracteres (r + baseUni) que su colección no tiene, y no CID.
const baseUni = 1 << 24

// dosBytes: los códigos de Identity-H, y de un CMap que no los dice.
var (
	dosBytes       = []espacioCod{{2, 0, 0xFFFF}}
	indiceDosBytes = sync.OnceValue(func() *indiceEspacios { return indexarEspacios(dosBytes) })
	identidades    = sync.OnceValue(func() (l [2]*cmap) { // Identity-H e Identity-V
		for i := range l {
			l[i] = &cmap{espacios: dosBytes, porLargo: indiceDosBytes(), rangos: []rangoCID{{2, 0, 0xFFFF, 0}}, identico: true, vertical: i == 1}
		}
		return l
	})
)

// Lo que se lee del texto de un CMap o de un /ToUnicode. Los de Adobe no pasan de 0,4 MB, y ninguno de verdad se comprime tanto como
// vecesCMap: a los que sí, se les da sobraCMap de más, y sobraCMaps entre todos los del documento.
const (
	maxTextoCMap = 16 << 20
	vecesCMap    = 20
	sobraCMap    = 1 << 20
	sobraCMaps   = 64 << 20
)

type claveSobra struct{} // en pdf.Doc.Aparte: lo gastado de sobraCMaps

func textoCMap(d *pdf.Doc, s *pdf.Stream) []byte {
	v, _ := d.Aparte.LoadOrStore(claveSobra{}, new(atomic.Int64))
	gastado := v.(*atomic.Int64)
	suyo := min(vecesCMap*len(s.Raw), maxTextoCMap)
	b, _ := pdf.DecodificarHasta(s, d, suyo+max(0, min(sobraCMap, sobraCMaps-int(gastado.Load()))))
	gastado.Add(int64(max(0, len(b)-suyo)))
	return b
}

// porDocumento da lo que ya se hizo en d con esa clave o, si es la primera vez, lo hace: lo que comparten miles de fuentes se lee
// una vez.
func porDocumento[K comparable, V any](d *pdf.Doc, k K, hacer func() V) V {
	v, ok := d.Aparte.Load(k)
	if !ok {
		v, _ = d.Aparte.LoadOrStore(k, hacer())
	}
	return v.(V)
}

// leerCMap lee /Encoding de una fuente Type0: un nombre predefinido o un CMap incrustado. De los predefinidos
// los que no se conocen se leen como Identity.
func leerCMap(d *pdf.Doc, o any, prof int) *cmap {
	s, ok := d.Resolver(o).(*pdf.Stream)
	if !ok {
		n := string(d.Nombre(o))
		if c := predefinedCMap(n); c != nil {
			return c
		}
		if strings.HasSuffix(n, "-V") {
			return identidades()[1]
		}
		return identidades()[0]
	}
	type clave struct {
		s    *pdf.Stream
		prof int
	}
	return porDocumento(d, clave{s, prof}, func() *cmap { return leerIncrustado(d, s, prof) })
}

func leerIncrustado(d *pdf.Doc, s *pdf.Stream, prof int) *cmap {
	c := &cmap{}
	if v, ok := pdf.Int(d.Resolver(s.Dict["WMode"])); ok {
		c.vertical = v == 1
	}
	u, escrito := s.Dict["UseCMap"], c.leer(textoCMap(d, s))
	if u == nil && (strings.HasPrefix(escrito, "Identity-") || predefinedCMap(escrito) != nil) {
		u = pdf.Name(escrito) // tenía que estar también en el diccionario (9.7.5.4), pero hay quien no lo pone
	}
	if u != nil && prof < 8 {
		c.padre = leerCMap(d, u, prof+1)
		c.espacios = append(c.espacios, c.padre.espacios...)
		c.coleccion = c.padre.coleccion
	}
	c.rangos, c.notdef = sinSolapes(c.rangos, true), sinSolapes(c.notdef, false)
	if len(c.espacios) == 0 {
		c.espacios, c.porLargo = dosBytes, indiceDosBytes()
	} else {
		c.porLargo = indexarEspacios(c.espacios)
	}
	return c
}

// sinSolapes ordena los rangos por (n, lo) y corta los que se pisan: en cada código manda el último que se definió. sube dice si
// el CID aumenta con el código a lo largo de un rango.
func sinSolapes(r []rangoCID, sube bool) []rangoCID {
	cidEn := func(e *rangoCID, v uint64) int {
		if sube {
			return e.cid + int(v-uint64(e.lo))
		}
		return e.cid
	}
	type orden struct {
		rangoCID
		k int // puesto en que se definió
	}
	v := make([]orden, 0, len(r))
	for k, e := range r {
		if e.lo <= e.hi {
			v = append(v, orden{e, k})
		}
	}
	sort.Slice(v, func(i, j int) bool {
		a, b := &v[i], &v[j]
		if a.n != b.n {
			return a.n < b.n
		}
		return a.lo < b.lo || a.lo == b.lo && a.k < b.k
	})
	sal := make([]rangoCID, 0, len(v))
	// Barrido de menor a mayor. vivos es un montículo con los rangos empezados, el definido más tarde arriba; los que ya
	// han acabado se quitan al llegar arriba.
	var vivos []orden
	meter := func(e orden) {
		vivos = append(vivos, e)
		for i := len(vivos) - 1; i > 0 && vivos[(i-1)/2].k < vivos[i].k; i = (i - 1) / 2 {
			vivos[i], vivos[(i-1)/2] = vivos[(i-1)/2], vivos[i]
		}
	}
	quitar := func() {
		u := len(vivos) - 1
		vivos[0] = vivos[u]
		vivos = vivos[:u]
		for i := 0; ; {
			m := i
			for h := 2*i + 1; h <= 2*i+2 && h < u; h++ {
				if vivos[h].k > vivos[m].k {
					m = h
				}
			}
			if m == i {
				return
			}
			vivos[i], vivos[m] = vivos[m], vivos[i]
			i = m
		}
	}
	for i := 0; i < len(v); {
		n, pos := v[i].n, uint64(v[i].lo)
		vivos = vivos[:0]
		for {
			for ; i < len(v) && v[i].n == n && uint64(v[i].lo) <= pos; i++ {
				meter(v[i])
			}
			for len(vivos) > 0 && uint64(vivos[0].hi) < pos {
				quitar()
			}
			hayMas := i < len(v) && v[i].n == n
			if len(vivos) == 0 {
				if !hayMas {
					break
				}
				pos = uint64(v[i].lo)
				continue
			}
			e := vivos[0]
			fin := uint64(e.hi)
			if hayMas {
				fin = min(fin, uint64(v[i].lo)-1)
			}
			cid := cidEn(&e.rangoCID, pos)
			if u := len(sal) - 1; u >= 0 && sal[u].n == n && uint64(sal[u].hi)+1 == pos && cidEn(&sal[u], pos) == cid {
				sal[u].hi = uint32(fin)
			} else {
				sal = append(sal, rangoCID{n, uint32(pos), uint32(fin), cid})
			}
			pos = fin + 1
		}
	}
	return sal
}

func numeroHex(s string) uint32 {
	var v uint32
	for i := 0; i < len(s); i++ {
		v = v<<8 | uint32(s[i])
	}
	return v
}

// leer interpreta las secciones codespacerange, cidrange, cidchar, notdefrange y notdefchar, y /WMode. usa es el CMap del que parte.
func (c *cmap) leer(b []byte) (usa string) {
	const maxRangos = 1 << 20
	seccion := ""
	var cad []string
	nombre := ""
	for i := pdf.SaltarBlancos(b, 0); i < len(b); i = pdf.SaltarBlancos(b, i) {
		switch ch := b[i]; {
		case ch == '<' && i+1 < len(b) && b[i+1] != '<':
			s, j := pdf.LeerHex(b, i)
			i = j
			if len(s) < 1 || len(s) > 4 {
				cad = cad[:0]
				continue
			}
			if len(cad) < 3 { // con más de dos ya no vale
				cad = append(cad, string(s))
			}
			if seccion == "espacio" && len(cad) == 2 {
				if len(cad[0]) == len(cad[1]) && len(c.espacios) < maxRangosCodigo {
					c.espacios = append(c.espacios, espacioCod{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[1])})
				}
				cad = cad[:0]
			}
		case ch == '/':
			n, j := pdf.LeerNombre(b, i)
			nombre, i = string(n), j
		case ch == '(':
			_, i = pdf.LeerLiteral(b, i)
		case ch == '-' || ch >= '0' && ch <= '9':
			v, j, ok := pdf.LeerNumero(b, i)
			if !ok {
				i++
				continue
			}
			i = j
			n, _ := pdf.Int(v)
			if nombre == "WMode" {
				c.vertical = n == 1
				nombre = ""
			}
			if len(c.rangos)+len(c.notdef) < maxRangos && n >= 0 {
				l := &c.rangos
				if seccion == "norango" || seccion == "nochar" {
					l = &c.notdef
				}
				switch {
				case strings.HasSuffix(seccion, "rango") && len(cad) == 2 && len(cad[0]) == len(cad[1]):
					*l = append(*l, rangoCID{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[1]), n})
				case strings.HasSuffix(seccion, "char") && len(cad) == 1:
					*l = append(*l, rangoCID{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[0]), n})
				}
			}
			cad = cad[:0]
		case pdf.EsRegular(ch):
			j := i
			for j < len(b) && pdf.EsRegular(b[j]) {
				j++
			}
			switch string(b[i:j]) {
			case "usecmap":
				usa = nombre
			case "begincodespacerange":
				seccion = "espacio"
			case "begincidrange":
				seccion = "rango"
			case "begincidchar":
				seccion = "char"
			case "beginnotdefrange":
				seccion = "norango"
			case "beginnotdefchar":
				seccion = "nochar"
			case "endcodespacerange", "endcidrange", "endcidchar", "endnotdefrange", "endnotdefchar":
				seccion = ""
			}
			cad = cad[:0]
			nombre = ""
			i = j
		default:
			i++
		}
	}
	return usa
}

// siguiente lee un código al principio de s: su CID y cuántos bytes ocupa.
func (c *cmap) siguiente(s []byte) (cid, n int) {
	if c.identico && len(s) > 1 {
		return int(s[0])<<8 | int(s[1]), 2
	}
	n, vale := c.porLargo.largo(s)
	n = min(n, len(s))
	v := codigoDe(s[:n])
	if vale {
		if g, ok := c.buscar(n, v); ok {
			return g, n
		}
	}
	if g, ok := c.sinGlifo(n, v); ok {
		return g, n
	}
	if r, ok := c.caracter(n, v); vale && ok {
		return baseUni + int(r), n
	}
	return 0, n
}

func codigoDe(s []byte) (v uint32) {
	for _, b := range s {
		v = v<<8 | uint32(b)
	}
	return v
}

// codigo es siguiente para una fuente: si va incrustada y no tiene el glifo de ese CID, da el que dice el CMap para esos casos y, si
// tampoco lo tiene, el CID 0 (9.7.6.3).
func (f *Tipo) codigo(s []byte) (cid, n int) {
	cid, n = f.cm.siguiente(s)
	if g, ok := f.cm.sinGlifo(n, codigoDe(s[:n])); ok && !f.tieneCID(cid) {
		if cid = g; !f.tieneCID(g) {
			cid = 0
		}
	}
	return cid, n
}

// tieneCID: la fuente tiene un glifo para ese CID. De una que no va incrustada no se sabe, y se da por hecho.
func (f *Tipo) tieneCID(cid int) bool {
	if f.susti || f.deAsia {
		return true
	}
	if f.prog != nil && f.prog.cids != nil {
		return cid == 0 || f.prog.glifoCID(cid) != 0
	}
	gid := cid
	if f.cidGid != nil && cid > 0 {
		if cid >= len(f.cidGid) || f.cidGid[cid] == 0 {
			return false
		}
		gid = int(f.cidGid[cid])
	}
	if f.prog != nil {
		return gid < len(f.prog.cs)
	}
	return f.sf != nil && gid < f.sf.ng
}

// maxRangosCodigo: los rangos de códigos que se leen de un CMap. Los de verdad tienen unos pocos.
const maxRangosCodigo = 1 << 18

// indiceEspacios dice cuánto ocupa cada código sin mirar los rangos uno a uno. Cada rango es un bit, y van del de códigos más
// cortos al de más largos.
type indiceEspacios struct {
	hasta [5]int // dónde acaban los rangos de códigos de n octetos
	pal   int    // palabras de cada fila
	// filas: por cada posición y cada octeto (256: ya no hay más), qué rangos lo admiten ahí. Los de códigos más cortos admiten
	// cualquiera.
	filas []uint64
	tramo [2][257][2]int // en las dos primeras posiciones, las palabras de la fila que no son cero
}

func (ix *indiceEspacios) fila(p, b int) []uint64 {
	return ix.filas[(257*p+b)*ix.pal:][:ix.pal]
}

func indexarEspacios(l []espacioCod) *indiceEspacios {
	l = slices.Clone(l[:min(len(l), maxRangosCodigo)])
	slices.SortFunc(l, func(a, b espacioCod) int {
		return cmp.Or(cmp.Compare(a.n, b.n), cmp.Compare(a.lo, b.lo), cmp.Compare(a.hi, b.hi))
	})
	l = slices.Compact(l)
	ix := &indiceEspacios{pal: (len(l) + 63) / 64}
	ix.filas = make([]uint64, 4*257*ix.pal)
	// Primero solo dónde empieza y dónde acaba cada uno; luego se llena lo de en medio.
	for i, e := range l {
		for n := e.n; n < len(ix.hasta); n++ {
			ix.hasta[n] = i + 1
		}
		for p := range 4 {
			a, b := 0, 257
			if p < e.n {
				k := 8 * (e.n - 1 - p)
				a, b = int(e.lo>>k&0xFF), int(e.hi>>k&0xFF)+1
			}
			if a < b {
				ix.fila(p, a)[i>>6] ^= 1 << (i & 63)
			}
			if a < b && b <= 256 {
				ix.fila(p, b)[i>>6] ^= 1 << (i & 63)
			}
		}
	}
	for p := range 4 {
		var antes []uint64
		for b := range 257 {
			f := ix.fila(p, b)
			for w, x := range antes {
				f[w] ^= x
			}
			antes = f
			if p < len(ix.tramo) {
				t := &ix.tramo[p][b]
				for t[0] < len(f) && f[t[0]] == 0 {
					t[0]++
				}
				for t[1] = len(f); t[1] > t[0] && f[t[1]-1] == 0; t[1]-- {
				}
			}
		}
	}
	return ix
}

// largo da los octetos del código con que empieza s, y si está en algún rango. Si no, son los del rango que admite más octetos
// del principio, y de esos el de códigos más cortos (9.7.6.3).
func (ix *indiceEspacios) largo(s []byte) (n int, vale bool) {
	b := [4]int{256, 256, 256, 256}
	for p := range min(len(s), 4) {
		b[p] = int(s[p])
	}
	de := func(w int, x uint64) int {
		i, n := w<<6+bits.TrailingZeros64(x), 1
		for ix.hasta[n] <= i {
			n++
		}
		return n
	}
	t, u := ix.tramo[0][b[0]], ix.tramo[1][b[1]]
	f0, f1, f2, f3 := ix.fila(0, b[0]), ix.fila(1, b[1]), ix.fila(2, b[2]), ix.fila(3, b[3])
	dos, tres := 0, 0
	for w := max(t[0], u[0]); w < min(t[1], u[1]); w++ {
		x := f0[w] & f1[w]
		if x == 0 {
			continue
		}
		if dos == 0 {
			dos = de(w, x)
		}
		if x &= f2[w]; x == 0 {
			continue
		}
		if tres == 0 {
			tres = de(w, x)
		}
		if x &= f3[w]; x != 0 {
			return de(w, x), true
		}
	}
	switch {
	case tres > 0:
		return tres, false
	case dos > 0:
		return dos, false
	case t[0] < t[1]:
		return de(t[0], f0[t[0]]), false
	}
	return de(0, 1), false
}

// rangoCon da el rango en que cae el código v, de n bytes, o nil.
func rangoCon(r []rangoCID, n int, v uint32) *rangoCID {
	k := sort.Search(len(r), func(i int) bool { return r[i].n > n || r[i].n == n && r[i].lo > v })
	if k == 0 || r[k-1].n != n || r[k-1].hi < v {
		return nil
	}
	return &r[k-1]
}

// buscar da el CID del código v, de n bytes.
func (c *cmap) buscar(n int, v uint32) (int, bool) {
	for ; c != nil; c = c.padre {
		if c.forma != 0 {
			var ok bool
			if v, ok = character(c.forma, n, v); !ok {
				return 0, false
			}
			n = 4
		}
		if e := rangoCon(c.rangos, n, v); e != nil {
			return e.cid + int(v-e.lo), e.cid >= 0
		}
	}
	return 0, false
}

// sinGlifo da el CID que se enseña si el código v, de n bytes, no tiene CID o la fuente no tiene su glifo.
func (c *cmap) sinGlifo(n int, v uint32) (int, bool) {
	for ; c != nil; c = c.padre {
		if e := rangoCon(c.notdef, n, v); e != nil {
			return e.cid, true
		}
	}
	return 0, false
}

// caracter da el del código v, de n bytes, si este CMap o de los que sale va por caracteres.
func (c *cmap) caracter(n int, v uint32) (uint32, bool) {
	for ; c != nil; c = c.padre {
		if c.forma != 0 {
			return character(c.forma, n, v)
		}
	}
	return 0, false
}
