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

package pcl_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/media/internal/pcl"
	_ "github.com/avsuite-go/picturemagic/media/pcl"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/go-opentype/fonts/arimo"
)

// read reads a document.
//
// Parameters:
//   - density: the number of pixels in an inch.
//   - scenes: the images that the user selected.
func read(data, density, scenes string) ([]*raster.Image, error) {
	o := &format.DecodeOptions{Scenes: scenes}
	o.Defines.Set("density", density)
	return format.Decode([]byte(data), "PCL", o)
}

// These are the colors for the tests.
var (
	none  = [4]int{255, 255, 255, 0}
	black = [4]int{0, 0, 0, 255}
	white = [4]int{255, 255, 255, 255}
	red   = [4]int{255, 0, 0, 255}
	green = [4]int{0, 255, 0, 255}
	blue  = [4]int{0, 0, 255, 255}
	gray  = [4]int{128, 128, 128, 255}
)

// near returns true if two colors differ only a little.
func near(a, b [4]int) bool {
	for i := range a {
		if d := a[i] - b[i]; d < -4 || d > 4 {
			return a[3] == 0 && b[3] == 0
		}
	}
	return true
}

// want is the expected color of a pixel.
type want struct {
	x, y  int
	color [4]int
}

// example is a page with some examined pixels.
type example struct {
	name, page string
	want       []want
}

// check draws the pages and examines the pixels.
//
// Parameters:
//   - density: the number of pixels in an inch.
//   - document: makes a document from a page.
func check(t *testing.T, density string, document func(page string) string, examples []example) {
	t.Helper()
	for _, c := range examples {
		images, err := read(document(c.page), density, "")
		if err != nil || len(images) != 1 {
			t.Errorf("%s: %d images and the error %v", c.name, len(images), err)
			continue
		}
		for _, w := range c.want {
			q := images[0].ColorAt(w.x, w.y)
			if got := [4]int{int(raster.To8(q.Red)), int(raster.To8(q.Green)), int(raster.To8(q.Blue)), int(raster.To8(q.Alpha))}; !near(got, w.color) {
				t.Errorf("%s: the pixel %d,%d has the color %v, not %v", c.name, w.x, w.y, got, w.color)
			}
		}
	}
}

// job makes a document from commands. The start removes the margins and moves the cursor to the first dot. At 75 pixels in an inch, 4 dots
// are 1 pixel, and the first dot of the lines is in column 19.
func job(page string) string {
	return "\x1bE" + commands("&l0E *p0x0Y") + page + "\x1bE"
}

// commands adds the escape character before each word.
func commands(text string) string {
	list := ""
	for word := range strings.FieldsSeq(text) {
		list += "\x1b" + word
	}
	return list
}

// block returns a command that has data.
//
// Parameters:
//   - name: the start of the command.
//   - end: its last letter.
func block(name string, data []byte, end string) string {
	return fmt.Sprintf("\x1b%s%d%s%s", name, len(data), end, data)
}

