package render

import (
	"testing"

	"gopdf/pdf"
)

const plainRed = "<< /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [1 0 0] /N 1 >>"

// A function that lacks part of its samples, of its program or of its limits is not valid.
func TestCutFunctions(t *testing.T) {
	const sampled, program = "/FunctionType 0 /Domain [0 1] /Range [0 1 0 1 0 1] /Size [2] /BitsPerSample 8", "/FunctionType 4 /Domain [0 1] /Range [0 1 0 1 0 1]"
	for _, c := range []struct {
		name, object string
		valid        bool
	}{
		{"samples", stream(sampled, "\xff\x00\x00\xff\x00\x00"), true},
		{"one sample less", stream(sampled, "\xff\x00\x00\xff\x00"), false},
		{"no samples", stream(sampled, ""), false},
		{"program", stream(program, "{ pop 1 0 0 } "), true},
		{"program and something else", stream(program, "{ pop 1 0 0 } } 7 {"), true},
		{"program without its end", stream(program, "{ pop 1 0 0 "), false},
		{"program without its start", stream(program, "pop 1 0 0 }"), false},
		{"program that ends in a block", stream(program, "{ pop 1 0 0 true { 2 mul }"), false},
		{"pieces", "<< /FunctionType 3 /Domain [0 1] /Functions [" + plainRed + plainRed + "] /Bounds [.5] /Encode [0 1 0 1] >>", true},
		{"pieces without limits", "<< /FunctionType 3 /Domain [0 1] /Functions [" + plainRed + plainRed + "] /Encode [0 1 0 1] >>", false},
	} {
		d, _ := docOf(t, "", [2]string{"", "0 g"}, [2]string{c.object, ""})
		if f := NuevasCaches().funcion(d, pdf.Ref{N: 5}); (f != nil) != c.valid {
			t.Errorf("%s: valid %v, want %v", c.name, f != nil, c.valid)
		}
	}
}
