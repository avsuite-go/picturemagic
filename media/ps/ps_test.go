// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

package ps

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the compression JPEG.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/media/internal/postscript/draw"
	"github.com/avsuite-go/picturemagic/raster"
)

// read reads a program.
//
// Parameters:
//   - program: the program.
//   - name: the format, or "" to find it from the start of the program.
//   - scenes: the images that the user selected.
//   - settings: pairs of a name and a value.
func read(t testing.TB, program, name, scenes string, settings ...string) ([]*raster.Image, error) {
	t.Helper()
	o := &format.DecodeOptions{Scenes: scenes}
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	return format.Decode([]byte(program), name, o)
}

// eps makes a program that draws in an area with 100 x 100 points.
func eps(program string) string {
	return "%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 100 100\n%%EndComments\n" + program + "\nshowpage\n"
}

// These are the colors for the tests.
var (
	none  = [4]int{255, 255, 255, 0}
	black = [4]int{0, 0, 0, 255}
	red   = [4]int{255, 0, 0, 255}
	green = [4]int{0, 255, 0, 255}
	blue  = [4]int{0, 0, 255, 255}
	white = [4]int{255, 255, 255, 255}
)

// want is the expected color at a position. The position is in points from the lower left corner.
type want struct {
	x, y  int
	color [4]int
}

// at returns the color of an image in 8 bits.
func at(m *raster.Image, x, y int) [4]int {
	c := m.ColorAt(x, y)
	return [4]int{int(raster.To8(c.Red)), int(raster.To8(c.Green)), int(raster.To8(c.Blue)), int(raster.To8(c.Alpha))}
}

// near returns true if the colors differ only a little.
func near(a, b [4]int) bool {
	if a[3] == 0 && b[3] == 0 {
		return true
	}
	for i := range a {
		if d := a[i] - b[i]; d < -3 || d > 3 {
			return false
		}
	}
	return true
}