// TestCommands draws small pages in the language PCL 5.
func TestCommands(t *testing.T) {
	box := commands("*c200a200b0P")                  // It has 50 x 50 pixels.
	font := commands("(8U (s0p1h100v0s3b4148T")      // The letters have a height of 100 points, and one letter needs an inch.
	fixed := commands("(8U (s0p2.5h40v0s0b4099T")    // The columns have a width of 30 pixels.
	pixels := "\xff\xf0\xff\xf0\xff\xf0\xff\xf0\x0f" // The first command for a row uses 2 bytes.
	row := func(count int, data string) string {
		return strings.Repeat(block("*b", []byte(data), "W"), count)
	}
	stamp := make([]byte, 64) // The header of a font with dots.
	stamp[1], stamp[3] = 64, 1
	binary.BigEndian.PutUint16(stamp[14:], 277)
	binary.BigEndian.PutUint16(stamp[16:], 4*120)
	binary.BigEndian.PutUint16(stamp[18:], 4*100)
	letter := func(kind byte, dots string) []byte { // It has 80 x 80 dots.
		b := []byte{4, 0, 14, kind, 0, 0, 0, 0, 0, 80, 0, 80, 0, 80, 1, 0xe0}
		return append(b, dots...)
	}
	soft := commands("*c7D") + block(")s", stamp, "W") + commands("*c65E") + block("(s", letter(1, strings.Repeat("\xff", 800)), "W") +
		commands("*c66E") + block("(s", letter(2, strings.Repeat("\x27\x28\x28", 2)), "W") + commands("(7X *p+0x400Y")
	check(t, "75", job, []example{
		{"rectangle", box, []want{{17, 25, none}, {21, 2, black}, {67, 48, black}, {71, 25, none}, {40, 52, none}}},
		{"units", commands("&u600D *p400x400Y") + box, []want{{67, 48, none}, {71, 52, black}, {92, 73, black}, {96, 52, none}}},
		{"decipoints", commands("&a720h720V") + box, []want{{92, 73, none}, {96, 77, black}}},
		{"columns and rows", commands("&k12H &l8C &a10c12R") + box, []want{{92, 165, none}, {96, 165, black}, {96, 148, none}, {96, 205, black}}},
		{"rule in decipoints", commands("*c720h1440v0P"), []want{{90, 145, black}, {97, 100, none}, {50, 153, none}}},
		{"shade", commands("*c200a200b50g2P"), []want{{40, 25, [4]int{0, 0, 0, 115}}}},
		{"white", box + commands("*c100a100b1P"), []want{{25, 10, white}, {55, 10, black}}},
		{"pattern of the user", commands("*c3G") + block("*c", []byte("\x14\x00\x01\x00\x00\x02\x00\x08\x00\x25\x00\x25\xf0\x0f"), "W") + commands("*c200a200b4P"),
			[]want{{22, 1, black}, {30, 1, none}, {22, 3, none}, {30, 3, black}, {38, 1, black}}},
		{"direction", commands("*p400x400Y &a90P") + box, []want{{122, 98, black}, {165, 55, black}, {110, 98, none}, {122, 105, none}}},
		{"landscape", commands("&l1O &l0E *p0x0Y") + box, []want{{2, 804, black}, {45, 760, black}, {60, 780, none}, {2, 750, none}}},
		{"colors", commands("*r3U *v1S") + box + commands("*p400x0Y *v4S") + box, []want{{40, 25, red}, {140, 25, blue}}},
		{"RGB palette", block("*v", []byte{0, 0, 8, 8, 8, 8}, "W") + commands("*v128a128b128c5I *v5S") + box, []want{{40, 25, gray}}},
		{"macro", commands("&f5Y &f0X") + box + commands("&f1X *p400x0Y &f5y3X"), []want{{40, 25, none}, {140, 25, black}, {200, 25, none}}},
		{"overlay", commands("&f5Y &f0X *p800x800Y") + box + commands("&f1X &f5y4X") + box, []want{{40, 25, black}, {240, 260, black}}},
		{"saved positions", commands("*p400x0Y &f0S *p800x0Y &f1S") + box, []want{{140, 25, black}, {240, 25, none}}},
		{"picture", commands("*t75R *r0A") + row(8, pixels[:2]), []want{{19, 0, black}, {30, 7, black}, {31, 7, none}, {25, 8, none}}},
		{"picture with runs", commands("*t75R *r0A *b1M") + row(8, "\x01\xff\x00\x0f"), []want{{34, 0, black}, {37, 0, none}, {40, 0, black}}},
		{"picture with packed bytes", commands("*t75R *r0A *b2M") + row(8, "\xff\xff\x00\x0f"), []want{{34, 0, black}, {37, 0, none}, {40, 0, black}}},
		{"picture with changes", commands("*t75R *r0A") + row(1, "\xff\xff") + commands("*b3M") + row(1, "") + row(1, "\x01\x00") + row(3, ""),
			[]want{{19, 1, black}, {34, 1, black}, {19, 3, black}, {28, 3, none}, {19, 5, black}}},
		{"rows without data", commands("*t75R *r0A") + row(4, "\xff") + commands("*b4Y") + row(4, "\xff"), []want{{20, 2, black}, {20, 6, none}, {20, 10, black}, {20, 13, none}}},
		{"cursor after a picture", commands("*t75R *r0A") + row(8, "\xff") + commands("*rC") + box, []want{{40, 4, none}, {40, 10, black}}},
		{"color planes", commands("*r3U *t75R *r0A") + strings.Repeat(block("*b", []byte("\xf0"), "V")+block("*b", []byte("\x0f"), "V")+block("*b", []byte{0}, "W"), 8),
			[]want{{20, 4, red}, {25, 4, green}}},
		{"scaled picture", block("*v", []byte{0, 3, 8, 8, 8, 8}, "W") + commands("*r2s1T *t480h240V *r2A") + row(1, "\xff\x00\x00\x00\x00\xff"),
			[]want{{30, 10, red}, {60, 10, blue}, {72, 10, none}, {30, 27, none}}},
		{"operation", commands("*r3U *v1S *l0O") + box, []want{{40, 25, black}}},
		{"letter", commands("*p0x400Y") + font + "I", []want{{57, 70, black}, {40, 70, none}, {57, 105, none}}},
		{"wide letters", commands("*p0x400Y (8U (s1p100v0s3b4148T") + "II", []want{{33, 70, black}, {48, 70, none}, {62, 70, black}}},
		{"underline", commands("*p0x399Y") + fixed + commands("&d0D") + "    " + commands("&d@") + "  ", []want{{25, 101, [4]int{0, 0, 0, 191}}, {130, 101, [4]int{0, 0, 0, 191}}, {150, 101, none}}},
		{"tab", commands("&k12H *p0x0Y") + "\t" + box, []want{{75, 25, none}, {82, 25, black}}},
		{"transparent data", commands("*p0x400Y") + soft + block("&p", []byte("A"), "X"), []want{{25, 90, black}}},
		{"font with dots", soft + "AB", []want{{20, 81, black}, {37, 97, black}, {41, 90, none}, {52, 81, none}, {62, 81, black}}},
		{"plotter", commands("*c7200x7200Y *p0x0Y *c0T %0B") + "IN;SP1;PU1000,-1000;" + commands("%0A") + box, []want{{40, 25, black}}},
	})
}

