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

package jpeg_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	codec "github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file is a test file.
type file struct {
	name string
	data []byte
}

// picture returns a JPEG file with a smooth pattern and some noise.
//
// Parameters:
//   - o: the options for the library. The value 0 for the precision selects 8 bits.
//   - markers: the markers after the header.
func picture(t testing.TB, o codec.EncodeOptions, markers ...codec.Marker) []byte {
	t.Helper()
	var b bytes.Buffer
	if o.Precision == 0 {
		o.Precision = 8
	}
	e, err := codec.NewEncoder(&b, o)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range markers {
		if err := e.WriteMarker(m.Code, m.Data); err != nil {
			t.Fatal(err)
		}
	}
	limit := float64(raster.DepthMax(o.Precision))
	small, large := make([]uint8, o.Width*o.Height*o.Components), make([]uint16, o.Width*o.Height*o.Components)
	for i := range small {
		pixel, component := i/o.Components, i%o.Components
		x, y := float64(pixel%o.Width), float64(pixel/o.Width)
		v := 0.5 + 0.4*math.Sin(x/7+float64(component))*math.Cos(y/9) + float64(i*7919%101)/1010
		large[i] = uint16(min(v, 1) * limit)
		small[i] = uint8(large[i])
	}
	if o.Precision > 8 {
		err = e.WriteRows16(large, o.Width*o.Components, o.Height)
	} else {
		err = e.WriteRows(small, o.Width*o.Components, o.Height)
	}
	if err = errors.Join(err, e.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// These are the options for the usual kinds of pictures.
var (
	gray  = codec.EncodeOptions{Width: 45, Height: 34, Components: 1, InputColor: codec.ColorGray, Quality: 80}
	color = codec.EncodeOptions{Width: 45, Height: 34, Components: 3, InputColor: codec.ColorRGB, Quality: 80}
	cmyk  = codec.EncodeOptions{Width: 45, Height: 34, Components: 4, InputColor: codec.ColorCMYK, Quality: 80}
)

// with returns a copy of options with a change.
func with(o codec.EncodeOptions, change func(o *codec.EncodeOptions)) codec.EncodeOptions {
	change(&o)
	return o
}

// marker returns an application marker.
func marker(index int, text string) codec.Marker {
	return codec.Marker{Code: uint8(0xe0 + index), Data: []byte(text)}
}

// files returns correct files of all kinds.
func files(t testing.TB) []file {
	comment := func(text string) codec.Marker { return codec.Marker{Code: 0xfe, Data: []byte(text)} }
	list := []file{
		{"gray", picture(t, gray)},
		{"color", picture(t, color)},
		{"CMYK", picture(t, cmyk)},
		{"YCCK", picture(t, with(cmyk, func(o *codec.EncodeOptions) { o.ColorSpace = codec.ColorYCCK }))},
		{"RGB", picture(t, with(color, func(o *codec.EncodeOptions) { o.ColorSpace = codec.ColorRGB }))},
		{"progressive", picture(t, with(color, func(o *codec.EncodeOptions) { o.Progressive = true }))},
		{"arithmetic", picture(t, with(color, func(o *codec.EncodeOptions) { o.Arithmetic = true }))},
		{"restart", picture(t, with(color, func(o *codec.EncodeOptions) { o.RestartInterval = 2 }))},
		{"gray, 12 bits", picture(t, with(gray, func(o *codec.EncodeOptions) { o.Precision = 12 }))},
		{"color, 12 bits", picture(t, with(color, func(o *codec.EncodeOptions) { o.Precision = 12 }))},
		{"CMYK, 12 bits", picture(t, with(cmyk, func(o *codec.EncodeOptions) { o.Precision = 12 }))},
		{"comments", picture(t, color, comment("one "), comment("two\x00three"))},
		{"empty comment", picture(t, color, comment(""))},
		{"application markers", picture(t, color, marker(1, "other"), marker(3, "a"), marker(3, "b"), marker(5, "c"), marker(12, "d"),
			marker(15, "e"), marker(14, "f"), marker(2, "short"), marker(2, "a long text without a name"))},
		{"XMP", picture(t, color, marker(1, "http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta xmlns:x='adobe:ns:meta/'></x:xmpmeta>"))},
		{"ICC", picture(t, color, marker(2, "ICC_PROFILE\x00\x01\x02first part "), marker(2, "ICC_PROFILE\x00\x02\x02second part"))},
		{"Photoshop", picture(t, color, marker(13, "Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x0a\x1c\x02\x05\x00\x05title"))},
	}
	for _, factors := range [][][2]int{{{1, 1}, {1, 1}, {1, 1}}, {{2, 1}, {1, 1}, {1, 1}}, {{1, 2}, {1, 1}, {1, 1}}, {{4, 1}, {1, 1}, {1, 1}}} {
		o := with(color, func(o *codec.EncodeOptions) { o.Sampling = factors })
		list = append(list, file{fmt.Sprint("factors ", factors[0]), picture(t, o)})
	}
	for _, quality := range []int{1, 5, 25, 49, 50, 75, 90, 95, 99, 100} {
		list = append(list, file{fmt.Sprint("quality ", quality), picture(t, with(color, func(o *codec.EncodeOptions) { o.Quality = quality }))},
			file{fmt.Sprint("gray quality ", quality), picture(t, with(gray, func(o *codec.EncodeOptions) { o.Quality = quality }))})
	}
	for _, density := range []codec.Density{{Unit: 0, X: 1, Y: 1}, {Unit: 0, X: 5, Y: 4}, {Unit: 1, X: 300, Y: 150}, {Unit: 2, X: 118, Y: 118}, {Unit: 1, X: 0, Y: 72}} {
		list = append(list, file{fmt.Sprint("density ", density), picture(t, with(color, func(o *codec.EncodeOptions) { o.Density = density }))})
	}
	for _, precision := range []int{2, 5, 8, 11, 16} {
		for _, o := range []codec.EncodeOptions{gray, color} {
			o.Quality, o.Precision, o.Lossless = 0, precision, &codec.LosslessOptions{Predictor: 4}
			list = append(list, file{fmt.Sprintf("lossless, %d bits, %d components", precision, o.Components), picture(t, o)})
		}
	}
	return list
}

// multiple returns an MPO file with two pictures.
func multiple(t testing.TB) []byte {
	first := picture(t, color, marker(1, "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00"), marker(2, "MPF\x00MM\x00*and more data"))
	return append(first, picture(t, gray)...)
}

// settings returns the settings with these names and values.
func settings(pairs ...string) (p raster.Properties) {
	for i := 0; i < len(pairs); i += 2 {
		p.Set(pairs[i], pairs[i+1])
	}
	return p
}

// TestDecodeReference compares the reader with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.data, "JPEG"), 0)
			magick.SameMetadata(t, got[0], f.data, "JPEG")
			if want := string(magick.Run(t, f.data, "JPEG:-", "-format", "%Q", "info:-")); fmt.Sprint(got[0].Quality) != want && got[0].Quality != 0 {
				t.Errorf("the quality is %d, the C program has %s", got[0].Quality, want)
			}
		})
	}
}