// TestDraw draws small programs and examines some pixels.
func TestDraw(t *testing.T) {
	const redBox = "1 0 0 setrgbcolor "
	for _, c := range []struct {
		name, program string
		want          []want
	}{
		{"fill", redBox + "10 10 moveto 50 10 lineto 50 50 lineto 10 50 lineto closepath fill",
			[]want{{30, 30, red}, {60, 30, none}, {30, 5, none}}},
		{"even-odd", "0 0 90 90 4 copy newpath pop pop pop pop 0 0 moveto 90 0 rlineto 0 90 rlineto -90 0 rlineto closepath " +
			"30 30 moveto 30 0 rlineto 0 30 rlineto -30 0 rlineto closepath eofill", []want{{10, 10, black}, {45, 45, none}}},
		{"stroke", "0 1 0 setrgbcolor 20 setlinewidth 10 50 moveto 90 50 lineto stroke", []want{{50, 50, green}, {50, 70, none}, {5, 50, none}}},
		{"long stroke", "2 setlinecap 20 setlinewidth 10 50 moveto 80 50 lineto stroke", []want{{5, 50, black}, {85, 50, black}, {95, 50, none}}},
		{"flat pen", "50 50 translate 4 1 scale 10 setlinewidth 0 -40 moveto 0 40 lineto stroke 0 0 moveto 10 0 lineto stroke",
			[]want{{35, 80, black}, {25, 80, none}, {85, 52, black}, {85, 60, none}}},
		{"dash", "10 setlinewidth [20 20] 0 setdash 0 50 moveto 100 50 lineto stroke", []want{{10, 50, black}, {30, 50, none}, {50, 50, black}}},
		{"arc", "0 0 1 setrgbcolor 50 50 40 0 360 arc closepath fill 1 setgray 50 50 10 360 0 arcn fill",
			[]want{{50, 80, blue}, {50, 50, white}, {15, 15, none}}},
		{"arct", "10 10 moveto 10 90 90 90 40 arct 90 90 lineto 90 10 lineto closepath fill", []want{{13, 87, none}, {50, 50, black}, {30, 80, black}}},
		{"clip", "20 20 40 40 rectclip " + redBox + "0 0 100 100 rectfill initclip 0 0 1 setrgbcolor 80 80 20 20 rectfill",
			[]want{{30, 30, red}, {70, 30, none}, {90, 90, blue}}},
		{"clip levels", "gsave 0 0 50 100 rectclip gsave 0 0 100 50 rectclip " + redBox + "0 0 100 100 rectfill grestore 0 0 1 setrgbcolor " +
			"0 50 100 10 rectfill grestore 0 1 0 setrgbcolor 60 60 10 10 rectfill",
			[]want{{20, 20, red}, {20, 80, none}, {60, 20, none}, {20, 55, blue}, {60, 55, none}, {65, 65, green}}},
		{"save", redBox + "save 0 0 1 setrgbcolor 50 50 translate restore 0 0 40 40 rectfill", []want{{20, 20, red}, {70, 70, none}}},
		{"cmyk", "0 1 1 0 setcmykcolor 0 0 100 100 rectfill", []want{{50, 50, [4]int{237, 28, 36, 255}}}},
		{"hsb", "0.66667 1 1 sethsbcolor 0 0 100 100 rectfill", []want{{50, 50, blue}}},
		{"separation", "[/Separation /Spot /DeviceRGB {0 exch 0 exch}] setcolorspace 1 setcolor 0 0 100 100 rectfill", []want{{50, 50, blue}}},
		{"indexed", "[/Indexed /DeviceRGB 1 <ff00000000ff>] setcolorspace 1 setcolor 0 0 100 100 rectfill", []want{{50, 50, blue}}},
		{"cie", "[/CIEBasedABC << /WhitePoint [0.9505 1 1.089] /DecodeLMN [{2.2 exp} dup dup] /MatrixLMN [0.4124 0.2126 0.0193 0.3576 0.7152 " +
			"0.1192 0.1805 0.0722 0.9505] >>] setcolorspace 1 0 0 setcolor 0 0 100 100 rectfill", []want{{50, 50, red}}},
		{"image", "100 100 scale 2 2 8 [2 0 0 2 0 0] {<ff000000>} image", []want{{25, 25, white}, {75, 25, black}, {25, 75, black}}},
		{"image from file", "100 100 scale /DeviceRGB setcolorspace << /ImageType 1 /Width 2 /Height 1 /BitsPerComponent 8 /Decode [0 1 0 1 0 1] " +
			"/ImageMatrix [2 0 0 -1 0 1] /DataSource currentfile /ASCIIHexDecode filter >> image\nff00000000ff>\n", []want{{25, 50, red}, {75, 50, blue}}},
		{"image with planes", "100 100 scale 1 1 8 [1 0 0 1 0 0] {<00>} {<ff>} {<00>} true 3 colorimage", []want{{50, 50, green}}},
		{"image with 12 bits", "100 100 scale 2 1 12 [2 0 0 1 0 0] {<fff000>} image", []want{{25, 50, white}, {75, 50, black}}},
		{"image in special space", "100 100 scale [/Separation /Spot /DeviceRGB {1 exch sub dup 1 exch}] setcolorspace << /ImageType 1 /Width 2 /Height 1 " +
			"/BitsPerComponent 1 /Decode [0 1] /ImageMatrix [2 0 0 1 0 0] /DataSource <40> >> image", []want{{25, 50, white}, {75, 50, [4]int{0, 255, 0, 255}}}},
		{"image mask", redBox + "100 100 scale 2 1 true [2 0 0 1 0 0] {<80>} imagemask", []want{{25, 50, red}, {75, 50, none}}},
		{"mask of a letter", "/F << /FontType 3 /FontMatrix [1 0 0 1 0 0] /FontBBox [0 0 1 1] /Encoding 256 array /BuildChar {pop pop 1 0 0 0 1 1 " +
			"setcachedevice 200 200 true [200 0 0 200 0 0] {<" + strings.Repeat("aa", 25) + ">} imagemask} >> definefont 100 scalefont setfont " +
			"0 0 moveto (a) show", []want{{50, 50, [4]int{0, 0, 0, 128}}}},
		{"smooth image", "100 100 scale /DeviceGray setcolorspace << /ImageType 1 /Width 200 /Height 200 /BitsPerComponent 1 /Decode [0 1] " +
			"/Interpolate true /ImageMatrix [200 0 0 200 0 0] /DataSource {<" + strings.Repeat("aa", 25) + ">} >> image",
			[]want{{50, 50, [4]int{128, 128, 128, 255}}}},
		{"masked image", "100 100 scale /DeviceGray setcolorspace << /ImageType 3 /InterleaveType 3 " +
			"/DataDict << /ImageType 1 /Width 1 /Height 1 /BitsPerComponent 8 /Decode [0 1] /ImageMatrix [1 0 0 1 0 0] /DataSource <00> >> " +
			"/MaskDict << /ImageType 1 /Width 2 /Height 1 /BitsPerComponent 1 /Decode [0 1] /ImageMatrix [2 0 0 1 0 0] /DataSource <40> >> >> image",
			[]want{{25, 50, black}, {75, 50, none}}},
		{"color key", "100 100 scale /DeviceGray setcolorspace << /ImageType 4 /Width 2 /Height 1 /BitsPerComponent 8 /Decode [0 1] /MaskColor [255] " +
			"/ImageMatrix [2 0 0 1 0 0] /DataSource <00ff> >> image", []want{{25, 50, black}, {75, 50, none}}},
		{"pattern", "<< /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 20 20] /XStep 20 /YStep 20 /PaintProc {pop 1 0 0 setrgbcolor " +
			"0 0 10 20 rectfill 0 0 1 setrgbcolor 10 0 10 20 rectfill} >> matrix makepattern setpattern 0 0 100 100 rectfill",
			[]want{{5, 50, red}, {15, 50, blue}, {45, 50, red}}},
		{"pattern without color", "0 1 0 setrgbcolor << /PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 20 20] /XStep 20 /YStep 20 " +
			"/PaintProc {pop 1 0 0 setrgbcolor 0 0 10 20 rectfill} >> matrix makepattern 0 1 0 4 3 roll setpattern 0 0 100 100 rectfill",
			[]want{{5, 50, green}, {15, 50, none}}},
		{"shading", "<< /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 100 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] " +
			"/C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> shfill", []want{{50, 50, [4]int{126, 0, 129, 255}}, {0, 50, [4]int{254, 0, 1, 255}}}},
		{"mesh", "<< /ShadingType 4 /ColorSpace /DeviceRGB /DataSource [0 0 0 1 0 0 0 200 0 1 0 0 0 0 200 1 0 0] >> shfill",
			[]want{{30, 30, red}, {48, 48, red}}},
		{"letter as procedure", "/F << /FontType 3 /FontMatrix [0.01 0 0 0.01 0 0] /FontBBox [0 0 100 100] /Encoding 256 array 0 1 255 {1 index exch /box put} " +
			"for /BuildGlyph {pop pop 60 0 0 0 50 50 setcachedevice 1 0 0 setrgbcolor 0 0 50 50 rectfill} >> definefont pop /F 100 selectfont " +
			"0 0 1 setrgbcolor 0 0 moveto (ab) show currentpoint pop 120 eq {80 80 20 20 rectfill} if",
			[]want{{25, 25, blue}, {55, 25, none}, {70, 25, blue}, {90, 90, blue}}},
		{"letter", "/Helvetica-Bold findfont 200 scalefont setfont 10 -20 moveto (I) show", []want{{38, 50, black}, {80, 50, none}}},
		{"symbol", "/ZapfDingbats 100 selectfont 0 0 moveto (n) show", []want{{35, 35, black}}},
		{"width", "/Times-Roman 1000 selectfont (AB) stringwidth pop round 1389 eq {0 0 100 100 rectfill} if", []want{{50, 50, black}}},
		{"spaces", "/Courier 100 selectfont 0 0 moveto 10 0 32 5 0 (a b) awidthshow currentpoint pop round 205 eq {0 0 100 100 rectfill} if",
			[]want{{50, 50, black}}},
		{"charpath", "/Helvetica-Bold 200 selectfont 10 -20 moveto (I) true charpath clip 1 0 0 setrgbcolor 0 0 100 100 rectfill",
			[]want{{38, 50, red}, {80, 50, none}}},
		{"strokepath", "20 setlinewidth 10 50 moveto 90 50 lineto strokepath clip newpath " + redBox + "0 0 100 100 rectfill",
			[]want{{50, 50, red}, {50, 70, none}}},
		{"user path", redBox + "{0 0 100 100 setbbox 10 10 moveto 80 0 rlineto 0 80 rlineto closepath} ufill", []want{{70, 30, red}, {20, 70, none}}},
		{"packed user path", redBox + "[[0 0 100 100 10 10 80 0 0 80] <00 01 22 04 0a>] cvlit ufill", []want{{70, 30, red}, {20, 70, none}}},
		{"form", "<< /FormType 1 /BBox [0 0 10 10] /Matrix [2 0 0 2 0 0] /PaintProc {pop 0 0 100 100 rectfill} >> execform 80 80 10 10 rectfill",
			[]want{{15, 15, black}, {25, 25, none}, {85, 85, black}}},
		{"path parts", "10 10 moveto 50 0 rlineto 0 50 rlineto closepath pathbbox 60 eq exch 60 eq and exch 10 eq and exch 10 eq and newpath " +
			"{0 0 100 100 rectfill} if", []want{{50, 50, black}}},
		{"caught error", "{1 0 div} stopped {pop pop 0 0 100 100 rectfill} if", []want{{50, 50, black}}},
	} {
		images, err := read(t, eps(c.program), "", "")
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		for _, w := range c.want {
			if got := at(images[0], w.x, 99-w.y); !near(got, w.color) {
				t.Errorf("%s: the color at %d,%d is %v, not %v", c.name, w.x, w.y, got, w.color)
			}
		}
	}
}

