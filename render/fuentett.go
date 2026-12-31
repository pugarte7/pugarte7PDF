package render

import (
	"encoding/binary"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"pugarte7pdf/pdf"
)

// Fuentes TrueType. Quien hace un PDF suele recortarlas a los glifos que usa y quitarles las tablas que PDF no pide (ISO
// 32000-1, 9.9: sin cmap, post, name ni OS/2), y las hay sin alinear, con algún byte de más o con tablas que no concuerdan.
// sfnt, pensado para fuentes instaladas, las rechaza enteras. Aquí cada tabla se lee por su cuenta, y lo que falte o esté
// mal solo se nota en lo suyo.

// tablasTT son las tablas de una fuente sfnt; las que se salen del fichero, recortadas.
type tablasTT map[string][]byte

func leerTablasTT(b []byte) tablasTT {
	t := tablasTT{}
	directorioTT(b, func(nombre string, o, l int) {
		if _, ya := t[nombre]; !ya && o < len(b) {
			t[nombre] = b[o:min(o+l, len(b))]
		}
	})
	return t
}

// directorioTT da a ver el nombre, el sitio y el largo de cada tabla de b, quepan o no.
func directorioTT(b []byte, ver func(nombre string, o, l int)) {
	if len(b) < 12 {
		return
	}
	be := binary.BigEndian
	dir := 0
	if string(b[:4]) == "ttcf" && len(b) >= 16 { // colección: la primera fuente
		if dir = int(be.Uint32(b[12:])); dir+12 > len(b) {
			return
		}
	}
	n := int(be.Uint16(b[dir+4:]))
	for i := 0; i < n && dir+28+16*i <= len(b); i++ {
		e := b[dir+12+16*i:]
		ver(string(e[:4]), int(be.Uint32(e[8:])), int(be.Uint32(e[12:])))
	}
}

// enormes: de una en una, las fuentes que ya se descomprimen entre todos los núcleos y las que crecen sin medida.
var enormes sync.Mutex

// leerPrograma descomprime el programa de una fuente. Si da mucho más de lo que ocupa, solo hasta donde acaba su última
// tabla: las hay con cientos de megas de ceros detrás.
func leerPrograma(d *pdf.Doc, s *pdf.Stream) ([]byte, error) {
	grande := len(s.Raw) > 2<<20
	if grande {
		enormes.Lock()
		defer enormes.Unlock()
	}
	tope := max(4<<20, 8*len(s.Raw))
	b, err := pdf.DecodificarHasta(s, d, tope)
	if err != nil || len(b) < tope {
		return b, err
	}
	fin := 0
	directorioTT(b, func(nombre string, o, l int) {
		switch nombre {
		case "CFF ", "cmap", "cvt ", "fpgm", "glyf", "head", "hhea", "hmtx", "loca", "maxp", "post", "prep":
			fin = max(fin, o+l)
		}
	})
	if fin = min(fin, s.Tope()); fin == 0 { // no es una sfnt, y las demás no se comprimen tanto
		fin = len(b)
	}
	if fin > len(b) {
		if !grande {
			enormes.Lock()
			defer enormes.Unlock()
		}
		if b, err = pdf.DecodificarHasta(s, d, fin); err != nil {
			return nil, err
		}
	}
	return slices.Clone(b[:min(fin, len(b))]), nil
}

// truetype es una fuente sfnt abierta.
type truetype struct {
	t        tablasTT
	ng, upem int
	cmaps    *cmapsTT
	nombres  func() map[string]int // el glifo de cada nombre de post
	montada  bool                  // sus glifos ya salen en su sitio (ver ttprograma.go)
	cff      *sfnt.Font            // OpenType con CFF: sus contornos los da sfnt
	ocupa    int                   // octetos del programa, si va incrustado, y de lo que se ha rehecho
}

