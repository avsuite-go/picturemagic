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

package webp_test

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"testing"

	codec "github.com/avsuite-go/imagelibs/webp"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/gif"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	_ "github.com/avsuite-go/picturemagic/format/webp"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file is a test file.
type file struct {
	name string
	data []byte
}

// pixels returns a picture with smooth areas and with some noise, with the bytes R, G, B and A.
//
// Parameters:
//   - width, height: the size.
//   - alpha: the picture has transparent pixels.
//   - seed: a number that changes the picture.
func pixels(width, height int, alpha bool, seed int) []byte {
	data := make([]byte, 0, 4*width*height)
	for y := range height {
		for x := range width {
			opacity := 255
			if alpha {
				opacity = min(max((x+y+seed)*255/(width+height)*2-128, 0), 255)
			}
			data = append(data, byte(x*200/width+(x*y*7919+seed)%13), byte(y*200/height+seed*20), byte((x+y)*100/(width+height)), byte(opacity))
		}
	}
	return data
}

// compress returns a file with one picture.
//
// Parameters:
//   - width, height, alpha, seed: refer to pixels.
//   - lossless: use lossless compression.
func compress(t testing.TB, width, height int, alpha bool, seed int, lossless bool) []byte {
	t.Helper()
	o := codec.NewEncodeOptions()
	o.Lossless = lossless
	data, err := codec.EncodeRGBA(pixels(width, height, alpha, seed), width, height, 4*width, o)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// change returns a file with other chunks or images.
//
// Parameters:
//   - data: the file, or nil for a new file.
//   - f: the function that changes it.
func change(t testing.TB, data []byte, f func(m *codec.Mux) error) []byte {
	t.Helper()
	m := new(codec.Mux)
	var err error
	if data != nil {
		if m, err = codec.ReadMux(data); err != nil {
			t.Fatal(err)
		}
	}
	if err = f(m); err == nil {
		data, err = m.Assemble()
	}
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// addProfiles adds all kinds of metadata to a file. It is a parameter for change.
func addProfiles(m *codec.Mux) error {
	return errors.Join(m.SetChunk("ICCP", bytes.Repeat([]byte("color"), 41)), m.SetChunk("EXIF", []byte("MM\x00*\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00")),
		m.SetChunk("XMP ", []byte("<x:xmpmeta/>")))
}

// animation returns an animation with images of different sizes, compression and effects.
//
// Parameters:
//   - x, y: the position of the first image.
func animation(t testing.TB, x, y int) []byte {
	return change(t, nil, func(m *codec.Mux) error {
		err := errors.Join(m.SetCanvasSize(40, 30), m.SetAnimation(codec.Animation{Background: 0x80402010, LoopCount: 7}))
		for i := range 5 {
			f := codec.Frame{X: x, Y: y, Duration: 40 * i, Data: compress(t, 40-x, 30-y, i%3 != 0, i, i%2 == 0)}
			if i > 0 {
				f.X, f.Y, f.Data = 2*i, 4*i, compress(t, 20-i, 10+i, i%3 != 0, i, i%2 == 0)
			}
			if i%2 == 1 {
				f.Dispose = codec.DisposeBackground
			}
			if i > 2 {
				f.Blend = codec.BlendNone
			}
			err = errors.Join(err, m.AddFrame(f))
		}
		return err
	})
}

// files returns correct files of all kinds.
func files(t testing.TB) []file {
	lossy := compress(t, 45, 34, false, 0, false)
	list := []file{
		{"lossy", lossy}, {"lossless", compress(t, 45, 34, false, 0, true)},
		{"lossy, alpha", compress(t, 45, 34, true, 0, false)}, {"lossless, alpha", compress(t, 45, 34, true, 0, true)},
		{"one pixel", compress(t, 1, 1, false, 0, false)},
		{"profiles", change(t, lossy, addProfiles)},
		{"bytes after the end", append(bytes.Clone(lossy), "0123456789"...)},
		{"animation", animation(t, 0, 0)}, {"animation, small first image", animation(t, 6, 4)},
		{"animation, profiles", change(t, animation(t, 0, 0), addProfiles)},
	}
	for _, more := range []int{12, 20} {
		data := bytes.Clone(lossy)
		binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8+more))
		list = append(list, file{fmt.Sprintf("size plus %d", more), data})
	}
	return list
}

