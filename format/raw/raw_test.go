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

package raw_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/raw"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// noise returns bytes without a pattern. The result is the same for each call.
func noise(count int) []byte {
	r := rand.New(rand.NewPCG(3, 5))
	data := make([]byte, count)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// settings changes command-line options to the settings of a reader or a writer.
//
// Parameters:
//   - args: pairs of an option and its value. The value of "-define" is a name and its value.
func settings(args []string) raster.Properties {
	var p raster.Properties
	for pair := range slices.Chunk(args, 2) {
		name, value := pair[0][1:], pair[1]
		if name == "define" {
			name, value, _ = strings.Cut(value, "=")
		}
		p.Set(name, value)
	}
	return p
}

// decode reads a file with settings.
//
// Parameters:
//   - data: the file.
//   - name: the format.
//   - args: refer to [settings].
func decode(data []byte, name string, args []string) ([]*raster.Image, error) {
	return format.Decode(data, name, &format.DecodeOptions{Defines: settings(args)})
}

// interleaved has the number of samples of a pixel for each format with a simple order.
var interleaved = map[string]int{
	"GRAY": 1, "GRAYA": 2, "RGB": 3, "RGBA": 4, "RGBO": 4, "BGR": 3, "BGRA": 4, "BGRO": 4, "CMYK": 4, "CMYKA": 5, "YCBCR": 3, "YCBCRA": 4,
}

// float selects floating-point samples.
const float = "quantum:format=floating-point"

// encodings are the options for the samples, with the number of their bits.
var encodings = []struct {
	depth int
	args  []string
}{
	{1, nil}, {2, nil}, {3, nil}, {4, nil}, {7, nil}, {8, nil}, {10, nil}, {12, nil}, {16, nil}, {16, []string{"-endian", "MSB"}},
	{16, []string{"-endian", "LSB"}}, {17, nil}, {24, nil}, {31, nil}, {32, nil}, {32, []string{"-endian", "MSB"}}, {48, nil}, {61, nil},
	{8, []string{"-define", "quantum:polarity=min-is-white"}}, {1, []string{"-define", "quantum:polarity=min-is-white"}},
}

// floats are the options for floating-point samples.
var floats = []struct {
	depth int
	args  []string
}{
	{16, nil}, {16, []string{"-endian", "MSB"}}, {24, nil}, {24, []string{"-endian", "MSB"}}, {32, nil}, {32, []string{"-endian", "MSB"}},
	{64, nil}, {64, []string{"-endian", "MSB"}}, {8, nil}, {32, []string{"-define", "quantum:minimum=-2", "-define", "quantum:maximum=6"}},
	{64, []string{"-define", "quantum:minimum=3", "-define", "quantum:maximum=3"}}, {32, []string{"-define", "quantum:scale=1000"}},
	{24, []string{"-define", "quantum:minimum=-1"}}, {16, []string{"-define", "quantum:polarity=min-is-white"}},
}

// TestDecodeReference compares the readers of the simple formats with the C program, for integer samples.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for name, count := range interleaved {
		for _, e := range encodings {
			for _, order := range []string{"none", "line", "plane"} {
				t.Run(fmt.Sprintf("%s %d %v %s", name, e.depth, e.args, order), func(t *testing.T) {
					t.Parallel()
					// There are two images and some bytes that are not sufficient for a row.
					data := noise(11 + 2*5*samplesSize(7, count, e.depth, order))
					args := append([]string{"-size", "7x5+10", "-depth", fmt.Sprint(e.depth), "-interlace", order}, e.args...)
					got, err := decode(data[:len(data)-1], name, args)
					if err != nil {
						t.Fatal(err)
					}
					reftest.Same(t, got, magick.Read(t, data[:len(data)-1], name, args...), 0)
				})
			}
		}
	}
}

// samplesSize returns the number of bytes for a row of an image.
//
// Parameters:
//   - width: the number of pixels.
//   - count: the number of samples of a pixel.
//   - depth: the number of bits of a sample.
//   - order: the setting "interlace".
func samplesSize(width, count, depth int, order string) int {
	if order == "none" {
		return (width*count*depth + 7) / 8
	}
	return count * ((width*depth + 7) / 8)
}

