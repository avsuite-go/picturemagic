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

package jp2_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strings"
	"testing"

	codec "github.com/avsuite-go/imagelibs/openjpeg"

	"github.com/avsuite-go/picturemagic/command"
	_ "github.com/avsuite-go/picturemagic/command/operators"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jp2"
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

// settings returns the settings with these names and values.
func settings(pairs ...string) (p raster.Properties) {
	for i := 0; i < len(pairs); i += 2 {
		p.Set(pairs[i], pairs[i+1])
	}
	return p
}

// picture returns a picture for the library, with a smooth pattern and some noise.
//
// Parameters:
//   - width, height: the size.
//   - precision: the number of bits of a sample.
//   - kinds: the kind of each component.
func picture(width, height, precision int, kinds ...codec.ChannelKind) *codec.Image {
	img := &codec.Image{Bounds: image.Rect(0, 0, width, height)}
	limit := float64(raster.DepthMax(precision))
	for i, kind := range kinds {
		c := codec.Component{Width: width, Height: height, Stride: width, DX: 1, DY: 1, Precision: precision, Kind: kind}
		for n := range width * height {
			x, y := float64(n%width), float64(n/width)
			v := 0.45 + 0.4*math.Sin(x/7+float64(i))*math.Cos(y/9) + float64(n*7919%101)/1010
			c.Samples = append(c.Samples, int32(min(v, 1)*limit))
		}
		img.Components = append(img.Components, c)
	}
	return img
}

// with returns a picture with a change.
func with(img *codec.Image, change func(img *codec.Image)) *codec.Image {
	change(img)
	return img
}

// subsample divides the size of some components by 2.
//
// Parameters:
//   - img: the picture.
//   - first: the number of the first component that changes.
func subsample(img *codec.Image, first int) {
	for i := first; i < len(img.Components); i++ {
		c := &img.Components[i]
		c.DX, c.DY, c.Width, c.Height = 2, 2, (c.Width+1)/2, (c.Height+1)/2
	}
}

// compress returns a file with a picture.
func compress(t testing.TB, img *codec.Image, o *codec.EncodeOptions) []byte {
	t.Helper()
	data, err := codec.Encode(img, o)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const (
	gray  = codec.ChannelColor
	alpha = codec.ChannelOpacity
)

// files returns correct files of all kinds.
func files(t testing.TB) []file {
	raw := &codec.EncodeOptions{Raw: true}
	list := []file{
		{"offset", compress(t, with(picture(45, 34, 8, gray, gray, gray), func(img *codec.Image) { img.Bounds = img.Bounds.Add(image.Pt(5, 3)) }), nil)},
		{"tiles", compress(t, picture(45, 34, 8, gray, gray, gray), &codec.EncodeOptions{TileSize: image.Pt(16, 20)})},
		{"loss", compress(t, picture(45, 34, 8, gray, gray, gray), &codec.EncodeOptions{Irreversible: true, Rates: []float32{20, 5}})},
		{"color with less samples", compress(t, with(picture(45, 34, 8, gray, gray, gray), func(img *codec.Image) {
			subsample(img, 1)
			img.ColorSpace = codec.ColorSYCC
		}), nil)},
		{"all with less samples", compress(t, with(picture(45, 34, 8, gray, gray, gray), func(img *codec.Image) { subsample(img, 0) }), nil)},
		{"profile", compress(t, with(picture(9, 7, 8, gray, gray, gray), func(img *codec.Image) { img.ICCProfile = bytes.Repeat([]byte("profile "), 40) }), nil)},
		{"premultiplied", compress(t, picture(9, 7, 8, gray, gray, gray, codec.ChannelPremultipliedAlpha), nil)},
	}
	for _, space := range []codec.ColorSpace{codec.ColorUnspecified, codec.ColorSRGB, codec.ColorGray, codec.ColorSYCC, codec.ColorEYCC} {
		for _, kinds := range [][]codec.ChannelKind{{gray}, {alpha}, {gray, gray}, {gray, alpha}, {gray, gray, gray}, {gray, gray, gray, alpha}} {
			img := with(picture(23, 17, 8, kinds...), func(img *codec.Image) { img.ColorSpace = space })
			list = append(list, file{fmt.Sprintf("space %d, components %v", space, kinds), compress(t, img, nil)},
				file{fmt.Sprintf("stream, space %d, components %v", space, kinds), compress(t, img, raw)})
		}
	}
	for _, precision := range []int{1, 2, 5, 8, 10, 12, 16, 17, 24} {
		for _, signed := range []bool{false, true} {
			img := with(picture(23, 17, precision, gray, gray, gray), func(img *codec.Image) {
				for i := range img.Components {
					c := &img.Components[i]
					if c.Signed = signed; signed {
						for n := range c.Samples {
							c.Samples[n] -= 1 << (precision - 1)
						}
					}
				}
			})
			list = append(list, file{fmt.Sprintf("%d bits, signed %v", precision, signed), compress(t, img, nil)})
		}
	}
	return list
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
			magick.SameMetadata(t, got[0], f.data, "JP2")
			if space := string(magick.Run(t, f.data, "JP2:-", "-format", "%[colorspace]", "info:-")); got[0].Space.String() != space {
				t.Fatalf("the color space is %v, the C program has %s", got[0].Space, space)
			}
			if got[0].Space != raster.Rec601YCbCr {
				reftest.Same(t, got, magick.Read(t, f.data, "JP2"), 0)
				return
			}
			// The C program changes the colors when it writes the samples, thus the comparison uses the numbers without a color space.
			if have, want := pam(t, got[0]), magick.Run(t, f.data, "JP2:-", "-set", "colorspace", "sRGB", "PAM:-"); !bytes.Equal(have, want) {
				t.Errorf("different samples, start %.70q, the C program has %.70q", have, want)
			}
		})
	}
}

