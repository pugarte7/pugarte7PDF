package pdf

import (
	"fmt"
	"testing"
)

// inFile returns the content of a page of which the object 4 is written like that.
func inFile(t *testing.T, object string) string {
	t.Helper()
	f := newFile().page(200, "/Contents 4 0 R").obj(4, object)
	return contentOf(t, f.end(f.table("", 1, 2, 3, 4)))
}

// The data of a stream start after the line of the keyword, even if there are blanks before its end.
func TestStreamKeywordLine(t *testing.T) {
	data := string(zlibLevel([]byte(contentInClear), 6))
	for _, line := range []string{"\n", "\r\n", "\r", "", " \n", " \r\n", "   \r", "\t\n", "\x00\f\n"} {
		for _, length := range []int{len(data), 3} {
			got := inFile(t, fmt.Sprintf("<< /Filter /FlateDecode /Length %d >>\nstream%s%s\nendstream", length, line, data))
			if got != contentInClear {
				t.Errorf("stream%q, length %d: %q", line, length, got)
			}
		}
	}
	// Without an end of line the blanks are data.
	if got := inFile(t, "<< /Length 6 >>\nstream  q\n Q\nendstream"); got != "  q\n Q" {
		t.Errorf("without an end of line: %q", got)
	}
}