// numbers returns a row of floating-point samples. Some of them are outside of the usual range.
//
// Parameters:
//   - count: the number of samples.
//   - depth: the number of bits of a sample.
//   - bigEndian: the first byte of a sample has the high bits.
func numbers(count, depth int, bigEndian bool) []byte {
	r := rand.New(rand.NewPCG(7, 9))
	row := make([]float32, count)
	for i := range row {
		row[i] = raster.Max * (1.5*r.Float32() - 0.25)
	}
	l := samples.Layout{Depth: samples.FloatDepth(depth), Float: true, LittleEndian: !bigEndian, Scale: raster.Max}
	data := make([]byte, l.RowSize(count))
	l.Packer()(data, row)
	return data
}

// TestDecodeFloatReference compares the readers with the C program for floating-point samples.
func TestDecodeFloatReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, name := range []string{"RGBA", "GRAYA", "CMYKA", "BGRO"} {
		for i, e := range floats {
			for _, order := range []string{"none", "plane"} {
				for _, random := range []bool{false, true} { // Random bits also give infinity, NaN and very small numbers.
					t.Run(fmt.Sprintf("%s %d %s %v", name, i, order, random), func(t *testing.T) {
						t.Parallel()
						data := numbers(8*4*interleaved[name], e.depth, slices.Contains(e.args, "MSB"))
						if random {
							data = noise(len(data))
						}
						args := append([]string{"-size", "8x4", "-depth", fmt.Sprint(e.depth), "-interlace", order, "-define", float}, e.args...)
						got, err := decode(data, name, args)
						if err != nil {
							t.Fatal(err)
						}
						reftest.Same(t, got, magick.Read(t, data, name, args...), 0)
					})
				}
			}
		}
	}
}

// compareWriters compares the bytes of the writers with the C program.
//
// Parameters:
//   - data: the input file.
//   - source: the format of the input file.
//   - args: the settings for the input and for the output.
//   - names: the formats of the output.
//   - more: more settings for the output.
func compareWriters(t *testing.T, data []byte, source string, args, names, more []string) {
	t.Helper()
	magick := reftest.Find(t)
	images, err := decode(data, source, args)
	if err != nil {
		t.Fatal(err)
	}
	all := append(slices.Clone(args), more...)
	defines := settings(all)
	for _, m := range images {
		if text, _ := defines.Get("interlace"); text != "" {
			for i := range raster.InterlacePNG {
				if strings.EqualFold(text, i.String()) {
					m.Interlace = i
				}
			}
		}
	}
	for _, name := range names {
		var got bytes.Buffer
		err := format.Encode(&got, images, name, &format.EncodeOptions{Defines: defines})
		want, wantErr := magick.Try(data, slices.Concat(args, []string{source + ":-"}, more, []string{name + ":-"})...)
		if (err != nil) != (wantErr != nil) {
			t.Errorf("%s to %s %v: the error is %v, the C program has %v", source, name, all, err, wantErr)
		} else if err == nil && !bytes.Equal(got.Bytes(), want) {
			different := 0
			for i := range min(got.Len(), len(want)) {
				if got.Bytes()[i] != want[i] {
					different++
				}
			}
			t.Errorf("%s to %s %v: %d and not %d bytes, %d are different:\n%.40x\nthe C program has\n%.40x", source, name, all, got.Len(), len(want),
				different, got.Bytes(), want)
		}
	}
}

// names returns the names of the simple formats in alphabetical order.
func names() []string { return slices.Sorted(maps.Keys(interleaved)) }

// TestEncodeReference compares the writers of the simple formats with the C program.
func TestEncodeReference(t *testing.T) {
	reftest.Find(t)
	for _, source := range []string{"RGB", "RGBA", "GRAY", "GRAYA", "CMYK", "CMYKA", "YCBCR"} {
		for i, e := range encodings {
			for _, order := range []string{"none", "line", "plane"} {
				t.Run(fmt.Sprintf("%s %d %s", source, i, order), func(t *testing.T) {
					t.Parallel()
					data := noise(2 * 5 * samplesSize(7, interleaved[source], e.depth, order))
					args := append([]string{"-size", "7x5", "-depth", fmt.Sprint(e.depth), "-interlace", order}, e.args...)
					compareWriters(t, data, source, args, names(), nil)
				})
			}
		}
		for i, e := range floats {
			t.Run(fmt.Sprintf("%s float %d", source, i), func(t *testing.T) {
				t.Parallel()
				data := numbers(7*5*interleaved[source], e.depth, slices.Contains(e.args, "MSB"))
				args := append([]string{"-size", "7x5", "-depth", fmt.Sprint(e.depth), "-define", float}, e.args...)
				compareWriters(t, data, source, args, names(), nil)
			})
		}
	}
}

