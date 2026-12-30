package render

//go:noescape
func copiaNormalN(f *filaPuntos)

//go:noescape
func copiaMultiplyN(f *filaPuntos)

//go:noescape
func copiaScreenN(f *filaPuntos)

//go:noescape
func copiaDifferenceN(f *filaPuntos)

// copiaLuminosityN needs f.n to be a multiple of four, and so does guardarPuntosN with n.
//
//go:noescape
func copiaLuminosityN(f *filaPuntos)

//go:noescape
func guardarPuntosN(d *uint32, s, t *float32, n int)

//go:noescape
func sumarPuntosN(d, s *float32, n, k int)
