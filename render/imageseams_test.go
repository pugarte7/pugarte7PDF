package render

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// The pieces of a turned picture leave no lines between them, and its outer sides stay where they were.
func TestTurnedPiecesLeaveNoSeams(t *testing.T) {
	const black = "/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 "
	objs := [][2]string{{black, "\x00"}, {black + "/SMask 7 0 R", "\x00"}, {black, "\xff"}}
	pieces := map[string]string{"plain": "/Plain Do", "masked": "/Masked Do", "inline": "BI /W 1 /H 1 /CS /G /BPC 8 /F /AHx ID 00> EI"}
	draw := func(turn, piece string, n int) []byte {
		var s strings.Builder
		fmt.Fprintf(&s, "%s cm\n", turn)
		for i := range n * n {
			fmt.Fprintf(&s, "q %[1]f 0 0 %[1]f %f %f cm %s Q\n", 1/float64(n), float64(i%n)/float64(n), float64(i/n)/float64(n), piece)
		}
		b, _ := drawOf(t, 200, "/XObject << /Plain 5 0 R /Masked 6 0 R /White 7 0 R >>", append([][2]string{{"", s.String()}}, objs...)...)
		return b
	}
	ink := func(b []byte) (dark float64) {
		for i := 0; i < len(b); i += 3 {
			dark += 1 - float64(b[i])/255
		}
		return
	}
	for _, turn := range []string{"512 -192 192 512 160 300", "-512 192 192 512 600 260", "512 .1 -.1 512 243 241"} {
		m := Matriz{}
		fmt.Sscan(turn, &m[0], &m[1], &m[2], &m[3], &m[4], &m[5])
		inv, _ := m.Inversa()
		// Two that only meet by chance, for a part of their sides, are not pieces: the second one takes nothing from the first.
		if whole, met := ink(draw(turn, "/Plain Do", 1)), ink(draw(turn, "/Plain Do 1 0 0 1 .4 -1 cm /White Do", 1)); whole-met > 20 {
			t.Errorf("turned %q: %.1f pixels of ink, %.1f by a neighbour", turn, whole, met)
		}
		for name, piece := range pieces {
			b := draw(turn, piece, 5)
			for i := range 200 * 200 {
				u, v := inv.Aplicar(5*float64(i%200)+2.5, 1000-5*float64(i/200)-2.5)
				if min(u, v) > .02 && max(u, v) < .98 && b[3*i] > 1 {
					t.Errorf("%s, turned %q: %d at %d,%d", name, turn, b[3*i], i%200, i/200)
					break
				}
			}
			if whole := ink(draw(turn, piece, 1)); math.Abs(ink(b)-whole) > 5 || math.Abs(whole-math.Abs(m.Det())/25) > 2 {
				t.Errorf("%s, turned %q: %.1f pixels of ink, %.1f in one piece, %.1f its area", name, turn, ink(b), whole, math.Abs(m.Det())/25)
			}
		}
	}
}