// TestSizes examines the size and the number of the images.
func TestSizes(t *testing.T) {
	const two = "%!PS\n10 10 20 20 rectfill showpage 20 10 20 20 rectfill showpage\n"
	const part = "%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 100 100 140.4 130.6\n100 100 5 5 rectfill showpage\n"
	for _, c := range []struct {
		program, name string
		settings      []string
		count         int
		width, height int
	}{
		{two, "", nil, 2, 611, 791},
		{two, "", []string{"density", "144x72"}, 2, 1223, 791},
		{two, "", []string{"page", "200x300"}, 2, 199, 299},
		{part, "", nil, 1, 39, 30},
		{part, "EPS", nil, 1, 40, 31},
		{part, "EPS", []string{"density", "144"}, 1, 81, 61},
		{part, "EPS", []string{"eps:use-cropbox", "false"}, 1, 39, 30},
		{"%!PS\n10 10 20 20 rectfill\n", "", nil, 1, 611, 791}, // The program does not finish its page.
	} {
		images, err := read(t, c.program, c.name, "", c.settings...)
		if err != nil {
			t.Fatal(err)
		}
		if m := images[0]; len(images) != c.count || m.Width() != c.width || m.Height() != c.height {
			t.Errorf("%q, %s, %v: there are %d images with %dx%d pixels", c.program[:20], c.name, c.settings, len(images), m.Width(), m.Height())
		}
	}
	images, err := read(t, two, "", "1")
	if err != nil || images[0].Width() != 1 || images[1].Width() != 611 {
		t.Errorf("the selection of an image is not correct: %v", err)
	}
	images, err = read(t, part, "EPS", "")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"ps:Level": "PS-Adobe-3.0 EPSF-3.0", "ps:HiResBoundingBox": "40.4x30.6+100+100"} {
		if got, _ := images[0].Properties.Get(name); got != text {
			t.Errorf("the property %s is %q, not %q", name, got, text)
		}
	}
	if got := at(images[0], 2, 28); got != black { // The left lower corner of the box is the corner of the image.
		t.Errorf("the color in the corner is %v", got)
	}
}

