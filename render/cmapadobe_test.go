package render

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// All the codes of all the CMaps against Adobe's own files, read as embedded CMaps. It takes a while, and needs the files: only
// with CMAP_RESOURCES, the folder of cmap-resources, after writing cmaps.bin again.
func TestCMapsAgainstAdobe(t *testing.T) {
	folder := os.Getenv("CMAP_RESOURCES")
	if folder == "" {
		t.Skip("no CMAP_RESOURCES")
	}
	files := map[string]string{}
	for _, p := range []string{"/*/CMap/*", "/deprecated/*/CMap/*"} {
		l, _ := filepath.Glob(folder + p)
		for _, f := range l {
			files[filepath.Base(f)] = f
		}
	}
	use, wmode := regexp.MustCompile(`/(\S+)\s+usecmap`), regexp.MustCompile(`/WMode 1 def`)
	read := map[string]*cmap{}
	var load func(name string) *cmap
	load = func(name string) *cmap {
		if c := read[name]; c != nil {
			return c
		}
		b, err := os.ReadFile(files[name])
		if err != nil {
			t.Fatal(err)
		}
		c := &cmap{vertical: wmode.Match(b)}
		if m := use.FindSubmatch(b); m != nil {
			c.padre = load(string(m[1]))
			c.espacios = append(c.espacios, c.padre.espacios...)
		}
		c.leer(b)
		c.rangos, c.notdef = sinSolapes(c.rangos, true), sinSolapes(c.notdef, false)
		c.porLargo = indexarEspacios(c.espacios)
		read[name] = c
		return c
	}
	codes, maps := 0, 0
	for name := range files {
		if strings.HasPrefix(name, "Adobe-") || strings.HasPrefix(name, "Identity-") {
			continue
		}
		want, got := load(name), predefinedCMap(name)
		if got == nil || got.vertical != want.vertical {
			t.Errorf("%s: %v", name, got)
			continue
		}
		maps++
		// Every code in the box of a codespace, and those around it.
		for _, e := range want.espacios {
			var lo, hi [4]int
			for k := range e.n {
				lo[k], hi[k] = max(int(e.lo>>(8*(e.n-1-k))&255)-1, 0), min(int(e.hi>>(8*(e.n-1-k))&255)+1, 255)
			}
			s := make([]byte, e.n)
			var try func(k int) bool
			try = func(k int) bool {
				for v := lo[k]; v <= hi[k]; v++ {
					s[k] = byte(v)
					if k < e.n-1 {
						if !try(k + 1) {
							return false
						}
						continue
					}
					codes++
					a, n := want.siguiente(s)
					b, m := got.siguiente(s)
					if b >= baseUni {
						b = 0
					}
					if a != b || n != m {
						t.Errorf("%s <%x>: CID %d of %d bytes, not %d of %d", name, s, b, m, a, n)
						return false
					}
				}
				return true
			}
			try(0)
		}
	}
	t.Logf("%d CMaps, %d codes", maps, codes)
}