// pam returns the image as a PAM file. The numbers are those of the image, without a change of the color space.
func pam(t testing.TB, m *raster.Image) []byte {
	t.Helper()
	m = m.Clone()
	if !m.Space.IsGray() {
		m.Space = raster.SRGB
	}
	var b bytes.Buffer
	if err := format.Encode(&b, []*raster.Image{m}, "PAM", nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestDecodeSettingsReference compares the settings of the reader with the C program.
func TestDecodeSettingsReference(t *testing.T) {
	magick := reftest.Find(t)
	layers := &codec.EncodeOptions{Irreversible: true, Rates: []float32{40, 10, 2}}
	moved := with(picture(45, 34, 8, gray, gray, gray), func(img *codec.Image) { img.Bounds = img.Bounds.Add(image.Pt(5, 3)) })
	for _, source := range []file{
		{"layers", compress(t, picture(45, 34, 8, gray, gray, gray), layers)},
		{"tiles", compress(t, picture(45, 34, 8, gray, gray, gray), &codec.EncodeOptions{TileSize: image.Pt(16, 20)})},
		{"offset", compress(t, moved, nil)},
		{"less samples", compress(t, with(picture(45, 34, 8, gray, gray, gray), func(img *codec.Image) { subsample(img, 0) }), nil)},
		{"two components", compress(t, picture(9, 7, 8, gray, gray), &codec.EncodeOptions{Raw: true})},
		{"four components", compress(t, picture(9, 7, 8, gray, gray, gray, gray), &codec.EncodeOptions{Raw: true})},
	} {
		for _, s := range [][2]string{
			{"jp2:reduce-factor", "0"}, {"jp2:reduce-factor", "1"}, {"jp2:reduce-factor", "2"}, {"jp2:reduce-factor", "9"}, {"jp2:reduce-factor", "-1"},
			{"jp2:quality-layers", "0"}, {"jp2:quality-layers", "1"}, {"jp2:quality-layers", "2"}, {"jp2:quality-layers", "7"}, {"jp2:quality-layers", "-1"},
			{"jp2:assume-alpha", "true"}, {"jp2:assume-alpha", "false"},
			{"size", "8x6"}, {"size", "8"}, {"size", "100x100"},
		} {
			if source.name == "two components" && s[1] == "true" {
				continue // The C program does not set the alpha values, thus they change from run to run.
			}
			t.Run(source.name+" "+s[0]+" "+s[1], func(t *testing.T) {
				t.Parallel()
				got, err := format.Decode(source.data, "", &format.DecodeOptions{Defines: settings(s[0], s[1])})
				args := []string{"-define", s[0] + "=" + s[1]}
				if s[0] == "size" {
					args = []string{"-size", s[1]}
				}
				want, wantErr := magick.Try(source.data, append(args, "JP2:-", "PAM:-")...)
				if (err == nil) != (wantErr == nil) {
					t.Fatalf("the error is %v, the C program has %v", err, wantErr)
				}
				if err != nil {
					return
				}
				if have := pam(t, got[0]); !bytes.Equal(have, want) {
					t.Errorf("different files, start %.90q, the C program has %.90q", have, want)
				}
			})
		}
	}
}

// TestExtractReference compares the option -extract with the C program. The program uses the option in the reader, and then again for
// the result.
func TestExtractReference(t *testing.T) {
	magick := reftest.Find(t)
	data := compress(t, picture(45, 34, 8, gray, gray, gray), nil)
	for _, part := range []string{"8x6+0+0", "8x6+3+2", "20x20+10+10", "8x6+100+100", "8x6-3+0", "0x0+1+1", "20x10"} {
		args := []string{"-extract", part, "JP2:-", "PAM:-"}
		var got, messages bytes.Buffer
		err := command.NewSession(bytes.NewReader(data), &got, &messages).Run(args)
		want, wantErr := magick.Try(data, args...)
		if (err == nil) != (wantErr == nil) {
			t.Errorf("%s: the error is %v, the C program has %v", part, err, wantErr)
		} else if err == nil && !bytes.Equal(got.Bytes(), want) {
			t.Errorf("%s: different files, start %.70q, the C program has %.70q", part, got.Bytes(), want)
		}
	}
}

// encodeOptions returns options for the writer. The parameters are the names and values of the settings.
func encodeOptions(quality int, pairs ...string) format.EncodeOptions {
	return format.EncodeOptions{Quality: quality, Defines: settings(pairs...)}
}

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

// TestEncodeReference compares the bytes of the writer with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	options := map[string]format.EncodeOptions{"usual": {}}
	for _, quality := range []int{1, 30, 50, 99, 100, 120} {
		options[fmt.Sprint("quality ", quality)] = encodeOptions(quality)
	}
	for _, s := range [][2]string{
		{"jp2:quality", "30"}, {"jp2:quality", "30,40,0"}, {"jp2:quality", "25,35,"}, {"jp2:quality", "x"}, {"jp2:rate", "10"},
		{"jp2:rate", "20,10.5,1"}, {"jp2:rate", "20,x"}, {"jp2:rate", "0"}, {"jp2:number-resolutions", "3"}, {"jp2:progression-order", "RLCP"},
		{"jp2:progression-order", "rpcl"}, {"jp2:progression-order", "PCRL"}, {"jp2:progression-order", "CPRL"}, {"jp2:progression-order", "x"},
		{"extract", "16x20"}, {"extract", "20"}, {"sampling-factor", "2"}, {"sampling-factor", "2x1"}, {"sampling-factor", "1x3"},
		{"sampling-factor", "4:2:0"},
	} {
		options[s[0]+" "+s[1]] = encodeOptions(0, s[0], s[1])
	}
	options["quality and rate"] = encodeOptions(40, "jp2:rate", "20,10")
	options["qualities and rate"] = encodeOptions(0, "jp2:quality", "30,40,45", "jp2:rate", "20")
	const pam = "P7\nWIDTH 45\nHEIGHT 34\nDEPTH %d\nMAXVAL %d\nTUPLTYPE %s\nENDHDR\n"
	for _, f := range []file{
		{"gray", pnm("P5 45 34 255\n", 45*34)},
		{"color", pnm("P6 45 34 255\n", 45*34*3)},
		{"color, 16 bits", pnm("P6 45 34 65535\n", 45*34*6)},
		{"color, 5 bits", []byte("P3 5 5 31\n" + strings.Repeat("1 5 31 2 5 7 30 31 0 5 5 5 ", 7))},
		{"black and white", pnm("P4 45 34\n", 6*34)},
		{"gray and alpha", pnm(fmt.Sprintf(pam, 2, 255, "GRAYSCALE_ALPHA"), 45*34*2)},
		{"color and alpha", pnm(fmt.Sprintf(pam, 4, 255, "RGB_ALPHA"), 45*34*4)},
		{"comment", pnm("P6\n# a comment\n45 34 255\n", 45*34*3)},
	} {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			for name, o := range options {
				t.Run(name, func(t *testing.T) { filetest.SameWriter(t, magick, f.data, "PNM", "JP2", o) })
			}
			for _, to := range []string{"J2K", "J2C", "JPC", "JPM"} {
				t.Run(to, func(t *testing.T) { filetest.SameWriter(t, magick, f.data, "PNM", to, format.EncodeOptions{}) })
			}
		})
	}
}

