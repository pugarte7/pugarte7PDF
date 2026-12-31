package pdf

import (
	"math"
	"testing"
)

// Numbers written with an exponent, as printf does, are read as what they mean (7.3.3 forbids them). An e that is not one is left alone.
func TestExponents(t *testing.T) {
	o, _ := ObjetoDirecto([]byte("[6.123e-17 1 -1E0 -1.5e+2 .5e1 3e-05 0e9]"), 0)
	a, _ := o.(Array)
	want := []float64{6.123e-17, 1, -1, -150, 5, 3e-5, 0}
	if len(a) != len(want) {
		t.Fatalf("%v", a)
	}
	for i, w := range want {
		if v, ok := Num(a[i]); !ok || math.Abs(v-w) > 1e-12*math.Abs(w) {
			t.Errorf("%v, want %v", a[i], w)
		}
	}
	for _, s := range []string{"12endobj", "12e", "12e+", "12e5x", "1.5e-"} {
		if v, _, _ := LeerNumero([]byte(s), 0); v != 12 && v != 1.5 {
			t.Errorf("%s: %v", s, v)
		}
	}
	if v, _, _ := LeerNumero([]byte("9e99999999999999999999"), 0); v != 9e38 {
		t.Errorf("%v", v)
	}
}
