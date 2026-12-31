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

// Package pagetest has the images and the comparisons for the tests of the PostScript and PDF writers.
package pagetest

import (
	"bytes"
	"compress/zlib"
	"io"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// Compressions has the methods whose results have the same bytes as those of the C program. The method Zip is not one of them, because
// two correct programs can compress in different ways.
var Compressions = []raster.Compression{
	raster.CompressionUnknown, raster.CompressionNone, raster.CompressionRLE, raster.CompressionLZW, raster.CompressionJPEG,
	raster.CompressionJPEG2000, raster.CompressionGroup4, raster.CompressionFax,
}

// Case is a document for a test.
type Case struct {
	Images      []*raster.Image
	Settings    []string // Pairs of a name and a value.
	Compression raster.Compression
}

// Options returns the settings for the writer.
//
// Parameters:
//   - more: more pairs of a name and a value.
func (c Case) Options(more ...string) format.EncodeOptions {
	o := format.EncodeOptions{Compression: c.Compression}
	pairs := append(more, c.Settings...)
	for i := 0; i < len(pairs); i += 2 {
		o.Defines.Set(pairs[i], pairs[i+1])
	}
	return o
}

// Compare compares the bytes of the document with those of the C program.
//
// Parameters:
//   - p: the C program.
//   - to: the name of the format.
//   - more: more pairs of a name and a value for the settings.
func (c Case) Compare(t testing.TB, p reftest.Program, to string, more ...string) {
	t.Helper()
	filetest.SameWriter(t, p, File(t, c.Images...), "MIFF", to, c.Options(more...))
}

// CompareZip compares the data that the method Zip compressed.
//
// Parameters:
//   - p: the C program.
//   - to: the name of the format.
func (c Case) CompareZip(t testing.TB, p reftest.Program, to string) {
	t.Helper()
	file := File(t, c.Images...)
	images, err := format.Decode(file, "MIFF", nil)
	if err != nil {
		t.Fatal(err)
	}
	var document bytes.Buffer
	if err := format.Encode(&document, images, to, &format.EncodeOptions{Compression: raster.CompressionZip}); err != nil {
		t.Fatal(err)
	}
	got, want := contents(document.Bytes()), contents(p.Run(t, file, "MIFF:-", "-compress", "Zip", to+":-"))
	if len(got) == 0 || len(got) != len(want) {
		t.Fatalf("the document has %d parts, but the C program has %d", len(got), len(want))
	}
	for i := range got {
		if !bytes.Equal(got[i], want[i]) {
			t.Errorf("the part %d is different", i)
		}
	}
}

// contents returns the data of all complete ZIP streams in a file.
func contents(file []byte) (list [][]byte) {
	for i := range file {
		z, err := zlib.NewReader(bytes.NewReader(file[i:]))
		if err != nil {
			continue
		}
		if data, err := io.ReadAll(z); err == nil {
			list = append(list, data)
		}
	}
	return list
}

// File writes images to a MIFF file.
func File(t testing.TB, images ...*raster.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := format.Encode(&b, images, "MIFF", nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Palette returns an image with a palette.
//
// Parameters:
//   - m: the image.
//   - count: the largest number of colors.
func Palette(t testing.TB, m *raster.Image, count int) *raster.Image {
	t.Helper()
	m, err := colors.Reduce(m, colors.ReduceOptions{Colors: count})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Bilevel returns a black and white image.
func Bilevel(t testing.TB, width, height int) *raster.Image {
	t.Helper()
	m, err := colors.SetType(reftest.Noise(t, width, height, raster.GRAY), raster.Bilevel, colors.Riemersma)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Profiled returns an image with a color profile. Only the start of the profile is important.
//
// Parameters:
//   - m: the image.
//   - space: the name of the color space, with four letters.
func Profiled(m *raster.Image, space string) *raster.Image {
	m.SetProfile("icc", append(append(make([]byte, 16), space...), "a profile that is not complete"...))
	return m
}

// Kinds returns an image for each type.
func Kinds(t testing.TB) map[string]*raster.Image {
	t.Helper()
	kinds := reftest.Kinds(t, 23, 17)
	kinds["palette"] = Palette(t, reftest.Noise(t, 23, 17, raster.SRGB), 20)
	kinds["bilevel"] = Bilevel(t, 23, 17)
	kinds["ink"] = reftest.Noise(t, 23, 17, raster.CMYK)
	// The noise has colors that are possible in sRGB. For other colors, ImageMagick writes JPEG 2000 samples that are too large.
	lab, err := colors.Convert(kinds["palette"], raster.Lab, colors.Options{})
	if err != nil {
		t.Fatal(err)
	}
	kinds["lab"] = lab
	return kinds
}

// Cases returns documents with different pages, labels, profiles and settings.
func Cases(t testing.TB) map[string]Case {
	t.Helper()
	noise := func(width, height int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
		return reftest.Noise(t, width, height, space, more...)
	}
	label := noise(30, 20, raster.SRGB)
	label.Properties.Set("label", "The (first) line\\\nand Größe\r\n")
	metric := noise(300, 200, raster.GRAY)
	metric.Resolution = raster.Resolution{X: 37.3, Y: 41.77, Unit: raster.PixelsPerCentimeter}
	paged := noise(40, 30, raster.SRGB)
	paged.Page = raster.Page{Width: 100, Height: 90, X: 7, Y: -9}
	direct, err := Bilevel(t, 30, 20).NewSpace(raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	for i := range direct.Pix {
		direct.Pix[i] = Bilevel(t, 30, 20).Pix[i/3]
	}
	resources := noise(9, 9, raster.SRGB)
	resources.SetProfile("8bim", reftest.Resource(1005, "", make([]byte, 40)))
	long := noise(9, 9, raster.SRGB)
	long.Properties.Set("label", strings.Repeat("ö\x01(", 300))
	runs := noise(700, 5, raster.SRGB)
	for i := range runs.Pix[:3*(4*700+350)] {
		runs.Pix[i] = float32(i % 3 * (1 + i/2000%2) * 10000)
	}
	hidden := noise(300, 6, raster.SRGB, raster.Alpha)
	for i := range hidden.Pix { // There are runs, and some of them are fully transparent.
		switch pixel := i / 4; {
		case i%4 != 3:
			hidden.Pix[i] = float32(pixel / 7 % 3 * 20000)
		default:
			hidden.Pix[i] = float32(pixel / 5 % 2 * raster.Max)
		}
	}
	return map[string]Case{
		"pages": {Images: []*raster.Image{noise(5, 6, raster.SRGB), Profiled(noise(9, 9, raster.SRGB), "RGB "),
			Palette(t, noise(20, 20, raster.SRGB), 9), noise(9, 2, raster.GRAY, raster.Alpha), noise(1, 1, raster.SRGB)}},
		"ink":                   {Images: []*raster.Image{noise(9, 8, raster.CMYK)}},
		"ink profile":           {Images: []*raster.Image{Profiled(noise(9, 8, raster.CMYK), "CMYK")}},
		"ink jpeg":              {Images: []*raster.Image{noise(9, 8, raster.CMYK)}, Compression: raster.CompressionJPEG},
		"other profile":         {Images: []*raster.Image{Profiled(noise(9, 8, raster.SRGB), "GRAY")}},
		"gray profile":          {Images: []*raster.Image{Profiled(noise(9, 8, raster.GRAY), "GRAY")}},
		"color profile":         {Images: []*raster.Image{Profiled(noise(9, 8, raster.GRAY), "RGB ")}},
		"palette profile":       {Images: []*raster.Image{Profiled(Palette(t, noise(20, 20, raster.SRGB), 9), "RGB ")}},
		"large palette":         {Images: []*raster.Image{Palette(t, noise(30, 30, raster.SRGB), 300)}},
		"lab":                   {Images: []*raster.Image{noise(9, 8, raster.Lab)}},
		"linear":                {Images: []*raster.Image{noise(9, 8, raster.RGB)}},
		"label":                 {Images: []*raster.Image{label}},
		"label size":            {Images: []*raster.Image{label}, Settings: []string{"pointsize", "17.3"}},
		"metric":                {Images: []*raster.Image{metric}},
		"density":               {Images: []*raster.Image{metric}, Settings: []string{"density", "71.3x19"}},
		"page of image":         {Images: []*raster.Image{paged}},
		"gravity":               {Images: []*raster.Image{paged}, Settings: []string{"gravity", "south"}},
		"page":                  {Images: []*raster.Image{paged}, Settings: []string{"page", "a4+10+20"}},
		"small page":            {Images: []*raster.Image{metric}, Settings: []string{"page", "50x60"}},
		"gravity on page":       {Images: []*raster.Image{metric}, Settings: []string{"page", "letter", "gravity", "center"}},
		"offset":                {Images: []*raster.Image{metric}, Settings: []string{"page", "letter+7-8", "gravity", "southeast"}},
		"black, white in color": {Images: []*raster.Image{direct}, Compression: raster.CompressionGroup4},
		"black, white palette":  {Images: []*raster.Image{Palette(t, direct, 2)}, Compression: raster.CompressionGroup4},
		"small palette":         {Images: []*raster.Image{Palette(t, direct, 2)}},
		"photoshop profile":     {Images: []*raster.Image{resources}},
		"long label":            {Images: []*raster.Image{long}},
		"color type":            {Images: []*raster.Image{noise(20, 20, raster.GRAY)}, Settings: []string{"type", "TrueColor"}},
		"runs":                  {Images: []*raster.Image{runs}, Compression: raster.CompressionRLE},
		"runs of palette":       {Images: []*raster.Image{Palette(t, runs, 3)}, Compression: raster.CompressionRLE},
		"runs with alpha":       {Images: []*raster.Image{hidden}, Compression: raster.CompressionRLE},
		"hidden pixels":         {Images: []*raster.Image{hidden}, Compression: raster.CompressionLZW},
		"many bytes":            {Images: []*raster.Image{noise(150, 100, raster.SRGB)}, Compression: raster.CompressionLZW},
		"sizes":                 {Images: []*raster.Image{noise(40, 30, raster.SRGB), noise(80, 10, raster.SRGB), noise(10, 90, raster.GRAY)}},
	}
}