// TestPlotter draws small pages in the language HP-GL/2. The user units have the size of a pixel, and the first one is at the top left.
func TestPlotter(t *testing.T) {
	document := func(page string) string {
		return job(commands("*c7200x7200Y *p0x0Y *c0T %0B") + "IN;IP0,10160,5080,5080;SC0,375,0,375;SP1;" + page + commands("%0A"))
	}
	const wide = "PW2.71;" // The pen has the width of 8 pixels.
	square := "PU20,20;PM0;PD70,20,70,70,20,70;PM2;"
	check(t, "75", document, []example{
		{"line", wide + "PU20,50;PD100,50;", []want{{60, 50, black}, {60, 53, black}, {60, 56, none}, {130, 50, none}}},
		{"relative line", wide + "PU20,50;PR;PD80,0;PA;", []want{{60, 50, black}, {130, 50, none}}},
		{"encoded line", wide + "PU20,50;PE=\x47\xc2\x63\xc0;", []want{{60, 50, black}, {130, 50, none}}},
		{"polygon", square + "FP;", []want{{59, 45, black}, {30, 45, none}, {95, 45, none}}},
		{"rectangle", "PU20,20;RA70,70;", []want{{59, 45, black}, {30, 45, none}, {95, 45, none}}},
		{"shade", "PU20,20;FT10,50;RA70,70;", []want{{59, 45, [4]int{0, 0, 0, 115}}}},
		{"hatch", "PW.35;PU20,20;FT3,20,0;RA70,70;", []want{{59, 29, none}, {59, 50, none}}},
		{"circle", wide + "PU100,100;CI50;", []want{{119, 100, none}, {169, 100, black}, {119, 50, black}, {119, 60, none}}},
		{"wedge", "PU100,100;WG50,0,90;", []want{{130, 110, black}, {130, 90, none}, {110, 110, none}}},
		{"arc", wide + "PU150,100;PD;AA100,100,180;", []want{{119, 150, black}, {119, 50, none}, {69, 102, black}}},
		{"dash", wide + "LT2,50,1;PU0,50;PD300,50;", []want{{30, 50, black}, {130, 50, none}}},
		{"colors", "NP8;PC2,255,0,0;SP2;PU20,20;RA70,70;", []want{{59, 45, red}}},
		{"window", "IW0,0,40,100;PU20,20;RA70,70;", []want{{50, 45, black}, {70, 45, none}}},
		{"label", "SD1,277,2,1,4,100,5,0,6,3,7,4148;PU20,120;LBI\x03;", []want{{53, 90, black}, {39, 90, none}, {80, 90, none}}},
		{"turned label", "SD1,277,2,1,4,100,5,0,6,3,7,4148;DI0,-1;PU20,20;LBI\x03;", []want{{70, 34, black}, {70, 60, none}}},
	})
}

