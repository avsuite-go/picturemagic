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

package reftest

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
)

// Apply lets the C program change an image, and returns the results. The samples do not lose precision on the way.
//
// Parameters:
//   - m: the image. It must not have a palette.
//   - args: the arguments for the change, such as "-crop" and "10x10+1+2".
func (p Program) Apply(t testing.TB, m *raster.Image, args ...string) []Image {
	t.Helper()
	return p.ApplyList(t, []*raster.Image{m}, args...)
}

// ApplyList lets the C program change a list of images, and returns the results. All images must have the same depth.
//
// Parameters:
//   - list: the images. They must not have a palette.
//   - args: the arguments for the change, such as "-coalesce".
func (p Program) ApplyList(t testing.TB, list []*raster.Image, args ...string) []Image {
	t.Helper()
	file := miff(list...)
	images := parseDetails(t, p.Run(t, file, slices.Concat([]string{"MIFF:-"}, args, []string{"-format", detailsFormat, "info:-"})...))
	if len(images) == 0 {
		t.Fatal("the C program gives no image")
	}
	raw := p.Run(t, file, slices.Concat([]string{"MIFF:-"}, args, exact, []string{images[0].channels() + ":-"})...)
	for i := range images {
		images[i].Depth = list[0].Depth // The depth of the file above is only for the transfer.
		images[i].Pix, raw = unpack(t, raw, images[i])
	}
	return images
}

// Composite lets the tool "composite" of the C program combine two images. Compare only the samples of the result.
//
// Parameters:
//   - m: the image below.
//   - top: the image above.
//   - args: the arguments, such as "-stereo" and "+3+0".
func (p Program) Composite(t testing.TB, m, top *raster.Image, args ...string) Image {
	t.Helper()
	files := []string{File(t, top), File(t, m), "MIFF:-"}
	return p.Read(t, p.Run(t, nil, slices.Concat([]string{"composite"}, exact, args, files)...), "MIFF")[0]
}

// File writes an image for the C program, and returns the name of the file.
func File(t testing.TB, m *raster.Image) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "image.miff")
	if err := os.WriteFile(name, miff(m), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// miff returns a file in the MIFF format with numbers of 64 bits.
//
// Parameters:
//   - list: the images.
func miff(list ...*raster.Image) []byte {
	var b bytes.Buffer
	for _, m := range list {
		fmt.Fprintf(&b, "id=ImageMagick  version=1.0\nclass=DirectClass  colors=0  colorspace=%v\n", m.Space)
		if m.Has(raster.Alpha) {
			b.WriteString("alpha-trait=Blend\n")
		}
		fmt.Fprintf(&b, "columns=%d  rows=%d  depth=64\ncompression=None  endian=MSB\nquantum:format={floating-point}\n",
			m.Width(), m.Height())
		if m.Page != (raster.Page{}) {
			fmt.Fprintf(&b, "page=%dx%d%+d%+d\n", m.Page.Width, m.Page.Height, m.Page.X, m.Page.Y)
		}
		if r := m.Resolution; r != (raster.Resolution{}) {
			fmt.Fprintf(&b, "resolution=%gx%g units=%v\n", r.X, r.Y, r.Unit)
		}
		if c := m.Background; c != raster.White {
			fmt.Fprintf(&b, "background-color=#%04X%04X%04X\n", raster.To16(c.Red), raster.To16(c.Green), raster.To16(c.Blue))
		}
		if m.Space.IsGray() && m.Chromaticities == nil { // Without this, the program uses the values for SRGB.
			b.WriteString("red-primary=0,0  green-primary=0,0  blue-primary=0,0  white-point=0,0\n")
		}
		a := m.Animation
		if a.Ticks != 0 {
			fmt.Fprintf(&b, "ticks-per-second=%d\n", a.Ticks)
		}
		var profiles []byte
		for name, data := range m.Profiles.All {
			profiles = append(binary.BigEndian.AppendUint32(profiles, uint32(len(data))), data...)
			fmt.Fprintf(&b, "profile=%s\n", name)
		}
		fmt.Fprintf(&b, "orientation=%v\nrendering-intent=%v\ndispose=%v\ndelay=%d\niterations=%d\n\f\n:\x1a", m.Orientation, m.Intent, a.Dispose, a.Delay, a.Iterations)
		b.Write(profiles)
		for _, v := range m.Pix {
			b.Write(binary.BigEndian.AppendUint64(nil, math.Float64bits(float64(v)/raster.Max)))
		}
	}
	return b.Bytes()
}

// Noise returns an image with samples that have no pattern. The result is the same for each call.
//
// Parameters:
//   - width, height: the size in pixels.
//   - space: the color space.
//   - more: the channels after the color channels.
func Noise(t testing.TB, width, height int, space raster.Colorspace, more ...raster.Channel) *raster.Image {
	t.Helper()
	m, err := raster.New(width, height, space, more...)
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for i := range m.Pix {
		m.Pix[i] = random.Float32() * raster.Max
	}
	return m
}

// Kinds returns an image without a pattern for each usual kind of image: gray and color, with and without alpha.
//
// Parameters:
//   - width, height: the size in pixels.
func Kinds(t testing.TB, width, height int) map[string]*raster.Image {
	t.Helper()
	return map[string]*raster.Image{
		"color":       Noise(t, width, height, raster.SRGB),
		"color alpha": Noise(t, width, height, raster.SRGB, raster.Alpha),
		"gray":        Noise(t, width, height, raster.GRAY),
		"gray alpha":  Noise(t, width, height, raster.GRAY, raster.Alpha),
	}
}

// TryEncode lets the C program write an image to a file, and returns the file or an error. The samples do not lose precision on the way.
//
// Parameters:
//   - m: the image. It must not have a palette.
//   - format: the name of the format of the file.
//   - args: the settings, such as "-quality" and "50".
func (p Program) TryEncode(m *raster.Image, format string, args ...string) ([]byte, error) {
	return p.TryEncodeList([]*raster.Image{m}, format, args...)
}

// TryEncodeList is the same as [Program.TryEncode], but the file has several images.
//
// Parameters:
//   - list: the images.
//   - format, args: refer to [Program.TryEncode].
func (p Program) TryEncodeList(list []*raster.Image, format string, args ...string) ([]byte, error) {
	return p.Try(miff(list...), slices.Concat([]string{"MIFF:-"}, args, []string{format + ":-"})...)
}
