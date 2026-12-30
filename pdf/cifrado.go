package pdf

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"slices"
)

// Cifrado estándar de PDF (ISO 32000-2, 7.6) con la contraseña de usuario vacía: el documento se abre sin
// pedir nada. RC4 de 40 a 128 bits, AES-128 y AES-256.

type metodoCifrado uint8

const (
	cifNinguno metodoCifrado = iota
	cifRC4
	cifAES
	cifAES256
)

type cifrado struct {
	clave       []byte
	stm, str    metodoCifrado
	num         int // objeto del diccionario /Encrypt, que no va cifrado (0 si es directo)
	metaEnClaro bool
	filtroCF    map[Name]metodoCifrado
}

var rellenoClave = []byte("\x28\xBF\x4E\x5E\x4E\x75\x8A\x41\x64\x00\x4E\x56\xFF\xFA\x01\x08" +
	"\x2E\x2E\x00\xB6\xD0\x68\x3E\x80\x2F\x0C\xA9\xFE\x64\x53\x69\x7A")

var errContrasena = errors.New("documento cifrado: hace falta una contraseña")

// prepararCifrado lee /Encrypt del trailer, si lo hay, y calcula la clave del fichero.
func (d *Doc) prepararCifrado() error {
	c, err := d.leerCifrado()
	if err == errContrasena && c != nil && c.stm == 0 && c.str == 0 {
		return nil // solo van cifrados los ficheros adjuntos: lo demás se lee sin contraseña
	}
	if err == nil {
		d.cif = c
	}
	return err
}

func (d *Doc) leerCifrado() (*cifrado, error) {
	o := d.Trailer["Encrypt"]
	if o == nil {
		return nil, nil
	}
	e := d.Dic(o)
	if e == nil {
		return nil, nil
	}
	if f := d.Nombre(e["Filter"]); f != "" && f != "Standard" {
		return nil, errors.New("documento cifrado con un método no soportado: " + string(f))
	}
	c := &cifrado{filtroCF: map[Name]metodoCifrado{}}
	if r, ok := o.(Ref); ok {
		c.num = r.N
	}
	V, _ := Int(d.Resolver(e["V"]))
	R, _ := Int(d.Resolver(e["R"]))
	meta := true
	if b, ok := d.Resolver(e["EncryptMetadata"]).(bool); ok {
		meta = b
	}
	c.metaEnClaro = !meta
	switch V {
	case 1, 2, 3:
		c.stm, c.str = cifRC4, cifRC4
	case 4, 5:
		for n, v := range d.Dic(e["CF"]) {
			switch d.Nombre(d.Dic(v)["CFM"]) {
			case "V2":
				c.filtroCF[n] = cifRC4
			case "AESV2":
				c.filtroCF[n] = cifAES
			case "AESV3":
				c.filtroCF[n] = cifAES256
			}
		}
		// Sin el filtro, o con /Identity, no se cifra.
		c.stm, c.str = c.filtroCF[d.Nombre(e["StmF"])], c.filtroCF[d.Nombre(e["StrF"])]
	default:
		return nil, errors.New("documento cifrado con una versión no soportada")
	}
	texto := func(k Name) []byte { s, _ := d.Resolver(e[k]).(String); return []byte(s) }
	O, U := texto("O"), texto("U")
	if V == 5 {
		if len(U) < 48 {
			return nil, errors.New("diccionario /Encrypt inválido")
		}
		// La contraseña vacía puede ser la del usuario o la del propietario, que se resume junto con /U.
		cl, sal, de := texto("UE"), U, []byte(nil)
		if !bytes.Equal(resumen256(nil, U[32:40], nil, R), U[:32]) {
			cl, sal, de = texto("OE"), O, U[:48]
			if len(O) < 48 || !bytes.Equal(resumen256(nil, O[32:40], de, R), O[:32]) {
				return c, errContrasena
			}
		}
		if len(cl) < 32 {
			return nil, errors.New("diccionario /Encrypt inválido")
		}
		b, err := aes.NewCipher(resumen256(nil, sal[40:48], de, R))
		if err != nil {
			return nil, err
		}
		c.clave = make([]byte, 32)
		cipher.NewCBCDecrypter(b, make([]byte, 16)).CryptBlocks(c.clave, cl[:32])
		return c, nil
	}
	if len(O) < 32 {
		return nil, errors.New("diccionario /Encrypt inválido")
	}
	P, _ := d.Num(e["P"])
	var id []byte
	if a := d.Arr(d.Trailer["ID"]); len(a) > 0 {
		s, _ := d.Resolver(a[0]).(String)
		id = []byte(s)
	}
	var p4 [4]byte
	binary.LittleEndian.PutUint32(p4[:], uint32(int64(P)))
	// /Length puede faltar, estar en octetos o no ser la de la clave: si con la suya no sale /U, vale la que lo dé.
	suya := 5
	if v, _ := Int(d.Resolver(e["Length"])); V == 4 {
		suya = 16
	} else if v >= 40 {
		suya = min(v/8, 16)
	}
	for _, n := range []int{suya, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5} {
		// La contraseña vacía puede ser la del usuario o la del propietario, con la que se saca de /O la del usuario.
		for _, usuario := range [][]byte{rellenoClave, usuarioDeO(O[:32], n, R)} {
			h := md5.New()
			h.Write(usuario)
			h.Write(O[:32])
			h.Write(p4[:])
			h.Write(id)
			if R >= 4 && !meta {
				h.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF})
			}
			k := h.Sum(nil)
			if R >= 3 {
				for range 50 {
					s := md5.Sum(k[:n])
					copy(k, s[:])
				}
			}
			c.clave = k[:n]
			if c.claveBuena(U, id, R) {
				if V == 4 && n < 16 {
					d.alargarClave(c)
				}
				return c, nil
			}
		}
	}
	return c, errContrasena
}