// TestJobs examines the parts of a file, the pages and the selection of pages.
func TestJobs(t *testing.T) {
	page := job(commands("*c200a200b0P"))
	file := "\x1b%-12345X@PJL SET RESOLUTION=600\r\n@PJL ENTER LANGUAGE=PCL\r\n" + page + "\x1b%-12345X" + page +
		"\x1b%-12345X@PJL ENTER LANGUAGE = PCLXL\n" + session(paint(red, true)+rectangle(10, 10, 40, 40)) + "\x1b%-12345X"
	images, err := read(file, "72", "1-2")
	if err != nil || len(images) != 3 {
		t.Fatalf("there are %d images and the error is %v", len(images), err)
	}
	for i, size := range [][2]int{{1, 1}, {612, 792}, {100, 100}} {
		if images[i].Width() != size[0] || images[i].Height() != size[1] {
			t.Errorf("the page %d has %d x %d pixels", i, images[i].Width(), images[i].Height())
		}
	}
	// Two form feeds make an empty page, and a new size of the paper ends the page.
	images, err = read(job("a\f\fb"+commands("&l26A")+"c"), "72", "")
	if err != nil || len(images) != 4 || images[3].Width() != 595 || images[3].Height() != 842 {
		t.Errorf("there are %d images and the error is %v", len(images), err)
	}
}

// TestWriter reads the files of the writer. All pixels must be the same.
func TestWriter(t *testing.T) {
	for name, colors := range map[string]int{"many colors": 1 << 12, "palette": 7} {
		p, err := raster.New(48, 31, raster.SRGB)
		if err != nil {
			t.Fatal(err)
		}
		for i := range p.Pix {
			p.Pix[i] = float32(raster.Max) * float32(i/3%colors*(i%3*7+11)%250) / 255
		}
		for _, compression := range []string{"None", "RLE", "Zip", "LZW"} {
			var b bytes.Buffer
			o := &format.EncodeOptions{}
			o.Defines.Set("compress", compression)
			o.Defines.Set("density", "75")
			if err := format.Encode(&b, []*raster.Image{p}, "PCL", o); err != nil {
				t.Fatal(err)
			}
			images, err := read(b.String(), "75", "")
			if err != nil {
				t.Errorf("%s, %s: %v", name, compression, err)
				continue
			}
			different := 0
			for y := range p.Height() {
				for x := range p.Width() {
					a, b := p.ColorAt(x, y), images[0].ColorAt(x+19, y+9)
					if raster.To8(a.Red) != raster.To8(b.Red) || raster.To8(a.Green) != raster.To8(b.Green) || raster.To8(a.Blue) != raster.To8(b.Blue) {
						different++
					}
				}
			}
			if different > 0 {
				t.Errorf("%s, %s: %d pixels are different", name, compression, different)
			}
		}
	}
}

// attribute returns an attribute of PCL XL with numbers of 16 bits and a sign.
//
// Parameters:
//   - name: the number of the attribute.
//   - v: one, two or four numbers.
func attribute(name byte, v ...int) string {
	b := []byte{map[int]byte{1: 0xc3, 2: 0xd3, 4: 0xe3}[len(v)]}
	for _, n := range v {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(n)))
	}
	return string(b) + "\xf8" + string([]byte{name})
}

// list returns an attribute with bytes.
func list(name byte, data string) string {
	return "\xc8\xc1" + string(binary.LittleEndian.AppendUint16(nil, uint16(len(data)))) + data + "\xf8" + string([]byte{name})
}

// embedded returns the data after an operator.
func embedded(data string) string {
	return "\xfa" + string(binary.LittleEndian.AppendUint32(nil, uint32(len(data)))) + data
}

// session makes a document with one page. The page has 100 x 100 units.
func session(page string) string {
	size := "\xd5" + string(binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, math.Float32bits(100/72.0)), math.Float32bits(100/72.0))) + "\xf8\x2f"
	return ") HP-PCL XL;2;0;Comment\n" + attribute(134, 0) + attribute(137, 72, 72) + "\x41" + size + attribute(48, 0) + "\x43" +
		attribute(3, 2) + "\x6a" + page + "\x44\x42"
}

