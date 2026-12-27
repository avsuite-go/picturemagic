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

package heic_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// write returns the file for some images.
//
// Parameters:
//   - name: the name of the format.
//   - list: the images.
//   - quality: the quality, or 0.
//   - defines: the names and the values of special settings.
func write(name string, list []*raster.Image, quality int, defines ...string) ([]byte, error) {
	o := &format.EncodeOptions{Quality: quality}
	for i := 0; i < len(defines); i += 2 {
		o.Defines.Set(defines[i], defines[i+1])
	}
	var b bytes.Buffer
	err := format.Encode(&b, list, name, o)
	return b.Bytes(), err
}

// addMetadata adds all metadata that a file can contain to an image.
//
// Parameters:
//   - m: the image.
func addMetadata(m *raster.Image) {
	m.SetProfile("exif", []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00"))
	m.SetProfile("xmp", []byte("<x>an example</x>"))
	m.SetProfile("icc", bytes.Repeat([]byte("icc!"), 50))
}

// compareFile compares the bytes of a file with those of the C program in a parallel test.
//
// Parameters:
//   - t: the test.
//   - p: the C program.
//   - kind, name: the name of the format, and the name of the images.
//   - list: the images. They must have the same depth.
//   - quality: the quality, or 0.
//   - defines: the names and the values of special settings.
func compareFile(t *testing.T, p reftest.Program, kind, name string, list []*raster.Image, quality int, defines ...string) {
	if quality == 0 && kind == "AVIF" {
		quality = 50 // The C program uses the quality 0 if there is no option.
	}
	t.Run(fmt.Sprint(name, quality, defines), func(t *testing.T) {
		t.Parallel()
		args := []string{"-depth", fmt.Sprint(list[0].Depth)}
		if quality > 0 {
			args = append(args, "-quality", fmt.Sprint(quality))
		}
		for i := 0; i < len(defines); i += 2 {
			args = append(args, "-define", defines[i]+"="+defines[i+1])
		}
		want, wantErr := p.TryEncodeList(list, kind, args...)
		got, err := write(kind, list, quality, defines...)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("the error is %v, and that of the C program is %v", err, wantErr)
		}
		if err == nil && !bytes.Equal(got, want) {
			t.Errorf("the file has %d bytes, and that of the C program has %d other bytes", len(got), len(want))
		}
	})
}

// withMetadata returns a copy of an image that has all metadata.
//
// Parameters:
//   - t: the test.
//   - m: the image.
func withMetadata(t *testing.T, m *raster.Image) *raster.Image {
	rich, err := m.NewLike(m.Width(), m.Height())
	if err != nil {
		t.Fatal(err)
	}
	copy(rich.Pix, m.Pix)
	rich.Depth = m.Depth
	addMetadata(rich)
	return rich
}

// withDepth returns a copy of an image with fewer possible values of the samples.
//
// Parameters:
//   - t: the test.
//   - m: the image.
//   - depth: the number of bits of a sample.
func withDepth(t *testing.T, m *raster.Image, depth int) *raster.Image {
	result, err := m.NewLike(m.Width(), m.Height())
	if err != nil {
		t.Fatal(err)
	}
	result.Depth = depth
	limit := float64(uint64(1)<<depth - 1)
	for i, v := range m.Pix {
		result.Pix[i] = raster.FromRange(uint64(float64(v)*limit/raster.Max+0.5), uint64(limit))
	}
	return result
}

// commonSettings has settings that have an effect on both encoders.
var commonSettings = [][2]string{{"heic:chroma-downsampling", "average"}, {"heic:chroma-downsampling", "nearest-neighbor"},
	{"heic:clli", "100, 20"}, {"heic:clli", "100"}, {"heic:cicp", "9/16/9/0"}, {"heic:cicp", "1/13/1/1"}, {"heic:cicp", "2/2/2/0"},
	{"heic:cicp", "5/6/12"}, {"heic:cicp", "1/13/0/1"}, {"heic:cicp", "99/1/1"}}

// compareSettings compares the files of an image with different settings.
//
// Parameters:
//   - t: the test.
//   - p: the C program.
//   - kind, name: the name of the format, and the name of the image.
//   - m: the image.
//   - more: settings for the encoder of this format.
func compareSettings(t *testing.T, p reftest.Program, kind, name string, m *raster.Image, more ...[2]string) {
	for _, quality := range []int{0, 1, 25, 60, 99} {
		compareFile(t, p, kind, name, []*raster.Image{m}, quality)
	}
	for _, s := range slices.Concat(commonSettings, more) {
		if limited := s[0] == "heic:cicp" && !strings.HasSuffix(s[1], "1/1"); kind == "AVIF" && m.Has(raster.Alpha) && limited {
			continue // The C program changes the range of the opacity, or it gives an error. TestAlphaRange has this case.
		}
		compareFile(t, p, kind, name, []*raster.Image{m}, 0, s[:]...)
	}
	for i := raster.TopLeft; i <= raster.LeftBottom; i++ {
		turned := *m
		turned.Orientation = i
		compareFile(t, p, kind, fmt.Sprint(name, i), []*raster.Image{&turned}, 0)
	}
	rich := []*raster.Image{withMetadata(t, m)}
	compareFile(t, p, kind, name+" metadata", rich, 0)
	compareFile(t, p, kind, name+" metadata", rich, 0, "heic:cicp", "9/16/9/1")
}