// TestMultipleReference compares the reader of MPO with the C program.
func TestMultipleReference(t *testing.T) {
	data := multiple(t)
	got, err := format.Decode(data, "MPO", nil)
	if err != nil {
		t.Fatal(err)
	}
	magick := reftest.Find(t)
	reftest.Same(t, got, magick.Read(t, data, "MPO"), 0)
	magick.SameMetadata(t, got[0], data, "MPO")
	if got, err = format.Decode(data, "", nil); err != nil || len(got) != 1 {
		t.Errorf("JPEG has %d images and the error %v", len(got), err)
	}
}

// pam lets the port write the images as PAM. The numbers are those of the file, without a change of the color space.
//
// Parameters:
//   - data: the JPEG file.
//   - defines: the settings for the reader.
func pam(t testing.TB, data []byte, defines raster.Properties) ([]byte, error) {
	t.Helper()
	images, err := format.Decode(data, "", &format.DecodeOptions{Defines: defines})
	if err != nil {
		return nil, err
	}
	if m := images[0]; m.Space != raster.CMYK && !m.Space.IsGray() {
		m.Space = raster.SRGB
	}
	var b bytes.Buffer
	if err := format.Encode(&b, images, "PAM", nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), nil
}

// TestDecodeSettingsReference compares the settings of the reader with the C program.
func TestDecodeSettingsReference(t *testing.T) {
	magick := reftest.Find(t)
	var all [][2]string
	for name, values := range map[string][]string{
		"jpeg:size":             {"45x34", "20x20", "12", "x9", "3x3", "90x90", "1000x1000", "44.9x33.9"},
		"jpeg:colors":           {"16", "256", "1000", "8"},
		"jpeg:block-smoothing":  {"true", "false"},
		"jpeg:fancy-upsampling": {"true", "false"},
		"jpeg:dct-method":       {"default", "islow", "ifast", "fastest", "float"},
	} {
		for _, value := range values {
			all = append(all, [2]string{name, value})
		}
	}
	for _, source := range []file{{"gray", picture(t, gray)}, {"color", picture(t, color)}, {"CMYK", picture(t, cmyk)},
		{"progressive", picture(t, with(color, func(o *codec.EncodeOptions) { o.Progressive = true }))}} {
		for _, s := range all {
			t.Run(source.name+" "+s[0]+" "+s[1], func(t *testing.T) {
				t.Parallel()
				got, err := pam(t, source.data, settings(s[0], s[1]))
				want, wantErr := magick.Try(source.data, "-define", s[0]+"="+s[1], "JPEG:-", "PAM:-")
				if (err == nil) != (wantErr == nil) {
					t.Fatalf("the error is %v, the C program has %v", err, wantErr)
				}
				if err == nil && !bytes.Equal(got, want) {
					t.Errorf("different files, start %.70q, the C program has %.70q", got, want)
				}
			})
		}
	}
}