// alargarClave: con V 4 y una clave corta, Acrobat saca las de los objetos de ella con ceros hasta 16 octetos. No lo dice en
// ningún sitio: se ve en cuál de las dos descomprime el primer stream Flate, o sale texto de uno sin filtros.
func (d *Doc) alargarClave(c *cifrado) {
	larga := *c
	larga.clave = append(slices.Clone(c.clave), make([]byte, 16-len(c.clave))...)
	probados := 0
	for n := 1; n < len(d.xref) && probados < 20; n++ {
		if d.xref[n].tipo != 1 {
			continue
		}
		s, _ := d.Obj(n).(*Stream) // aún sin descifrar
		if s == nil || len(s.Raw) == 0 {
			continue
		}
		gen, _, _ := d.lugar(n)
		seAbre := func(c *cifrado) bool {
			v := &Stream{Dict: Dict{"Type": s.Dict["Type"], "Filter": s.Dict["Filter"], "DecodeParms": s.Dict["DecodeParms"]}, Raw: s.Raw}
			c.objeto(d, v, n, gen, false)
			fs, _ := d.filtros(v)
			if len(fs) == 0 {
				return looksLikeContent(v.Raw)
			}
			_, err := inflarRapido(v.Raw, 4096)
			return err == nil && (fs[0] == "FlateDecode" || fs[0] == "Fl")
		}
		if ceros := seAbre(&larga); ceros != seAbre(c) {
			if ceros {
				c.clave = larga.clave
			}
			return
		}
		probados++
	}
}

// usuarioDeO saca de /O la contraseña del usuario, ya rellena, con la del propietario vacía (algoritmo 7).
func usuarioDeO(O []byte, n, R int) []byte {
	s := md5.Sum(rellenoClave)
	if R < 3 {
		return rc4De(s[:n], O)
	}
	for range 50 {
		s = md5.Sum(s[:n])
	}
	for i := 19; i >= 0; i-- {
		k := make([]byte, n)
		for j := range k {
			k[j] = s[j] ^ byte(i)
		}
		O = rc4De(k, O)
	}
	return O
}

// claveBuena comprueba la clave contra /U (algoritmos 4 y 5).
func (c *cifrado) claveBuena(U, id []byte, R int) bool {
	if R < 3 {
		return len(U) >= 32 && bytes.Equal(rc4De(c.clave, rellenoClave), U[:32])
	}
	if len(U) < 16 {
		return false
	}
	s := md5.Sum(append(append([]byte{}, rellenoClave...), id...))
	x := s[:]
	for i := range 20 {
		k := make([]byte, len(c.clave))
		for j := range k {
			k[j] = c.clave[j] ^ byte(i)
		}
		x = rc4De(k, x)
	}
	return bytes.Equal(x, U[:16])
}

