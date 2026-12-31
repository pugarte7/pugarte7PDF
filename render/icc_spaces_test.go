package render

import (
	"encoding/binary"
	"fmt"
	"math"
	"testing"
)

type iccTag struct {
	name string
	data []byte
}

func iccProfile(space, pcs string, tags ...iccTag) string {
	b := make([]byte, 132+12*len(tags))
	copy(b[16:], space+pcs)
	copy(b[36:], "acsp")
	binary.BigEndian.PutUint32(b[128:], uint32(len(tags)))
	for i, tag := range tags {
		entry := b[132+12*i:]
		copy(entry, tag.name)
		binary.BigEndian.PutUint32(entry[4:], uint32(len(b)))
		binary.BigEndian.PutUint32(entry[8:], uint32(len(tag.data)))
		b = append(b, tag.data...)
	}
	return string(b)
}

// iccTable is an mft2 table with straight curves, from n components to the L*, a* and b* that node gives.
func iccTable(n, side int, node func(c []float64) [3]float64) []byte {
	b := append([]byte("mft2\x00\x00\x00\x00"), byte(n), 3, byte(side), 0)
	b = append(b, make([]byte, 36)...)
	b = append(b, 0, 2, 0, 2)
	straight := []byte{0, 0, 255, 255}
	for range n {
		b = append(b, straight...)
	}
	c := make([]float64, n)
	for k := range int(math.Pow(float64(side), float64(n))) {
		for i := n - 1; i >= 0; i-- {
			c[i] = float64(k%side) / float64(side-1)
			k /= side
		}
		v := node(c)
		for _, x := range [3]float64{v[0] * 652.8, (v[1] + 128) * 256, (v[2] + 128) * 256} {
			b = binary.BigEndian.AppendUint16(b, uint16(math.Round(x)))
		}
	}
	for range 3 {
		b = append(b, straight...)
	}
	return b
}

// A profile may take L*, a* and b* (Table 68), in their own ranges and not from 0 to 1.
func TestICCLab(t *testing.T) {
	v2 := iccTable(3, 2, func(c []float64) [3]float64 {
		return [3]float64{c[0] * 65535 / 652.8, c[1]*65535/256 - 128, c[2]*65535/256 - 128}
	})
	v4 := append([]byte("mAB \x00\x00\x00\x00\x03\x03\x00\x00\x00\x00\x00\x20"), make([]byte, 16)...) // only the last curves
	for range 3 {
		v4 = append(v4, "curv\x00\x00\x00\x00\x00\x00\x00\x00"...)
	}
	const resources = "/ColorSpace << /A [/ICCBased 7 0 R] /I [/Indexed [/ICCBased 7 0 R] 1 <00000080BC80>] >> /XObject << /M 8 0 R >>"
	image := stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/ICCBased 7 0 R]", "\x80\xbc\x80")
	for name, table := range map[string][]byte{"version 2": v2, "version 4": v4} {
		for _, extra := range []string{"", "/Range [0 100 -128 127 -128 127]", "/Alternate /DeviceRGB"} {
			profile := stream("/N 3 "+extra, iccProfile("Lab ", "Lab ", iccTag{"A2B0", table}))
			for content, want := range map[string][3]int{
				"/A cs 50 60 0 scn" + wholePage:   {206, 63, 122},
				"/A cs 80 -40 50 scn" + wholePage: {141, 217, 98},
				"/A cs" + wholePage:               {0, 0, 0},
				"/I cs 1 scn" + wholePage:         {206, 63, 122},
				"100 0 0 100 0 0 cm /M Do":        {206, 63, 122},
			} {
				if p := puntoDe(t, 50, 50, resources, content, profile, image); !pareceA(p, want) {
					t.Errorf("%s, %s, %s: %v instead of %v", name, extra, content, p, want)
				}
			}
		}
	}
}

