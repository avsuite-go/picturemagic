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
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// write returns the file for some images.
//
// Parameters:
//   - list: the images.
//   - quality: the quality, or 0.
//   - defines: the names and the values of special settings.
func write(list []*raster.Image, quality int, defines ...string) ([]byte, error) {
	o := &format.EncodeOptions{Quality: quality}
	for i := 0; i < len(defines); i += 2 {
		o.Defines.Set(defines[i], defines[i+1])
	}
	var b bytes.Buffer
	err := format.Encode(&b, list, "HEIC", o)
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

// TestSameFile compares the bytes of the files with those of the C program.
func TestSameFile(t *testing.T) {
	p := reftest.Find(t)
	check := func(name string, list []*raster.Image, quality int, defines ...string) {
		t.Run(fmt.Sprint(name, quality, defines), func(t *testing.T) {
			t.Parallel()
			args := []string{"-depth", "8"}
			if quality > 0 {
				args = append(args, "-quality", fmt.Sprint(quality))
			}
			for i := 0; i < len(defines); i += 2 {
				args = append(args, "-define", defines[i]+"="+defines[i+1])
			}
			want, wantErr := p.TryEncodeList(list, "HEIC", args...)
			got, err := write(list, quality, defines...)
			if (err != nil) != (wantErr != nil) {
				t.Fatalf("the error is %v, and that of the C program is %v", err, wantErr)
			}
			if err == nil && !bytes.Equal(got, want) {
				t.Errorf("the file has %d bytes, and that of the C program has %d other bytes", len(got), len(want))
			}
		})
	}
	settings := [][2]string{{"heic:chroma-downsampling", "average"}, {"heic:chroma-downsampling", "nearest-neighbor"}, {"heic:clli", "100, 20"},
		{"heic:clli", "100"}, {"heic:cicp", "9/16/9/0"}, {"heic:cicp", "1/13/1/1"}, {"heic:cicp", "2/2/2/0"}, {"heic:cicp", "5/6/12"},
		{"heic:cicp", "1/13/0/1"}, {"heic:cicp", "99/1/1"}, {"heic:chroma", "444"}}
	for _, size := range [][2]int{{16, 16}, {33, 21}, {130, 70}, {1, 1}, {3, 130}} {
		for name, m := range reftest.Kinds(t, size[0], size[1]) {
			name, list := fmt.Sprint(name, size), []*raster.Image{m}
			for _, quality := range []int{0, 1, 25, 60, 99, 100} {
				check(name, list, quality)
			}
			for _, s := range settings {
				check(name, list, 0, s[:]...)
			}
			for i := raster.TopLeft; i <= raster.LeftBottom; i++ {
				turned := *m
				turned.Orientation = i
				check(fmt.Sprint(name, i), []*raster.Image{&turned}, 0)
			}
			rich, err := m.NewLike(size[0], size[1])
			if err != nil {
				t.Fatal(err)
			}
			copy(rich.Pix, m.Pix)
			addMetadata(rich)
			check(name+" two", []*raster.Image{rich, m}, 0)
			check(name+" metadata", []*raster.Image{rich, rich}, 0, "heic:cicp", "9/16/9/0")
		}
	}
}

// TestWriteAndRead reads the files that the writer made.
func TestWriteAndRead(t *testing.T) {
	for _, size := range [][2]int{{16, 16}, {33, 21}, {130, 70}, {1, 1}} {
		for name, m := range reftest.Kinds(t, size[0], size[1]) {
			for i := range m.Pix { // Noise is not usual in an image.
				m.Pix[i] = raster.Max/4 + m.Pix[i]/16
			}
			addMetadata(m)
			m.Orientation = raster.RightTop
			m.Properties.Set("heic:clli", "100,20")
			file, err := write([]*raster.Image{m, m}, 90)
			if err != nil {
				t.Fatal(err)
			}
			o := &format.DecodeOptions{}
			o.Defines.Set("heic:preserve-orientation", "true")
			list, err := format.Decode(file, "HEIC", o)
			if err != nil || len(list) != 2 {
				t.Fatalf("%s: %d images, %v", name, len(list), err)
			}
			for _, got := range list {
				if got.Width() != size[0] || got.Height() != size[1] || got.Orientation != m.Orientation || got.Has(raster.Alpha) != m.Has(raster.Alpha) {
					t.Fatalf("%s: the image has %d×%d pixels, the orientation %v and the channels %v", name, got.Width(), got.Height(),
						got.Orientation, got.Channels())
				}
				for _, profile := range []string{"exif", "xmp", "icc"} {
					a, _ := got.Profiles.Get(profile)
					if b, _ := m.Profiles.Get(profile); !bytes.Equal(a, b) {
						t.Errorf("%s: the profile %s is %q", name, profile, a)
					}
				}
				if text, _ := got.Properties.Get("heic:clli"); text != "100,20" {
					t.Errorf("%s: the brightness is %q", name, text)
				}
				want, err := m.Arrange(got.Space, got.Channels()[3:]...)
				if err != nil {
					t.Fatal(err)
				}
				sum := 0.0
				for i, v := range got.Pix {
					d := float64(v-want.Pix[i]) / raster.Max
					sum += d * d
				}
				if mean := sum / float64(len(got.Pix)); mean > 3e-4 {
					t.Errorf("%s %v: the mean square of the difference is %g", name, size, mean)
				}
			}
		}
	}
}

// TestWriteErrors uses settings that the encoder cannot obey.
func TestWriteErrors(t *testing.T) {
	list := []*raster.Image{reftest.Noise(t, 8, 8, raster.SRGB)}
	for _, s := range [][2]string{{"heic:chroma", "422"}, {"heic:chroma-downsampling", "sharp-yuv"}, {"heic:cicp", "1/1/14"}} {
		if _, err := write(list, 0, s[:]...); !errors.Is(err, format.ErrUnsupported) {
			t.Errorf("%s: %v", s, err)
		}
	}
	list[0].Properties.Set("heic:cicp", "1/13/0/1") // The property of a file with RGB components does not prevent a new file.
	if _, err := write(list, 0); err != nil {
		t.Error(err)
	}
}

// BenchmarkWrite measures the writer with an image that has 2 million pixels.
func BenchmarkWrite(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	for i := range m.Pix {
		m.Pix[i] = m.Pix[i]/16 + float32(i%4096)*8
	}
	for b.Loop() {
		if _, err := write([]*raster.Image{m}, 0); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(b.N)*1920*1080/1e6/b.Elapsed().Seconds(), "Mpixel/s")
}