// TestSingleReference compares the formats with one component. The C program reads only the channel red and does not set the other
// channels, thus the comparison uses the format GRAY.
func TestSingleReference(t *testing.T) {
	magick := reftest.Find(t)
	args := []string{"-size", "7x5", "-depth", "12"}
	data := noise(2 * 5 * samplesSize(7, 1, 12, "none"))
	want := magick.Read(t, data, "GRAY", args...)
	for i := range want {
		want[i].Space = "sRGB"
	}
	for name := range strings.SplitSeq("R G B A O C M Y K", " ") {
		got, err := decode(data, name, args)
		if err != nil {
			t.Fatal(err)
		}
		reftest.Same(t, got, want, 0)
	}
}

// TestEncodeSingle examines the formats with one component. There is no comparison with the C program, because it selects the
// component with the format of the input.
func TestEncodeSingle(t *testing.T) {
	for _, test := range []struct{ name, source, data, want string }{
		{"R", "RGBA", "abcdefgh", "ae"}, {"G", "RGBA", "abcdefgh", "bf"}, {"B", "RGBA", "abcdefgh", "cg"}, {"A", "RGBA", "abcdefgh", "dh"},
		{"O", "RGBA", "abcdefgh", "\x9b\x97"}, {"C", "CMYK", "abcdefgh", "ae"}, {"M", "CMYK", "abcdefgh", "bf"}, {"Y", "CMYK", "abcdefgh", "cg"},
		{"K", "CMYK", "abcdefgh", "dh"}, {"B", "GRAY", "ab", "ab"}, {"A", "RGB", "abcdef", ""}, {"O", "GRAY", "ab", ""}, {"K", "RGB", "abcdef", ""},
	} {
		args := []string{"-size", "2x1", "-depth", "8"}
		images, err := decode([]byte(test.data), test.source, args)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		err = format.Encode(&b, images, test.name, &format.EncodeOptions{Defines: settings(args)})
		if b.String() != test.want || (err != nil) != (test.want == "") {
			t.Errorf("%s to %s: %q and the error %v", test.source, test.name, b.String(), err)
		}
	}
}

// special are the settings for the formats with their own arrangement, with a file size that gives one or two images.
var special = []struct {
	name string
	size int
	args string
}{
	{"RGB565", 2 * 7 * 5 * 2, "-size 7x5"}, {"RGB565", 2*7*5 + 3, "-size 7x5 -depth 8 -endian MSB"},
	{"UYVY", 2 * 8 * 5, "-size 8x5"}, {"UYVY", 2*8*5 + 9, "-size 7x5"}, {"PAL", 2*8*5 + 9, "-size 7x5+9"},
	{"YUV", 2 * (8*6 + 2*4*3), "-size 8x6 -depth 8"}, {"YUV", 7*5 + 2*4*3, "-size 7x5 -depth 8"}, {"YUV", 2 * (7*5 + 2*4*3), "-size 7x5"},
	{"YUV", 2 * 7 * 5, "-size 7x5 -depth 8 -sampling-factor 2x1"}, {"YUV", 2 * 2 * 2 * 8 * 5, "-size 8x5 -sampling-factor 2x1"},
	{"YUV", 7*5 + 2*4*5, "-size 7x5 -depth 8 -sampling-factor 2x1 -interlace plane"}, {"YUV", 3 * 7 * 5, "-size 7x5 -depth 8 -sampling-factor 1 -interlace line"},
	{"YUV", 7*5 + 2*7*3, "-size 7x5 -depth 8 -sampling-factor 1x2"}, {"YUV", 6 + 7*5 + 2*4*3, "-size 7x5+6 -depth 8 -interlace none"},
	{"MONO", 2 * 5, "-size 11x5"}, {"MONO", 2*5 + 3, "-size 16x5+3 -endian MSB"}, {"MONO", 2 * 5, "-size 11x5 -endian LSB"},
	{"MAP", 3*256 + 7*5, "-size 7x5 -depth 8"}, {"MAP", 6*256 + 7*5, "-size 7x5 -depth 16"},
	{"BAYER", 2 * 8 * 6, "-size 8x6"}, {"BAYERA", 8 * 6, "-size 8x6 -depth 8"}, {"BAYER", 7 * 5, "-size 7x5 -depth 8 -filter point"},
	{"BAYER", 2 * 2 * 3, "-size 2x3 -depth 16"},
	// The setting "extract" cuts an area out of the image.
	{"RGB", 3 * 9 * 8, "-size 9x8 -depth 8 -extract 4x3+2+1"}, {"RGBA", 4 * 9 * 8, "-size 9x8 -depth 8 -extract 4x3+0+5"},
	{"CMYKA", 5 * 9 * 8, "-size 9x8 -depth 8 -extract 9x8+1+0 -interlace plane"}, {"GRAY", 9 * 8, "-size 9x8 -depth 8 -extract 4x3+7+1"},
	{"YUV", 4*2 + 2*2, "-size 9x8 -depth 8 -extract 4x2+2+1"},
}