// The first colour of an ICCBased space is all zeros, or the nearest that /Range allows, also with four components and also when the profile is
// no good (Table 74). The one of /DeviceCMYK is black, whatever is painted in its place.
func TestICCInitialColour(t *testing.T) {
	ink := iccTable(4, 2, func(c []float64) [3]float64 {
		return [3]float64{100 * (1 - c[0]) * (1 - c[1]) * (1 - c[2]) * (1 - c[3]), 0, 0}
	})
	good, bad := stream("/N 4", iccProfile("CMYK", "Lab ", iccTag{"A2B0", ink})), stream("/N 4", "no profile")
	for name, profile := range map[string]string{"good": good, "bad": bad, "alternate": stream("/N 4 /Alternate /DeviceCMYK", "no profile")} {
		if p := puntoDe(t, 50, 50, "/ColorSpace << /A [/ICCBased 7 0 R] >>", "0 1 0 rg /A cs"+wholePage, profile); p != [3]int{255, 255, 255} {
			t.Errorf("%s profile: %v", name, p)
		}
		if p := puntoDe(t, 50, 50, "/ColorSpace << /DefaultCMYK [/ICCBased 7 0 R] >>", "0 1 0 rg /DeviceCMYK cs"+wholePage, profile); max(p[0], p[1], p[2]) > 40 {
			t.Errorf("/DeviceCMYK on a %s profile: %v", name, p)
		}
	}
}

// /Range bounds the colours, the first one too, and is what the samples of an image go through (Table 90).
func TestICCRange(t *testing.T) {
	image := func(extra string) string {
		return stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/ICCBased 7 0 R] "+extra, "\x00\x80\xff")
	}
	const resources = "/ColorSpace << /A [/ICCBased 7 0 R] /I [/Indexed [/ICCBased 7 0 R] 1 <0000000080FF>] >> /XObject << /M 8 0 R /N 9 0 R >>"
	for name, data := range map[string]string{"sRGB": string(perfilRGB(2.2)), "unreadable": "no profile"} {
		profile := stream("/N 3 /Range [.5 1 0 .5 0 1]", data)
		for content, want := range map[string][3]int{
			"/A cs" + wholePage:           {128, 0, 0},
			"/A cs 0 0 0 scn" + wholePage: {128, 0, 0},
			"/A cs 0 1 1 scn" + wholePage: {128, 128, 255},
			"/I cs 1 scn" + wholePage:     {128, 64, 255},
			"100 0 0 100 0 0 cm /M Do":    {128, 64, 255},
			"100 0 0 100 0 0 cm /N Do":    {128, 128, 255}, // its own /Decode
		} {
			if p := puntoDe(t, 50, 50, resources, content, profile, image(""), image("/Decode [0 1 0 1 0 1]")); !pareceA(p, want) {
				t.Errorf("%s, %s: %v instead of %v", name, content, p, want)
			}
		}
	}
}

// An /Alternate written as an array serves an unreadable profile wherever its space is, also under another one (Table 66).
func TestICCNestedAlternate(t *testing.T) {
	const (
		turned    = "/Alternate [/DeviceN [/X /Y /Z] /DeviceRGB 8 0 R]" // red and blue exchanged
		resources = "/ColorSpace << /A [/ICCBased 7 0 R] /I [/Indexed [/ICCBased 7 0 R] 1 <000000CC6633>] " +
			"/S [/Separation /T [/ICCBased 7 0 R] 9 0 R] /P [/Pattern [/ICCBased 7 0 R]] >> /Pattern << /P 10 0 R >>"
	)
	objs := []string{
		stream("/N 3 "+turned, "no profile"),
		stream("/FunctionType 4 /Domain [0 1 0 1 0 1] /Range [0 1 0 1 0 1]", "{ exch 3 -1 roll }"),
		"<< /FunctionType 2 /Domain [0 1] /C0 [1 1 1] /C1 [.8 .4 .2] /N 1 >>",
		stream("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9 /Resources << >>", "0 0 9 9 re f"),
	}
	for _, content := range []string{"/A cs .8 .4 .2 scn", "/I cs 1 scn", "/S cs 1 scn", "/P cs .8 .4 .2 /P scn"} {
		if p := puntoDe(t, 50, 50, resources, content+wholePage, objs...); !pareceA(p, [3]int{51, 102, 204}) {
			t.Errorf("%s: %v", content, p)
		}
	}
	// One that is its own alternate has to end.
	loop := []string{stream("/N 3 /Alternate 8 0 R", "no profile"), "[/ICCBased 7 0 R]"}
	if p := puntoDe(t, 50, 50, "/ColorSpace << /A 8 0 R >>", "/A cs .8 .4 .2 scn"+wholePage, loop...); !pareceA(p, [3]int{204, 102, 51}) {
		t.Errorf("its own alternate: %v", p)
	}
}

