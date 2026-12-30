package render

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestIDCTComoLaDeGo(t *testing.T) {
	az := rand.New(rand.NewSource(1))
	for n := range 20000 {
		var c [64]int16
		var q [64]int32
		for i := range q {
			q[i] = int32(1 + az.Intn(40))
		}
		for range 1 + az.Intn(20) {
			c[az.Intn(64)] = int16(az.Intn(200) - 100)
		}
		if n%5 == 0 {
			c = [64]int16{int16(az.Intn(3000) - 1500)}
		}
		if n%7 == 0 {
			for i := range c {
				c[i], q[i] = int16(az.Uint32()), int32(az.Intn(65536))
			}
		}
		a, b := make([]byte, 80), make([]byte, 80)
		idctGo(&c, &q, a, 9)
		idctBloque(&c, &q, b, 9)
		if !bytes.Equal(a, b) {
			t.Fatalf("%d: %v\n%v", n, a, b)
		}
		if n%5 == 0 && n%7 != 0 {
			clear(b)
			idctPlano(int32(c[0])*q[0], b, 9)
			if !bytes.Equal(a, b) {
				t.Fatalf("plano %d: %v\n%v", n, a, b)
			}
		}
	}
}

func TestFilasVectoriales(t *testing.T) {
	az := rand.New(rand.NewSource(2))
	for _, n := range []int{1, 15, 16, 17, 100, 4096} {
		y, cb, cr := make([]byte, n), make([]byte, n), make([]byte, n)
		az.Read(y)
		az.Read(cb)
		az.Read(cr)
		a, b := make([]byte, 3*n), make([]byte, 3*n)
		yccUnoAUno(a, y, cb, cr)
		yccARGB(b, y, cb, cr)
		if !bytes.Equal(a, b) {
			t.Fatal("ycc", n)
		}
		d := make([]byte, 2*n-1)
		doblar(d, y)
		acc := make([]uint32, n)
		for i := range acc {
			acc[i] = az.Uint32() >> 8
		}
		quiero := append([]uint32(nil), acc...)
		sumarPeso(acc, y, 233)
		for i := range d {
			if d[i] != y[i/2] {
				t.Fatal("doblar", n, i)
			}
		}
		for i := range acc {
			if acc[i] != quiero[i]+233*uint32(y[i]) {
				t.Fatal("sumarPeso", n, i)
			}
		}
	}
}

func comparaJPEG(t *testing.T, nombre string, b []byte) bool {
	m, err := leerJPEG(b, 0, 0, rejilla{})
	if err != nil {
		return false
	}
	im, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return true
	}
	px, nc, w, h := pixelesJPEG(im)
	if nc == 4 {
		for i := range px {
			px[i] = 255 - px[i]
		}
	}
	if nc != m.nc || w != m.w || h != m.h || !bytes.Equal(px, m.pixeles()) {
		t.Errorf("%s: distinta (%d x %d, %d)", nombre, w, h, nc)
	}
	return true
}

// compruebaRoto: de un JPEG estropeado, de una pasada y sin marcas de reinicio, sale lo mismo que leyéndolo despacio y en orden.
func compruebaRoto(t *testing.T, nombre string, b []byte) {
	t.Helper()
	var s *pasadaJPEG
	espiaArranques = func(x *pasadaJPEG, _ []arranqueJPEG) { s = x }
	defer func() { espiaArranques = nil }()
	im, err := leerJPEG(b, 0, 0, rejilla{})
	if err != nil {
		return
	}
	r, ant, planos := bitsJPEG{b: s.tramos[0]}, [4]int32{}, make([][]byte, len(s.comp))
	hay := len(r.b) > 0
	for m := range s.total {
		for i := range s.comp {
			c := &s.comp[i]
			if m == 0 {
				planos[i] = make([]byte, 64*c.bw*c.bh)
			}
			for j := range c.uh * c.uv {
				var x [64]int16
				if hay {
					r.bloqueRoto(&x, c.dc, c.ac, &ant[i])
				}
				idctGo(&x, c.q, planos[i][8*((m/s.ancho*c.uv+j/c.uh)*8*c.bw+m%s.ancho*c.uh+j%c.uh):], 8*c.bw)
			}
		}
		hay = hay && !r.pasado()
	}
	for i, p := range planos {
		for y := 0; len(p) > 0; y++ {
			f := im.deComp(i, y)
			if !bytes.Equal(p[:len(f)], f) {
				t.Errorf("%s: componente %d distinto en la fila %d", nombre, i, y)
				break
			}
			p = p[len(f):]
		}
	}
}

func pixelesJPEG(im image.Image) (px []byte, nc, w, h int) {
	b := im.Bounds()
	w, h, nc = b.Dx(), b.Dy(), 3
	switch v := im.(type) {
	case *image.Gray:
		nc = 1
		for y := range h {
			px = append(px, v.Pix[y*v.Stride:][:w]...)
		}
	case *image.CMYK:
		nc = 4
		for y := range h {
			px = append(px, v.Pix[y*v.Stride:][:4*w]...)
		}
	default:
		for y := range h {
			for x := range w {
				r, g, b, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
				px = append(px, byte(r>>8), byte(g>>8), byte(b>>8))
			}
		}
	}
	return
}

func TestJPEGComoElDeGo(t *testing.T) {
	az := rand.New(rand.NewSource(3))
	for _, d := range [][2]int{{1, 1}, {8, 8}, {17, 33}, {640, 479}} {
		im := image.NewRGBA(image.Rect(0, 0, d[0], d[1]))
		gris := image.NewGray(im.Rect)
		for y := range d[1] {
			for x := range d[0] {
				c := color.RGBA{byte(x), byte(y * 2), byte(x * y / 50), 255}
				if (x/40+y/40)%2 == 0 {
					c = color.RGBA{byte(az.Intn(256)), byte(az.Intn(256)), 0, 255}
				}
				im.Set(x, y, c)
				gris.Set(x, y, c)
			}
		}
		for _, q := range []int{5, 75, 100} {
			for _, i := range []image.Image{im, gris} {
				var b bytes.Buffer
				jpeg.Encode(&b, i, &jpeg.Options{Quality: q})
				if !comparaJPEG(t, "hecho aquí", b.Bytes()) {
					t.Error("no se lee", d, q)
				}
				if d[0] > 600 {
					for range 12 {
						r := bytes.Clone(b.Bytes())
						r[600+az.Intn(len(r)-600)] ^= byte(1 + az.Intn(255))
						compruebaRoto(t, "roto", r)
						compruebaRoto(t, "cortado", r[:az.Intn(len(r))])
					}
				}
			}
		}
	}
	// Una carpeta de JPEG cualesquiera.
	fs, _ := filepath.Glob(os.Getenv("GOPDF_JPEGS") + "/*.jpg")
	paralelo(0, len(fs), 1<<30, func(a, b int) {
		for _, f := range fs[a:b] {
			b, _ := os.ReadFile(f)
			if !comparaJPEG(t, f, b) {
				if _, err := jpeg.Decode(bytes.NewReader(b)); err == nil {
					t.Log("solo con image/jpeg:", f)
				}
			}
		}
	})
}