// TestDecodeSpaceReference compares the samples of pictures that the reader does not change to the colors of a screen.
func TestDecodeSpaceReference(t *testing.T) {
	magick := reftest.Find(t)
	fax := picture(t, color, marker(13, "Photoshop 3.0\x00G3FAX and some more text"))
	for _, c := range []struct {
		name  string
		data  []byte
		space string
		want  raster.Colorspace
	}{
		{"color fax", fax, "sRGB", raster.Lab},
		{"YCbCr", picture(t, color), "YCbCr", raster.YCbCr},
		{"Rec601YCbCr", picture(t, color), "Rec601YCbCr", raster.YCbCr},
		{"RGB file", picture(t, with(color, func(o *codec.EncodeOptions) { o.ColorSpace = codec.ColorRGB })), "YCbCr", raster.SRGB},
	} {
		images, err := format.Decode(c.data, "", &format.DecodeOptions{Defines: settings("colorspace", c.space)})
		if err != nil {
			t.Fatal(err)
		}
		space := string(magick.Run(t, c.data, "-colorspace", c.space, "JPEG:-", "-format", "%[colorspace]", "info:-"))
		if got := images[0].Space; got != c.want || got.String() != space {
			t.Errorf("%s: the color space is %v, the C program has %s", c.name, got, space)
		}
		got, _ := pam(t, c.data, settings("colorspace", c.space))
		if want := magick.Run(t, c.data, "-colorspace", c.space, "JPEG:-", "-set", "colorspace", "sRGB", "PAM:-"); !bytes.Equal(got, want) {
			t.Errorf("%s: different files, start %.70q, the C program has %.70q", c.name, got, want)
		}
	}
}

// TestSkipProfiles makes sure that the setting "profile:skip" has an effect.
func TestSkipProfiles(t *testing.T) {
	data := picture(t, color, marker(1, "http://ns.adobe.com/xap/1.0/\x00<x/>"), marker(2, "ICC_PROFILE\x00\x01\x01data"), marker(5, "other"),
		marker(13, "Photoshop 3.0\x008BIM and some data"))
	for list, want := range map[string]string{"": "xmp icc 8bim app5", "ICC": "xmp 8bim app5", "app,iptc": "icc", "*": ""} {
		images, err := format.Decode(data, "", &format.DecodeOptions{Defines: settings("profile:skip", list)})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for name := range images[0].Profiles.All {
			names = append(names, name)
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("with %q the profiles are %q, not %q", list, got, want)
		}
	}
}