// A profile of one component may have a table and no curve, and then it need not be gray.
func TestICCGrayTable(t *testing.T) {
	node := func(c []float64) [3]float64 { return [3]float64{92.82 * c[0], -36.95 * c[0], -11.52 * c[0]} }
	faded := func(c []float64) [3]float64 { return [3]float64{20 + 80*c[0], 0, 0} }
	profile := stream("/N 1", iccProfile("GRAY", "Lab ", iccTag{"A2B0", iccTable(1, 2, node)}))
	image := stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/ICCBased 7 0 R]", "\xff")
	black := stream("/N 1", iccProfile("GRAY", "Lab ", iccTag{"A2B1", iccTable(1, 2, faded)}))
	if p := puntoDe(t, 50, 50, "/ColorSpace << /A [/ICCBased 7 0 R] >>", "/A cs 0 scn"+wholePage, black); p != [3]int{} {
		t.Errorf("its black is that of the screen, as with the other tables: %v", p)
	}
	for content, want := range map[string][3]int{
		"/A cs 1 scn" + wholePage:  {128, 255, 255},
		"/A cs .5 scn" + wholePage: {66, 119, 119}, // half way in L*, a* and b*
		"/A cs 0 scn" + wholePage:  {0, 0, 0},
		"100 0 0 100 0 0 cm /M Do": {128, 255, 255},
	} {
		if p := puntoDe(t, 50, 50, "/ColorSpace << /A [/ICCBased 7 0 R] >> /XObject << /M 8 0 R >>", content, profile, image); !pareceA(p, want) {
			t.Errorf("%s: %v instead of %v", content, p, want)
		}
	}
}

// With few nodes a side it shows what is interpolated: the values of the table, not the colours of the screen.
func TestICCCoarseTable(t *testing.T) {
	image := func(sample string) string {
		return stream("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace [/ICCBased 7 0 R]", sample)
	}
	for _, c := range []struct {
		space, half, sample string
		n                   int
		node                func(c []float64) [3]float64
	}{
		{"RGB ", ".5 0 0", "\x80\x00\x00", 3, func(c []float64) [3]float64 { return [3]float64{92.82 * c[0], -36.95 * c[0], -11.52 * c[0]} }},
		{"CMYK", ".5 0 0 0", "\x80\x00\x00\x00", 4, func(c []float64) [3]float64 {
			v := (1 - c[0]) * (1 - c[3])
			return [3]float64{92.82 * v, -36.95 * v, -11.52 * v}
		}},
	} {
		profile := stream(fmt.Sprintf("/N %d", c.n), iccProfile(c.space, "Lab ", iccTag{"A2B0", iccTable(c.n, 2, c.node)}))
		for _, content := range []string{"/A cs " + c.half + " scn" + wholePage, "100 0 0 100 0 0 cm /M Do"} {
			if p := puntoDe(t, 50, 50, "/ColorSpace << /A [/ICCBased 7 0 R] >> /XObject << /M 8 0 R >>", content, profile, image(c.sample)); !pareceA(p, [3]int{66, 119, 119}) {
				t.Errorf("%s, %s: %v", c.space, content, p)
			}
		}
	}
}

// The black of a profile of lights is taken to that of the screen only with the table of the relative intent, as the other readers do.
func TestICCBlackOfLights(t *testing.T) {
	table := iccTable(3, 5, func(c []float64) [3]float64 { return [3]float64{30 + 70*min(c[0], c[1], c[2]), 0, 0} })
	for name, want := range map[string][3]int{"A2B0": {71, 71, 71}, "A2B1": {}} {
		profile := stream("/N 3", iccProfile("RGB ", "Lab ", iccTag{name, table}))
		if p := puntoDe(t, 50, 50, "/ColorSpace << /A [/ICCBased 7 0 R] >>", "/A cs 0 0 0 scn"+wholePage, profile); !pareceA(p, want) {
			t.Errorf("%s: %v instead of %v", name, p, want)
		}
	}
}
