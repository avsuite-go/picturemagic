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
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	_ "github.com/avsuite-go/picturemagic/media/heic"
	. "github.com/avsuite-go/picturemagic/media/internal/heiftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// file returns a file with some items.
//
// Parameters:
//   - items: the items. The first one is the primary image.
func file(items ...Item) []byte { return File{Items: items}.Bytes() }

// transformations has some rotations, mirrors and apertures.
var transformations = map[string][][]byte{
	"rotate 90":           {Rotate(1)},
	"rotate 180":          {Rotate(2)},
	"rotate 270":          {Rotate(3)},
	"mirror 0":            {Mirror(0)},
	"mirror 1":            {Mirror(1)},
	"rotate and mirror":   {Rotate(1), Mirror(1)},
	"mirror and rotate":   {Mirror(1), Rotate(1)},
	"mirror 0 and rotate": {Mirror(0), Rotate(3)},
	"crop":                {Crop([8]int{20, 1, 11, 1, 0, 1, 0, 1})},
	"crop odd":            {Crop([8]int{21, 1, 12, 1, 3, 2, -5, 2})},
	"crop fraction":       {Crop([8]int{41, 2, 25, 2, 1, 3, -1, 3})},
	"crop and rotate":     {Crop([8]int{20, 1, 11, 1, 2, 1, 1, 1}), Rotate(1)},
	"rotate and crop":     {Rotate(1), Crop([8]int{11, 1, 20, 1, 0, 1, 0, 1})},
	"crop two times":      {Crop([8]int{20, 1, 15, 1, 0, 1, 0, 1}), Crop([8]int{8, 1, 6, 1, 1, 1, 0, 1})},
	"all":                 {Crop([8]int{20, 1, 11, 1, 2, 1, 1, 1}), Rotate(3), Mirror(0)},
}

// exif is a small block with metadata. Its orientation is not the one of the image.
const exif = "MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"