// TestComments examines the profiles and the names of inks.
func TestComments(t *testing.T) {
	c := readComments([]byte("%!PS-Adobe-3.0\r%%BoundingBox: 0 0 10 10\r%%HiResBoundingBox: 0 0 9.5 9.5\r%%BeginDocument: a\r" +
		"%%HiResBoundingBox: 0 0 99 99\r%%EndDocument\r%%DocumentCustomColors: (Gold)\r%%+ (Silver)\r%%BeginICCProfile: x\r% 0102 0a\r" +
		"%%EndICCProfile\r%BeginPhotoshop: 2\r% ff00ee\r%%EndPhotoshop\r<?xpacket begin='x'?><x/><?xpacket end='w'?>\r"))
	if c.box != [4]float64{0, 0, 9.5, 9.5} {
		t.Errorf("the box is %v", c.box)
	}
	for name, want := range map[string]string{"icc": "\x01\x02\x0a", "8bim": "\xff\x00", "xmp": "<?xpacket begin='x'?><x/><?xpacket end='w'?>"} {
		if string(c.profiles[name]) != want {
			t.Errorf("the profile %s is %q", name, c.profiles[name])
		}
	}
	if got, _ := c.properties.Get("pdf:SpotColor-1"); got != "(Silver)" {
		t.Errorf("the second ink is %q", got)
	}
}