// TestCinemaReference compares files with the sizes for digital cinema with the C program. Such a picture has 12 bits for each sample.
func TestCinemaReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, size := range [][2]int{{2048, 24}, {4096, 24}, {24, 1080}, {24, 2160}} {
		header := fmt.Sprintf("P6 %d %d 4095\n", size[0], size[1])
		img := picture(size[0], size[1], 12, gray, gray, gray)
		data := []byte(header)
		for i := range size[0] * size[1] {
			for _, c := range img.Components {
				data = append(data, byte(c.Samples[i]>>8), byte(c.Samples[i]))
			}
		}
		for name, o := range map[string]format.EncodeOptions{
			"usual": {}, "quality": encodeOptions(40), "rate": encodeOptions(0, "jp2:rate", "20,10"),
		} {
			t.Run(fmt.Sprint(size, name), func(t *testing.T) {
				t.Parallel()
				filetest.SameWriter(t, magick, data, "PNM", "JP2", o)
			})
		}
	}
}

// TestEncodeSpaceReference compares files with images that have a different color space.
func TestEncodeSpaceReference(t *testing.T) {
	magick := reftest.Find(t)
	const header = "P7\nWIDTH 45\nHEIGHT 34\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n"
	data := pnm(header, 45*34*4)
	for _, space := range []string{"YUV", "Lab", "CMYK", "LinearGray", "RGB"} {
		args := []string{"PNM:-", "-colorspace", space, "JP2:-"}
		var got, messages bytes.Buffer
		if err := command.NewSession(bytes.NewReader(data), &got, &messages).Run(args); err != nil {
			t.Fatal(err)
		}
		want := magick.Run(t, data, args...)
		if space == "YUV" {
			// Some samples are outside of the range. The port limits them before the compression, and the C program after it. Thus the
			// files are different, but the pictures are the same.
			images, err := format.Decode(got.Bytes(), "", nil)
			if err != nil {
				t.Fatal(err)
			}
			got = *bytes.NewBuffer(pam(t, images[0]))
			want = magick.Run(t, want, "JP2:-", "-set", "colorspace", "sRGB", "PAM:-")
		}
		if !bytes.Equal(got.Bytes(), want) {
			t.Errorf("%s: different files with %d bytes, the C program has %d", space, got.Len(), len(want))
		}
	}
}