// stills returns files with images.
func stills() map[string][]byte {
	result := map[string][]byte{}
	for _, name := range []string{"av1-420", "av1-420-limited", "av1-420-wide", "av1-422", "av1-422-limited", "av1-444", "av1-gray",
		"av1-420-10", "av1-422-10", "av1-444-10", "av1-gray-10", "av1-420-12", "hevc-420", "hevc-420-limited", "hevc-422-10", "hevc-444",
		"hevc-gray", "hevc-420-12", "h264-420"} {
		result[name] = file(Picture(name))
		for _, c := range [][3]uint16{{1, 13, 1}, {9, 16, 9}, {12, 13, 5}, {2, 2, 2}, {1, 1, 8}, {1, 13, 0}, {1, 1, 12}, {5, 6, 4}, {1, 13, 7}} {
			for _, full := range []bool{false, true} {
				result[fmt.Sprint(name, " colors ", c, full)] = file(Picture(name, Colors(c[0], c[1], c[2], full)))
			}
		}
	}
	for name, list := range transformations {
		for _, picture := range []string{"av1-420", "av1-422", "av1-444-10", "hevc-420", "av1-gray"} {
			result[picture+" "+name] = file(Picture(picture, list...))
			result[picture+" alpha "+name] = file(Picture(picture, list...), Picture("av1-gray", append(list, AlphaName)...).With("auxl", 1).Hide())
		}
	}
	for _, picture := range []string{"av1-420", "av1-420-limited", "av1-444-10", "av1-gray", "av1-420-12", "hevc-420"} {
		for _, alpha := range []string{"av1-gray", "av1-gray-10", "av1-gray-small", "av1-420-limited"} {
			result[picture+" with "+alpha] = file(Picture(picture), Picture(alpha, AlphaName).With("auxl", 1).Hide())
		}
		result[picture+" premultiplied"] = file(Picture(picture).With("prem", 2), Picture("av1-gray", AlphaName).With("auxl", 1).Hide())
	}
	small, wide := Picture("av1-gray-small").Hide(), Picture("av1-420-wide").Hide()
	result["grid"] = file(Grid(2, 2, 68, 44, 2), wide, wide, wide, wide)
	result["grid crop"] = file(Grid(2, 2, 60, 40, 2, Rotate(1)), wide, wide, wide, wide)
	result["grid odd"] = file(Grid(2, 2, 60, 31, 2), wide, wide, wide, wide)
	result["grid too large"] = file(Grid(2, 1, 70, 22, 2), wide, wide)
	result["grid mixed"] = file(Grid(2, 1, 68, 22, 2), wide, Picture("av1-420").Hide())
	result["grid 444"] = file(Grid(1, 3, 33, 63, 2), Picture("av1-444").Hide(), Picture("av1-444").Hide(), Picture("av1-444").Hide())
	result["grid gray"] = file(Grid(3, 1, 51, 11, 2, Colors(1, 13, 6, true)), small, small, small)
	result["grid rotated parts"] = file(Grid(2, 1, 42, 33, 2), Picture("av1-444", Rotate(1)).Hide(), Picture("av1-444", Rotate(3)).Hide())
	result["grid alpha"] = file(Grid(2, 1, 68, 22, 3), Grid(2, 1, 34, 11, 5, AlphaName).With("auxl", 1).Hide(), wide, wide, small, small)
	result["grid hevc"] = file(Grid(1, 2, 50, 60, 2), Picture("hevc-420").Hide(), Picture("hevc-420").Hide())
	for name, background := range map[string][4]uint16{"clear": {}, "blue": {0x1234, 0x5678, 0xffff, 0xffff}, "half": {0, 0xffff, 0, 0x8000}} {
		result["overlay "+name] = file(Overlay(background, 80, 50, [][3]int{{2, 3, 4}, {3, 20, -5}, {4, 60, 40}, {2, -10, 30}}), wide,
			Picture("av1-444").Hide(), Picture("av1-420-limited").Hide())
	}
	result["overlay alpha"] = file(Overlay([4]uint16{0xffff, 0, 0, 0xffff}, 50, 40, [][3]int{{2, 3, 4}, {2, 15, 9}}), Picture("av1-420").Hide(),
		Picture("av1-gray", AlphaName).With("auxl", 2).Hide())
	result["overlay 10 bits"] = file(Overlay([4]uint16{0xffff, 0, 0, 0xffff}, 50, 40, [][3]int{{2, 3, 4}}), Picture("av1-420-10").Hide())
	result["overlay outside"] = file(Overlay([4]uint16{0xffff, 0, 0, 0xffff}, 50, 40, [][3]int{{2, 100, 4}, {2, -34, 0}}), wide)
	identity := Item{Kind: "iden", Properties: [][]byte{Size(22, 34), Rotate(1)}, Links: []Link{{Kind: "dimg", To: []int{2}}}}
	result["identity"] = file(identity, wide)
	result["several"] = File{Primary: 2, Items: []Item{Picture("av1-420"), Picture("av1-444-10"), small, Picture("av1-gray")}}.Bytes()
	result["depth"] = file(Picture("av1-420"), Picture("av1-gray-small", DepthName).With("auxl", 1).Hide())
	result["light"] = file(Picture("av1-420", Box("clli", uint16(1000), uint16(400)), Colors(9, 16, 9, true)))
	result["profile"] = file(Picture("av1-420", Box("colr", "prof", strings.Repeat("profile ", 20)), Colors(1, 13, 1, true)))
	result["metadata"] = file(Picture("av1-420", Rotate(3)), Metadata("Exif", Join(0, exif), 1), Metadata("mime", []byte("<x:xmpmeta/>"), 1))
	result["metadata offset"] = file(Picture("av1-420"), Metadata("Exif", Join(6, "Exif\x00\x00", exif), 1))
	return result
}

// frames returns the frames of an image sequence.
//
// Parameters:
//   - name: the name of a file in testdata.
//   - handler: the purpose of the track.
//   - boxes: more boxes in the description of the frames.
func frames(name, handler string, boxes ...byte) Track {
	c := Load(name)
	t := Track{Coded: c, Handler: handler, Scale: 30, Boxes: boxes}
	for i := range c.Frames {
		t.Duration = append(t.Duration, 1+i%3)
	}
	return t
}

