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

package miff_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// errNoFile is the error for a second file that is not there.
var errNoFile = errors.New("there is no second file")

// writeCache writes images as MPC, and returns the two files.
//
// Parameters:
//   - images: the images.
func writeCache(t testing.TB, images []*raster.Image) (file, cache []byte) {
	t.Helper()
	var out bytes.Buffer
	o := &format.EncodeOptions{Beside: func(extension string, data []byte) error {
		if extension != ".cache" {
			t.Errorf("the extension is %q", extension)
		}
		cache = data
		return nil
	}}
	if err := format.Encode(&out, images, "MPC", o); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), cache
}

// readCache reads the two files of the format MPC.
//
// Parameters:
//   - file: the file with the headers.
//   - cache: the file with the samples, or nil if there is no such file.
func readCache(file, cache []byte) ([]*raster.Image, error) {
	return format.Decode(file, "MPC", &format.DecodeOptions{Beside: func(string) ([]byte, error) {
		if cache == nil {
			return nil, errNoFile
		}
		return cache, nil
	}})
}

// TestCache writes images of all types and reads them again.
func TestCache(t *testing.T) {
	var images []*raster.Image
	for _, m := range reftest.Kinds(t, 21, 13) {
		images = append(images, m)
	}
	file, cache := writeCache(t, images)
	got, err := readCache(file, cache)
	if err != nil || len(got) != len(images) {
		t.Fatalf("there are %d images and the error %v", len(got), err)
	}
	for i, m := range images {
		if !slices.Equal(got[i].Pix, m.Pix) || !slices.Equal(got[i].Channels(), m.Channels()) || !slices.Equal(got[i].Palette, m.Palette) {
			t.Errorf("image %d with the channels %v is different", i, m.Channels())
		}
	}
}

// TestCacheErrors reads files that are not correct. There must be an error and no crash.
func TestCacheErrors(t *testing.T) {
	palette, err := raster.New(4, 3, raster.SRGB, raster.Index)
	if err != nil {
		t.Fatal(err)
	}
	palette.Palette = make([]raster.Color, 2)
	file, cache := writeCache(t, []*raster.Image{palette})
	wrong := slices.Clone(cache)
	copy(wrong[12:], "\x00\x00\x00\x40") // The first pixel has the color 2.
	missing := slices.Clone(cache)
	copy(missing[12:], "\x00\x00\xc0\x7f") // The first pixel has a color that is not a number.
	for name, files := range map[string][2][]byte{
		"no cache":       {file, nil},
		"short cache":    {file, cache[:len(cache)-1]},
		"wrong color":    {file, wrong},
		"not a number":   {file, missing},
		"signature":      {bytes.Replace(file, []byte("762599890"), []byte("762599891"), 1), cache},
		"large size":     {bytes.Replace(file, []byte("columns=4 rows=3"), []byte("columns=9999999999 rows=9999999999"), 1), cache},
		"no identifier":  {[]byte("columns=4 rows=3\n\f\n:\x1a"), cache},
		"other format":   {bytes.Replace(file, []byte("MagickPixelCache"), []byte("ImageMagick"), 1), cache},
		"empty cache":    {file, []byte{}},
		"no end of text": {file[:40], cache},
	} {
		if images, err := readCache(files[0], files[1]); err == nil {
			t.Errorf("%s: there are %d images and no error", name, len(images))
		}
	}
	if err := format.Encode(&bytes.Buffer{}, []*raster.Image{palette}, "MPC", nil); err == nil {
		t.Error("there is no error for a file without a name")
	}
}

// FuzzCache reads files with random changes. There must be no crash.
func FuzzCache(f *testing.F) {
	for _, m := range reftest.Kinds(f, 5, 4) {
		file, cache := writeCache(f, []*raster.Image{m, m})
		f.Add(file, cache)
	}
	f.Fuzz(func(_ *testing.T, file, cache []byte) { readCache(file, cache) })
}

// BenchmarkCache measures the reader and the writer with a picture of 1920×1080 pixels.
func BenchmarkCache(b *testing.B) {
	images := []*raster.Image{reftest.Noise(b, 1920, 1080, raster.SRGB)}
	file, cache := writeCache(b, images)
	b.Run("read", func(b *testing.B) {
		b.SetBytes(int64(len(cache)))
		for b.Loop() {
			if _, err := readCache(file, cache); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("write", func(b *testing.B) {
		b.SetBytes(int64(len(cache)))
		for b.Loop() {
			writeCache(b, images)
		}
	})
}