// paint selects a color.
//
// Parameters:
//   - area: true for areas, or false for lines. The other one is not visible.
func paint(c [4]int, area bool) string {
	color := list(11, string([]byte{byte(c[0]), byte(c[1]), byte(c[2])}))
	if area {
		return color + "\x63" + attribute(5, 0) + "\x79"
	}
	return color + "\x79" + attribute(4, 0) + "\x63"
}

// rectangle paints a rectangle.
func rectangle(left, top, right, bottom int) string {
	return attribute(66, left, top, right, bottom) + "\xa0"
}

// TestStream draws small pages in the language PCL XL.
func TestStream(t *testing.T) {
	fill, line := paint(red, true), paint(green, false)
	all := rectangle(0, 0, 100, 100)
	image := func(more string, data string) string {
		return attribute(98, 2) + attribute(100, 0) + attribute(108, 2) + attribute(107, 1) + attribute(103, 80, 40) + "\xb0" +
			attribute(109, 0) + attribute(99, 1) + more + "\xb1" + embedded(data) + "\xb2"
	}
	wide := attribute(75, 10) + "\x7a"
	at := func(x, y int) string { return attribute(76, x, y) + "\x6b" }
	// The header of the font has 8 bytes. Then it has segments with their sizes.
	font := string([]byte{0, 0, 0, 0, 0, 0, 0, 0}) + "GT" + string(binary.BigEndian.AppendUint32(nil, uint32(len(arimo.TTF)))) + string(arimo.TTF) + "\xff\xff\x00\x00\x00\x00"
	load := list(168, "F") + "\x4f" + "\x50" + embedded(font) + "\x51"
	header := "\x00\x00\x00\x00\xfe\x00\x00\x00BR\x00\x00\x00\x04\x00\x48\x00\x48\xff\xff\x00\x00\x00\x00"
	dots := list(168, "D") + "\x4f\x50" + embedded(header) + "\x51" + list(168, "D") + "\x52" + attribute(162, 65) + "\x53" +
		embedded("\x00\x00\x00\x00\x00\x14\x00\x10\x00\x14"+strings.Repeat("\xff", 40)) + "\x54" + list(168, "D") + attribute(166, 1) + attribute(170, 629) + "\x6f"
	check(t, "72", session, []example{
		{"rectangle", fill + rectangle(10, 20, 50, 60), []want{{30, 40, red}, {8, 40, none}, {30, 18, none}, {52, 40, none}}},
		{"line", line + wide + rectangle(10, 20, 50, 60), []want{{30, 20, green}, {30, 40, none}, {30, 60, green}}},
		{"ellipse", fill + attribute(66, 10, 20, 50, 60) + "\x98", []want{{30, 40, red}, {12, 22, none}}},
		{"round corners", fill + attribute(66, 10, 20, 50, 60) + attribute(68, 20, 20) + "\xa2", []want{{30, 21, red}, {11, 21, none}, {11, 40, red}}},
		{"pie", fill + attribute(66, 0, 0, 100, 100) + attribute(79, 50, 0) + attribute(69, 100, 50) + "\x9e", []want{{70, 30, red}, {30, 30, none}, {70, 70, none}}},
		{"chord", fill + attribute(66, 0, 0, 100, 100) + attribute(79, 0, 50) + attribute(69, 100, 50) + "\x96", []want{{50, 30, red}, {50, 70, none}}},
		{"path", fill + "\x85" + at(10, 10) + attribute(69, 50, 10) + "\x9b" + attribute(69, 0, 40) + "\x9d\x84\x86", []want{{45, 20, red}, {15, 40, none}}},
		{"list of positions", fill + "\x85" + at(10, 10) + attribute(77, 2) + attribute(80, 1) + "\x9d" + embedded("\x28\x00\x00\x28") + "\x86", []want{{45, 20, red}, {15, 40, none}}},
		{"curve", fill + "\x85" + at(10, 80) + attribute(81, 10, 0) + attribute(82, 90, 0) + attribute(69, 90, 80) + "\x93\x86", []want{{50, 40, red}, {50, 15, none}, {50, 85, none}}},
		{"rules", fill + attribute(70, 0) + "\x6e\x85" + attribute(66, 10, 10, 90, 90) + "\xa1" + attribute(66, 30, 30, 70, 70) + "\xa1\x86", []want{{50, 50, red}}},
		{"settings", fill + "\x61" + paint(blue, true) + attribute(42, 50, 0) + "\x75" + rectangle(0, 0, 20, 20) + "\x60" + rectangle(0, 0, 20, 20),
			[]want{{10, 10, red}, {60, 10, blue}, {40, 10, none}}},
		{"rotation", fill + attribute(42, 0, 100) + "\x75" + attribute(41, 90) + "\x76" + rectangle(0, 0, 40, 20), []want{{10, 80, red}, {30, 80, none}, {10, 50, none}}},
		{"clip", fill + attribute(66, 0, 0, 50, 100) + attribute(83, 0) + "\x68" + all, []want{{25, 50, red}, {75, 50, none}}},
		{"clip outside", fill + "\x85" + attribute(66, 0, 0, 50, 100) + "\xa1" + attribute(83, 1) + "\x67" + all, []want{{25, 50, none}, {75, 50, red}}},
		{"picture", at(10, 10) + image("", "\xff\x00\x00\x00\x00\xff\x00\x00"), []want{{30, 30, red}, {70, 30, blue}, {70, 52, none}}},
		{"picture with runs", at(10, 10) + image(attribute(101, 1), "\x07\xff\x00\x00\x00\x00\xff\x00\x00"), []want{{30, 30, red}, {70, 30, blue}}},
		{"picture with changes", at(10, 10) + image(attribute(101, 3), "\x07\x00\xa0\xff\x00\x00\x00\x00\xff"), []want{{30, 30, red}, {70, 30, blue}}},
		{"palette", at(10, 10) + attribute(3, 2) + attribute(2, 2) + list(6, "\xff\x00\x00\x00\x00\xff") + "\x6a" + attribute(98, 0) + attribute(100, 1) +
			attribute(108, 2) + attribute(107, 1) + attribute(103, 80, 40) + "\xb0" + attribute(109, 0) + attribute(99, 1) + "\xb1" + embedded("\x40\x00\x00\x00") + "\xb2",
			[]want{{30, 30, red}, {70, 30, blue}}},
		{"pattern", attribute(98, 2) + attribute(100, 0) + attribute(108, 2) + attribute(107, 1) + attribute(103, 40, 20) + attribute(105, 5) + attribute(104, 1) + "\xb3" +
			attribute(109, 0) + attribute(99, 1) + "\xb4" + embedded("\xff\x00\x00\x00\x00\xff\x00\x00") + "\xb5" + attribute(8, 5) + "\x63" + attribute(5, 0) + "\x79" + all,
			[]want{{10, 10, red}, {30, 10, blue}, {50, 70, red}, {70, 70, blue}}},
		{"stream", list(139, "s") + "\x5b\x5c" + embedded(rectangle(10, 20, 50, 60)) + "\x5d" + fill + list(139, "s") + "\x5e", []want{{30, 40, red}, {8, 40, none}}},
		{"resident font", fill + list(168, "Univers       Bd") + attribute(166, 100) + attribute(170, 629) + "\x6f" + at(0, 90) + list(171, "II") + "\xa8",
			[]want{{14, 50, red}, {28, 50, none}, {42, 50, red}}},
		{"distances", fill + list(168, "Univers       Bd") + attribute(166, 100) + attribute(170, 629) + "\x6f" + at(0, 90) + list(171, "II") + list(175, "\x3c\x00") + "\xa8",
			[]want{{14, 50, red}, {42, 50, none}, {74, 50, red}}},
		{"turned text", fill + list(168, "Univers       Bd") + attribute(166, 100) + attribute(170, 629) + "\x6f" + attribute(161, 90) + "\x64" + at(90, 100) + list(171, "I") + "\xa8",
			[]want{{50, 86, red}, {50, 60, none}}},
		{"text as a path", line + list(168, "Univers       Bd") + attribute(166, 100) + attribute(170, 629) + "\x6f\x85" + at(0, 90) + list(171, "I") + "\xa9\x86",
			[]want{{14, 50, none}}},
		{"font without letters", load + fill + list(168, "F") + attribute(166, 50) + attribute(170, 629) + "\x6f" + at(0, 90) + list(171, "I") + "\xa8", []want{{14, 50, none}}},
		{"font with dots", dots + fill + at(20, 60) + list(171, "A") + "\xa8", []want{{21, 41, red}, {34, 58, red}, {38, 50, none}, {25, 62, none}}},
	})
}

