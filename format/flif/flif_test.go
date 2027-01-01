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

package flif

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// read reads the images of a file.
//
// Parameters:
//   - data: the file.
//   - pairs: the settings, as names and values.
func read(t testing.TB, data []byte, pairs ...string) []*raster.Image {
	t.Helper()
	o := &format.DecodeOptions{}
	for i := 0; i < len(pairs); i += 2 {
		o.Defines.Set(pairs[i], pairs[i+1])
	}
	images, err := format.Decode(data, "FLIF", o)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

// write returns a file.
//
// Parameters:
//   - o: the settings.
//   - images: the images.
func write(t testing.TB, o *format.EncodeOptions, images ...*raster.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := format.Encode(&b, images, "FLIF", o); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// canvas returns an image with calculated pixels.
//
// Parameters:
//   - space: the color space.
//   - depth: the number of bits of a sample.
//   - shift: the distance of the contents from the left side.
//   - more: the channels that are not colors.
func canvas(t testing.TB, space raster.Colorspace, depth, shift int, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(40, 30, space, more...)
	if err != nil {
		t.Fatal(err)
	}
	m.Depth = depth
	for y := range m.Height() {
		for i := range m.Row(y) {
			v := (i*3 + y*5 + shift*7 + i*i*y*31%23) % 256
			if m.Row(y)[i] = raster.From8(uint8(v)); depth > 8 {
				m.Row(y)[i] = raster.From16(uint16(v*250 + i))
			}
		}
	}
	return m
}

// largest returns the largest difference between the samples of two images, as 8-bit steps. The colors of transparent pixels have no effect.
func largest(t testing.TB, a, b *raster.Image) float32 {
	t.Helper()
	if a.Width() != b.Width() || a.Height() != b.Height() || len(a.Channels()) != len(b.Channels()) {
		t.Fatalf("got %d×%d pixels with %d channels", b.Width(), b.Height(), len(b.Channels()))
	}
	worst, size := float32(0), len(a.Channels())
	for i, v := range a.Pix {
		if size < 4 || i%size == 3 || a.Pix[i/size*size+3] > 0 {
			worst = max(worst, v-b.Pix[i], b.Pix[i]-v)
		}
	}
	return worst / 257
}

// TestSamples reads files that the FLIF library made. Each file has a checksum of its pixels, and the reader examines it.
func TestSamples(t *testing.T) {
	for name, want := range map[string]struct {
		depth   int
		profile bool
	}{"gopher-iccp": {8, true}, "gopher-mini-16bit": {16, false}} {
		data, err := os.ReadFile("testdata/" + name + ".flif")
		if err != nil {
			t.Fatal(err)
		}
		m := read(t, data)[0]
		if m.Width() != 400 || m.Height() != 544 || m.Depth != want.depth || !m.Has(raster.Alpha) {
			t.Errorf("%s: %d×%d pixels, %d bits", name, m.Width(), m.Height(), m.Depth)
		}
		if _, found := m.Profiles.Get("icc"); found != want.profile {
			t.Errorf("%s: a color profile: %v", name, found)
		}
		if d := largest(t, m, read(t, write(t, &format.EncodeOptions{}, m))[0]); d > 0 {
			t.Errorf("%s: the new file has a difference of %f", name, d)
		}
		if d := largest(t, m, read(t, data, "quality", "40")[0]); d == 0 {
			t.Errorf("%s: the quality has no effect", name)
		}
	}
}

// TestRoundTrip writes images and reads them again.
func TestRoundTrip(t *testing.T) {
	for name, m := range map[string]*raster.Image{
		"color":   canvas(t, raster.SRGB, 8, 0),
		"alpha":   canvas(t, raster.SRGB, 8, 0, raster.Alpha),
		"16 bits": canvas(t, raster.SRGB, 16, 0),
	} {
		if d := largest(t, m, read(t, write(t, &format.EncodeOptions{Interlace: raster.InterlacePlane}, m))[0]); d > 0 {
			t.Errorf("%s: the difference is %f", name, d)
		}
		exact, small := write(t, &format.EncodeOptions{}, m), write(t, &format.EncodeOptions{Quality: 60}, m)
		if d := largest(t, m, read(t, small)[0]); d > 25 || len(small) >= len(exact) {
			t.Errorf("%s: with loss, the difference is %f, and the size is %d instead of %d", name, d, len(small), len(exact))
		}
	}
	gray := canvas(t, raster.GRAY, 8, 0)
	if got := read(t, write(t, &format.EncodeOptions{}, gray))[0]; got.Pix[3*77] != gray.Pix[77] || got.Pix[3*77+2] != gray.Pix[77] {
		t.Error("the gray image is different")
	}
}

// TestAnimation writes an animation and reads it again.
func TestAnimation(t *testing.T) {
	var images []*raster.Image
	for i := range 4 {
		m := canvas(t, raster.SRGB, 8, i%3)
		m.Animation = raster.Animation{Delay: 5 * i, Ticks: 100, Iterations: 3}
		images = append(images, m)
	}
	images[0].SetProfile("xmp", []byte("<x:xmpmeta/>"))
	got := read(t, write(t, &format.EncodeOptions{}, images...))
	if len(got) != len(images) {
		t.Fatalf("got %d images", len(got))
	}
	for i, m := range got {
		if d := largest(t, images[i], m); d > 0 {
			t.Errorf("image %d: the difference is %f", i, d)
		}
		if want := (raster.Animation{Delay: 50 * i, Ticks: 1000, Dispose: raster.DisposeBackground, Iterations: 3}); m.Animation != want {
			t.Errorf("image %d: got %+v, want %+v", i, m.Animation, want)
		}
		if xmp, _ := m.Profiles.Get("xmp"); string(xmp) != "<x:xmpmeta/>" {
			t.Errorf("image %d has the metadata %q", i, xmp)
		}
	}
}

// TestRefuse gives images to the writer that a file cannot contain, and a damaged file to the reader.
func TestRefuse(t *testing.T) {
	m := canvas(t, raster.SRGB, 8, 0)
	wide, err := raster.New(maxSize+1, 1, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	small, err := raster.New(2, 2, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	if err := format.Encode(&bytes.Buffer{}, []*raster.Image{wide}, "FLIF", &format.EncodeOptions{}); !errors.Is(err, format.ErrLimit) {
		t.Errorf("wide image: %v", err)
	}
	if err := format.Encode(&bytes.Buffer{}, []*raster.Image{m, small}, "FLIF", &format.EncodeOptions{}); !errors.Is(err, errSize) {
		t.Errorf("different sizes: %v", err)
	}
	if _, err := format.Decode([]byte("FLIF"), "FLIF", &format.DecodeOptions{}); !errors.Is(err, format.ErrCorrupt) {
		t.Errorf("short file: %v", err)
	}
}