// sequences returns files with image sequences.
func sequences() map[string][]byte {
	brands := []string{"avis", "avis", "msf1", "mif1", "avif"}
	alpha := frames("av1-frames-gray", "auxv", Box("auxi", 0, "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha\x00")...)
	alpha.Master = 1
	return map[string][]byte{
		"frames":         File{Brands: brands, Tracks: []Track{frames("av1-frames", "pict")}}.Bytes(),
		"frames gray":    File{Brands: brands, Tracks: []Track{frames("av1-frames-gray", "pict")}}.Bytes(),
		"frames alpha":   File{Brands: brands, Tracks: []Track{frames("av1-frames", "pict"), alpha}}.Bytes(),
		"frames colors":  File{Brands: brands, Tracks: []Track{frames("av1-frames", "pict", Colors(9, 16, 9, false)...)}}.Bytes(),
		"frames profile": File{Brands: brands, Tracks: []Track{frames("av1-frames", "pict", Box("colr", "prof", "some profile")...)}}.Bytes(),
		"frames hevc":    File{Brands: []string{"hevc", "msf1", "heic"}, Tracks: []Track{frames("hevc-frames", "pict")}}.Bytes(),
		"frames h264":    File{Brands: []string{"avcs", "msf1", "mif1"}, Tracks: []Track{frames("h264-frames", "pict")}}.Bytes(),
		"frames and image": File{Brands: []string{"msf1", "msf1", "mif1"}, Items: []Item{Picture("hevc-420")},
			Tracks: []Track{frames("hevc-frames", "pict")}}.Bytes(),
		"image and frames": File{Items: []Item{Picture("av1-420")}, Tracks: []Track{frames("av1-frames", "pict")}}.Bytes(),
		"image and video": File{Brands: []string{"msf1", "msf1", "mif1"}, Items: []Item{Picture("av1-420")},
			Tracks: []Track{frames("av1-frames", "vide")}}.Bytes(),
	}
}

// compare reads a file with the port and with the C program. The two must give the same images or both an error.
//
// Parameters:
//   - data: the file.
//   - settings: the names and the values of special settings.
func compare(t *testing.T, magick reftest.Program, data []byte, settings ...string) {
	t.Helper()
	var o format.DecodeOptions
	var args []string
	for i := 0; i+1 < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
		args = append(args, "-define", settings[i]+"="+settings[i+1])
	}
	images, err := format.Decode(data, "HEIC", &o)
	if err != nil {
		if output, other := magick.Try(data, append(args, "HEIC:-", "INFO:-")...); other == nil {
			t.Errorf("%v, but the C program reads it: %s", err, output)
		}
		return
	}
	if output, other := magick.Try(data, append(args, "HEIC:-", "INFO:-")...); other != nil {
		t.Fatalf("the C program cannot read it: %v %s", other, output)
	}
	reftest.Same(t, images, magick.Read(t, data, "HEIC", args...), 0)
	if len(settings) == 0 {
		magick.SameMetadata(t, images[0], data, "HEIC")
	}
}

// TestDecodeReference compares the images with the C program.
func TestDecodeReference(t *testing.T) {
	magick := reftest.Find(t)
	for _, list := range []map[string][]byte{stills(), sequences()} {
		for name, data := range list {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				compare(t, magick, data)
			})
		}
	}
}

// TestSettingsReference compares the images with the C program for each special setting.
func TestSettingsReference(t *testing.T) {
	magick := reftest.Find(t)
	files := stills()
	run := func(name string, data []byte, settings ...string) {
		t.Run(name+" "+settings[0], func(t *testing.T) {
			t.Parallel()
			compare(t, magick, data, settings...)
		})
	}
	for name, data := range files {
		if strings.Contains(name, "42") && !strings.Contains(name, "colors") {
			run(name, data, "heic:chroma-upsampling", "bilinear")
		}
	}
	for name := range transformations {
		run(name, files["av1-420 "+name], "heic:preserve-orientation", "true")
	}
	run("metadata", files["metadata"], "heic:preserve-orientation", "true")
	run("depth", files["depth"], "heic:depth-image", "true")
	run("several", files["several"], "heic:primary-image", "true")
	run("frames and image", sequences()["frames and image"], "heic:primary-image", "true")
}

