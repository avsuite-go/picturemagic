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

package png

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pnm" // The tests read the images of the C program as PAM.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// apngFrame describes a frame for the tests of the reader.
type apngFrame struct {
	width, height, x, y int
	dispose, blend      byte
	delay, ticks        uint16
}

// animated returns an APNG file with random pixels of 12×10 pixels. It plays 3 times.
//
// Parameters:
//   - colorType: the type of the colors. The samples have 8 bits.
//   - included: the image from the chunks IDAT is the first frame.
//   - list: the frames.
func animated(colorType uint8, included bool, list ...apngFrame) []byte {
	h := header{12, 10, 8, colorType, false, false}
	limit := 0
	chunks := [][]byte{piece("IHDR", headerData(h)...), piece("acTL", big(uint32(len(list)), 3)...)}
	if colorType == typePalette {
		limit = 200
		chunks = append(chunks, colorsFor(8), piece("tRNS", 0, 100, 200))
	}
	pixels := piece("IDAT", deflate(noise(h, limit))...)
	if !included {
		chunks = append(chunks, pixels)
	}
	number := uint32(0)
	for i, f := range list {
		data := big(number, uint32(f.width), uint32(f.height), uint32(f.x), uint32(f.y))
		chunks = append(chunks, piece("fcTL", slices.Concat(data, put16(f.delay, f.ticks), []byte{f.dispose, f.blend})...))
		number++
		if i == 0 && included {
			chunks = append(chunks, pixels)
			continue
		}
		h.width, h.height = f.width, f.height
		compressed := deflate(noise(h, limit))
		for _, part := range [][]byte{compressed[:3], compressed[3:]} {
			chunks = append(chunks, piece("fdAT", append(big(number), part...)...))
			number++
		}
	}
	return assemble(append(chunks, piece("IEND"))...)
}

// apngFile is an APNG file.
type apngFile struct {
	testFile
	opaque bool // The type of the pixels has no alpha.
}

// apngFiles returns files with all methods to combine the frames.
func apngFiles() (list []apngFile) {
	full := apngFrame{width: 12, height: 10, delay: 1, ticks: 10}
	for _, colorType := range []uint8{typeGray, typeRGB, typePalette, typeGrayAlpha, typeRGBA} {
		for method := range byte(6) {
			start := full
			start.dispose = method / 2
			part := apngFrame{5, 6, 2, 3, method / 2, method % 2, 1, 10}
			small := apngFrame{4, 4, 5, 1, 0, method % 2, 1, 10}
			for _, included := range []bool{true, false} {
				name := fmt.Sprintf("type %d dispose %d blend %d included %t", colorType, method/2, method%2, included)
				data := animated(colorType, included, start, part, small, part, small)
				list = append(list, apngFile{testFile{name, data}, colorType == typeGray || colorType == typeRGB})
			}
		}
	}
	return list
}

// overlayFrame is a simple version of the rules in the PNG specification. It returns the image that a user sees.
//
// Parameters:
//   - canvas: the pixels before the frame, with red, green, blue and alpha from 0 to 1. The function changes them.
//   - m: the pixels of the frame.
//   - f: the frame.
func overlayFrame(canvas [][4]float64, m [][4]float64, f apngFrame) {
	for i, p := range m {
		q := &canvas[(f.y+i/f.width)*12+f.x+i%f.width]
		if f.blend == 0 || p[alpha] == 1 {
			*q = p
			continue
		}
		result := p[alpha] + q[alpha]*(1-p[alpha])
		for c := red; c <= blue && result > 0; c++ {
			q[c] = (p[c]*p[alpha] + q[c]*q[alpha]*(1-p[alpha])) / result
		}
		q[alpha] = result
	}
}

// colorsOf returns the pixels of an image with values from 0 to 1.
func colorsOf(m *raster.Image) (list [][4]float64) {
	for y := range m.Height() {
		for x := range m.Width() {
			c := m.ColorAt(x, y)
			if m.Space.IsGray() {
				c.Green, c.Blue = c.Red, c.Red
			}
			list = append(list, [4]float64{float64(c.Red) / raster.Max, float64(c.Green) / raster.Max, float64(c.Blue) / raster.Max, float64(c.Alpha) / raster.Max})
		}
	}
	return list
}

// sameFrame compares two images. The colors of transparent pixels are not important.
func sameFrame(t *testing.T, name string, got, want [][4]float64, tolerance float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d pixels, not %d", name, len(got), len(want))
	}
	for i := range got {
		for c := range got[i] {
			// The colors of nearly transparent pixels are not exact.
			if difference := math.Abs(got[i][c] - want[i][c]); difference > tolerance && (c == alpha || difference*want[i][alpha] > tolerance) {
				t.Fatalf("%s: the pixel %d is %v, not %v", name, i, got[i], want[i])
			}
		}
	}
}