// encodeOptions returns options for the writer. The parameters are the names and values of the settings.
func encodeOptions(quality int, pairs ...string) format.EncodeOptions {
	return format.EncodeOptions{Quality: quality, Defines: settings(pairs...)}
}

// TestEncodeReference compares the bytes of the writer with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	table := filepath.Join(t.TempDir(), "tables.xml")
	if err := os.WriteFile(table, []byte(tables), 0o600); err != nil {
		t.Fatal(err)
	}
	options := map[string]format.EncodeOptions{
		"usual":          {},
		"line":           {Interlace: raster.InterlaceLine},
		"lossless":       {Compression: raster.CompressionLosslessJPEG, Quality: 100},
		"lossless 402":   {Compression: raster.CompressionLosslessJPEG, Quality: 402},
		"lossless usual": {Compression: raster.CompressionLosslessJPEG},
		"lossless 50":    {Compression: raster.CompressionLosslessJPEG, Quality: 50},
		"lossless line":  {Compression: raster.CompressionLosslessJPEG, Quality: 100, Interlace: raster.InterlaceLine},
		"lossless deep":  {Compression: raster.CompressionLosslessJPEG, Quality: 100, Defines: settings("jpeg:high-bit-depth", "true")},
	}
	for _, quality := range []int{1, 50, 89, 90, 91, 100} {
		options[fmt.Sprint("quality ", quality)] = encodeOptions(quality)
	}
	for _, s := range [][2]string{
		{"jpeg:optimize-coding", "false"}, {"jpeg:optimize-coding", "true"}, {"jpeg:arithmetic-coding", "true"}, {"jpeg:dct-method", "float"},
		{"jpeg:dct-method", "ifast"}, {"jpeg:restart-interval", "3"}, {"jpeg:high-bit-depth", "true"}, {"jpeg:q-table", table},
		{"jpeg:sampling-factor", "2x1,1x1,1x1"}, {"jpeg:colorspace", "3"}, {"sampling-factor", "1x2"}, {"sampling-factor", "4:2:0"},
		{"sampling-factor", "2x2,1x1,1x1"}, {"jpeg:extent", "1500"}, {"jpeg:extent", "1KB"}, {"jpeg:extent", "2KiB"}, {"jpeg:extent", "10"},
	} {
		options[s[0]+" "+s[1]] = encodeOptions(0, s[0], s[1])
	}
	sources := []struct {
		file
		format string
	}{
		{file{"PGM", pnm("P5 45 34 255\n", 45*34)}, "PNM"},
		{file{"PPM", pnm("P6 45 34 255\n", 45*34*3)}, "PNM"},
		{file{"PPM, 16 bits", pnm("P6 45 34 65535\n", 45*34*6)}, "PNM"},
		{file{"PPM, gray", append([]byte("P6 9 2 255\n"), bytes.Repeat([]byte{70, 70, 70}, 18)...)}, "PNM"},
		{file{"alpha", pnm("P7\nWIDTH 45\nHEIGHT 34\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n", 45*34*4)}, "PNM"},
	}
	for _, f := range files(t) {
		sources = append(sources, struct {
			file
			format string
		}{f, "JPEG"})
	}
	for _, f := range sources {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			for name, o := range options {
				t.Run(name, func(t *testing.T) { filetest.SameWriter(t, magick, f.data, f.format, "JPEG", o) })
			}
			filetest.SameWriter(t, magick, f.data, f.format, "PJPEG", format.EncodeOptions{})
		})
	}
}

// TestTypeReference makes sure that the setting "type" prevents a gray file.
func TestTypeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, name := range []string{"TrueColor", "Grayscale"} {
		filetest.SameWriter(t, magick, pnm("P5 45 34 255\n", 45*34), "PNM", "JPEG", encodeOptions(0, "type", name))
	}
}

