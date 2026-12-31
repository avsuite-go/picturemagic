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

package pdf_test

import (
	"bytes"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/pagetest"
	_ "github.com/avsuite-go/picturemagic/format/jp2"  // For the compression JPEG 2000.
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the compression JPEG.
	_ "github.com/avsuite-go/picturemagic/format/miff" // The format for the C program.
	_ "github.com/avsuite-go/picturemagic/format/pdf"  // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/tiff" // For the fax methods.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() { os.Setenv("SOURCE_DATE_EPOCH", "1234567890") }

// constants has the settings for the parts of a document that are different each time. The title is the name of the file.
var constants = []string{"pdf:create-epoch", "1234567890", "pdf:modify-epoch", "1234567899", "pdf:title", "A title & Größe"}

// TestKinds compares the bytes of files with the C program, for each kind of image and each compression.
func TestKinds(t *testing.T) {
	p := reftest.Find(t)
	for name, m := range pagetest.Kinds(t) {
		c := pagetest.Case{Images: []*raster.Image{m}}
		for _, to := range []string{"PDF", "PDFA"} {
			for _, c.Compression = range pagetest.Compressions {
				t.Run(name+"/"+c.Compression.String()+"/"+to, func(t *testing.T) { c.Compare(t, p, to, constants...) })
			}
			t.Run(name+"/Zip/"+to, func(t *testing.T) { c.CompareZip(t, p, to) })
		}
	}
}

// TestPages compares the bytes of files with the C program, for the settings that change the page.
func TestPages(t *testing.T) {
	p := reftest.Find(t)
	for name, c := range pagetest.Cases(t) {
		for _, to := range []string{"PDF", "PDFA", "AI"} {
			if len(c.Images) == 1 || !format.Find(to).Single {
				t.Run(name+"/"+to, func(t *testing.T) { c.Compare(t, p, to, constants...) })
			}
		}
	}
}

// TestSettings compares the bytes of files with the C program, for the settings that only PDF has.
func TestSettings(t *testing.T) {
	p := reftest.Find(t)
	metric := reftest.Noise(t, 300, 200, raster.GRAY)
	ink := reftest.Noise(t, 9, 8, raster.CMYK)
	for name, c := range map[string]pagetest.Case{
		"ink jpeg 2000":  {Images: []*raster.Image{pagetest.Profiled(ink, "CMYK")}, Compression: raster.CompressionJPEG2000},
		"thumbnail":      {Images: []*raster.Image{metric}, Settings: []string{"pdf:thumbnail", "true"}},
		"thumbnail jpeg": {Images: []*raster.Image{metric}, Settings: []string{"pdf:thumbnail", "true"}, Compression: raster.CompressionJPEG},
		"thumbnail fax": {Images: []*raster.Image{pagetest.Bilevel(t, 300, 200)}, Settings: []string{"pdf:thumbnail", "true"},
			Compression: raster.CompressionGroup4},
		"version":      {Images: []*raster.Image{ink}, Settings: []string{"pdf:version", "1.6"}},
		"high version": {Images: []*raster.Image{ink}, Settings: []string{"pdf:version", "3"}},
		"direction":    {Images: []*raster.Image{ink}, Settings: []string{"pdf:page-direction", "right-to-left"}},
		"identifier":   {Images: []*raster.Image{ink}, Settings: []string{"pdf:no-identifier", "false"}},
		"information": {Images: []*raster.Image{ink}, Settings: []string{"pdf:author", "An (author)", "pdf:creator", "a\xffb",
			"pdf:producer", "😀", "pdf:subject", "x", "pdf:keywords", "a, b"}},
		"marks": {Images: []*raster.Image{ink}, Settings: []string{"pdf:creator", "<a>", "pdf:producer", "\"😀\""}},
	} {
		for _, to := range []string{"PDF", "PDFA"} {
			t.Run(name+"/"+to, func(t *testing.T) { c.Compare(t, p, to, constants...) })
		}
	}
}

// TestOffsets makes sure that the table at the end of a document has the correct position of each object.
func TestOffsets(t *testing.T) {
	var b bytes.Buffer
	images := []*raster.Image{reftest.Noise(t, 40, 30, raster.SRGB), pagetest.Profiled(reftest.Noise(t, 4, 3, raster.SRGB), "RGB ")}
	if err := format.Encode(&b, images, "PDF", &format.EncodeOptions{Compression: raster.CompressionZip}); err != nil {
		t.Fatal(err)
	}
	offsets := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(b.Bytes(), -1)
	if len(offsets) != 3+14+16 {
		t.Errorf("there are %d objects", len(offsets))
	}
	for i, m := range offsets {
		offset, _ := strconv.Atoi(string(m[1]))
		if want := strconv.Itoa(i+1) + " 0 obj\n"; !bytes.HasPrefix(b.Bytes()[offset:], []byte(want)) {
			t.Errorf("the object %d is not at %d", i+1, offset)
		}
	}
}

// BenchmarkEncode measures the writer with each compression.
func BenchmarkEncode(b *testing.B) {
	images := []*raster.Image{reftest.Noise(b, 1024, 1024, raster.SRGB)}
	for _, c := range []raster.Compression{raster.CompressionNone, raster.CompressionRLE, raster.CompressionLZW} {
		b.Run(c.String(), func(b *testing.B) {
			b.SetBytes(3 << 20)
			for b.Loop() {
				if err := format.Encode(&bytes.Buffer{}, images, "PDF", &format.EncodeOptions{Compression: c}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