// TestDecodeReference compares the pixels and the metadata with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range files(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Decode(f.data, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			magick.SameMetadata(t, got[0], f.data, "WEBP")
			reftest.Same(t, got, magick.Read(t, f.data, "WEBP"), 0)
			want := string(magick.Run(t, f.data, "WEBP:-", "-format", "%Q %D %[webp:mux-blend]\n", "info:-"))
			repetitions := regexp.MustCompile(`"iterations": \d+`).FindAllString(string(magick.Run(t, f.data, "WEBP:-", "JSON:-")), -1)
			have := ""
			for i, m := range got {
				blend, _ := m.Properties.Get("webp:mux-blend")
				have += fmt.Sprintf("%d %v %s\n", cmp.Or(m.Quality, 92), m.Animation.Dispose, blend)
				if number := fmt.Sprintf(`"iterations": %d`, m.Animation.Iterations); m.Animation.Iterations != 0 && number != repetitions[i] {
					t.Errorf("image %d: %s, the C program has %s", i, number, repetitions[i])
				}
			}
			if have != want {
				t.Errorf("the quality, the effect and the blend mode are\n%sthe C program has\n%s", have, want)
			}
		})
	}
}

// encodeOptions returns options for the writer.
//
// Parameters:
//   - quality: the quality, or 0.
//   - pairs: the names and the values of the settings.
func encodeOptions(quality int, pairs ...string) format.EncodeOptions {
	o := format.EncodeOptions{Quality: quality}
	for pair := range slices.Chunk(pairs, 2) {
		o.Defines.Set(pair[0], pair[1])
	}
	return o
}

// TestEncodeReference compares the bytes of the writer with the C program.
func TestEncodeReference(t *testing.T) {
	magick := reftest.Find(t)
	options := map[string]format.EncodeOptions{"usual": {}}
	for _, quality := range []int{1, 30, 99, 100, 120} {
		options[fmt.Sprint("quality ", quality)] = encodeOptions(quality)
	}
	for _, s := range [][2]string{
		{"lossless", "true"}, {"lossless", "1"}, {"lossless", "yes"}, {"auto-filter", "true"}, {"target-psnr", "35.5"}, {"target-size", "900"},
		{"alpha-compression", "0"}, {"alpha-filtering", "0"}, {"alpha-filtering", "2"}, {"alpha-quality", "20"}, {"filter-strength", "90"},
		{"filter-sharpness", "5"}, {"filter-type", "0"}, {"method", "0"}, {"method", "6"}, {"partitions", "2"}, {"partition-limit", "60"},
		{"pass", "3"}, {"preprocessing", "1"}, {"preprocessing", "2"}, {"preprocessing", "4"}, {"segments", "1"}, {"sns-strength", "0"},
		{"emulate-jpeg-size", "true"}, {"low-memory", "true"}, {"thread-level", "1"}, {"exact", "true"}, {"use-sharp-yuv", "1"},
		{"image-hint", "photo"}, {"show-compressed", "1"},
	} {
		options[s[0]+" "+s[1]] = encodeOptions(0, "webp:"+s[0], s[1])
	}
	options["low quality without loss"] = encodeOptions(40, "webp:lossless", "true")
	options["high quality with loss"] = encodeOptions(100, "webp:lossless", "false")
	options["effort"] = encodeOptions(60, "webp:lossless", "true", "webp:method", "6", "webp:exact", "true")
	for _, f := range []struct{ from, name, data string }{
		{"PNM", "color", "P6 45 34 255\n" + string(opaque(45, 34))},
		{"PNM", "gray", "P5 51 30 255\n" + string(opaque(17, 30))},
		{"PNM", "16 bits", "P6 21 17 65535\n" + string(opaque(42, 17))},
		{"PNM", "alpha", "P7\nWIDTH 45\nHEIGHT 34\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n" + string(pixels(45, 34, true, 0))},
		{"WEBP", "profiles", string(change(t, compress(t, 20, 20, true, 0, true), addProfiles))},
		{"WEBP", "animation", string(change(t, animation(t, 0, 0), addProfiles))},
		{"WEBP", "animation, small first image", string(animation(t, 6, 4))},
	} {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			for name, o := range options {
				t.Run(name, func(t *testing.T) { filetest.SameWriter(t, magick, []byte(f.data), f.from, "WEBP", o) })
			}
		})
	}
}