// tables is a file with quantization tables. The second table is short, thus its last number continues.
const tables = `<?xml version="1.0" encoding="UTF-8"?>
<quantization-tables>
  <table slot="0" alias="luma">
    <description>Luma</description>
    <levels width="8" height="8" divisor="2">
      32, 22, 20, 32, 48, 80, 102, 122, 24, 24, 28, 38, 52, 116, 120, 110, 28, 26, 32, 48, 80, 114, 138, 112, 28, 34, 44, 58, 102, 174, 160, 124,
      36, 44, 74, 112, 136, 218, 206, 154, 48, 70, 110, 128, 162, 208, 226, 184, 98, 128, 156, 174, 206, 242, 240, 202, 144, 184, 190, 196, 224, 200, 206, 198
    </levels>
  </table>
  <table slot="x" alias="1"><description>Chroma</description><levels width="4" height="1" divisor="1">17, 18, 24, 99</levels></table>
</quantization-tables>`

// pnm returns a PNM file with pixels that have no pattern.
//
// Parameters:
//   - header: the header.
//   - size: the number of bytes after the header.
func pnm(header string, size int) []byte {
	data := []byte(header)
	for i := range size {
		data = append(data, byte(i*i>>3^i*31))
	}
	return data
}

// TestStereoReference compares the picture with two views side by side.
func TestStereoReference(t *testing.T) {
	images, err := format.Decode(slices.Concat(pnm("P6 45 34 255\n", 45*34*3), pnm("P5 20 40 255\n", 20*40)), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var both bytes.Buffer
	if err := format.Encode(&both, images, "PNM", nil); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := format.Encode(&got, images, "JPS", nil); err != nil {
		t.Fatal(err)
	}
	// The C program writes the picture, and then the second image alone.
	want := reftest.Find(t).Run(t, both.Bytes(), "PNM:-", "JPS:-")
	if rest, found := bytes.CutPrefix(want, got.Bytes()); !found || !bytes.HasPrefix(rest, []byte("\xff\xd8\xff")) {
		t.Errorf("the file has %d bytes, the C program has %d other bytes", got.Len(), len(want))
	}
}

// TestEncodeMetadata makes sure that the reader gets all metadata of the writer.
func TestEncodeMetadata(t *testing.T) {
	m, err := raster.New(3, 2, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{
		"xmp": []byte("<x/>"), "icc": pnm("", 200_000), "8bim": pnm("8BIM", 100_000), "app5": pnm("", 70_000), "exif": pnm("Exif\x00\x00", 500),
	}
	for name, data := range want {
		m.Profiles.Set(name, data)
	}
	m.Properties.Set("comment", strings.Repeat("long ", 20_000))
	m.Resolution = raster.Resolution{X: 300.2, Y: 72, Unit: raster.PixelsPerInch}
	var b bytes.Buffer
	if err := format.Encode(&b, []*raster.Image{m}, "JPEG", nil); err != nil {
		t.Fatal(err)
	}
	images, err := format.Decode(b.Bytes(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := images[0]
	for name, data := range want {
		if have, _ := got.Profiles.Get(name); !bytes.Equal(have, data) {
			t.Errorf("the profile %s has %d bytes, not %d, or other contents", name, len(have), len(data))
		}
	}
	if text, _ := got.Properties.Get("comment"); text != strings.Repeat("long ", 20_000) {
		t.Errorf("the comment has %d bytes", len(text))
	}
	if r := (raster.Resolution{X: 300, Y: 72, Unit: raster.PixelsPerInch}); got.Resolution != r {
		t.Errorf("the resolution is %v, not %v", got.Resolution, r)
	}
}

// TestDetect makes sure that the name of the file selects MPO, but that the start of the file is also necessary.
func TestDetect(t *testing.T) {
	for _, c := range []struct{ start, name, want string }{
		{"\xff\xd8\xff", "", "JPEG"}, {"\xff\xd8\xff", "JPG", "JPEG"}, {"\xff\xd8\xff", "MPO", "MPO"}, {"\xff\xd8\xff", "PNM", "JPEG"},
		{"P6 ", "MPO", "PPM"},
	} {
		if f, err := format.Detect([]byte(c.start), c.name); err != nil || f.Name != c.want {
			t.Errorf("%q with the name %q: %v, %v, not %s", c.start, c.name, f, err, c.want)
		}
	}
}

// damaged returns files that the reader must refuse.
func damaged(t testing.TB) []file {
	data := picture(t, color)
	return []file{
		{"empty", nil},
		{"start", []byte("\xff\xd8\xff")},
		{"zeros", append([]byte("\xff\xd8\xff"), make([]byte, 200)...)},
		{"header", data[:120]},
		{"two components", picture(t, codec.EncodeOptions{Width: 9, Height: 9, Components: 2, Quality: 80})},
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged(t) {
		if _, err := format.Decode(f.data, "JPEG", nil); !errors.Is(err, format.ErrCorrupt) && !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged(t) {
		if output, err := magick.Try(f.data, "JPEG:-", "PAM:-"); err == nil {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// TestDecodeShort compares files without their end. The reader accepts them, and gives the rows that are there.
func TestDecodeShort(t *testing.T) {
	magick := reftest.Find(t)
	data := picture(t, color)
	for _, size := range []int{len(data) - 2, len(data) - 100, len(data) - 700} {
		got, err := format.Decode(data[:size], "", nil)
		output, wantErr := magick.Try(data[:size], "JPEG:-", "PAM:-")
		if (err == nil) != (wantErr == nil) {
			t.Errorf("%d of %d bytes: the error %v, the C program has %v and %d bytes", size, len(data), err, wantErr, len(output))
		} else if err == nil {
			reftest.Same(t, got, magick.Read(t, data[:size], "JPEG"), 0)
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(f), damaged(f)...) {
		f.Add(file.data)
	}
	f.Add(multiple(f))
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Find("MPO").Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		// The library reads some sampling factors that it cannot write. The C program also gives an error for them.
		images[0].Properties.Delete("jpeg:sampling-factor")
		var b bytes.Buffer
		if err := format.Encode(&b, images[:1], "JPEG", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := format.Decode(b.Bytes(), "", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// large returns options for the measurements. The picture has two million pixels.
func large(o codec.EncodeOptions) codec.EncodeOptions {
	o.Width, o.Height = 1920, 1080
	return o
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for _, f := range []file{{"gray", picture(b, large(gray))}, {"color", picture(b, large(color))}, {"CMYK", picture(b, large(cmyk))},
		{"progressive", picture(b, with(large(color), func(o *codec.EncodeOptions) { o.Progressive = true }))}} {
		b.Run(f.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Decode(f.data, "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	for _, f := range []file{{"gray", picture(b, large(gray))}, {"color", picture(b, large(color))}, {"CMYK", picture(b, large(cmyk))}} {
		images, err := format.Decode(f.data, "", nil)
		if err != nil {
			b.Fatal(err)
		}
		for _, to := range []string{"JPEG", "PJPEG"} {
			b.Run(f.name+" "+to, func(b *testing.B) {
				for b.Loop() {
					var buffer bytes.Buffer
					if err := format.Encode(&buffer, images, to, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// TestGrayPalette makes sure that a gray image has a palette, as in ImageMagick. Formats such as GIF then keep the exact samples.
func TestGrayPalette(t *testing.T) {
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{reftest.Noise(t, 20, 10, raster.GRAY)}, "JPEG", nil); err != nil {
		t.Fatal(err)
	}
	images, err := format.Decode(file.Bytes(), "JPEG", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := images[0]
	if len(m.Palette) != 256 || !m.Has(raster.Index) {
		t.Fatalf("the palette has %d colors", len(m.Palette))
	}
	for y := range m.Height() {
		for row := m.Row(y); len(row) > 0; row = row[len(m.Channels()):] {
			if number := int(row[m.Offset(raster.Index)]); m.Palette[number].Red != row[0] {
				t.Fatalf("the color %d does not agree with the sample %g", number, row[0])
			}
		}
	}
}