// TestDetect makes sure that the name of a file selects the format only for a JP2 file, as in ImageMagick.
func TestDetect(t *testing.T) {
	jp2, stream := compress(t, picture(9, 7, 8, gray), nil), compress(t, picture(9, 7, 8, gray), &codec.EncodeOptions{Raw: true})
	for _, c := range []struct {
		data       []byte
		name, want string
	}{
		{jp2, "", "JP2"}, {jp2, "PNM", "JP2"}, {jp2, "J2C", "J2C"}, {jp2, "J2K", "J2K"}, {jp2, "JPC", "JPC"}, {jp2, "JPT", "JPT"},
		{stream, "", "J2K"}, {stream, "JP2", "J2K"}, {stream, "J2C", "J2K"},
	} {
		if f, err := format.Detect(c.data, c.name); err != nil || f.Name != c.want {
			t.Errorf("%.4q with the name %q: %v, %v, not %s", c.data, c.name, f, err, c.want)
		}
	}
}

// damaged returns files that the reader must refuse.
func damaged(t testing.TB) []file {
	data := compress(t, picture(45, 34, 8, gray, gray, gray), nil)
	return []file{
		{"empty", nil},
		{"start", data[:12]},
		{"short start", []byte("\r\n\x87\n and more bytes")},
		{"header", data[:100]},
		{"half", data[:len(data)/2]},
		{"different numbers of bits", compress(t, with(picture(9, 7, 8, gray, gray, gray), func(img *codec.Image) { img.Components[1].Precision = 9 }), nil)},
	}
}