// TestSameHEIC compares the bytes of HEIC files with those of the C program.
func TestSameHEIC(t *testing.T) {
	p := reftest.Find(t)
	for _, size := range [][2]int{{16, 16}, {33, 21}, {130, 70}, {1, 1}, {3, 130}} {
		for name, m := range reftest.Kinds(t, size[0], size[1]) {
			m.Depth = 8
			name := fmt.Sprint(name, size)
			compareSettings(t, p, "HEIC", name, m, [2]string{"heic:chroma", "444"})
			compareFile(t, p, "HEIC", name, []*raster.Image{m}, 100)
			rich := withMetadata(t, m)
			compareFile(t, p, "HEIC", name+" two", []*raster.Image{rich, m}, 0)
			compareFile(t, p, "HEIC", name+" two", []*raster.Image{rich, rich}, 0, "heic:cicp", "9/16/9/0")
		}
	}
}

// TestSameAVIF compares the bytes of AVIF files with those of the C program.
func TestSameAVIF(t *testing.T) {
	p := reftest.Find(t)
	for i, size := range [][2]int{{16, 16}, {33, 21}, {130, 70}, {1, 1}, {3, 130}} {
		for name, m := range reftest.Kinds(t, size[0], size[1]) {
			for _, depth := range []int{8, 10, 16} {
				name, m := fmt.Sprint(name, size, depth), withDepth(t, m, depth)
				compareSettings(t, p, "AVIF", name, m, [2]string{"heic:chroma", "422"}, [2]string{"heic:chroma", "444"},
					[2]string{"heic:chroma", "411"}, [2]string{"heic:speed", fmt.Sprint(8 + i%3)}, [2]string{"heic:speed", "11"})
			}
		}
	}
	for i, size := range [][2]int{{640, 480}, {1100, 65}, {70, 900}, {515, 387}} { // These images have more than one tile.
		m := reftest.Noise(t, size[0], size[1], raster.SRGB)
		for at := range m.Pix {
			m.Pix[at] = m.Pix[at]/16 + float32((at/17+at/size[0]/9)%512)*110
		}
		for _, chroma := range []string{"420", "422", "444"} {
			compareFile(t, p, "AVIF", fmt.Sprint(size), []*raster.Image{withDepth(t, m, 8+2*(i%3))}, 40+20*(i%3), "heic:chroma", chroma,
				"heic:speed", fmt.Sprint(8+i%3))
		}
	}
}

// TestWriteAndRead reads the files that the writer made.
func TestWriteAndRead(t *testing.T) {
	for _, kind := range []string{"AVIF", "HEIC"} {
		for _, size := range [][2]int{{16, 16}, {33, 21}, {130, 70}, {1, 1}} {
			for name, m := range reftest.Kinds(t, size[0], size[1]) {
				t.Run(fmt.Sprint(kind, name, size), func(t *testing.T) { writeAndRead(t, kind, m) })
			}
		}
	}
}

// writeAndRead writes a file with an image and its metadata, and reads the file.
//
// Parameters:
//   - t: the test.
//   - kind: the name of the format.
//   - m: the image. The function changes it.
func writeAndRead(t *testing.T, kind string, m *raster.Image) {
	for i := range m.Pix { // Noise is not usual in an image.
		m.Pix[i] = raster.Max/4 + m.Pix[i]/16
	}
	addMetadata(m)
	m.Orientation = raster.RightTop
	m.Properties.Set("heic:clli", "100,20")
	file, err := write(kind, []*raster.Image{m, m}, 90)
	if err != nil {
		t.Fatal(err)
	}
	o := &format.DecodeOptions{}
	o.Defines.Set("heic:preserve-orientation", "true")
	list, err := format.Decode(file, kind, o)
	if err != nil || len(list) != 2 {
		t.Fatalf("%d images, %v", len(list), err)
	}
	for _, got := range list {
		if got.Width() != m.Width() || got.Height() != m.Height() || got.Orientation != m.Orientation || got.Has(raster.Alpha) != m.Has(raster.Alpha) {
			t.Fatalf("the image has %d×%d pixels, the orientation %v and the channels %v", got.Width(), got.Height(), got.Orientation, got.Channels())
		}
		for _, profile := range []string{"exif", "xmp", "icc"} {
			a, _ := got.Profiles.Get(profile)
			if b, _ := m.Profiles.Get(profile); !bytes.Equal(a, b) {
				t.Errorf("the profile %s is %q", profile, a)
			}
		}
		if text, _ := got.Properties.Get("heic:clli"); text != "100,20" {
			t.Errorf("the brightness is %q", text)
		}
		if mean := difference(t, got, m); mean > 3e-4 {
			t.Errorf("the mean square of the difference is %g", mean)
		}
	}
}