func rc4De(k, b []byte) []byte {
	out := make([]byte, len(b))
	if c, err := rc4.NewCipher(k); err == nil {
		c.XORKeyStream(out, b)
	}
	return out
}

// resumen256: SHA-256 de la contraseña y la sal (R 5) o el algoritmo 2.B (R 6). de es el /U con que se resume la
// contraseña del propietario; con la del usuario no hay.
func resumen256(clave, sal, de []byte, R int) []byte {
	s := sha256.Sum256(slices.Concat(clave, sal, de))
	k := s[:]
	if R < 6 {
		return k
	}
	for i := 0; ; i++ {
		k1 := bytes.Repeat(slices.Concat(clave, k, de), 64)
		b, err := aes.NewCipher(k[:16])
		if err != nil {
			return k
		}
		cipher.NewCBCEncrypter(b, append([]byte{}, k[16:32]...)).CryptBlocks(k1, k1)
		m := 0
		for _, v := range k1[:16] {
			m += int(v)
		}
		switch m % 3 {
		case 0:
			t := sha256.Sum256(k1)
			k = t[:]
		case 1:
			t := sha512.Sum384(k1)
			k = t[:]
		default:
			t := sha512.Sum512(k1)
			k = t[:]
		}
		if i >= 63 && int(k1[len(k1)-1]) <= i-31 {
			return k[:32]
		}
	}
}

// bytes descifra b, del objeto n g, con el método m.
func (c *cifrado) bytes(b []byte, n, g int, m metodoCifrado) []byte {
	if m == cifNinguno {
		return b
	}
	k := c.clave
	if m != cifAES256 {
		k = append(append(make([]byte, 0, len(k)+9), k...), byte(n), byte(n>>8), byte(n>>16), byte(g), byte(g>>8))
		largo := min(len(c.clave)+5, 16)
		if m == cifAES {
			k = append(k, "sAlT"...)
			largo = 16
		}
		s := md5.Sum(k)
		k = s[:largo]
	}
	if m == cifRC4 {
		return rc4De(k, b)
	}
	// AES en CBC: 16 bytes de vector inicial, y relleno PKCS#5 al final.
	if len(b) < 32 {
		return nil
	}
	ini, b := b[:16], b[16:len(b)-len(b)%16]
	bl, err := aes.NewCipher(k)
	if err != nil {
		return nil
	}
	out := make([]byte, len(b))
	cipher.NewCBCDecrypter(bl, ini).CryptBlocks(out, b)
	if r := int(out[len(out)-1]); r >= 1 && r <= 16 {
		out = out[:len(out)-r]
	}
	return out
}

// objeto descifra las cadenas y el stream del objeto o, que es el n g. sinStms: ver longitud.
func (c *cifrado) objeto(d *Doc, o any, n, g int, sinStms bool) any {
	switch v := o.(type) {
	case String:
		return String(c.bytes([]byte(v), n, g, c.str))
	case Array:
		for i := range v {
			v[i] = c.objeto(d, v[i], n, g, sinStms)
		}
	case Dict:
		for k := range v {
			v[k] = c.objeto(d, v[k], n, g, sinStms)
		}
	case *Stream:
		t, _ := v.Dict["Type"].(Name)
		if t == "XRef" {
			return v
		}
		c.objeto(d, v.Dict, n, g, sinStms)
		m := c.stm
		if t == "Metadata" && c.metaEnClaro {
			m = cifNinguno
		}
		// Un filtro /Crypt propio manda sobre el del documento. Lo que vaya por referencia se lee como un /Length: por Resolver,
		// un filtro que lleva al propio stream no acabaría.
		valor := func(o any) any { return d.longitud(o, sinStms) }
		f, prm := valor(v.Dict["Filter"]), valor(v.Dict["DecodeParms"])
		if a, ok := f.(Array); ok && len(a) > 0 {
			f = valor(a[0])
			if p, ok := prm.(Array); ok && len(p) > 0 {
				prm = valor(p[0])
			}
		}
		if f == Name("Crypt") {
			p, _ := prm.(Dict)
			nm, _ := valor(p["Name"]).(Name)
			m = c.filtroCF[nm]
		}
		v.Raw = c.bytes(v.Raw, n, g, m)
	}
	return o
}