// TestDecodeDamaged makes sure that the reader gives an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged(t) {
		if images, err := format.Decode(f.data, "JP2", nil); !errors.Is(err, format.ErrCorrupt) && !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: the error is %v, and there are %d images", f.name, err, len(images))
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged(t) {
		if output, err := magick.Try(f.data, "JP2:-", "PAM:-"); err == nil && len(output) > 0 {
			t.Errorf("%s: the C program gives no error and %.60q", f.name, output)
		}
	}
}

// TestLimits makes sure that the limits stop a large picture in a small file.
func TestLimits(t *testing.T) {
	c := codec.Component{Width: 3000, Height: 3000, Stride: 3000, Precision: 8, Samples: make([]int32, 9_000_000)}
	data := compress(t, &codec.Image{Bounds: image.Rect(0, 0, 3000, 3000), Components: []codec.Component{c}}, nil)
	for _, limits := range []format.Limits{{Width: 2999}, {Height: 2999}, {Memory: 4*9_000_000 - 1}} {
		if _, err := format.Decode(data, "", &format.DecodeOptions{Limits: &limits}); !errors.Is(err, format.ErrLimit) {
			t.Errorf("%d bytes with the limits %v: the error is %v", len(data), limits, err)
		}
	}
	if _, err := format.Decode(data, "", &format.DecodeOptions{Limits: &format.Limits{}}); err != nil {
		t.Errorf("without limits: %v", err)
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(f), damaged(f)...) {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Find("JP2").Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil || images[0].Depth > 16 { // The library refuses some pictures with more bits.
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "JP2", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := format.Decode(b.Bytes(), "", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// large returns pictures for the measurements, with two million pixels.
func large() map[string]*codec.Image {
	return map[string]*codec.Image{
		"gray": picture(1920, 1080, 8, gray), "color": picture(1920, 1080, 8, gray, gray, gray), "color, 16 bits": picture(1920, 1080, 16, gray, gray, gray),
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for name, img := range large() {
		for kind, o := range map[string]*codec.EncodeOptions{"without loss": nil, "ratio 20": {Irreversible: true, Rates: []float32{20}}} {
			data := compress(b, img, o)
			b.Run(name+", "+kind, func(b *testing.B) {
				for b.Loop() {
					if _, err := format.Decode(data, "", nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	for name, img := range large() {
		images, err := format.Decode(compress(b, img, nil), "", nil)
		if err != nil {
			b.Fatal(err)
		}
		for kind, o := range map[string]format.EncodeOptions{"without loss": {}, "quality 40": {Quality: 40}} {
			b.Run(name+", "+kind, func(b *testing.B) {
				for b.Loop() {
					if err := format.Encode(io.Discard, images, "JP2", &o); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
