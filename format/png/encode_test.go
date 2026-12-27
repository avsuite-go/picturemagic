// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

package png

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// contents returns the chunks of a file as texts. The function decompresses the contents, because the port and zlib do not find the
// same repetitions. It joins the parts of the pixels, and removes the time. The file has one image or an animation.
func contents(t testing.TB, file []byte) (list []string) {
	t.Helper()
	s := format.NewSource(file)
	animated := bytes.HasPrefix(file, []byte(animationSignature))
	if start := string(s.Next(len(signature))); start != signature && start != jngSignature && !animated {
		t.Fatalf("there is no signature: %.40q", file)
	}
	var pixels []byte
	for {
		c, err := readChunk(s, false)
		if err != nil || c.damaged {
			t.Fatalf("%v %v", c.name, err)
		}
		start, data := "", c.data
		expand := func(skip int) {
			at := bytes.IndexByte(data, 0) + skip
			start, data = string(data[:at]), inflate(data[at:], 1<<30)
		}
		switch c.name {
		case "IDAT":
			pixels = append(pixels, data...)
			continue
		case "IEND":
			if pixels == nil { // This is a JNG image without an alpha channel in the format PNG.
				if list = append(list, "IEND"); !animated {
					return list
				}
				continue
			}
			all := inflate(pixels, 1<<30)
			if all == nil {
				t.Fatal("the pixels are damaged")
			}
			if list, pixels = append(list, "IDAT "+string(all)), nil; !animated {
				return list
			}
			continue
		case "MEND":
			return list
		case "tIME":
			if animated { // The C program writes it also if the image has no time.
				continue
			}
			data = nil
		case "zTXt", "iCCP":
			expand(2)
		case "iTXt":
			if data[bytes.IndexByte(data, 0)+1] == 1 {
				expand(5)
			}
		}
		list = append(list, fmt.Sprintf("%s %q %q", c.name, start, data))
	}
}

// sameContents reports the first difference between two files.
//
// Parameters:
//   - got: the file of the port.
//   - want: the file of the C program.
//   - ignored: the names of chunks that can be different.
func sameContents(t testing.TB, got, want []byte, ignored ...string) {
	t.Helper()
	list := func(file []byte) []string {
		return slices.DeleteFunc(contents(t, file), func(text string) bool { return slices.Contains(ignored, text[:4]) })
	}
	a, b := list(got), list(want)
	for i := range max(len(a), len(b)) {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x == y {
			continue
		}
		at := 0
		for at < min(len(x), len(y)) && x[at] == y[at] {
			at++
		}
		from := max(0, at-20)
		t.Errorf("part %d, byte %d of %d and %d: %.140q\nthe C program has %.140q", i, at, len(x), len(y), x[min(5, len(x)):][:0]+x[from:], y[from:])
		return
	}
}

// writerCase has the settings of a test, for the port and for the C program.
type writerCase struct {
	name    string
	format  string
	options format.EncodeOptions
}

// args returns the arguments for the C program.
func (c *writerCase) args() (args []string) {
	for name, value := range c.options.Defines.All {
		args = append(args, "-define", name+"="+value)
	}
	if c.options.Quality != 0 {
		args = append(args, "-quality", fmt.Sprint(c.options.Quality))
	}
	if c.options.Interlace != 0 {
		args = append(args, "-interlace", c.options.Interlace.String())
	}
	if c.options.Compression != 0 {
		args = append(args, "-compress", c.options.Compression.String())
	}
	return args
}

// defines returns a case with defines of the form "bit-depth=4".
func defines(name string, list ...string) writerCase {
	c := writerCase{name: name + " " + strings.Join(list, " "), format: name}
	for _, text := range append(list, "exclude-chunks=date,time") {
		key, value, _ := strings.Cut(text, "=")
		if old, found := c.options.Defines.Get(propertyPrefix + key); found {
			value = old + "," + value
		}
		c.options.Defines.Set(propertyPrefix+key, value)
	}
	return c
}

// pixelCases returns the settings that change how the file has the pixels.
func pixelCases() (list []writerCase) {
	for _, name := range []string{"PNG", "PNG00", "PNG8", "PNG24", "PNG32", "PNG48", "PNG64"} {
		list = append(list, defines(name))
	}
	for _, colorType := range []string{"0", "2", "3", "4", "6"} {
		for _, depth := range []string{"2", "8", "16"} {
			list = append(list, defines("PNG", "color-type="+colorType, "bit-depth="+depth))
		}
		list = append(list, defines("PNG", "color-type="+colorType))
	}
	for _, depth := range []string{"1", "2", "4", "8", "16"} {
		list = append(list, defines("PNG", "bit-depth="+depth))
	}
	for _, quality := range []int{5, 45, 74, 76, 77, 99} {
		c := defines("PNG")
		c.name, c.options.Quality = fmt.Sprintf("PNG quality %d", quality), quality
		list = append(list, c)
	}
	adam7 := defines("PNG")
	adam7.name, adam7.options.Interlace = "PNG interlaced", raster.InterlacePNG
	return append(list, adam7, defines("PNG8", "format=png24"), defines("PNG", "exclude-chunks=trns"),
		defines("PNG", "compression-filter=5", "compression-level=3", "compression-strategy=1"))
}

// metadataCases returns the settings that change the other chunks.
func metadataCases() []writerCase {
	list := []writerCase{defines("PNG"), defines("PNG8"), defines("PNG00"), defines("PNG32")}
	for _, name := range chunkNames {
		list = append(list, defines("PNG", "exclude-chunks="+name))
	}
	for _, compression := range []raster.Compression{raster.CompressionNone, raster.CompressionZip} {
		c := defines("PNG")
		c.name, c.options.Compression = "PNG "+compression.String(), compression
		list = append(list, c)
	}
	return append(list,
		defines("PNG", "exclude-chunks=text,ztxt"), defines("PNG", "exclude-chunks=iccp,zccp"), defines("PNG", "exclude-chunks=all"),
		defines("PNG", "exclude-chunks=all", "include-chunk=gama,phys"), defines("PNG", "preserve-iCCP=true"))
}