// TestDecodeFrames compares the reader with the rules of the specification.
func TestDecodeFrames(t *testing.T) {
	full := apngFrame{width: 12, height: 10}
	for _, colorType := range []uint8{typeGray, typeRGB, typePalette, typeGrayAlpha, typeRGBA} {
		for method := range byte(6) {
			part, small := apngFrame{5, 6, 2, 3, method / 2, method % 2, 1, 10}, apngFrame{4, 4, 5, 1, 0, method % 2, 1, 10}
			full.dispose = method / 2
			frames := []apngFrame{full, part, small, part, small}
			images, err := format.Decode(animated(colorType, true, frames...), "", nil)
			if err != nil || len(images) != 1 {
				t.Fatal("the format PNG must have only one image", err)
			}
			if images, err = format.Find("APNG").Read(animated(colorType, true, frames...), nil); err != nil || len(images) != len(frames) {
				t.Fatalf("%d images: %v", len(images), err)
			}
			canvas := make([][4]float64, 12*10)
			for i, f := range frames {
				h := header{f.width, f.height, 8, colorType, false, false}
				var chunks [][]byte
				if colorType == typePalette {
					chunks = [][]byte{colorsFor(8), piece("tRNS", 0, 100, 200)}
				}
				single := decodeAll(t, simple(h, chunks...))[0]
				before := slices.Clone(canvas)
				overlayFrame(canvas, colorsOf(single), f)
				sameFrame(t, fmt.Sprintf("type %d method %d frame %d", colorType, method, i), colorsOf(images[i]), canvas, 1e-5)
				switch {
				case f.dispose == 1 || f.dispose == 2 && i == 0:
					clearing := f
					clearing.blend = 0
					overlayFrame(canvas, make([][4]float64, f.width*f.height), clearing)
				case f.dispose == 2:
					canvas = before
				}
			}
		}
	}
}

// findFFmpeg stops the test if the C program cannot use FFmpeg, which it needs for APNG.
func findFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ImageMagick needs the program ffmpeg for APNG")
	}
}

// referenceFrames reads an APNG file with the C program, which uses FFmpeg. The result has 8 bits for each sample.
func referenceFrames(t *testing.T, magick reftest.Program, file []byte) (list [][][4]float64) {
	// Without this define, the C program repeats images to get the same time for each of them.
	pam := magick.Run(t, file, "-define", "video:vsync=passthrough", "apng:-", "-depth", "8", "pam:-")
	images, err := format.Decode(pam, "PAM", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range images {
		list = append(list, colorsOf(m))
	}
	return list
}

// TestFramesReference compares the reader with the C program.
func TestFramesReference(t *testing.T) {
	findFFmpeg(t)
	magick := reftest.Find(t)
	for _, f := range apngFiles() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			want := referenceFrames(t, magick, f.data)
			images, err := format.Find("APNG").Read(f.data, nil)
			if err != nil || len(images) != len(want) {
				t.Fatalf("%d images, not %d: %v", len(images), len(want), err)
			}
			for i, m := range images {
				got := colorsOf(m)
				for j := range got {
					if got[j][alpha] == 0 && f.opaque { // FFmpeg cannot make such an image transparent, and uses black.
						got[j] = [4]float64{alpha: 1}
					}
				}
				sameFrame(t, fmt.Sprint(i), got, want[i], 3.0/255)
			}
		})
	}
}

// writtenFrames has lists of complete images.
var writtenFrames = map[string][]part{
	"color":         {{width: 9, height: 8}, {width: 9, height: 8, gray: true}, {width: 9, height: 8}},
	"alpha":         {{width: 9, height: 8, alpha: true}, {width: 9, height: 8}, {width: 9, height: 8, gray: true, alpha: true}},
	"gray":          {{width: 9, height: 8, gray: true}, {width: 9, height: 8, gray: true}},
	"gray and one":  {{width: 9, height: 8, gray: true}, {width: 9, height: 8, alpha: true}},
	"delay and end": {{width: 9, height: 8, animation: raster.Animation{Delay: 7, Iterations: 4}}, {width: 9, height: 8, animation: raster.Animation{Delay: 50, Iterations: 4}}},
}

