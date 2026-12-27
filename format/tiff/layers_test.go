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

package tiff_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// layered returns a picture and two layers. The last layer has an alpha channel, if the color space is not GRAY.
//
// Parameters:
//   - space: the color space.
//   - depth: the number of bits of a sample.
func layered(t testing.TB, space raster.Colorspace, depth int) []*raster.Image {
	t.Helper()
	images := []*raster.Image{scene(t, 40, 30, 9, space), scene(t, 21, 11, 90, space), scene(t, 16, 17, 50, space)}
	if space != raster.GRAY {
		images[2] = scene(t, 16, 17, 50, space, raster.Alpha)
	}
	for i, m := range images {
		m.Depth, m.Page.X, m.Page.Y = depth, 5*i, -3*i
	}
	return images
}

// encodeLayers returns a file with layers.
//
// Parameters:
//   - images: the full picture and its layers.
//   - setting: refer to [newCase].
func encodeLayers(t testing.TB, images []*raster.Image, setting string) []byte {
	t.Helper()
	c := newCase(setting + " tiff:write-layers=true")
	var b bytes.Buffer
	if err := format.Encode(&b, images, c.format, &c.options); err != nil {
		t.Fatal(setting, err)
	}
	return b.Bytes()
}

// layerSettings has the settings for the tests of the layers.
var layerSettings = []string{"TIFF", "TIFF tiff:endian=msb", "TIFF compress=zip", "TIFF compress=rle", "TIFF compress=jpeg"}

// TestLayers makes sure that the reader gets the layers that the writer got.
func TestLayers(t *testing.T) {
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY, raster.CMYK} {
		for _, depth := range []int{8, 16} {
			images := layered(t, space, depth)
			for _, setting := range layerSettings {
				data := encodeLayers(t, images, setting)
				got, err := format.Decode(data, "TIFF", nil)
				if err != nil || len(got) != len(images) {
					t.Fatalf("%v, %d bits, %s: %d images and the error %v", space, depth, setting, len(got), err)
				}
				for i, m := range got[1:] {
					want := images[i+1]
					samePixels(t, m, want, 0)
					if m.Page.X != want.Page.X || m.Page.Y != want.Page.Y || m.Layer == nil {
						t.Errorf("%v, %d bits, %s: layer %d has the position %v", space, depth, setting, i, m.Page)
					}
					if _, found := m.Profiles.Get("tiff:37724"); found {
						t.Errorf("%v, %d bits, %s: layer %d has the data of all layers", space, depth, setting, i)
					}
				}
				o := &format.DecodeOptions{}
				o.Defines.Set("tiff:ignore-layers", "true")
				if got, err = format.Decode(data, "TIFF", o); err != nil || len(got) != 1 {
					t.Errorf("without layers there are %d images and the error %v", len(got), err)
				}
			}
		}
	}
}

// TestLayersReference compares the layers with those that the C program reads, and reads the layers that it writes.
func TestLayersReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, space := range []raster.Colorspace{raster.SRGB, raster.GRAY} { // The C program inverts the inks of the layers.
		for _, depth := range []int{8, 16} {
			for _, setting := range layerSettings {
				if setting == "TIFF compress=jpeg" && depth == 16 {
					continue // The C program writes layers with an incorrect number of bits.
				}
				data := encodeLayers(t, layered(t, space, depth), setting)
				files := [][]byte{data}
				if setting != "TIFF compress=rle" { // The C program cannot read its own layers with this compression.
					args := append([]string{"TIFF:-"}, newCase(setting).args...)
					files = append(files, magick.Run(t, data, append(args, "-define", "tiff:write-layers=true", "TIFF:-")...))
				}
				for _, file := range files {
					got, err := format.Decode(file, "TIFF", nil)
					if err != nil || len(got) != 3 {
						t.Fatalf("%v, %d bits, %s: %d images and the error %v", space, depth, setting, len(got), err)
					}
					reftest.Same(t, got, magick.Read(t, file, "TIFF"), 0)
				}
			}
		}
	}
}

// TestLayersPalette makes sure that the layers and the picture use the same palette, also if the file has fewer than 8 bits.
func TestLayersPalette(t *testing.T) {
	images, err := format.Decode(newFile("", source{photometric: 3, samples: 1, bits: 4}).data, "TIFF", nil)
	if err != nil {
		t.Fatal(err)
	}
	images = append(images, images[0])
	for _, setting := range []string{"TIFF", "TIFF compress=jpeg"} {
		got, err := format.Decode(encodeLayers(t, images, setting), "TIFF", nil)
		if err != nil || len(got) != 2 {
			t.Fatalf("%s: %d images and the error %v", setting, len(got), err)
		}
		want, isPalette := images[1], setting == "TIFF"
		if got[1].Has(raster.Index) != isPalette {
			t.Errorf("%s: the use of a palette is not %v", setting, isPalette)
		}
		direct := func(m *raster.Image) *raster.Image {
			result, err := m.Direct(false, true)
			if err != nil {
				t.Fatal(err)
			}
			return result
		}
		samePixels(t, direct(got[1]), direct(want), raster.From8(1)/2+1) // The file has 8 bits.
	}
}

// TestLayersErrors makes sure that damaged layers have no effect on the picture, and that the writer refuses incorrect settings.
func TestLayersErrors(t *testing.T) {
	images := layered(t, raster.SRGB, 8)
	data := encodeLayers(t, images, "TIFF")
	start := bytes.Index(data, []byte("MIB8ryaL")) + 12
	copy(data[start:], "\xff\x7f\xff\xff\xff\xff")
	got, err := format.Decode(data, "TIFF", nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("damaged layers give %d images and the error %v", len(got), err)
	}
	samePixels(t, got[0], images[0], 0)
	c := newCase("TIFF tiff:write-layers=true quantum:format=floating-point")
	if err := format.Encode(&bytes.Buffer{}, images, c.format, &c.options); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error for floating-point samples is %v", err)
	}
}