// TestWriter reads the programs that the port writes.
func TestWriter(t *testing.T) {
	for _, name := range []string{"EPS", "EPSF", "EPI", "EPSI", "EPS2", "EPS3", "EPT", "EPT2", "EPT3"} {
		for _, c := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionLZW, raster.CompressionZip} {
			source := reftest.Noise(t, 23, 17, raster.SRGB)
			var b bytes.Buffer
			if err := format.Encode(&b, []*raster.Image{source}, name, &format.EncodeOptions{Compression: c}); err != nil {
				t.Fatal(err)
			}
			reader := "EPS" // The names with a number are only for the writers.
			if strings.HasPrefix(name, "EPT") {
				reader = "EPT"
			}
			images, err := read(t, b.String(), reader, "")
			if err != nil {
				t.Fatalf("%s, %v: %v", name, c, err)
			}
			for y := range 17 {
				for x := range 23 {
					if p, q := at(images[0], x, y), at(source, x, y); p != q {
						t.Fatalf("%s, %v: the pixel %d,%d is %v, not %v", name, c, x, y, p, q)
					}
				}
			}
		}
	}
}

// TestLossy reads programs with compressed photographs.
func TestLossy(t *testing.T) {
	source := reftest.Noise(t, 64, 48, raster.SRGB)
	var b bytes.Buffer
	if err := format.Encode(&b, []*raster.Image{source}, "EPS3", &format.EncodeOptions{Compression: raster.CompressionJPEG, Quality: 100}); err != nil {
		t.Fatal(err)
	}
	images, err := read(t, b.String(), "EPS", "")
	if err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for y := range 48 {
		for x := range 64 {
			p, q := at(images[0], x, y), at(source, x, y)
			for i := range 3 {
				total += math.Abs(float64(p[i] - q[i]))
			}
		}
	}
	if mean := total / (64 * 48 * 3); mean > 40 { // The picture has noise, and JPEG removes a large part of its colors.
		t.Errorf("the mean difference is %.1f", mean)
	}
}

// TestErrors reads programs that are not correct.
func TestErrors(t *testing.T) {
	for _, c := range []struct{ program, text string }{
		{"%!PS\nunknown\n", "undefined in unknown"},
		{"%!PS\n1 0 div\n", "undefinedresult in div"},
		{"%!PS\n10 lineto\n", "stackunderflow in lineto"},
		{"%!PS\n10 10 lineto\n", "nocurrentpoint in lineto"},
		{"%!PS\n(a) (r) file\n", "undefinedfilename in file"},
		{"%!PS\n/F {F 1} def F\n", "limitcheck"},
		{"%!PS\n{gsave} loop\n", "limitcheck in gsave"},
	} {
		if _, err := read(t, c.program, "", ""); err == nil || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%q: the error is %v", c.program, err)
		}
	}
	for _, header := range []string{previewMark, previewMark + strings.Repeat("\x00", 40), previewMark + strings.Repeat("\xff", 40)} {
		if _, err := read(t, header, "EPT", ""); err == nil {
			t.Errorf("%q is not an error", header)
		}
	}
}

// page returns a program that draws many shapes and a text.
func page() string {
	var b strings.Builder
	b.WriteString("%!PS\n/Times-Roman 10 selectfont\n")
	for i := range 100 {
		fmt.Fprintf(&b, "0 0 1 setrgbcolor %d %d 200 200 rectfill\n0 setgray 20 %d moveto (The quick brown fox jumps over the lazy dog.) show\n", 3*i, 5*i, 7*i)
	}
	return b.String() + "showpage\n"
}

// BenchmarkDecode measures a page with 100 squares and 100 lines of text.
func BenchmarkDecode(b *testing.B) {
	program := page()
	for b.Loop() {
		if _, err := read(b, program, "", ""); err != nil {
			b.Fatal(err)
		}
	}
}

// FuzzDecode examines that no file stops the program.
func FuzzDecode(f *testing.F) {
	f.Add(eps("/Helvetica 20 selectfont 10 10 moveto (a) show 0 0 10 10 rectfill"))
	f.Add(eps("100 100 scale 2 2 8 [2 0 0 2 0 0] {<ff000000>} image"))
	f.Add(eps("<< /ShadingType 4 /ColorSpace /DeviceRGB /DataSource [0 0 0 1 0 0 0 200 0 1 0 0 0 0 200 1 0 0] >> shfill"))
	f.Fuzz(func(t *testing.T, program string) {
		draw.Limits.Steps, draw.Limits.Memory = 100000, 1<<24
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 800, Height: 800, Memory: 1 << 24}}
		format.Find("EPS").Read([]byte(program), o)
	})
}