// TestSpecialReference compares the readers of the other formats with the C program.
func TestSpecialReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, test := range special {
		t.Run(test.name+" "+test.args, func(t *testing.T) {
			t.Parallel()
			data, args := noise(test.size), strings.Fields(test.args)
			got, err := decode(data, test.name, args)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, data, test.name, args...), 0)
		})
	}
}

// TestSpecialEncodeReference compares the writers of the other formats with the C program.
func TestSpecialEncodeReference(t *testing.T) {
	reftest.Find(t)
	for _, source := range []string{"RGB", "RGBA", "GRAY", "GRAYA", "CMYK", "YCBCR"} {
		for _, size := range []string{"8x6", "7x5", "1x1", "1x4"} {
			for _, depth := range []int{8, 16} {
				t.Run(fmt.Sprintf("%s %s %d", source, size, depth), func(t *testing.T) {
					t.Parallel()
					var width, height int
					fmt.Sscanf(size, "%dx%d", &width, &height)
					data := noise(height * samplesSize(width, interleaved[source], depth, "none"))
					args := []string{"-size", size, "-depth", fmt.Sprint(depth)}
					compareWriters(t, data, source, args, []string{"UYVY", "PAL", "YUV", "MONO", "MAP", "BAYER", "BAYERA"}, nil)
					for _, more := range []string{"-sampling-factor 2x1", "-sampling-factor 1x1 -interlace plane", "-sampling-factor 1x1",
						"-sampling-factor 2x1 -interlace plane", "-sampling-factor 1x2", "-sampling-factor 3"} {
						compareWriters(t, data, source, args, []string{"YUV"}, strings.Fields(more))
					}
					compareWriters(t, data, source, args, []string{"MONO", "MAP", "BAYER"}, []string{"-endian", "MSB"})
					compareWriters(t, data, source, args, []string{"MONO", "MAP"}, []string{"-dither", "FloydSteinberg"})
				})
			}
		}
	}
}

// damaged are files that a reader must refuse.
var damaged = []struct {
	name string
	size int
	args string
	want error // The value nil accepts all errors.
}{
	{"RGB", 3, "", nil}, {"RGB", 3, "-size 0x4", nil}, {"MAP", 1000, "-size 1x1", nil}, {"RGB", 11, "-size 2x2 -depth 8", format.ErrCorrupt},
	{"RGB", 12 + 6, "-size 2x2 -depth 8", format.ErrCorrupt}, {"RGB", 12, "-size 2x2+13 -depth 8", format.ErrCorrupt},
	{"RGB", 12, "-size 2x2-1 -depth 8", format.ErrCorrupt}, {"GRAY", 9, "-size 1000000000x1000000000", format.ErrCorrupt},
	{"RGBA", 15, "-size 2x2 -depth 8 -interlace plane", format.ErrCorrupt}, {"UYVY", 7, "-size 2x2", format.ErrCorrupt},
	{"YUV", 5, "-size 2x2 -depth 8", format.ErrCorrupt}, {"YUV", 99, "-size 2x2 -sampling-factor 3", nil},
	{"YUV", 99, "-size 2x2 -sampling-factor 1x1", nil}, {"MONO", 1, "-size 2x2", format.ErrCorrupt},
	{"MAP", 3*256 + 3, "-size 2x2 -depth 8", format.ErrCorrupt}, {"MAP", 3*300 + 8, "-size 2x2+300 -depth 8", format.ErrCorrupt},
	{"MAP", 767, "-size 2x2 -depth 8", format.ErrCorrupt}, {"BAYER", 2, "-size 1x2 -depth 8", format.ErrCorrupt},
	{"RGB", 12, "-size 2x2 -depth 8 -interlace partition", format.ErrUnsupported}, {"YUV", 12, "-size 2x2 -interlace partition", format.ErrUnsupported},
}

