package render

import (
	"encoding/hex"
	"math"
	"testing"

	"pugarte7pdf/pdf"
)

// type0 reads a Type 0 font that is not embedded.
func type0(encoding any, ordering string, more pdf.Dict) *Tipo {
	font := pdf.Dict{"Subtype": pdf.Name("CIDFontType0"), "DW": 1000, "CIDSystemInfo": pdf.Dict{"Ordering": pdf.String(ordering)}}
	for k, v := range more {
		font[k] = v
	}
	return leerFuente(&pdf.Doc{}, pdf.Dict{"Subtype": pdf.Name("Type0"), "Encoding": encoding, "DescendantFonts": pdf.Array{font}})
}

// The CIDs of Adobe's CMap files, for codes that a standard encoding or a system font answers otherwise.
func TestPredefinedCMaps(t *testing.T) {
	for _, c := range []struct {
		cmap, ordering, code string
		cid                  int
	}{
		{"GBK-EUC-H", "GB1", "41", 846}, {"GBK-EUC-H", "GB1", "20", 7716}, {"GB-EUC-H", "GB1", "7a", 903}, {"GBK-EUC-V", "GB1", "42", 847},
		{"GBK2K-H", "GB1", "41", 34}, {"HKscs-B5-H", "CNS1", "42", 35}, {"GBK2K-H", "GB1", "81398b33", 4707}, {"GBpc-EUC-H", "GB1", "a6da", 574},

		{"UniJIS-UCS2-V", "Japan1", "3001", 7887}, {"UniJIS-UCS2-V", "Japan1", "300c", 7911}, {"90ms-RKSJ-V", "Japan1", "815b", 7891},
		{"V", "Japan1", "2123", 7888}, {"EUC-V", "Japan1", "a1d6", 7911}, {"UniJIS-UTF16-V", "Japan1", "300c", 7911},
		{"UniGB-UCS2-V", "GB1", "3002", 574}, {"GBK-EUC-V", "GB1", "a3ac", 573}, {"ETen-B5-V", "CNS1", "a175", 154},
		{"UniCNS-UCS2-V", "CNS1", "300c", 154}, {"KSCms-UHC-V", "Korea1", "a1a3", 8057}, {"UniKS-UCS2-V", "Korea1", "300c", 8069},
		{"UniJIS-UTF16-V", "Japan1", "65e5", 3284},

		{"UniJIS-UCS2-H", "Japan1", "2018", 670}, {"UniJIS-UCS2-H", "Japan1", "201c", 672}, {"UniJIS-UCS2-H", "Japan1", "221e", 703},
		{"90ms-RKSJ-H", "Japan1", "8167", 672}, {"90ms-RKSJ-H", "Japan1", "8cae", 1892}, {"90ms-RKSJ-H", "Japan1", "96dd", 3819},
		{"UniJIS-UTF16-H", "Japan1", "9905", 3819}, {"H", "Japan1", "2148", 672}, {"EUC-H", "Japan1", "a1c7", 671},
		{"UniJIS-UTF16-H", "Japan1", "d842dfb7", 13706}, {"UniJIS-UTF8-H", "Japan1", "e697a5", 3284}, {"UniJIS-UTF32-H", "Japan1", "000065e5", 3284},

		{"ETen-B5-H", "CNS1", "a55d", 781}, {"ETen-B5-H", "CNS1", "b4e4", 3237}, {"UniCNS-UCS2-H", "CNS1", "5305", 781},
		{"UniCNS-UCS2-H", "CNS1", "00e9", 18808}, {"UniCNS-UTF16-H", "CNS1", "56fd", 15716}, {"UniCNS-UTF16-H", "CNS1", "00fc", 18827},

		{"HKscs-B5-H", "CNS1", "9def", 16002}, {"HKscs-B5-H", "CNS1", "925d", 14755}, {"UniCNS-UTF16-H", "CNS1", "5605", 16002},
		{"UniCNS-UTF16-H", "CNS1", "d860dee2", 16005}, {"UniCNS-UTF16-H", "CNS1", "d841df79", 15805},

		{"CNS-EUC-H", "CNS1", "41", 13681}, {"CNS-EUC-H", "CNS1", "e5ed", 3773}, {"CNS-EUC-H", "CNS1", "8ea2e9dd", 12824},
		{"CNS-EUC-V", "CNS1", "e5c5", 3733}, {"CNS-EUC-V", "CNS1", "8ea2ecb1", 13062},

		{"83pv-RKSJ-H", "Japan1", "41", 34}, {"83pv-RKSJ-H", "Japan1", "86af", 7492}, {"90pv-RKSJ-H", "Japan1", "5c", 61},
		{"90pv-RKSJ-H", "Japan1", "fd", 152}, {"Ext-RKSJ-H", "Japan1", "948d", 7774}, {"Add-RKSJ-H", "Japan1", "ec9a", 7610},
		{"KSCpc-EUC-H", "Korea1", "a5da", 8578}, {"GBpc-EUC-H", "GB1", "fd", 7713}, {"B5pc-H", "CNS1", "fd", 96},
	} {
		f := type0(pdf.Name(c.cmap), c.ordering, nil)
		b, _ := hex.DecodeString(c.code)
		code, n := f.cm.siguiente(append(b, "zzz"...))
		if cid := f.cidDe(code); cid != c.cid || n != len(b) {
			t.Errorf("%s <%s>: CID %d of %d bytes, not %d of %d", c.cmap, c.code, cid, n, c.cid, len(b))
		}
		if v := c.cmap[len(c.cmap)-1] == 'V'; f.cm.vertical != v {
			t.Errorf("%s: vertical is %v", c.cmap, !v)
		}
	}
}

// A font of a collection that is not embedded shows the characters of its CIDs, whatever CMap says them and whatever it is called.
func TestCollectionWithoutFont(t *testing.T) {
	font := func(name, encoding, ordering string) *Tipo {
		return leerFuente(&pdf.Doc{}, pdf.Dict{"Subtype": pdf.Name("Type0"), "BaseFont": pdf.Name(name), "Encoding": pdf.Name(encoding), "DescendantFonts": pdf.Array{
			pdf.Dict{"Subtype": pdf.Name("CIDFontType2"), "CIDSystemInfo": pdf.Dict{"Ordering": pdf.String(ordering)}, "DW": 1000}}})
	}
	like := font("MingLiU", "UniCNS-UTF8-H", "CNS1")
	for _, c := range []struct{ what, name, encoding, ordering, code, like string }{
		{"CIDs of Identity-H", "MingLiU", "Identity-H", "CNS1", "\x02\x95", "中"},
		{"vertical bracket", "MingLiU", "ETen-B5-V", "CNS1", "\xa1\x75", "﹁"},
		{"narrow A", "MingLiU", "ETen-B5-H", "CNS1", "A", "A"},
		{"the collection is that of the CMap", "MingLiU", "ETen-B5-H", "Identity", "\xa4\xa4", "中"},
		{"the system has one of that name", "Arial", "UniCNS-UTF16-H", "CNS1", "\x00A", "A"},
	} {
		f := font(c.name, c.encoding, c.ordering)
		cid, _ := f.cm.siguiente([]byte(c.code))
		want, _ := like.cm.siguiente([]byte(c.like))
		a, b := f.glifoDe(cid).caja, like.glifoDe(want).caja
		if d := max(math.Abs(a.X0-b.X0), math.Abs(a.X1-b.X1), math.Abs(a.Y0-b.Y0), math.Abs(a.Y1-b.Y1)); d > 0.02 {
			t.Errorf("%s: a glyph in %v, not the one of %s, in %v", c.what, a, c.like, b)
		}
	}
}
