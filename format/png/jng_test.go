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
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// jpegFile returns a JPEG file with random pixels.
func jpegFile(t testing.TB, width, height int, space raster.Colorspace) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := format.Encode(&b, []*raster.Image{reftest.Noise(t, width, height, space)}, "JPEG", nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// jng returns the chunks of a JNG image with 12×10 pixels.
//
// Parameters:
//   - colorType: the type of the colors.
//   - alphaDepth, alphaCompression: the values for the alpha channel.
//   - chunks: the chunks after the header.
func jng(colorType, alphaDepth, alphaCompression byte, chunks ...[]byte) []byte {
	header := append(big(12, 10), colorType, 8, 8, 0, alphaDepth, alphaCompression, 0, 0)
	return slices.Concat(piece("JHDR", header...), bytes.Join(chunks, nil), piece("IEND"))
}

// jngFiles returns files with all chunks that the port reads.
func jngFiles(t testing.TB) (list []testFile) {
	add := func(name string, colorType, alphaDepth, alphaCompression byte, chunks ...[]byte) {
		list = append(list, testFile{name, append([]byte(jngSignature), jng(colorType, alphaDepth, alphaCompression, chunks...)...)})
	}
	color, gray := jpegFile(t, 12, 10, raster.SRGB), jpegFile(t, 12, 10, raster.GRAY)
	pixels := piece("JDAT", color...)
	add("color", 10, 0, 0, pixels)
	add("gray", 8, 0, 0, piece("JDAT", gray...))
	add("parts", 10, 0, 0, piece("JDAT", color[:99]...), piece("tEXt", 'a', 0, 'b'), piece("JDAT", color[99:]...))
	for _, depth := range []int{1, 2, 4, 8, 16} {
		alpha := deflate(noise(header{12, 10, depth, typeGray, false, false}, 0))
		add(fmt.Sprint("alpha ", depth), 14, byte(depth), 0, piece("IDAT", alpha[:5]...), pixels, piece("IDAT", alpha[5:]...))
	}
	add("alpha JPEG", 14, 8, 8, piece("JDAA", gray...), pixels)
	add("gray and alpha", 12, 8, 8, piece("JDAT", gray...), piece("JDAA", gray...))
	add("wrong checksum", 10, 0, 0, damage(piece("JDAT", color...)))
	add("metadata", 10, 0, 0, piece("bKGD", 0, 9, 0, 8, 0, 7), piece("gAMA", big(50000)...), piece("cHRM", big(31000, 32000, 60000, 33000, 29000, 61000, 14000, 5000)...),
		piece("pHYs", append(big(3000, 2000), 1)...), piece("oFFs", append(big(3, 1<<32-4), 0)...), pixels)
	add("other metadata", 10, 0, 0, piece("bKGD", 0, 77), piece("sRGB", 1), piece("pHYs", append(big(30, 20), 0)...),
		piece("oFFs", append(big(30000, 50000), 1)...), pixels)
	add("separator", 10, 0, 0, pixels, piece("JSEP"), pixels)
	return list
}

// TestDecodeJNG compares the reader with the C program.
func TestDecodeJNG(t *testing.T) {
	magick := reftest.Find(t)
	for _, f := range jngFiles(t) {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			got := decodeAll(t, f.data)
			reftest.Same(t, got, magick.Read(t, f.data, "JNG"), 0)
			magick.SameMetadata(t, got[0], f.data, "JNG")

			inside := f.data[len(jngSignature):]
			file := animate(0, inner(12, 10, typeRGB), piece("DEFI", append(make([]byte, 4), big(2, 3)...)...), inside, inside)
			got = decodeAll(t, file)
			reftest.Same(t, got, magick.Read(t, file, "MNG"), 1e-6)
			file = animate(1, inside, inner(12, 10, typeRGB))
			got = decodeAll(t, file)
			reftest.Same(t, got, magick.Read(t, file, "MNG"), 1e-6)
			magick.SameMetadata(t, got[0], file, "MNG")
		})
	}
}

// TestEncodeJNG compares the chunks that the port and the C program write.
func TestEncodeJNG(t *testing.T) {
	magick := reftest.Find(t)
	parts := map[string]part{
		"color": {}, "alpha": {alpha: true}, "gray": {gray: true}, "gray and alpha": {gray: true, alpha: true},
		"metadata": {alpha: true, page: raster.Page{Width: 40, Height: 30, X: 5, Y: -6}, background: raster.Color{Red: 257, Blue: raster.Max, Alpha: raster.Max},
			resolution: raster.Resolution{X: 30, Y: 40, Unit: raster.PixelsPerInch}},
		"gray metadata": {gray: true, alpha: true, resolution: raster.Resolution{X: 30, Y: 40}},
	}
	for name, p := range parts {
		for _, depth := range []int{8, 16} {
			p.width, p.height = 25, 19
			m := p.image(t)
			if m.Depth = depth; depth == 16 {
				m.Pix = reftest.Noise(t, p.width, p.height, m.Space, m.Channels()[len(m.Space.Channels()):]...).Pix
			}
			for _, c := range []writerCase{{}, {options: format.EncodeOptions{Quality: 90, Interlace: raster.InterlaceLine}},
				{options: format.EncodeOptions{Compression: raster.CompressionJPEG}},
				{options: format.EncodeOptions{Compression: raster.CompressionJPEG, Quality: 40080}}} {
				t.Run(fmt.Sprint(name, depth, c.args()), func(t *testing.T) {
					t.Parallel()
					want, err := magick.TryEncode(m, "JNG", c.args()...)
					if err != nil {
						t.Fatal(err)
					}
					var b bytes.Buffer
					if err := format.Encode(&b, []*raster.Image{m}, "JNG", &c.options); err != nil {
						t.Fatal(err)
					}
					sameContents(t, b.Bytes(), want)
					reftest.Same(t, decodeAll(t, b.Bytes()), magick.Read(t, want, "JNG"), 0)
				})
			}
		}
	}
}

