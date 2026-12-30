package pdf

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

// encryption is how a file is encrypted: what its /Encrypt says, and the length of the key that it really has.
type encryption struct {
	dict     string
	revision int
	length   int
	padded   bool // the keys of the objects come from the key with zeros up to 16 bytes
	aes      bool
}

const contentInClear = "0 0 200 200 re f"

// file writes a page with contentInClear, in a stream with the dictionary dic (deflated if it is not empty), encrypted or not, and
// the objects more, from 6 on.
func (e encryption) file(dic string, inClear bool, more ...string) []byte {
	pad, id := []byte(rellenoClave), "0123456789abcdef"
	owner := strings.Repeat("o", 32)
	h := md5.Sum(append(bytes.Clone(pad), owner+"\xFC\xFF\xFF\xFF"+id...))
	user := bytes.Clone(pad)
	if e.revision > 2 {
		for range 50 {
			h = md5.Sum(h[:e.length])
		}
		s := md5.Sum(append(bytes.Clone(pad), id...))
		user = s[:]
		for i := range 20 {
			k := bytes.Clone(h[:e.length])
			for j := range k {
				k[j] ^= byte(i)
			}
			user = rc4De(k, user)
		}
		user = append(user, make([]byte, 16)...)
	} else {
		user = rc4De(h[:e.length], user)
	}
	data := []byte(contentInClear)
	if dic != "" {
		data = zlibLevel(data, 6)
	}
	if !inClear {
		k := bytes.Clone(h[:e.length])
		if e.padded {
			k = append(k, make([]byte, 16-len(k))...)
		}
		n := min(len(k)+5, 16)
		k = append(k, 4, 0, 0, 0, 0)
		if e.aes {
			s := md5.Sum(append(k, "sAlT"...))
			b, _ := aes.NewCipher(s[:])
			r := 16 - len(data)%16
			data = append(data, bytes.Repeat([]byte{byte(r)}, r)...)
			iv := []byte("initial vector..")
			cipher.NewCBCEncrypter(b, iv).CryptBlocks(data, data)
			data = append(iv, data...)
		} else {
			s := md5.Sum(k)
			data = rc4De(s[:n], data)
		}
	}
	f := newFile().page(200, "/Contents 4 0 R")
	f.obj(4, streamOf(dic, string(data)))
	f.obj(5, fmt.Sprintf("<< /Filter /Standard /P -4 /R %d /O <%s> /U <%s> %s >>", e.revision, hex.EncodeToString([]byte(owner)), hex.EncodeToString(user), e.dict))
	nums := []int{1, 2, 3, 4, 5}
	for i, o := range more {
		f.obj(6+i, o)
		nums = append(nums, 6+i)
	}
	return f.end(f.table(fmt.Sprintf("/Encrypt 5 0 R /ID [<%x> <%x>]", id, id), nums...))
}

func contentOf(t *testing.T, data []byte) string {
	t.Helper()
	d, err := AbrirDatos(data)
	if err != nil {
		return err.Error()
	}
	p, err := d.Pagina(1)
	if err != nil {
		return err.Error()
	}
	b, err := d.Contenido(p)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

const filterV2 = "/V 4 /CF << /F << /CFM /V2 /Length 5 >> >> /StmF /F /StrF /F"

// The length of the key is the one with which /U comes out right, whatever /Length says.
func TestKeyLengths(t *testing.T) {
	for name, e := range map[string]encryption{
		"40 bits, V 1":            {"/V 1", 2, 5, false, false},
		"40 bits, V 2":            {"/V 2 /Length 40", 3, 5, false, false},
		"128 bits, in bytes":      {"/V 2 /Length 16", 3, 16, false, false},
		"64 bits, no length":      {"/V 2", 3, 8, false, false},
		"40 bits, V 4":            {filterV2 + " /Length 40", 4, 5, false, false},
		"64 bits, V 4":            {filterV2 + " /Length 64", 4, 8, false, false},
		"40 bits, V 4, padded":    {filterV2 + " /Length 40", 4, 5, true, false},
		"48 bits, V 4, padded":    {filterV2 + " /Length 48", 4, 6, true, false},
		"128 bits, V 4":           {filterV2, 4, 16, false, false},
		"AES that says 40 bits":   {strings.Replace(filterV2, "/V2", "/AESV2", 1) + " /Length 40", 4, 16, false, true},
		"AES that says 16":        {strings.Replace(filterV2, "/V2", "/AESV2", 1) + " /Length 16", 4, 16, false, true},
		"AES with a key of 40":    {strings.Replace(filterV2, "/V2", "/AESV2", 1) + " /Length 40", 4, 5, true, true},
		"AES with 40, not padded": {strings.Replace(filterV2, "/V2", "/AESV2", 1) + " /Length 40", 4, 5, false, true},
	} {
		for _, dic := range []string{"/Filter /FlateDecode", ""} {
			if c := contentOf(t, e.file(dic, false)); c != contentInClear {
				t.Errorf("%s %s: the content is %q", name, dic, c)
			}
		}
	}
}

// A stream has its own Crypt filter, written directly or by reference.
func TestCryptFilterByReference(t *testing.T) {
	for _, own := range []string{"/Identity", "/F"} {
		e := encryption{strings.Replace(filterV2, "/StmF /F", "/StmF "+map[string]string{"/F": "/Identity", "/Identity": "/F"}[own], 1), 4, 16, false, false}
		for _, dic := range []string{
			"/Filter [/Crypt /FlateDecode] /DecodeParms [<< /Name " + own + " >> null]",
			"/Filter 6 0 R /DecodeParms [<< /Name " + own + " >> null]",
			"/Filter [7 0 R /FlateDecode] /DecodeParms [8 0 R null]",
			"/Filter [/Crypt /FlateDecode] /DecodeParms 9 0 R",
			"/Filter [/Crypt /FlateDecode] /DecodeParms [<< /Name 10 0 R >> null]",
		} {
			c := contentOf(t, e.file(dic, own == "/Identity", "[/Crypt /FlateDecode]", "/Crypt", "<< /Name "+own+" >>", "[8 0 R null]", own))
			if c != contentInClear {
				t.Errorf("%s, with %s: the content is %q", dic, own, c)
			}
		}
	}
	// A filter that is the stream itself: only that it ends.
	contentOf(t, encryption{filterV2, 4, 16, false, false}.file("/Filter 4 0 R", false))
}