// isWrong tells if the C program writes a file with wrong pixels. The port writes the correct pixels.
//
// Parameters:
//   - m: the image.
//   - c: the settings.
func isWrong(m *raster.Image, c *writerCase) bool {
	want, _ := c.options.Defines.Get("png:color-type")
	depth, _ := c.options.Defines.Get("png:bit-depth")
	if c.format == "PNG00" {
		want, _ = m.Properties.Get(propertyOldType)
	}
	r := newPixelReader(m, false)
	colors := countColors(&r)
	few := (want == "" || want == "0") && !colors.color && colors.palette
	switch {
	case m.Space == raster.Lab && (c.format == "PNG48" || want == "2") && colors.notOpaque() > 0:
		return true // The transparent color is outside of the usual range, and the program writes other digits.
	case want == "0" && colors.notOpaque() > 0: // The wrong color is transparent.
		return true
	case want == "0" && colors.color && m.Has(raster.Index): // The background is missing.
		return true
	case want == "0" && !colors.color && m.Depth > 1 && len(colors.table().pixels) <= 16:
		return true // The program examines the first colors of the table, and not those that the image uses.
	case few && depth == "16" && !colors.shades: // The rows have 8 bits.
		return true
	case few && depth != "" && depth != "16" && !fits8(&r): // The rows have 16 bits.
		return true
	}
	return false
}

// compareWriters writes an image in all ways, and compares the files with those of the C program.
//
// Parameters:
//   - m: the image for the port.
//   - cases: the ways.
//   - run: runs the C program with arguments and the name of the format.
func compareWriters(t *testing.T, m *raster.Image, cases []writerCase, run func(name string, args []string) ([]byte, error)) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			err := format.Encode(&b, []*raster.Image{m}, c.format, &c.options)
			want, wantErr := run(c.format, c.args())
			if wantErr != nil || err != nil {
				if (wantErr != nil) != (err != nil) {
					t.Errorf("the error is %v, the C program has %v", err, wantErr)
				}
				return
			}
			sameContents(t, b.Bytes(), want)
		})
	}
}

// TestEncodeReference reads files, writes them again, and compares the results with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	compare := func(f testFile, cases []writerCase) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			images, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			m := images[0]
			compareWriters(t, m, slices.DeleteFunc(cases, func(c writerCase) bool { return isWrong(m, &c) }), func(name string, args []string) ([]byte, error) {
				return magick.Try(f.data, append(append([]string{"PNG:-"}, args...), name+":-")...)
			})
		})
	}
	for _, f := range typeFiles() {
		if strings.HasSuffix(strings.TrimSuffix(f.name, " transparent"), "interlaced false") && !strings.Contains(f.name, "[3 2]") && !strings.Contains(f.name, "[8 9]") {
			compare(f, pixelCases())
		}
	}
	for _, f := range metadataFiles() {
		cases := metadataCases()
		if strings.HasSuffix(f.name, "gray") { // There is the same file with colors.
			cases = cases[:2]
		}
		compare(f, cases)
	}
}

// paint returns an image with few or many colors, and with samples that need 8 or more bits.
//
// Parameters:
//   - levels: the number of different values for each channel.
//   - space, more: the channels.
func paint(t testing.TB, levels int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	m := reftest.Noise(t, 23, 17, space, more...)
	for i, v := range m.Pix {
		m.Pix[i] = float32(math.Floor(float64(v)/raster.Max*float64(levels))) * float32(raster.Max/(levels-1))
	}
	return m
}

// images returns images that are not from a PNG file.
func images(t testing.TB) map[string]*raster.Image {
	all := reftest.Kinds(t, 21, 9)
	for name, space := range map[string]raster.Colorspace{"color": raster.SRGB, "gray": raster.GRAY, "linear": raster.RGB, "CMYK": raster.CMYK, "Lab": raster.Lab} {
		for _, levels := range []int{2, 3, 6, 16} {
			all[fmt.Sprintf("%s %d levels", name, levels)] = paint(t, levels, space)
			all[fmt.Sprintf("%s %d levels alpha", name, levels)] = paint(t, levels, space, raster.Alpha)
		}
	}
	background := paint(t, 2, raster.SRGB, raster.Alpha)
	background.Page = raster.Page{Width: 50, Height: 40, X: 3, Y: -2}
	all["page"] = background
	return all
}

// TestEncodeImages writes images that are not from a PNG file, and compares the results with the C program.
func TestEncodeImages(t *testing.T) {
	magick := reftest.Find(t)
	cases := []writerCase{defines("PNG"), defines("PNG8"), defines("PNG24"), defines("PNG32"), defines("PNG48"), defines("PNG64"),
		defines("PNG", "color-type=3"), defines("PNG", "color-type=2"), defines("PNG", "exclude-chunks=trns")}
	for name, m := range images(t) {
		if m.Space != raster.CMYK && m.Space != raster.Lab {
			m.Chromaticities = &raster.SRGBPrimaries // The format for the transfer to the C program adds them.
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			correct := slices.DeleteFunc(slices.Clone(cases), func(c writerCase) bool { return isWrong(m, &c) })
			compareWriters(t, m, correct, func(name string, args []string) ([]byte, error) {
				return magick.TryEncode(m, name, args...)
			})
		})
	}
}