// abrirTrueType abre una fuente sfnt, o da nil si le falta algo sin lo que no hay glifos. Devuelve también sus cmap.
func abrirTrueType(b []byte, pasos *atomic.Int64) (*truetype, *cmapsTT) {
	be := binary.BigEndian
	t := leerTablasTT(b)
	f := &truetype{t: t, cmaps: leerCmapsTT(t["cmap"])}
	if head, maxp := t["head"], t["maxp"]; t["CFF "] != nil && (t["loca"] == nil || string(b[:4]) == "OTTO") {
		var err error
		if f.cff, err = sfnt.Parse(b); err != nil {
			return nil, nil
		}
		f.ng, f.upem = f.cff.NumGlyphs(), int(f.cff.UnitsPerEm())
	} else if t["loca"] != nil && len(head) >= 52 && len(maxp) >= 6 {
		f.ng, f.upem = int(be.Uint16(maxp[4:])), int(be.Uint16(head[18:]))
		t.completarLoca(b, f.ng)
		if be.Uint16(head[50:]) == 0 && t.locaLarga(f.ng) {
			t["head"] = slices.Clone(head)
			t["head"][51] = 1
		}
	}
	if f.ng == 0 || f.upem < 16 || f.upem > 16384 { // los límites de head: fuera de ellos, letras como la página o como un punto
		return nil, nil
	}
	if f.cff == nil {
		if h := t.montar(pasos); h != nil {
			f.t, f.montada, f.ocupa = h, true, len(h["glyf"])
		}
	}
	f.nombres = sync.OnceValue(func() map[string]int { return nombresPost(t["post"], f.ng) })
	return f, f.cmaps
}

// completarLoca: el directorio puede dar a loca menos de lo que mide. Sigue hasta donde pide maxp, si antes no empieza otra tabla.
func (t tablasTT) completarLoca(b []byte, ng int) {
	largo, ini, fin := 2*(ng+1), -1, len(b)
	if binary.BigEndian.Uint16(t["head"][50:]) != 0 {
		largo *= 2
	}
	if len(t["loca"]) >= largo {
		return
	}
	directorioTT(b, func(nombre string, o, _ int) {
		if nombre == "loca" && ini < 0 && o < len(b) {
			ini = o
		}
	})
	directorioTT(b, func(_ string, o, _ int) {
		if o > ini {
			fin = min(fin, o)
		}
	})
	if ini+largo <= fin {
		t["loca"] = b[ini : ini+largo]
	}
}

// locaLarga dice si loca, que según head tiene posiciones de 16 bits, las tiene de 32: solo así están en orden y dentro de
// glyf.
func (t tablasTT) locaLarga(ng int) bool {
	be := binary.BigEndian
	loca, glyf := t["loca"], t["glyf"]
	if len(loca) < 4*(ng+1) {
		return false
	}
	corta, larga := true, true
	for i := range ng {
		corta = corta && be.Uint16(loca[2*i:]) <= be.Uint16(loca[2*i+2:])
		larga = larga && be.Uint32(loca[4*i:]) <= be.Uint32(loca[4*i+4:])
	}
	return !corta && larga && int(be.Uint32(loca[4*ng:])) <= len(glyf)
}

// medidas da el avance y el margen izquierdo de un glifo, 0 si solo falta el margen; hay es falso si la fuente no los trae, o
// hmtx se corta antes: el avance es entonces el del último que haya.
func (t tablasTT) medidas(g int) (av, margen int, hay bool) {
	be := binary.BigEndian
	hhea, hmtx := t["hhea"], t["hmtx"]
	if len(hhea) < 36 {
		return 0, 0, false
	}
	n := int(be.Uint16(hhea[34:]))
	suyo := min(g, n-1) // los últimos comparten avance
	k := min(suyo, len(hmtx)/4-1)
	if k < 0 {
		return 0, 0, false
	}
	o := 4*k + 2
	if g >= n {
		o = 4*n + 2*(g-n)
	}
	if hay = k == suyo; hay && o+2 <= len(hmtx) {
		margen = int(int16(be.Uint16(hmtx[o:])))
	}
	return int(be.Uint16(hmtx[4*k:])), margen, hay
}

// avance del glifo g, en unidades de la fuente.
func (f *truetype) avance(g int) float64 {
	av, _, _ := f.t.medidas(g)
	return float64(av)
}

// mide dice si la fuente tiene los anchos t, los de una de las 14 estándar.
func (f *truetype) mide(t *[256]uint16) bool {
	for _, c := range "Mn" {
		if math.Abs(f.avance(f.cmaps.runa(c))/float64(f.upem)*1000-float64(t[c])) > 2 {
			return false
		}
	}
	return true
}

// contorno da el glifo g a esas escalas por unidad de la fuente; vacío si está roto.
func (f *truetype) contorno(g int, ex, ey float64) *Trazado {
	if g < 0 || g >= f.ng {
		return &Trazado{}
	}
	if f.cff != nil {
		return contornoSfnt(f.cff, g, ex, ey)
	}
	m := maquinaTT{t: f.t, pasos: maxPasosGlifo}
	z, fan, err := m.glifo(g, 0)
	if err != nil {
		return &Trazado{}
	}
	dx := -fan[0].x // desde su origen
	if f.montada {
		dx = 0
	}
	return z.trazado(dx, ex/64, ey/64)
}

