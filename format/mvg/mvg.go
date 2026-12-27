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

// Changed: ported to Go from coders/mvg.c in ImageMagick 7.1.2-39.

// Package mvg reads and writes drawings in the language MVG (Magick Vector Graphics). The package draw has the commands.
//
// These settings in [format.DecodeOptions.Defines] have an effect:
//
//   - "size": the size of the image. Without it, a line of the drawing such as "viewbox 0 0 640 480" gives the size.
//   - "density": the resolution. The size of the drawing is for 96 dots per inch.
//   - "background": the color of the canvas.
//   - "mvg:external-references": the value "true" permits that the drawing reads files.
//   - "mvg:max-canvas-area": the largest number of pixels that a drawing can select.
//   - The names in [draw.ReadSettings], such as "fill".
package mvg

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	"github.com/avsuite-go/picturemagic/format/inline"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the errors of the format.
var (
	ErrSize   = errors.New("must specify image size")
	ErrHeader = errors.New("improper image header")
	ErrNone   = errors.New("no image vector graphics")
)

// Setting is the name of the setting that has the text of a drawing. A writer uses it before [raster.Metadata.Vectors].
const Setting = "mvg:vector-graphics"

// maxArea is the usual limit for the number of pixels, if the drawing selects the size.
const maxArea = 1 << 26

// init registers the format. A drawing has no clear start, and it can use much time. Thus the user must select the format.
func init() {
	format.Register(&format.Format{
		Name: "MVG", Description: "Magick Vector Graphics", PrefixOnly: true, Single: true, Decode: decode, Encode: encode,
	})
}

// decode reads a drawing.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	m, err := Render(string(s.Next(s.Left())), o, Reader(o))
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// encode writes the drawing that made an image. Later changes of the image have no effect on the drawing.
//
// Parameters:
//   - w: the destination.
//   - images: one image.
//   - o: the options.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	text := Drawing(images[0], o)
	if text == "" {
		return ErrNone
	}
	_, err := io.WriteString(w, text)
	return err
}

// Drawing returns the drawing of an image, or an empty text if the image is not from a drawing.
//
// Parameters:
//   - m: the image.
//   - o: the options of the writer.
func Drawing(m *raster.Image, o *format.EncodeOptions) string {
	if text, found := o.Defines.Get(Setting); found {
		return text
	}
	return m.Vectors
}

// Render makes an image from a drawing.
//
// Parameters:
//   - text: the drawing.
//   - o: the options.
//   - read: returns the image with a name in the drawing. Refer to [Reader].
func Render(text string, o *format.DecodeOptions, read func(name string) (*raster.Image, error)) (*raster.Image, error) {
	text, _, _ = strings.Cut(text, "\x00")
	size := geometry.Rect{}
	if v, found := o.Defines.Get("size"); found {
		geometry.Absolute(v, &size)
	}
	width, height, limit := float64(size.Width), float64(size.Height), math.Inf(1)
	if width == 0 || height == 0 {
		width, height = viewbox(text)
		limit = area(o)
	}
	settings, err := draw.ReadSettings(&o.Defines)
	if err != nil {
		return nil, err
	}
	settings.Read, settings.Typesetter = read, o.Typesetter
	x, y := density(o)
	settings.Affine.SX, settings.Affine.SY = x/96, y/96
	width, height = math.Floor(settings.Affine.SX*width), math.Floor(settings.Affine.SY*height)
	switch {
	case !(width >= 1 && height >= 1):
		return nil, ErrSize
	case width*height > limit || width > math.MaxInt32 || height > math.MaxInt32:
		return nil, format.ErrLimit
	case strings.HasPrefix(text, "@"): // In a command line, this is the name of a file.
		return nil, ErrHeader
	}
	background, _ := o.Defines.Get("background")
	color, err := colors.Parse(background)
	if err != nil || background == "" {
		color, _ = colors.Parse("white")
	}
	m, err := canvas.Sized(color, int(width), int(height), o)
	if err != nil {
		return nil, err
	}
	if m, err = draw.Commands(m, text, settings); err != nil {
		return nil, fmt.Errorf("non-conforming drawing primitive definition: %w", err)
	}
	m.Vectors = text
	return m, nil
}

// viewbox returns the size in the first correct line of a drawing that starts with "viewbox". The result is 0 if there is no such line.
func viewbox(text string) (width, height float64) {
	const name = "viewbox"
	for line := range strings.Lines(text) {
		line = strings.TrimLeft(line, " \t")
		if len(line) <= len(name) || !strings.EqualFold(line[:len(name)], name) || line[len(name)] != ' ' && line[len(name)] != '\t' {
			continue
		}
		fields := strings.Fields(strings.ReplaceAll(line[len(name):], ",", " "))
		if len(fields) < 4 {
			continue
		}
		var v [4]float64
		correct := true
		for i := range v {
			n := 0
			v[i], n = number.Parse(fields[i])
			correct = correct && (n == len(fields[i]) || i == 3 && n > 0) && !math.IsInf(v[i], 0) && !math.IsNaN(v[i])
		}
		width, height = v[2]-v[0], v[3]-v[1]
		if correct && width >= 1 && height >= 1 {
			return math.Floor(width + 0.5), math.Floor(height + 0.5)
		}
	}
	return 0, 0
}

// area returns the largest number of pixels for a drawing that selects its size.
func area(o *format.DecodeOptions) float64 {
	if text, found := o.Defines.Get("mvg:max-canvas-area"); found {
		if v := number.ParseSize(text); v >= 1 && !math.IsInf(v, 0) {
			return v
		}
	}
	return maxArea
}

// density returns the resolution in dots per inch. The usual value is 96.
func density(o *format.DecodeOptions) (x, y float64) {
	text, _ := o.Defines.Get("density")
	g, flags := geometry.Parse(text)
	x, y = g.Rho, g.Sigma
	if flags&geometry.HasHeight == 0 {
		y = x
	}
	if x == 0 {
		x = 96
	}
	if y == 0 {
		y = 96
	}
	return x, y
}

// Reader returns the function that reads the images in a drawing. An image in a data address is always permitted. A file is only
// permitted if one of the settings "svg:external-references" and "mvg:external-references" permits it.
//
// Parameters:
//   - o: the options of the drawing.
func Reader(o *format.DecodeOptions) func(name string) (*raster.Image, error) {
	inner := *o
	inner.Defines = o.Defines.Clone()
	inner.Defines.Delete("size") // It is the size of the drawing.
	return func(name string) (*raster.Image, error) {
		var images []*raster.Image
		var err error
		switch {
		case inline.Is(name):
			images, err = inline.Read(name, &inner)
		case o.Open != nil && references(o):
			images, err = o.Open(name)
		default:
			err = fmt.Errorf("%q: %w", name, draw.ErrDenied)
		}
		if err == nil && len(images) == 0 {
			err = format.ErrUnsupported
		}
		if err != nil {
			return nil, err
		}
		return images[0], nil
	}
}

// references tells if a drawing can read files.
func references(o *format.DecodeOptions) bool {
	text, found := o.Defines.Get("svg:external-references")
	if !found {
		text, _ = o.Defines.Get("mvg:external-references")
	}
	return slices.Contains([]string{"true", "on", "yes", "1"}, strings.ToLower(text))
}
