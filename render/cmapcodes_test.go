package render

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

// cmapOf reads an embedded CMap with those sections.
func cmapOf(sections string, more pdf.Dict) *cmap {
	d := pdf.Dict{"Type": pdf.Name("CMap")}
	for k, v := range more {
		d[k] = v
	}
	return leerCMap(&pdf.Doc{}, &pdf.Stream{Dict: d, Raw: []byte(sections)}, 0)
}

// cids splits a string, in hexadecimal, into the CIDs of its codes.
func cids(c *cmap, text string) (got []int) {
	s, _ := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	for len(s) > 0 {
		cid, n := c.siguiente(s)
		got = append(got, cid)
		s = s[n:]
	}
	return got
}

// A code outside the codespace takes as many bytes as the codes of the range that it looks most like (9.7.6.3).
func TestPartialCodespace(t *testing.T) {
	const (
		one  = "<00> <7F> "
		two  = "<8140> <9FFC> "
		four = "<81308130> <FE39FE39> "
	)
	for _, c := range []struct {
		name, ranges, text string
		want               []int
	}{
		{"second byte", one + two, "41 8120 42 43", []int{1, 0, 2, 3}},
		{"first byte", one + two, "41 FF 42 43", []int{1, 0, 2, 3}},
		{"fourth byte", one + four, "41 8130 81 20 42", []int{1, 0, 2}},
		{"third byte", one + four, "41 8130 20 41 42", []int{1, 0, 2}},
		{"the longest match", one + two + four, "8130 2041 42", []int{0, 2}},
		{"the shortest codes of two", four + two + one, "8120 41", []int{0, 1}},
		{"no first byte, no one-byte codes", two + four, "4142 8141", []int{0, 9}},
		{"cut", one + two, "41 81", []int{1, 0}},
		{"cut, longer", one + four, "41 8130", []int{1, 0}},
		{"in order", "<8140> <9FFC> <00> <7F> ", "41 9FFC 7F", []int{1, 0, 0}},
	} {
		m := cmapOf("9 begincodespacerange "+c.ranges+"endcodespacerange 2 begincidrange <41> <5A> 1 <8141> <8142> 9 endcidrange", nil)
		if got := cids(m, c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: CIDs %v, want %v", c.name, got, c.want)
		}
	}
}

// Each letter does not look at every range.
func TestManyCodeRanges(t *testing.T) {
	const ranges, letters = 40000, 60000
	var b strings.Builder
	b.WriteString("1 begincodespacerange ")
	for i := range ranges {
		fmt.Fprintf(&b, "<%08X> <%08X>", 0x01000000+4*i, 0x01000001+4*i)
	}
	b.WriteString("<00000000> <000000FF> endcodespacerange 1 begincidrange <00000000> <000000FF> 0 endcidrange")
	c := cmapOf(b.String(), nil)
	text := strings.Repeat("\x00\x00\x00\x24", letters)
	start, sum := time.Now(), 0
	for i := 0; i < len(text); i += 4 {
		cid, _ := c.siguiente([]byte(text[i : i+4]))
		sum += cid
	}
	if d := time.Since(start); d > time.Second/2 || sum != 0x24*letters {
		t.Errorf("%d letters with %d ranges: %v, sum %d", letters, ranges, d, sum)
	}
}