// trazado da los contornos de z, desplazados dx y a esas escalas.
func (z *zonaTT) trazado(dx, ex, ey float64) *Trazado {
	curvas := 0
	for _, c := range z.curva {
		if !c {
			curvas++
		}
	}
	n := len(z.act) + 3*len(z.fin)
	tr := &Trazado{Ops: make([]uint8, 0, n), P: make([]float64, 0, 2*n+4*curvas)}
	en := func(p vecTT) vecTT { return vecTT{(p.x + dx) * ex, p.y * ey} }
	medio := func(a, b vecTT) vecTT { return vecTT{(a.x + b.x) / 2, (a.y + b.y) / 2} }
	ini := 0
	for _, fin := range z.fin {
		p, dentro := z.act[ini:fin+1], z.curva[ini:fin+1]
		ini = fin + 1
		// Se empieza en el primer punto o, si es de control, en el segundo; si también, entre los dos.
		n := len(p)
		de, puntos := 0, n-1
		if n == 0 {
			continue
		}
		q := en(p[0])
		if !dentro[0] {
			de = 1 % n
			if dentro[de] {
				q = en(p[de])
			} else {
				q = en(medio(p[0], p[de]))
				de, puntos = 0, n
			}
		}
		tr.Mover(q.x, q.y)
		var control vecTT
		hay := false
		curva := func(c, b vecTT) { // la cuadrática hasta b con control c, como cúbica
			tr.Curva(q.x+2.0/3*(c.x-q.x), q.y+2.0/3*(c.y-q.y), b.x+2.0/3*(c.x-b.x), b.y+2.0/3*(c.y-b.y), b.x, b.y)
			q = b
		}
		primero := q
		for k := 1; k <= puntos; k++ {
			i := (de + k) % n
			switch {
			case dentro[i] && hay:
				curva(en(control), en(p[i]))
				hay = false
			case dentro[i]:
				q = en(p[i])
				tr.Linea(q.x, q.y)
			default:
				if hay {
					curva(en(control), en(medio(control, p[i])))
				}
				control, hay = p[i], true
			}
		}
		if hay {
			curva(en(control), primero)
		} else {
			tr.Linea(primero.x, primero.y)
		}
		tr.Cerrar()
	}
	return tr
}

// contornoSfnt es contorno para los glifos CFF que lee sfnt, pedidos a tantos píxeles como unidades tiene la fuente.
func contornoSfnt(f *sfnt.Font, g int, ex, ey float64) *Trazado {
	tr := &Trazado{}
	var buf sfnt.Buffer
	segs, err := f.LoadGlyph(&buf, sfnt.GlyphIndex(g), fixed.Int26_6(f.UnitsPerEm()), nil)
	if err != nil {
		return tr
	}
	for _, s := range segs {
		var p [6]float64
		for k, a := range s.Args {
			p[2*k], p[2*k+1] = float64(a.X)*ex, -float64(a.Y)*ey // sfnt la da hacia abajo
		}
		switch s.Op {
		case sfnt.SegmentOpMoveTo:
			tr.Cerrar()
			tr.Mover(p[0], p[1])
		case sfnt.SegmentOpLineTo:
			tr.Linea(p[0], p[1])
		case sfnt.SegmentOpCubeTo:
			tr.Curva(p[0], p[1], p[2], p[3], p[4], p[5])
		}
	}
	tr.Cerrar()
	return tr
}

// nombresMac son los de los glifos de las fuentes de Macintosh, a los que se refiere post por su número.
var nombresMac = strings.Fields(`.notdef .null nonmarkingreturn space exclam quotedbl numbersign dollar percent ampersand quotesingle parenleft
parenright asterisk plus comma hyphen period slash zero one two three four five six seven eight nine colon semicolon less equal greater
question at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z bracketleft backslash bracketright asciicircum underscore grave a b c d e f
g h i j k l m n o p q r s t u v w x y z braceleft bar braceright asciitilde Adieresis Aring Ccedilla Eacute Ntilde Odieresis Udieresis
aacute agrave acircumflex adieresis atilde aring ccedilla eacute egrave ecircumflex edieresis iacute igrave icircumflex idieresis ntilde
oacute ograve ocircumflex odieresis otilde uacute ugrave ucircumflex udieresis dagger degree cent sterling section bullet paragraph
germandbls registered copyright trademark acute dieresis notequal AE Oslash infinity plusminus lessequal greaterequal yen mu partialdiff
summation product pi integral ordfeminine ordmasculine Omega ae oslash questiondown exclamdown logicalnot radical florin approxequal Delta
guillemotleft guillemotright ellipsis nonbreakingspace Agrave Atilde Otilde OE oe endash emdash quotedblleft quotedblright quoteleft
quoteright divide lozenge ydieresis Ydieresis fraction currency guilsinglleft guilsinglright fi fl daggerdbl periodcentered quotesinglbase
quotedblbase perthousand Acircumflex Ecircumflex Aacute Edieresis Egrave Iacute Icircumflex Idieresis Igrave Oacute Ocircumflex apple
Ograve Uacute Ucircumflex Ugrave dotlessi circumflex tilde macron breve dotaccent ring cedilla hungarumlaut ogonek caron Lslash lslash
Scaron scaron Zcaron zcaron brokenbar Eth eth Yacute yacute Thorn thorn minus multiply onesuperior twosuperior threesuperior onehalf
onequarter threequarters franc Gbreve gbreve Idotaccent Scedilla scedilla Cacute cacute Ccaron ccaron dcroat`)

