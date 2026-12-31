package pdf

import (
	"bytes"
	"testing"
)

// The end of the data of a small inline image that has none is not looked for in all that follows: there may be thousands of them.
func TestFilterEndStopsLooking(t *testing.T) {
	const size = 1
	for _, c := range []struct {
		filter Name
		data   string
	}{{"ASCII85Decode", "!!!! "}, {"ASCIIHexDecode", "00 "}, {"RunLengthDecode", "\x01ab"}, {"LZWDecode", "\x80\x0B\x60\x50"}} {
		s := &Stream{Dict: Dict{"Filter": c.filter}, Raw: bytes.Repeat([]byte(c.data), 1<<18)}
		tried, far := 0, 0
		(&Doc{}).FilterEnd(s, size, func(k int) bool {
			tried, far = tried+1, max(far, k)
			return false
		})
		if tried == 0 || far > 1<<14 {
			t.Errorf("%s: %d ends tried, up to byte %d of an image of %d", c.filter, tried, far, size)
		}
	}
}
