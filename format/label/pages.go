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

// Changed: ported to Go from ReadTEXTImage in coders/txt.c in ImageMagick 7.1.2-39.

package label

import (
	"bytes"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	"github.com/avsuite-go/picturemagic/format/pattern"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxLine is the largest number of bytes in a line of a text file. The remaining part of a longer line becomes a new line.
const maxLine = 4095

// pages makes an image for each page of a text file.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func pages(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	style, err := settings(o)
	if err != nil {
		return nil, err
	}
	size, err := style.Typesetter.Measure("x", &style)
	if err != nil {
		return nil, err
	}
	var offset geometry.Rect                                     // The position of the images after the first one.
	page := geometry.Rect{X: 43, Y: 43, Width: 612, Height: 792} // This is the paper size "Letter" in points.
	if v, found := o.Defines.Get("page"); found {
		geometry.Absolute(v, &page)
		geometry.Absolute(v, &offset)
	}
	x, y := resolution(o)
	width, height := whole(float64(page.Width)*x/72+0.5), whole(float64(page.Height)*y/72+0.5)
	at := draw.Point{X: float64(page.X), Y: math.Ceil(float64(page.Y) + size.Ascent - 0.5)}
	var texture *raster.Image
	if name, found := o.Defines.Get("texture"); found && o.Open != nil {
		images, err := o.Open(name)
		if err != nil {
			return nil, err
		}
		if len(images) > 0 {
			texture = images[0]
		}
	}
	paint := func(lines string, later bool) (*raster.Image, error) {
		m, err := canvas.Sized(canvas.Background(o), width, height, o)
		if err == nil && texture != nil {
			m, err = pattern.Fill(m, texture, o)
		}
		if err != nil {
			return nil, err
		}
		if later { // As in the C program, the text of these pages moves by the position of the image.
			m.Page.X, m.Page.Y = offset.X, offset.Y
		}
		return draw.Annotate(m, lines, at, style)
	}

	var images []*raster.Image
	var text strings.Builder
	lines := fileLines(s.Next(s.Left()))
	first, step := 2*int(at.Y), int(size.Ascent-size.Descent)
	position := first
	for i, line := range lines {
		text.WriteString(line)
		text.WriteByte('\n')
		position += step
		if i < len(lines)-1 && position < height {
			continue
		}
		m, err := paint(text.String(), len(images) > 0)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
		text.Reset()
		position = first
	}
	return images, nil
}

// fileLines returns the lines of a text file. The result has a minimum of one line.
func fileLines(data []byte) (lines []string) {
	for len(data) > 0 {
		line := data[:min(len(data), maxLine)]
		if end := bytes.IndexByte(line, '\n'); end >= 0 {
			line = line[:end+1]
		}
		data = data[len(line):]
		line, _, _ = bytes.Cut(line, []byte{0})
		lines = append(lines, string(bytes.TrimRight(line, "\r\n")))
	}
	if lines == nil {
		return []string{""}
	}
	return lines
}

// resolution returns the resolution in dots per inch. The usual value is 72.
func resolution(o *format.DecodeOptions) (x, y float64) {
	density, _ := o.Defines.Get("density")
	v, flags := geometry.Parse(density)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	if v.Rho == 0 || v.Sigma == 0 {
		return 72, 72
	}
	return v.Rho, v.Sigma
}