// nombresPost da el glifo de cada nombre de una tabla post de la versión 1, que son los de Macintosh, o de la 2, que además
// trae los suyos: cada glifo dice el número de su nombre, y puede haber menos que en la fuente. Si un nombre se repite, vale
// el primero.
func nombresPost(post []byte, ng int) map[string]int {
	be := binary.BigEndian
	r := map[string]int{}
	pon := func(n string, g int) {
		if _, ya := r[n]; !ya {
			r[n] = g
		}
	}
	switch {
	case len(post) >= 4 && be.Uint32(post) == 0x10000:
		for g, n := range nombresMac[:min(len(nombresMac), ng)] {
			pon(n, g)
		}
	case len(post) >= 34 && be.Uint32(post) == 0x20000:
		n := min(int(be.Uint16(post[32:])), (len(post)-34)/2)
		var propios [][]byte
		for b := post[34+2*n:]; len(b) > 0 && len(b) > int(b[0]); b = b[1+int(b[0]):] {
			propios = append(propios, b[1:1+int(b[0])])
		}
		for g := range min(n, ng) {
			if k := int(be.Uint16(post[34+2*g:])); k < len(nombresMac) {
				pon(nombresMac[k], g)
			} else if k -= len(nombresMac); k < len(propios) {
				pon(string(propios[k]), g)
			}
		}
	}
	return r
}

// ---------------------------------------------------------------- cmap

// cmapsTT son las subtablas de cmap que usan las fuentes simples de PDF (9.6.6.4): la de símbolos (3, 0), la
// de Mac Roman (1, 0) y la Unicode.
type cmapsTT struct{ simbolos, mac, unicode []byte }

func leerCmapsTT(b []byte) *cmapsTT {
	c := &cmapsTT{}
	if len(b) < 4 {
		return c
	}
	be := binary.BigEndian
	for i := 0; i < int(be.Uint16(b[2:])) && 12+8*i <= len(b); i++ {
		e := b[4+8*i:]
		p, s, o := be.Uint16(e), be.Uint16(e[2:]), uint64(be.Uint32(e[4:]))
		if o+6 > uint64(len(b)) || slices.Index([]uint16{0, 2, 4, 6, 8, 10, 12, 13}, be.Uint16(b[o:])) < 0 {
			continue
		}
		switch {
		case p == 3 && s == 0:
			c.simbolos = b[o:]
		case p == 1 && s == 0:
			c.mac = b[o:]
		case p == 3 && (s == 1 || s == 10), p == 0 && c.unicode == nil:
			c.unicode = b[o:]
		}
	}
	return c
}

// vacia dice si la fuente no trae ninguna subtabla que sirva.
func (c *cmapsTT) vacia() bool { return c.simbolos == nil && c.mac == nil && c.unicode == nil }

// codigo da el glifo de un código tal cual: en (3, 0), donde los códigos van sumados a 0xF000 (o 0xF100, 0xF200), o en
// (1, 0), donde alguna fuente los suma también.
func (c *cmapsTT) codigo(code int) int {
	for _, alto := range [...]int{0xF000, 0, 0xF100, 0xF200} {
		if g := buscarCmap(c.simbolos, uint32(alto+code)); g != 0 {
			return g
		}
	}
	if g := buscarCmap(c.mac, uint32(code)); g != 0 {
		return g
	}
	return buscarCmap(c.mac, uint32(0xF000+code))
}

// simbolo es codigo para las fuentes simbólicas, que a veces solo traen tabla Unicode.
func (c *cmapsTT) simbolo(code int) int {
	if g := c.codigo(code); g != 0 {
		return g
	}
	if g := buscarCmap(c.unicode, uint32(0xF000+code)); g != 0 {
		return g
	}
	return buscarCmap(c.unicode, uint32(code))
}

