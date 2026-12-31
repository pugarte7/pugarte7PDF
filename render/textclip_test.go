package render

import (
	"bytes"
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"testing"
)

// clipText is a page of n letters in rendering mode tr, and then a fill of everything.
func clipText(n, tr int) string {
	r := rand.New(rand.NewSource(3))
	var b strings.Builder
	fmt.Fprintf(&b, "q BT /F 20 Tf %d Tr\n", tr)
	for y := 0; n > 0; y++ {
		fmt.Fprintf(&b, "1 0 0 1 %d %d Tm (", r.Intn(12), 980-24*(y%41))
		for range 100 {
			b.WriteByte("aeighlnorst8"[r.Intn(12)])
		}
		b.WriteString(") Tj\n")
		n -= 100
	}
	b.WriteString("ET 0 0 1000 1000 re f Q 1 0 0 rg 0 0 20 20 re f")
	return b.String()
}

// blocksApart counts the patches of 4 x 4 pixels, w to a row of the picture, whose means differ by more than limit.
func blocksApart(a, b []byte, w int, limit float64) int {
	n := 0
	for y := 0; 3*w*(y+4) <= len(a); y += 4 {
		for x := 0; x+4 <= w; x += 4 {
			d := 0
			for j := range 4 {
				for i := range 4 {
					k := 3 * ((y+j)*w + x + i)
					d += int(a[k]) - int(b[k])
				}
			}
			if d > int(16*limit) || d < -int(16*limit) {
				n++
			}
		}
	}
	return n
}

func drawClipText(t *testing.T, content string) ([]byte, uint64) {
	t.Helper()
	d, p := docOf(t, "/Font << /F 5 0 R >>", [2]string{"", content}, [2]string{"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"})
	defer d.Cerrar()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	out := DibujarPagina(d, p, 400, 400, NuevasCaches())
	runtime.ReadMemStats(&b)
	return out, b.TotalAlloc - a.TotalAlloc
}

// The outlines of a long text that clips (modes 4 to 7) are not all kept, and what is painted through them is the text.
func TestLongTextClip(t *testing.T) {
	old := maxOpsRecorteTexto
	defer func() { maxOpsRecorteTexto = old }()
	for mode := 4; mode < 8; mode++ {
		maxOpsRecorteTexto = 1 << 30
		want, _ := drawClipText(t, clipText(4100, mode))
		maxOpsRecorteTexto = 1 << 11
		got, _ := drawClipText(t, clipText(4100, mode))
		if k := blocksApart(want, got, 400, 16); k > 0 {
			t.Errorf("mode %d: %d patches unlike keeping them all", mode, k)
		}
	}
	if _, bytes := drawClipText(t, clipText(20500, 7)); bytes > 80<<20 {
		t.Errorf("20500 letters took %d MB", bytes>>20)
	}
}

// A rendering mode that does not exist changes nothing.
func TestUnknownRenderingMode(t *testing.T) {
	const c = " Tr BT /F 200 Tf 50 100 Td (AB) Tj 0 1 0 rg 0 300 Td (AB) Tj ET 0 0 1 rg 0 700 1000 200 re f"
	want, _ := drawClipText(t, "2"+c)
	for _, mode := range []string{"8", "-1", "99", "10000000000"} {
		if got, _ := drawClipText(t, "2 Tr "+mode+c); !bytes.Equal(want, got) {
			t.Errorf("mode %s is not ignored", mode)
		}
	}
}

// The same in a content so big that it is interpreted in pieces.
func TestLongTextClipInPieces(t *testing.T) {
	oldU, oldMin, oldMax, oldPar, oldOps := umbralLexPar, trozoMin, trozoMax, sinInterPar, maxOpsRecorteTexto
	umbralLexPar, trozoMin, trozoMax = 1<<12, 1000, 1000
	defer func() {
		umbralLexPar, trozoMin, trozoMax, sinInterPar, maxOpsRecorteTexto = oldU, oldMin, oldMax, oldPar, oldOps
	}()
	content := clipText(4100, 7) + strings.Repeat(" q 5 0 0 5 700 300 cm 0 0 1 rg BT /F 3 Tf 1 0 0 1 3 3 Tm 5 Tr (Clip) Tj ET 0 0 20 20 re f Q\n", 40) + "0 1 0 rg 900 0 50 50 re f"
	for _, maxOps := range []int{1 << 11, 1 << 15, 1 << 24} {
		maxOpsRecorteTexto = maxOps
		sinInterPar = true
		want, _ := drawClipText(t, content)
		sinInterPar = false
		before := cuentaInterPar.Load()
		got, _ := drawClipText(t, content)
		if cuentaInterPar.Load() == before {
			t.Error("not interpreted in pieces")
		}
		if k := blocksApart(want, got, 400, 8); k > 0 {
			t.Errorf("%d operators kept: %d patches unlike the picture made in sequence", maxOps, k)
		}
	}
}