// opaque returns a picture with the bytes R, G and B. Refer to pixels.
func opaque(width, height int) []byte {
	var data []byte
	for pixel := range slices.Chunk(pixels(width, height, false, 0), 4) {
		data = append(data, pixel[:3]...)
	}
	return data
}

// TestEncodeSpaceReference compares the writer with the C program for images with other color spaces.
func TestEncodeSpaceReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, space := range []raster.Colorspace{raster.GRAY, raster.LinearGRAY, raster.RGB, raster.Lab, raster.CMYK, raster.Rec601YCbCr} {
		t.Run(space.String(), func(t *testing.T) {
			m := reftest.Noise(t, 19, 23, space)
			want, err := magick.TryEncode(m, "WEBP", "-quality", "100")
			if err != nil {
				t.Fatal(err)
			}
			var got bytes.Buffer
			if err := format.Encode(&got, []*raster.Image{m}, "WEBP", &format.EncodeOptions{Quality: 100}); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("the files are different: %d bytes, the C program has %d", got.Len(), len(want))
			}
		})
	}
}

// frame describes an image of a GIF file.
type frame struct {
	x, y, width, height int
	delay               int // In 1/100 seconds.
	dispose             raster.Dispose
	alpha               bool
}

// TestAnimationReference compares the writer with the C program for GIF files.
func TestAnimationReference(t *testing.T) {
	const none, unknown, background, previous = raster.DisposeNone, raster.DisposeUnknown, raster.DisposeBackground, raster.DisposePrevious
	magick := reftest.Find(t)
	for name, frames := range map[string][]frame{
		"complete images":         {{0, 0, 30, 20, 10, none, false}, {0, 0, 30, 20, 20, none, false}, {0, 0, 30, 20, 5, none, false}},
		"no delay":                {{0, 0, 30, 20, 0, none, false}, {0, 0, 30, 20, 30, none, false}, {0, 0, 30, 20, 0, none, false}},
		"alpha, none":             {{0, 0, 30, 20, 10, none, true}, {0, 0, 30, 20, 20, none, true}, {0, 0, 30, 20, 5, none, true}},
		"alpha, unknown":          {{0, 0, 30, 20, 10, unknown, true}, {0, 0, 30, 20, 20, unknown, true}},
		"alpha, background":       {{0, 0, 30, 20, 10, background, true}, {0, 0, 30, 20, 20, background, true}},
		"previous":                {{0, 0, 30, 20, 10, none, false}, {0, 0, 30, 20, 20, previous, true}, {0, 0, 30, 20, 20, none, true}},
		"small images":            {{0, 0, 30, 20, 10, none, false}, {5, 3, 10, 9, 20, background, true}, {12, 7, 10, 9, 1, previous, false}, {2, 2, 4, 4, 9, none, true}},
		"small images, positions": {{4, 4, 10, 10, 10, none, false}, {5, 3, 10, 10, 20, none, false}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gif := animate(t, frames)
			for _, quality := range []int{0, 100} {
				filetest.SameWriter(t, magick, gif, "GIF", "WEBP", encodeOptions(quality))
			}
		})
	}
}