// TestTypeJNG makes sure that the setting "type" selects the type of the file, but does not change the alpha channel.
func TestTypeJNG(t *testing.T) {
	magick := reftest.Find(t)
	for _, p := range []part{{}, {gray: true}, {alpha: true}, {gray: true, alpha: true}} {
		p.width, p.height = 25, 19
		var file bytes.Buffer // The C program must read a file after it knows the type.
		if err := format.Encode(&file, []*raster.Image{p.image(t)}, "PNG", nil); err != nil {
			t.Fatal(err)
		}
		images := decodeAll(t, file.Bytes())
		for _, kind := range []raster.Type{raster.Grayscale, raster.GrayscaleAlpha, raster.TrueColor, raster.TrueColorAlpha} {
			if !p.gray && kind.IsGray() {
				continue // The option also changes the image, and this is not a part of the writer.
			}
			o := format.EncodeOptions{Compression: raster.CompressionJPEG}
			o.Defines.Set("type", kind.String())
			var b bytes.Buffer
			if err := format.Encode(&b, images, "JNG", &o); err != nil {
				t.Fatal(err)
			}
			want := magick.Run(t, file.Bytes(), "-type", kind.String(), "PNG:-", "-compress", "JPEG", "JNG:-")
			if !p.alpha && (kind == raster.GrayscaleAlpha || kind == raster.TrueColorAlpha) {
				// The C program writes an alpha channel that hides the full image.
				sameContents(t, b.Bytes(), want, "JDAA")
				got := decodeAll(t, b.Bytes())[0]
				for i := got.Offset(raster.Alpha); i < len(got.Pix); i += len(got.Channels()) {
					if got.Pix[i] != raster.Max {
						t.Fatalf("%v: the alpha channel has %g", kind, got.Pix[i])
					}
				}
				continue
			}
			sameContents(t, b.Bytes(), want)
		}
	}
}

// TestDamagedJNG makes sure that the reader and the writer give the correct errors.
func TestDamagedJNG(t *testing.T) {
	file := func(chunks []byte) []byte { return append([]byte(jngSignature), chunks...) }
	color, small := piece("JDAT", jpegFile(t, 12, 10, raster.SRGB)...), piece("JDAT", jpegFile(t, 5, 4, raster.SRGB)...)
	full := file(jng(10, 0, 0, color))
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"short":             {full[:100], format.ErrCorrupt},
		"no end":            {full[:len(full)-12], format.ErrCorrupt},
		"no header":         {file(slices.Concat(color, piece("IEND"))), format.ErrCorrupt},
		"short header":      {file(slices.Concat(piece("JHDR", 1), color, piece("IEND"))), format.ErrCorrupt},
		"no size":           {bytes.Replace(full, big(12, 10), big(0, 10), 1), format.ErrCorrupt},
		"large size":        {bytes.Replace(full, big(12, 10), big(65536, 10), 1), format.ErrLimit},
		"different size":    {file(jng(10, 0, 0, small)), format.ErrCorrupt},
		"no pixels":         {file(jng(10, 0, 0, piece("tEXt", make([]byte, 200)...))), format.ErrCorrupt},
		"damaged pixels":    {file(jng(10, 0, 0, piece("JDAT", make([]byte, 200)...))), format.ErrCorrupt},
		"no alpha":          {file(jng(14, 8, 0, color)), format.ErrCorrupt},
		"alpha size":        {file(jng(14, 8, 8, color, piece("JDAA", small[8:len(small)-4]...))), format.ErrCorrupt},
		"alpha depth":       {file(jng(14, 3, 0, color, piece("IDAT", 1))), format.ErrCorrupt},
		"alpha compression": {file(jng(14, 8, 3, color)), format.ErrCorrupt},
	} {
		if _, err := format.Decode(test.data, "JNG", nil); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", name, err)
		}
	}
	large, err := raster.New(largestWrittenJNG+1, 1, raster.GRAY)
	if err != nil {
		t.Fatal(err)
	}
	if err := format.Encode(io.Discard, []*raster.Image{large}, "JNG", nil); !errors.Is(err, format.ErrLimit) {
		t.Errorf("the error is %v", err)
	}
}

// FuzzJNG makes sure that the reader accepts all files without a panic.
func FuzzJNG(f *testing.F) {
	for _, file := range jngFiles(f) {
		f.Add(file.data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		images, err := format.Decode(data, "JNG", &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
		if err != nil {
			return
		}
		if err := format.Encode(io.Discard, images, "JNG", nil); err != nil {
			t.Fatal(err)
		}
	})
}

// BenchmarkJNG measures an image of 1920×1080 pixels with an alpha channel.
func BenchmarkJNG(b *testing.B) {
	m := scene(b, 1920, 1080, 2, raster.Alpha)
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "JNG", nil); err != nil {
		b.Fatal(err)
	}
	b.Run("read", func(b *testing.B) {
		for b.Loop() {
			decodeAll(b, file.Bytes())
		}
	})
	b.Run("write", func(b *testing.B) {
		for b.Loop() {
			if err := format.Encode(io.Discard, []*raster.Image{m}, "JNG", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}
