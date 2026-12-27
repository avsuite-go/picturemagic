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

package formattest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/png" // The files of the function Images.
	_ "github.com/avsuite-go/picturemagic/format/pnm" // The files of the function Images.
	"github.com/avsuite-go/picturemagic/raster"
)

// Random returns bytes that look random but are always the same.
//
// Parameters:
//   - n: the number of bytes.
func Random(n int) []byte {
	r := rand.New(rand.NewPCG(uint64(n), 7))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// Runs returns bytes that have many equal groups. The lengths of the runs go from 1 to a number, with a few very long ones.
//
// Parameters:
//   - count: the number of groups.
//   - size: the number of bytes of a group.
//   - longest: the length of the usual longest run.
func Runs(count, size, longest int) []byte {
	r := rand.New(rand.NewPCG(uint64(count), uint64(size)))
	var data []byte
	for len(data) < count*size {
		group := make([]byte, size)
		for i := range group {
			group[i] = byte(r.IntN(4) * 85)
		}
		length := 1 + r.IntN(longest)
		if r.IntN(20) == 0 {
			length = 300
		}
		data = append(data, bytes.Repeat(group, length)...)
	}
	return data[:count*size]
}

// Images returns a file for each type of image: gray, color, alpha, black and white, and palettes with different sizes.
func Images() []File {
	const width, height = 9, 5
	const count = width * height
	pam := func(channels, limit int, kind string) string {
		return fmt.Sprintf("P7\nWIDTH %d\nHEIGHT %d\nDEPTH %d\nMAXVAL %d\nTUPLTYPE %s\nENDHDR\n", width, height, channels, limit, kind)
	}
	pnm := func(name, header string, data []byte) File {
		return File{Name: name, Format: "PNM", Data: append([]byte(header), data...)}
	}
	list := []File{
		pnm("gray", "P5 9 5 255\n", Random(count)),
		pnm("gray, 16 bits", "P5 9 5 65535\n", Random(2*count)),
		pnm("black and white", "P4 9 5\n", Random(2*height)),
		pnm("color", "P6 9 5 255\n", Random(3*count)),
		pnm("color, 16 bits", "P6 9 5 65535\n", Random(6*count)),
		pnm("color, runs", "P6 500 6 255\n", Runs(3000, 3, 6)),
		pnm("gray, runs", "P5 500 6 255\n", Runs(3000, 1, 6)),
		pnm("many colors", "P6 40 30 255\n", Random(3600)),
		pnm("alpha", pam(4, 255, "RGB_ALPHA"), Random(4*count)),
		pnm("alpha, 16 bits", pam(4, 65535, "RGB_ALPHA"), Random(8*count)),
		pnm("alpha, runs", "P7\nWIDTH 500\nHEIGHT 6\nDEPTH 4\nMAXVAL 255\nTUPLTYPE RGB_ALPHA\nENDHDR\n", Runs(3000, 4, 6)),
		pnm("gray and alpha", pam(2, 255, "GRAYSCALE_ALPHA"), Random(2*count)),
		pnm("CMYK", pam(4, 255, "CMYK"), Random(4*count)),
	}
	for _, colors := range []int{1, 2, 3, 5, 16, 17, 60, 100, 256} {
		list = append(list, palette(fmt.Sprintf("%d colors", colors), colors, 0))
	}
	return append(list, palette("5 colors and alpha", 5, 2), palette("200 colors and alpha", 200, 9), blackWhite())
}

// palette returns a PNG file with a palette.
//
// Parameters:
//   - name: the name of the test.
//   - colors: the number of colors.
//   - transparent: the number of colors that are not opaque.
func palette(name string, colors, transparent int) File {
	list, data := make(color.Palette, colors), Random(3*colors)
	for i := range list {
		c := color.NRGBA{R: data[3*i], G: data[3*i+1], B: data[3*i+2], A: 255}
		if i < transparent {
			c.A = uint8(100 * i)
		}
		list[i] = c
	}
	m := image.NewPaletted(image.Rect(0, 0, 33, 11), list)
	for i, v := range Random(len(m.Pix)) {
		m.Pix[i] = uint8(int(v) % colors)
	}
	return pngFile(name, m)
}

// blackWhite returns a PNG file with a palette of black, white and gray, but no pixel is gray.
func blackWhite() File {
	m := image.NewPaletted(image.Rect(0, 0, 17, 3), color.Palette{color.White, color.Gray{Y: 128}, color.Black})
	for i, v := range Random(len(m.Pix)) {
		m.Pix[i] = v & 2
	}
	return pngFile("black, white and a color without pixels", m)
}

// pngFile returns a PNG file.
func pngFile(name string, m image.Image) File {
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		panic(err) // This cannot occur, because the function makes the image.
	}
	return File{Name: name, Format: "PNG", Data: b.Bytes()}
}

// photo returns an image that is similar to a photograph, with flat areas, and the same image with a palette of 256 colors.
func photo(t testing.TB, width, height int) (full, small *raster.Image) {
	full, err := raster.New(width, height, raster.SRGB)
	if err != nil {
		t.Fatal(err)
	}
	if small, err = raster.New(width, height, raster.SRGB, raster.Index); err != nil {
		t.Fatal(err)
	}
	for i := range 256 {
		c := raster.Color{Red: raster.From8(uint8(i)), Green: raster.From8(uint8(i * 3)), Blue: raster.From8(uint8(i * 7)), Alpha: raster.Max}
		small.Palette = append(small.Palette, c)
	}
	noise := rand.New(rand.NewPCG(3, 4))
	for y := range height {
		for x := range width {
			v := 128 + 90*math.Sin(float64(x)/200)*math.Cos(float64(y)/150)
			if (x/160+y/90)%3 != 0 { // Two thirds of the areas have small differences.
				v += 8 * noise.Float64()
			} else {
				v = float64((x/160 + y/90) * 9)
			}
			p := full.Row(y)[3*x:]
			p[0], p[1], p[2] = raster.From8(uint8(v)), raster.From8(uint8(v*0.8)), raster.From8(uint8(255-v))
			c := small.Palette[uint8(v)]
			copy(small.Row(y)[4*x:], []float32{c.Red, c.Green, c.Blue, float32(uint8(v))})
		}
	}
	full.Depth, small.Depth = 8, 8
	return full, small
}