// TestDecodeDamaged makes sure that the readers give an error, and that the C program does the same.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged {
		if _, err := decode(noise(f.size), f.name, strings.Fields(f.args)); err == nil || f.want != nil && !errors.Is(err, f.want) {
			t.Errorf("%s, %d bytes %s: the error is %v", f.name, f.size, f.args, err)
		}
	}
	magick := reftest.Find(t)
	for _, f := range damaged {
		if f.name == "UYVY" || f.name == "MONO" {
			continue // The C program gives an image with random samples.
		}
		if output, err := magick.Try(noise(f.size), append(strings.Fields(f.args), f.name+":-", "RGB:-")...); err == nil {
			t.Errorf("%s, %d bytes %s: the C program gives no error and %.20q", f.name, f.size, f.args, output)
		}
	}
	// The palette has 200 colors, and one index is 255.
	file := append(noise(600), 0, 255)
	if _, err := decode(file, "MAP", []string{"-size", "2x1+200", "-depth", "8"}); !errors.Is(err, format.ErrCorrupt) {
		t.Errorf("an index that is too large: the error is %v", err)
	}
}

// FuzzDecode makes sure that no file and no setting stops the program.
func FuzzDecode(f *testing.F) {
	list := format.All()
	list = slices.DeleteFunc(list, func(f *format.Format) bool { return f.Decode == nil })
	for i := range list {
		f.Add(i, noise(100), "3x5+1", "8", "none", "2x2")
		f.Add(i, noise(1000), "8x4", "3", "plane", "1x1+3-2")
	}
	f.Fuzz(func(t *testing.T, index int, data []byte, size, depth, order, extract string) {
		name := list[int(uint(index)%uint(len(list)))].Name
		o := &format.DecodeOptions{
			Limits:  &format.Limits{Memory: 1 << 20},
			Defines: settings([]string{"-size", size, "-depth", depth, "-interlace", order, "-extract", extract, "-sampling-factor", extract}),
		}
		images, err := format.Decode(data, name, o)
		if err != nil {
			return
		}
		if err := format.Encode(io.Discard, images, "RGBA", &format.EncodeOptions{Defines: o.Defines}); err != nil && order != "partition" {
			t.Fatal(err)
		}
	})
}

// speeds are the settings for the benchmarks.
var speeds = []struct{ name, args string }{
	{"RGB", "-depth 8"}, {"RGB", "-depth 16"}, {"RGB", "-depth 10"}, {"RGB", "-depth 16 -interlace plane"}, {"GRAY", "-depth 8"},
	{"RGBA", "-depth 32 -define " + float}, {"YUV", "-depth 8"}, {"UYVY", "-depth 8"},
}

// BenchmarkDecode measures the readers for a photo with two million pixels.
func BenchmarkDecode(b *testing.B) {
	for _, test := range speeds {
		b.Run(test.name+" "+test.args, func(b *testing.B) {
			images, args := photo(b, test.args)
			var file bytes.Buffer
			if err := format.Encode(&file, images, test.name, &format.EncodeOptions{Defines: settings(args)}); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(file.Len()))
			for b.Loop() {
				if _, err := decode(file.Bytes(), test.name, args); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writers for a photo with two million pixels.
func BenchmarkEncode(b *testing.B) {
	for _, test := range speeds {
		b.Run(test.name+" "+test.args, func(b *testing.B) {
			images, args := photo(b, test.args)
			b.SetBytes(int64(4 * len(images[0].Pix)))
			for b.Loop() {
				if err := format.Encode(io.Discard, images, test.name, &format.EncodeOptions{Defines: settings(args)}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// photo returns an image with two million pixels and the settings with its size.
func photo(b *testing.B, args string) ([]*raster.Image, []string) {
	b.Helper()
	all := append(strings.Fields(args), "-size", "1920x1080")
	images, err := decode(noise(1920*1080*3), "RGB", []string{"-size", "1920x1080", "-depth", "8"})
	if err != nil {
		b.Fatal(err)
	}
	defines := settings(all)
	text, _ := defines.Get("depth")
	fmt.Sscan(text, &images[0].Depth)
	return images, all
}