// animate returns a GIF file.
func animate(t testing.TB, frames []frame) []byte {
	t.Helper()
	var images []*raster.Image
	for i, f := range frames {
		var more []raster.Channel
		if f.alpha {
			more = append(more, raster.Alpha)
		}
		m, err := raster.New(f.width, f.height, raster.SRGB, more...)
		if err != nil {
			t.Fatal(err)
		}
		n := len(m.Channels())
		for j := range m.Width() * m.Height() {
			x, y := j%f.width, j/f.width
			copy(m.Pix[j*n:], []float32{raster.From8(uint8(x / 4 * 30)), raster.From8(uint8(y / 4 * 40)), raster.From8(uint8(i * 50))})
			if f.alpha {
				m.Pix[j*n+3] = float32((x/3+y/3+i)%2) * raster.Max
			}
		}
		m.Page = raster.Page{Width: 30, Height: 20, X: f.x, Y: f.y}
		m.Animation = raster.Animation{Delay: f.delay, Ticks: 100, Dispose: f.dispose, Iterations: 3}
		images = append(images, m)
	}
	var b bytes.Buffer
	if err := format.Encode(&b, images, "GIF", nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestEncodeErrors examines the images and the settings that the writer refuses.
func TestEncodeErrors(t *testing.T) {
	encode := func(width int, o format.EncodeOptions) error {
		m, err := raster.New(width, 2, raster.SRGB)
		if err != nil {
			t.Fatal(err)
		}
		return format.Encode(&bytes.Buffer{}, []*raster.Image{m}, "WEBP", &o)
	}
	if err := encode(16383, format.EncodeOptions{}); err != nil {
		t.Errorf("the largest width: %v", err)
	}
	if err := encode(16384, format.EncodeOptions{}); !errors.Is(err, format.ErrLimit) {
		t.Errorf("a width that is too large: the error is %v", err)
	}
	for _, s := range [][2]string{{"method", "7"}, {"segments", "0"}, {"alpha-filtering", "-1"}, {"alpha-compression", "-1"}, {"filter-type", "2"},
		{"preprocessing", "8"}, {"thread-level", "2"}, {"show-compressed", "2"}} {
		if err := encode(2, encodeOptions(0, "webp:"+s[0], s[1])); err == nil {
			t.Errorf("%s %s: there is no error", s[0], s[1])
		}
	}
}

// damaged returns files that are not complete or that have wrong bytes.
func damaged(t testing.TB) []file {
	var list []file
	for _, f := range files(t) {
		for n := 0; n < len(f.data); n += max(len(f.data)/12, 1) {
			data := bytes.Clone(f.data)
			data[n] ^= 0x55
			list = append(list, file{fmt.Sprintf("%s, %d bytes", f.name, n), f.data[:n]}, file{fmt.Sprintf("%s, byte %d", f.name, n), data})
		}
	}
	return list
}

// TestDecodeDamaged makes sure that the reader gives the correct error for damaged files.
func TestDecodeDamaged(t *testing.T) {
	for _, f := range damaged(t) {
		if _, err := format.Find("WEBP").Read(f.data, nil); err != nil && !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s: the error is %v", f.name, err)
		}
	}
}

// TestDecodeDamagedReference makes sure that the reader accepts and refuses the same damaged files as the C program.
func TestDecodeDamagedReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range damaged(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			_, err := format.Find("WEBP").Read(f.data, nil)
			_, want := magick.Try(f.data, "WEBP:-", "null:-")
			if (err == nil) != (want == nil) {
				t.Errorf("the error is %v, the C program has %v", err, want)
			}
		})
	}
}

// TestLimits makes sure that the reader examines the limits.
func TestLimits(t *testing.T) {
	for _, f := range files(t) {
		if f.name == "one pixel" {
			continue
		}
		for _, limits := range []format.Limits{{Width: 10}, {Height: 10}, {Memory: 100}} {
			if _, err := format.Find("WEBP").Read(f.data, &format.DecodeOptions{Limits: &limits}); !errors.Is(err, format.ErrLimit) {
				t.Errorf("%s with the limits %v: the error is %v", f.name, limits, err)
			}
		}
	}
}

// FuzzDecode makes sure that no file stops the program, and that the reader accepts all files of the writer.
func FuzzDecode(f *testing.F) {
	for _, file := range append(files(f), damaged(f)...) {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Find("WEBP").Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 18}})
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "WEBP", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := format.Decode(b.Bytes(), "", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// kinds has the kinds of compression for the benchmarks.
var kinds = []struct {
	name    string
	quality int
}{{"lossy", 75}, {"lossless", 100}}

// BenchmarkDecode measures the reader with pictures of 1920×1080 pixels.
func BenchmarkDecode(b *testing.B) {
	for _, k := range kinds {
		data := compress(b, 1920, 1080, false, 0, k.quality == 100)
		b.Run(k.name, func(b *testing.B) {
			b.SetBytes(1920 * 1080)
			for b.Loop() {
				if _, err := format.Decode(data, "", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures the writer with pictures of 1920×1080 pixels.
func BenchmarkEncode(b *testing.B) {
	images, err := format.Decode(compress(b, 1920, 1080, false, 0, true), "", nil)
	if err != nil {
		b.Fatal(err)
	}
	for _, k := range kinds {
		b.Run(k.name, func(b *testing.B) {
			b.SetBytes(1920 * 1080)
			for b.Loop() {
				if err := format.Encode(&bytes.Buffer{}, images, "WEBP", &format.EncodeOptions{Quality: k.quality}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