// TestEncodeFrames reads the files of the port with the port and with the C program.
func TestEncodeFrames(t *testing.T) {
	_, noFFmpeg := exec.LookPath("ffmpeg")
	for name, parts := range writtenFrames {
		for _, depth := range []int{8, 16} {
			t.Run(fmt.Sprint(name, depth), func(t *testing.T) {
				t.Parallel()
				images := make([]*raster.Image, len(parts))
				for i, p := range parts {
					m := p.image(t)
					if depth == 16 {
						m = reftest.Noise(t, p.width, p.height, m.Space, m.Channels()[len(m.Space.Channels()):]...)
						m.Map(0, func(v float32) float32 { return float32(math.Round(float64(v))) })
						m.Depth, m.Animation = 16, p.animation
						m.Animation.Ticks = 100
					}
					if i > 0 && depth == 8 { // Change only an area.
						if first, err := images[0].Direct(m.Has(raster.Alpha), m.Has(raster.Green)); err != nil {
							t.Fatal(err)
						} else if len(first.Channels()) == len(m.Channels()) {
							copy(m.Pix[:len(m.Pix)/2], first.Pix)
						}
					}
					images[i] = m
				}
				for _, o := range []format.EncodeOptions{{}, {Interlace: raster.InterlacePNG, Quality: 95}} {
					var b bytes.Buffer
					if err := format.Encode(&b, images, "APNG", &o); err != nil {
						t.Fatal(err)
					}
					got, err := format.Find("APNG").Read(b.Bytes(), nil)
					if err != nil || len(got) != len(images) {
						t.Fatalf("%d images: %v", len(got), err)
					}
					for i, m := range got {
						sameFrame(t, fmt.Sprint(i), colorsOf(m), colorsOf(images[i]), 0)
						want := images[i].Animation
						if want.Delay == 0 {
							want.Delay = 4 // This is the usual delay.
						}
						if m.Animation.Delay != want.Delay || m.Animation.Ticks != 100 || m.Animation.Iterations != want.Iterations {
							t.Errorf("the animation is %+v, not %+v", m.Animation, want)
						}
					}
					if noFFmpeg != nil {
						continue
					}
					for i, want := range referenceFrames(t, reftest.Find(t), b.Bytes()) {
						sameFrame(t, fmt.Sprint(i), colorsOf(images[i]), want, 2.0/255)
					}
				}
			})
		}
	}
}

