package render

import (
	"bytes"
	"fmt"
	"testing"
)

// The data of an inline image end where its filter says, even with an EI inside: they are those of a stream (8.9.7).
func TestInlineDataHoldsEI(t *testing.T) {
	const after = " Q 0 0 1 rg 0 0 1000 200 re f"
	draw := func(content string, more ...[2]string) []byte {
		b, _ := drawOf(t, 100, "/XObject << /I 5 0 R >>", append([][2]string{{"", content}}, more...)...)
		return b
	}
	empty := draw(" ")
	for _, c := range []struct {
		short, filter string
		width         int
		data          string
	}{
		{"RL", "RunLengthDecode", 20, "\x13\nEI 0123456789abcdef\x80"},
		{"A85", "ASCII85Decode", 12, "\nEI\nEIEEIEIEEIEIE~>"},
		{"A85", "ASCII85Decode", 12, "\nEI\nEIEEIEIEEIEIE~\n>"},
		// In codes of nine bits: 256 to start, fourteen samples and 257 to end.
		{"LZW", "LZWDecode", 14, "\x80\nEI       @    !\x01"},
	} {
		size := fmt.Sprintf("/Width %d /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray ", c.width)
		inline := draw(fmt.Sprintf("q 1000 0 0 700 0 300 cm BI /W %d /H 1 /BPC 8 /CS /G /F /%s ID %s\nEI%s", c.width, c.short, c.data, after))
		stream := draw("q 1000 0 0 700 0 300 cm /I Do"+after, [2]string{"/Type /XObject /Subtype /Image " + size + "/Filter /" + c.filter, c.data})
		if bytes.Equal(stream, empty) {
			t.Fatalf("%s: nothing drawn", c.short)
		}
		if !bytes.Equal(inline, stream) {
			t.Errorf("%s: the inline image is not that of the stream", c.short)
		}
	}
	// Without its end mark, an image does not reach that of the next one.
	const image = "q 1000 0 0 300 0 %d cm BI /W 12 /H 1 /BPC 8 /CS /G /F /A85 ID 5sdq,5sdq,5sdq,%s\nEI Q "
	red := "1 0 0 rg 0 0 1000 200 re f "
	if with, without := draw(fmt.Sprintf(image+red+image, 700, "~>", 300, "~>")), draw(fmt.Sprintf(image+red+image, 700, "", 300, "~>")); !bytes.Equal(with, without) {
		t.Error("the content after an image without its end mark is lost")
	}
}

// Contents cut anywhere in an inline image keep what they have painted before.
func TestContentsCutInInlineImage(t *testing.T) {
	const blue = "0 0 1 rg 0 0 1000 1000 re f "
	const image = "BI /W 1 /H 1 /CS /G /BPC 8 /DP << /K 0 >> /D [0 1] ID x EI "
	for n := range len(image) {
		for _, objs := range [][][2]string{
			{{"", blue + image[:n]}},
			{{"", "/F Do"}, {"/Type /XObject /Subtype /Form /BBox [0 0 1000 1000]", blue + image[:n]}},
		} {
			if _, at := drawOf(t, 20, "/XObject << /F 5 0 R >>", objs...); at(500, 500) != [3]int{0, 0, 255} {
				t.Errorf("cut after %q: %v", image[:n], at(500, 500))
			}
		}
	}
}