// TestFormats tests that the program finds the formats from the start of a file.
func TestFormats(t *testing.T) {
	for _, name := range []string{"HEIC", "HEIF", "AVIF", "AVCI"} {
		if f := format.Find(name); f == nil || f.Decode == nil {
			t.Errorf("there is no reader for %s", name)
		}
	}
	images, err := format.Decode(file(Picture("av1-420")), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if m := images[0]; m.Width() != 33 || m.Height() != 21 || m.Depth != 8 {
		t.Errorf("the image has %d×%d pixels with %d bits", m.Width(), m.Height(), m.Depth)
	}
}

// TestLimits tests that the limits prevent large images before the decoder starts.
func TestLimits(t *testing.T) {
	for name, data := range map[string][]byte{"item": stills()["av1-420"], "grid": stills()["grid"], "frames": sequences()["frames"]} {
		for _, l := range []format.Limits{{Width: 32}, {Height: 20}, {Memory: 1 << 12}} {
			if _, err := format.Decode(data, "HEIC", &format.DecodeOptions{Limits: &l}); !errors.Is(err, format.ErrLimit) {
				t.Errorf("%s: the error for the limits %v is %v", name, l, err)
			}
		}
	}
}

// damage returns a copy of a file with one different byte, or a shorter copy.
//
// Parameters:
//   - data: the file.
//   - step: the number of the change.
func damage(data []byte, step int) []byte {
	if position := step * 7 % len(data); step%4 == 0 {
		return data[:position]
	} else {
		result := append([]byte(nil), data...)
		result[position] ^= byte(1 << (step % 8))
		return result
	}
}

// TestDamaged reads damaged files. The reader must stop with a usual error or give usable images.
func TestDamaged(t *testing.T) {
	list := stills()
	for _, name := range []string{"av1-420", "hevc-420", "grid alpha", "overlay alpha", "metadata", "frames alpha"} {
		data := list[name]
		if data == nil {
			data = sequences()[name]
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for step := range min(len(data), 1500) {
				check(t, damage(data, step))
			}
		})
	}
}

// check reads a file that can have damage, and tests the result.
//
// Parameters:
//   - data: the file.
func check(t *testing.T, data []byte) {
	t.Helper()
	images, err := format.Find("HEIC").Read(data, &format.DecodeOptions{Limits: &format.Limits{Width: 4096, Height: 4096, Memory: 1 << 22}})
	if err != nil {
		if !errors.Is(err, format.ErrCorrupt) && !errors.Is(err, format.ErrLimit) && !errors.Is(err, format.ErrUnsupported) && !errors.Is(err, raster.ErrSize) {
			t.Errorf("the error is %v", err)
		}
		return
	}
	for _, m := range images {
		if m.Width() < 1 || m.Height() < 1 {
			t.Errorf("an image has %d×%d pixels", m.Width(), m.Height())
		}
	}
}

// FuzzDecode reads files with changes from the fuzzer.
func FuzzDecode(f *testing.F) {
	list := stills()
	for _, name := range []string{"av1-420", "hevc-420", "h264-420", "grid alpha", "overlay alpha", "identity", "metadata", "light", "av1-420 all"} {
		f.Add(list[name])
	}
	for _, data := range sequences() {
		f.Add(data)
	}
	f.Fuzz(check)
}

// BenchmarkDecode reads an image with 2048×1024 pixels that is made from 8 tiles. This is the usual structure of a photograph.
func BenchmarkDecode(b *testing.B) {
	for _, name := range []string{"av1", "hevc"} {
		tile := Picture("large-" + name).Hide()
		data := file(Grid(4, 2, 2048, 1024, 2), tile, tile, tile, tile, tile, tile, tile, tile)
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := format.Decode(data, "HEIC", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
