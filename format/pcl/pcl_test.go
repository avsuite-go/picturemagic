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

package pcl_test

import (
	"bytes"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/pagetest"
	_ "github.com/avsuite-go/picturemagic/format/miff" // The format for the C program.
	_ "github.com/avsuite-go/picturemagic/format/pcl"  // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// compressions has the methods of the writer.
var compressions = []raster.Compression{raster.CompressionUnknown, raster.CompressionNone, raster.CompressionRLE}

// TestKinds compares the bytes of files with the C program, for each kind of image and each compression.
func TestKinds(t *testing.T) {
	p := reftest.Find(t)
	for name, m := range pagetest.Kinds(t) {
		c := pagetest.Case{Images: []*raster.Image{m}}
		for _, c.Compression = range compressions {
			t.Run(name+"/"+c.Compression.String(), func(t *testing.T) { c.Compare(t, p, "PCL") })
		}
	}
}

// TestPages compares the bytes of files with the C program, for different documents and settings.
func TestPages(t *testing.T) {
	p := reftest.Find(t)
	cases := pagetest.Cases(t)
	// The rows have long equal parts, so that the distances between the differences need more than one byte.
	wide := reftest.Noise(t, 2000, 9, raster.SRGB)
	for y := range wide.Height() {
		row := wide.Row(y)
		for i := range row {
			if i%(700*(y+1)) > 20 {
				row[i] = 0
			}
		}
	}
	cases["long distances"] = pagetest.Case{Images: []*raster.Image{wide}}
	cases["fit"] = pagetest.Case{Images: []*raster.Image{wide}, Settings: []string{"pcl:fit-to-page", "true"}}
	for name, c := range cases {
		c.Compression = raster.CompressionUnknown
		t.Run(name, func(t *testing.T) { c.Compare(t, p, "PCL") })
	}
}

// BenchmarkEncode measures the writer with each compression.
func BenchmarkEncode(b *testing.B) {
	images := []*raster.Image{reftest.Noise(b, 1024, 1024, raster.SRGB)}
	for _, c := range compressions {
		b.Run(c.String(), func(b *testing.B) {
			b.SetBytes(3 << 20)
			for b.Loop() {
				if err := format.Encode(&bytes.Buffer{}, images, "PCL", &format.EncodeOptions{Compression: c}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