// TestMosaic draws a picture from many thin rectangles. The picture must have the average color.
func TestMosaic(t *testing.T) {
	rows := ""
	for i := range 160 {
		rows += commands(fmt.Sprintf("*p0x%dY *c400a1b0P *p200x%dY *c200a1b1P", i, i))
		if i%2 != 0 {
			rows += commands(fmt.Sprintf("*p0x%dY *c100a1b1P", i))
		}
	}
	check(t, "75", job, []example{{"rows", rows, []want{{30, 20, gray}, {55, 20, black}, {100, 20, white}}}})
}

// TestErrors makes sure that files without pages give errors.
func TestErrors(t *testing.T) {
	for name, data := range map[string]string{
		"empty":            "\x1bE\x1bE",
		"unknown language": "\x1b%-12345X@PJL ENTER LANGUAGE=POSTSCRIPT\n%!PS",
		"macro in itself":  job(commands("&f5Y &f0X &f5y2X &f1X") + strings.Repeat(commands("&f5y2X"), 3))[:20],
		"stream":           ") HP-PCL XL;2;0\n\xff",
	} {
		if _, err := read(data, "72", ""); err == nil {
			t.Errorf("%s: there is no error", name)
		}
	}
}

// BenchmarkDecode reads a page with 60 lines of text and 500 rectangles.
func BenchmarkDecode(b *testing.B) {
	var page strings.Builder
	page.WriteString(commands("(8U (s0p10h12v0s0b4099T"))
	for i := range 60 {
		page.WriteString(commands(fmt.Sprintf("*p0x%dY", 50*i+50)) + "The quick brown fox jumps over the lazy dog, and it does this again.")
	}
	for i := range 500 {
		page.WriteString(commands(fmt.Sprintf("*p%dx%dY *c30a30b%dg2P", i%50*45, i/50*300, i%100)))
	}
	data := job(page.String())
	for b.Loop() {
		if _, err := read(data, "72", ""); err != nil {
			b.Fatal(err)
		}
	}
}