// difference returns the mean square of the differences between the samples of two images. The largest difference is 1.
//
// Parameters:
//   - t: the test.
//   - got, m: the images. The function converts the second one to the channels of the first one.
func difference(t *testing.T, got, m *raster.Image) float64 {
	want, err := m.Arrange(got.Space, got.Channels()[3:]...)
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for i, v := range got.Pix {
		d := float64(v-want.Pix[i]) / raster.Max
		sum += d * d
	}
	return sum / float64(len(got.Pix))
}

// TestAlphaRange makes sure that opaque pixels stay opaque if the colors have a limited range or RGB components.
func TestAlphaRange(t *testing.T) {
	m := reftest.Noise(t, 40, 30, raster.SRGB, raster.Alpha)
	for i := range m.Pix {
		if m.Pix[i] = raster.Max / 4; i%4 == 3 {
			m.Pix[i] = raster.Max
		}
	}
	for _, color := range []string{"9/16/9/0", "1/13/0/1"} {
		file, err := write("AVIF", []*raster.Image{m}, 90, "heic:cicp", color)
		if err != nil {
			t.Fatal(err)
		}
		list, err := format.Decode(file, "AVIF", nil)
		if err != nil {
			t.Fatal(err)
		}
		if mean := difference(t, list[0], m); mean > 1e-5 {
			t.Errorf("%s: the mean square of the difference is %g", color, mean)
		}
	}
}

// TestBits makes sure that a file keeps more than 8 bits, and that a better quality gives a smaller difference.
func TestBits(t *testing.T) {
	m := reftest.Noise(t, 64, 64, raster.SRGB)
	for i := range m.Pix {
		m.Pix[i] = 20000 + float32(i/3%64)*50
	}
	last := 1.0
	for _, quality := range []int{10, 60, 100} {
		file, err := write("AVIF", []*raster.Image{m}, quality)
		if err != nil {
			t.Fatal(err)
		}
		list, err := format.Decode(file, "AVIF", nil)
		if err != nil {
			t.Fatal(err)
		}
		mean := difference(t, list[0], m)
		if list[0].Depth != 12 || mean >= last {
			t.Errorf("quality %d: the image has %d bits, and the mean square of the difference is %g", quality, list[0].Depth, mean)
		}
		last = mean
	}
	if last > 1e-7 {
		t.Errorf("the mean square of the difference is %g for the best quality", last)
	}
}

// TestWriteErrors uses settings that the encoder cannot obey.
func TestWriteErrors(t *testing.T) {
	list := []*raster.Image{reftest.Noise(t, 8, 8, raster.SRGB)}
	for _, test := range []struct {
		kind    string
		defines []string
	}{
		{"HEIC", []string{"heic:chroma", "422"}},
		{"HEIC", []string{"heic:chroma-downsampling", "sharp-yuv"}},
		{"HEIC", []string{"heic:cicp", "1/1/14"}},
		{"AVIF", []string{"heic:chroma", "411"}},
		{"AVIF", []string{"heic:speed", "11"}},
		{"AVIF", []string{"heic:speed", "fast"}},
		{"AVIF", []string{"heic:chroma", "420", "heic:cicp", "1/13/0/1"}},
	} {
		if _, err := write(test.kind, list, 0, test.defines...); !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: %v", test, err)
		}
	}
	list[0].Properties.Set("heic:cicp", "1/13/0/1") // The property of a file with RGB components does not prevent a new file.
	for _, kind := range []string{"AVIF", "HEIC"} {
		if _, err := write(kind, list, 0, "heic:chroma", "420"); err != nil {
			t.Error(err)
		}
	}
}

// BenchmarkWrite measures the writers with an image that has 2 million pixels.
func BenchmarkWrite(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for i := range m.Pix {
		m.Pix[i] = m.Pix[i]/16 + float32(i%4096)*8
	}
	m.Depth = 8
	for _, kind := range []string{"AVIF", "HEIC"} {
		b.Run(kind, func(b *testing.B) {
			for b.Loop() {
				if _, err := write(kind, []*raster.Image{m}, 0); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.N)*1920*1080/1e6/b.Elapsed().Seconds(), "Mpixel/s")
		})
	}
}