// TestLayers makes sure that the writer combines images that are only a part of the animation.
func TestLayers(t *testing.T) {
	page := raster.Page{Width: 9, Height: 8, X: 2, Y: 3}
	images := []*raster.Image{
		part{width: 9, height: 8}.image(t),
		part{width: 4, height: 3, page: page, animation: raster.Animation{Dispose: raster.DisposeBackground}}.image(t),
		part{width: 4, height: 3, page: raster.Page{Width: 9, Height: 8, X: 5, Y: 5}, alpha: true}.image(t),
	}
	var b bytes.Buffer
	if err := format.Encode(&b, images, "APNG", nil); err != nil {
		t.Fatal(err)
	}
	got, err := format.Find("APNG").Read(b.Bytes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	first, second, third := images[0].ColorAt(0, 0), images[1].ColorAt(0, 0), got[2].ColorAt(2, 3).Alpha
	if got[1].ColorAt(0, 0) != first || got[1].ColorAt(2, 3) != second || third != 0 {
		t.Error("the images are not combined correctly")
	}
	if text := string(b.Bytes()); bytes.Count([]byte(text), []byte("fcTL")) != 3 {
		t.Error("the file does not have three frames")
	}
}

// TestSingleFrame makes sure that one image gives a usual PNG file, and that the reader accepts it.
func TestSingleFrame(t *testing.T) {
	images := []*raster.Image{part{width: 9, height: 8}.image(t)}
	var one, usual bytes.Buffer
	if err := errors.Join(format.Encode(&one, images, "APNG", nil), format.Encode(&usual, images, "PNG", nil)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(one.Bytes(), usual.Bytes()) {
		t.Error("the files are not equal")
	}
	if got, err := format.Find("APNG").Read(one.Bytes(), nil); err != nil || len(got) != 1 {
		t.Errorf("%d images: %v", len(got), err)
	}
}

// TestDelays makes sure that a file has the nearest possible delay.
func TestDelays(t *testing.T) {
	for _, a := range []raster.Animation{{Delay: 0, Ticks: 100}, {Delay: 7, Ticks: 100}, {Delay: 150, Ticks: 100}, {Delay: 1, Ticks: 24},
		{Delay: 5, Ticks: 1}, {Delay: 1 << 20, Ticks: 100}, {Delay: 100000, Ticks: 99999}, {Delay: 1, Ticks: 1 << 20}} {
		data := delayData(&a)
		var got raster.Animation
		setDelay(&got, int(data[0])<<8|int(data[1]), int(data[2])<<8|int(data[3]))
		seconds, want := float64(got.Delay)/float64(got.Ticks), float64(a.Delay)/float64(a.Ticks)
		if math.Abs(seconds-want) > 1e-5*max(want, 1) {
			t.Errorf("%+v is %+v", a, got)
		}
	}
	for _, a := range []raster.Animation{{Delay: 1 << 30, Ticks: 1}, {Delay: 1 << 30}} {
		if data := delayData(&a); !slices.Equal(data, put16(math.MaxUint16, 1)) {
			t.Errorf("%+v is %v", a, data)
		}
	}
	if data := delayData(&raster.Animation{Delay: -3, Ticks: 100}); !slices.Equal(data, put16(0, 1)) {
		t.Errorf("a negative delay is %v", data)
	}
}

// TestDamagedFrames makes sure that the reader gives the correct error for damaged files.
func TestDamagedFrames(t *testing.T) {
	full := apngFrame{width: 12, height: 10}
	file := func(list ...apngFrame) []byte { return animated(typeRGB, true, append([]apngFrame{full}, list...)...) }
	replace := func(old, value string) []byte { return bytes.Replace(file(full), []byte(old), []byte(value), 1) }
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"outside":        {file(apngFrame{width: 12, height: 10, x: 1}), format.ErrCorrupt},
		"large position": {file(apngFrame{width: 1, height: 1, x: math.MaxUint32}), format.ErrCorrupt},
		"empty":          {file(apngFrame{width: 0, height: 10}), format.ErrCorrupt},
		"dispose":        {file(apngFrame{width: 1, height: 1, dispose: 3}), format.ErrCorrupt},
		"blend":          {file(apngFrame{width: 1, height: 1, blend: 2}), format.ErrCorrupt},
		"first frame":    {animated(typeRGB, true, apngFrame{width: 4, height: 4}), format.ErrCorrupt},
		"checksum":       {replace("fcTL", "fdAT"), format.ErrCorrupt},
		"signature":      {[]byte("PNG"), format.ErrCorrupt},
		"no pixels": {assemble(piece("IHDR", headerData(header{12, 10, 8, typeGray, false, false})...), piece("acTL", big(1, 0)...),
			piece("IDAT", deflate(make([]byte, 130))...), piece("fcTL", append(big(0, 12, 10, 0, 0), 0, 0, 0, 0, 0, 0)...), piece("IEND")), format.ErrCorrupt},
		"wrong order": {assemble(piece("IHDR", headerData(header{12, 10, 8, typeGray, false, false})...), piece("acTL", big(1, 0)...),
			piece("fcTL", append(big(4, 12, 10, 0, 0), 0, 0, 0, 0, 0, 0)...), piece("IDAT", deflate(make([]byte, 130))...), piece("IEND")), format.ErrCorrupt},
	} {
		if _, err := format.Find("APNG").Read(test.data, nil); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	o := &format.DecodeOptions{Limits: &format.Limits{Memory: 12 * 10 * 4 * 4 * 3}}
	if _, err := format.Find("APNG").Read(file(full, full, full), o); !errors.Is(err, format.ErrLimit) {
		t.Errorf("many images: the error is %v", err)
	}
	var options format.EncodeOptions
	options.Defines.Set("png:preserve-colormap", "1")
	if err := format.Encode(io.Discard, []*raster.Image{part{width: 2, height: 2}.image(t)}, "APNG", &options); !errors.Is(err, format.ErrUnsupported) {
		t.Errorf("the error is %v", err)
	}
}

// FuzzFrames makes sure that the reader accepts all files without a panic, and that the port can write the images that it reads.
func FuzzFrames(f *testing.F) {
	for _, file := range apngFiles() {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}}
		o.Defines.Set("png:ignore-crc", "true")
		images, err := format.Find("APNG").Read(data, o)
		if err != nil {
			return
		}
		var b bytes.Buffer
		if err := format.Encode(&b, images, "APNG", nil); err != nil {
			t.Fatal(err)
		}
		if again, err := format.Find("APNG").Read(b.Bytes(), nil); err != nil || len(again) != len(images) {
			t.Fatal(len(again), len(images), err)
		}
	})
}

// BenchmarkFrames measures eight images of 960×540 pixels. In the case "part", only a small area changes.
func BenchmarkFrames(b *testing.B) {
	for _, name := range []string{"full", "part"} {
		var images []*raster.Image
		for i := range 8 {
			m := scene(b, 960, 540, 2)
			if name == "full" { // Move the image, thus all pixels change.
				m.Pix = append(m.Pix[37*3*i:len(m.Pix):len(m.Pix)], m.Pix[:37*3*i]...)
			}
			for y := range 100 {
				clear(m.Row(100 + 20*i + y)[900:1200])
			}
			images = append(images, m)
		}
		var file bytes.Buffer
		if err := format.Encode(&file, images, "APNG", nil); err != nil {
			b.Fatal(err)
		}
		b.Run("read "+name, func(b *testing.B) {
			for b.Loop() {
				if _, err := format.Find("APNG").Read(file.Bytes(), nil); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("write "+name, func(b *testing.B) {
			for b.Loop() {
				if err := format.Encode(io.Discard, images, "APNG", nil); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(file.Len()), "bytes")
		})
	}
}