// FuzzDocument makes sure that no document stops the program.
func FuzzDocument(f *testing.F) {
	f.Add([]byte(job(commands("*t75R *r3U *r2A *b2M") + block("*b", []byte("\x01ab\xffc"), "V") + block("*b", []byte("\x01ab"), "W") + commands("*rC &l1O (s1p9v4099T") + "ab\tc\r\n" + commands("&d0D &a90P *c9a9b30g2P"))))
	f.Add([]byte(job(commands("&f1Y &f0X *p+9x+9Y &f1X &f1y3X *c5G") + block("*c", []byte("\x00\x00\x01\x00\x00\x08\x00\x08abcdefgh"), "W") + commands("*c90a90b4P"))))
	f.Add([]byte(job(commands("%0B") + "IN;SP1;PW2;LT2,5;PA5,5;PD900,900;CI99;FT3,50,45;RA999,99;WG99,0,90,5;PM0;PD5,9,9,9;PM2;FP;EP;PE<=" + "ab;SD4,20;DI1,1;LO5;LBab\r\nc\x03AA5,5,90;BZ1,2,3,4,5,6;" + commands("%0A"))))
	f.Add([]byte(session(paint(red, true) + rectangle(1, 2, 30, 40) + attribute(66, 0, 0, 100, 100) + attribute(79, 50, 0) + attribute(69, 100, 50) + "\x9e" +
		attribute(98, 2) + attribute(100, 0) + attribute(108, 2) + attribute(107, 1) + attribute(103, 80, 40) + "\xb0" + attribute(109, 0) + attribute(99, 1) + "\xb1" + embedded("\xff\x00\x00\x00\x00\xff\x00\x00") + "\xb2" +
		list(168, "Courier") + attribute(166, 9) + "\x6f" + list(171, "ab") + "\xa8")))
	f.Fuzz(func(_ *testing.T, data []byte) {
		pcl.Document(data, pcl.Options{Pixel: 1, Selected: func(int) bool { return true }})
	})
}