// runa da el glifo de un carácter en la subtabla que manda: la Unicode o, si no la hay, la de Mac Roman.
func (c *cmapsTT) runa(r rune) int {
	if c.unicode != nil {
		return buscarCmap(c.unicode, uint32(r))
	}
	return c.otra(r)
}

// conGemela es runa, también por el otro código que puede tener el mismo carácter.
func (c *cmapsTT) conGemela(r rune) int {
	for _, x := range [...]rune{r, gemela(r)} {
		if g := c.runa(x); x != 0 && g != 0 {
			return g
		}
	}
	return 0
}

// otra lo busca en las demás: la de Mac Roman, por su código, y la de símbolos, que a veces lleva caracteres.
func (c *cmapsTT) otra(r rune) int {
	if r == 0 {
		return 0
	}
	if r == '¤' {
		return buscarCmap(c.mac, 0xDB)
	}
	for code, u := range macRoman {
		if rune(u) == r {
			if g := buscarCmap(c.mac, uint32(code)); g != 0 {
				return g
			}
			break
		}
	}
	return buscarCmap(c.simbolos, uint32(r))
}

// buscarCmap busca un código en una subtabla; 0 si no está o la subtabla está rota.
func buscarCmap(b []byte, c uint32) int {
	if len(b) < 6 {
		return 0
	}
	be := binary.BigEndian
	u16 := func(o int) int {
		if o < 0 || o+2 > len(b) {
			return 0
		}
		return int(be.Uint16(b[o:]))
	}
	// rango: el código número i de un tramo, cuyos glifos están en o (0: no hay lista) y a los que se suma delta.
	rango := func(o, i, delta int) int {
		if o == 0 {
			return (i + delta) & 0xFFFF
		}
		if g := u16(o + 2*i); g != 0 {
			return (g + delta) & 0xFFFF
		}
		return 0
	}
	switch formato := be.Uint16(b); formato {
	case 0:
		if c < 256 && 6+int(c) < len(b) {
			return int(b[6+c])
		}
	case 2:
		// El octeto alto elige un tramo de octetos bajos; los que no son el alto de nada van solos, por el primer tramo.
		k := u16(6 + 2*int(c>>8&0xFF))
		if c < 256 && u16(6+2*int(c)) != 0 || c >= 256 && k == 0 || c > 0xFFFF {
			return 0
		}
		o := 6 + 512 + k
		if c < 256 {
			o = 6 + 512
		}
		if i := int(c&0xFF) - u16(o); i >= 0 && i < u16(o+2) {
			return rango(o+6+u16(o+6), i, u16(o+4))
		}
	case 4:
		if c > 0xFFFF {
			return 0
		}
		n, code := u16(6)/2, int(c)
		// Segmentos ordenados por su último código. Si son pocos y no sale, se miran todos: los hay desordenados.
		k := sort.Search(n, func(i int) bool { return u16(14+2*i) >= code })
		dentro := func(k int) bool { return k < n && u16(16+2*n+2*k) <= code && code <= u16(14+2*k) }
		if !dentro(k) && n <= min(256, (len(b)-16)/8) {
			for k = 0; k < n && !dentro(k); k++ {
			}
		}
		if !dentro(k) {
			return 0
		}
		ini, delta, ro := u16(16+2*n+2*k), u16(16+4*n+2*k), u16(16+6*n+2*k)
		if ro == 0 {
			return rango(0, code, delta)
		}
		return rango(16+6*n+2*k+ro, code-ini, delta)
	case 6:
		if k := int(c) - u16(6); k >= 0 && k < u16(8) {
			return u16(10 + 2*k)
		}
	case 10:
		if len(b) < 20 {
			return 0
		}
		if ini := be.Uint32(b[12:]); c >= ini && c-ini < be.Uint32(b[16:]) {
			return u16(20 + 2*int(c-ini))
		}
	case 8, 12, 13:
		o := 12 // donde está cuántos tramos hay
		if formato == 8 {
			o += 8192
		}
		if len(b) < o+4 {
			return 0
		}
		n := min(int(be.Uint32(b[o:])), (len(b)-o-4)/12)
		b = b[o+4:]
		k := sort.Search(n, func(i int) bool { return be.Uint32(b[12*i+4:]) >= c })
		if k < n {
			if ini := be.Uint32(b[12*k:]); c >= ini {
				g := be.Uint32(b[12*k+8:])
				if formato != 13 { // en el 13, todo el tramo es el mismo glifo
					g += c - ini
				}
				return int(g & 0xFFFF)
			}
		}
	}
	return 0
}
