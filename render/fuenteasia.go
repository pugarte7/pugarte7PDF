package render

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"pugarte7pdf/pdf"
)

// Texto chino, japonés y coreano sin la fuente incrustada (9.7.5.2). El CID dice qué carácter de su colección es, y en macOS
// las propias fuentes del sistema llevan los glifos numerados por CID de Adobe-Japan1, GB1 y Korea1. Donde no hay una así se
// pasa del CID a Unicode (ver cidRunes) y se busca en la que la sustituya.

// fuenteAsia: una fuente del sistema con los CID de una colección de Adobe.
type fuenteAsia struct {
	prog      *programaFuente
	cmaps     *cmapsTT
	coleccion string
}

var fuentesAsia struct {
	mu     sync.Mutex
	leidas map[string]*fuenteAsia
}

// abrirAsia abre la fuente del sistema de una colección, o nil si no la hay.
func abrirAsia(coleccion string, serif, negrita bool) *fuenteAsia {
	if runtime.GOOS != "darwin" {
		return nil
	}
	var fichero string
	indice := 0
	switch {
	case coleccion == "Japan1" && serif:
		fichero = "ヒラギノ明朝 ProN.ttc"
		if negrita {
			indice = 2
		}
	case coleccion == "Japan1" && negrita:
		fichero = "ヒラギノ角ゴシック W6.ttc"
	case coleccion == "Japan1":
		fichero = "ヒラギノ角ゴシック W3.ttc"
	case coleccion == "GB1":
		fichero = "Hiragino Sans GB.ttc"
		if negrita {
			indice = 2
		}
	case coleccion == "Korea1":
		fichero = "AppleSDGothicNeo.ttc"
		if negrita {
			indice = 6
		}
	default:
		return nil
	}
	s := &fuentesAsia
	s.mu.Lock()
	defer s.mu.Unlock()
	clave := fichero + string(rune('0'+indice))
	if f, ya := s.leidas[clave]; ya {
		return f
	}
	if s.leidas == nil {
		s.leidas = map[string]*fuenteAsia{}
	}
	f := leerAsia(filepath.Join("/System/Library/Fonts", fichero), indice)
	if f != nil {
		f.coleccion = coleccion
	}
	s.leidas[clave] = f
	return f
}

// leerAsia lee las tablas que hacen falta (son colecciones de decenas de megas) de la fuente número indice.
func leerAsia(ruta string, indice int) *fuenteAsia {
	fi, err := os.Open(ruta)
	if err != nil {
		return nil
	}
	defer fi.Close()
	be := binary.BigEndian
	leer := func(pos, n uint32) []byte {
		if n > 64<<20 {
			return nil
		}
		b := make([]byte, n)
		if _, err := fi.ReadAt(b, int64(pos)); err != nil {
			return nil
		}
		return b
	}
	cab := leer(0, uint32(16+4*indice))
	if cab == nil || string(cab[:4]) != "ttcf" || indice >= int(be.Uint32(cab[8:])) {
		return nil
	}
	dir := be.Uint32(cab[12+4*indice:])
	n := leer(dir, 12)
	if n == nil {
		return nil
	}
	tabla := leer(dir+12, 16*uint32(be.Uint16(n[4:])))
	f := &fuenteAsia{}
	for i := 0; i+16 <= len(tabla); i += 16 {
		pos, largo := be.Uint32(tabla[i+8:]), be.Uint32(tabla[i+12:])
		switch string(tabla[i : i+4]) {
		case "cmap":
			f.cmaps = leerCmapsTT(leer(pos, largo))
		case "CFF ":
			f.prog, _ = leerCFF(leer(pos, largo))
		}
	}
	if f.prog == nil || !f.prog.esCID || f.cmaps == nil {
		return nil
	}
	return f
}

// prepararAsia busca para una fuente Type0 que no va incrustada, si es de una colección de Adobe, la del sistema que la
// sustituye. cid es su CIDFont y base su nombre.
func (f *Tipo) prepararAsia(d *pdf.Doc, cid pdf.Dict, base string) {
	if f.sf != nil || f.prog != nil {
		return
	}
	if f.coleccion = f.cm.coleccion; f.coleccion == "" {
		orden, _ := d.Resolver(d.Dic(cid["CIDSystemInfo"])["Ordering"]).(pdf.String)
		f.coleccion = string(orden)
	}
	flags, _ := pdf.Int(d.Resolver(d.Dic(cid["FontDescriptor"])["Flags"]))
	e := estiloDe(base, flags)
	b := strings.ToLower(base)
	serif := flags&2 != 0
	for _, n := range []string{"mincho", "ming", "song", "sung", "serif", "ryumin", "batang", "myeongjo", "明朝"} {
		serif = serif || strings.Contains(b, n)
	}
	de := f.coleccion
	if de == "Japan2" {
		de = "Japan1" // otros CID, pero la misma fuente tiene sus caracteres
	}
	if f.asia = abrirAsia(de, serif, e.negrita); f.asia != nil {
		f.prog, f.deAsia = f.asia.prog, true
	}
}

// glifoAsia da el glifo de la fuente del sistema para un código: el de su CID y, si no lo tiene, el de su carácter.
func (f *Tipo) glifoAsia(code int) int {
	if f.coleccion == f.asia.coleccion {
		if g := f.prog.glifoCID(code); g > 0 && g < len(f.prog.cs) {
			return g
		}
	}
	return buscarCmap(f.asia.cmaps.unicode, uint32(f.runaDe(code)))
}

// runaDe da el carácter de un código de una fuente Type0 que no va incrustada, 0 si no se sabe.
func (f *Tipo) runaDe(code int) rune {
	if code >= baseUni {
		return rune(code - baseUni)
	}
	t := cidRunes(f.coleccion)
	if code < len(t) && t[code] != 0 {
		return t[code]
	}
	if t != nil || f.aUnic != nil {
		return f.aUnic.runa(code)
	}
	return rune(code)
}

// cidDe da el CID de un código: 0 si es un carácter que su colección no tiene (ver baseUni).
func (f *Tipo) cidDe(code int) int {
	if code >= baseUni {
		return 0
	}
	return code
}
