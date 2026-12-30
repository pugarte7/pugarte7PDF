//go:build !arm64

package render

func copiaNormalN(f *filaPuntos)                     {}
func copiaMultiplyN(f *filaPuntos)                   {}
func copiaScreenN(f *filaPuntos)                     {}
func copiaDifferenceN(f *filaPuntos)                 {}
func copiaLuminosityN(f *filaPuntos)                 {}
func guardarPuntosN(d *uint32, s, t *float32, n int) {}
func sumarPuntosN(d, s *float32, n, k int)           {}
