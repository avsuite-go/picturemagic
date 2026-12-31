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

// Changed: ported to Go from coders/pdf.c, coders/ps.c, coders/ps2.c, coders/ps3.c and coders/ghostscript-private.h in ImageMagick
// 7.1.2-39.

// Package page calculates the position and the size of an image on a page of a PostScript or PDF file.
package page

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/notation"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	Points = 72 // The number of units of a page in an inch.

	LabelMargin = 12 // The distance between the image and its label.

	usualSize     = "612x792" // The paper size "letter".
	usualFontSize = 12
)

// Rules has the small differences between the formats.
type Rules struct {
	Paper    bool // An image with the setting "gravity" but no page gets the usual paper size.
	Truncate bool // A resolution for centimeters changes to a number with two digits after the point.
	Divide   bool // The function divides by the resolution. If it is false, it multiplies with the reciprocal.
}

// Layout tells where the image is on the page. The origin is at the bottom left. The unit is 1/72 inch.
type Layout struct {
	X, Y           int
	Width, Height  int     // The size of the image, as integers.
	ScaleX, ScaleY float64 // The size of the image.

	PageWidth, PageHeight int               // The size of the page, in pixels.
	Resolution            raster.Resolution // The number of pixels in an inch.

	FontSize  float64
	Labels    []string // The lines of the property "label".
	LabelRows int      // The number of the lines in the property. A label with control characters has more lines in Labels.
	LabelSize int      // The height of the rows.
}

// New calculates the position of an image. It uses the settings "density", "gravity", "page" and "pointsize".
//
// Parameters:
//   - m: the image.
//   - o: the options of the writer.
//   - rules: the rules of the format.
func New(m *raster.Image, o *format.EncodeOptions, rules Rules) (*Layout, error) {
	l := &Layout{Resolution: resolution(m, o, rules), FontSize: usualFontSize}
	gravity := geometry.GravityUnknown
	if text, found := o.Defines.Get("gravity"); found {
		gravity, _ = geometry.ParseGravity(text)
	}
	text, found := o.Defines.Get("page")
	switch {
	case found:
		text = geometry.Paper(text)
	case m.Page.Width != 0 && m.Page.Height != 0:
		text = fmt.Sprintf("%dx%d%+d%+d", m.Page.Width, m.Page.Height, m.Page.X, m.Page.Y)
	case gravity != geometry.GravityUnknown && rules.Paper:
		text = usualSize
	default:
		text = fmt.Sprintf("%dx%d", m.Width(), m.Height())
	}
	text += ">" // An image can become smaller than its size, but not larger.
	size, _, err := geometry.Region(text, m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	l.X, l.Y = size.X, size.Y
	l.ScaleX, l.ScaleY = scale(size.Width, l.Resolution.X, rules), scale(size.Height, l.Resolution.Y, rules)
	l.Width, l.Height = int(l.ScaleX+0.5), int(l.ScaleY+0.5)

	var media geometry.Rect
	geometry.Absolute(text, &media)
	l.PageWidth, l.PageHeight = media.Width, media.Height
	if gravity != geometry.GravityUnknown {
		place, _, err := geometry.Aligned(text, m, gravity)
		if err != nil {
			return nil, err
		}
		l.X, l.Y = -place.X, media.Height+place.Y-m.Height()
	}

	if text, found := o.Defines.Get("pointsize"); found {
		if v, _ := number.Parse(text); v != 0 {
			l.FontSize = v
		}
	}
	if text, found := m.Properties.Get("label"); found {
		for _, line := range notation.Lines(text) {
			l.Labels = append(l.Labels, string(line))
		}
		l.LabelRows = strings.Count(text, "\n") + 1
		l.LabelSize = int(float64(l.LabelRows)*l.FontSize + LabelMargin)
	}
	return l, nil
}

// resolution returns the number of pixels in an inch. Refer to [New] for the parameters.
func resolution(m *raster.Image, o *format.EncodeOptions, rules Rules) raster.Resolution {
	r := m.Resolution
	if r.X == 0 || r.Y == 0 {
		r.X, r.Y = Points, Points
	}
	if text, found := o.Defines.Get("density"); found {
		v, flags := geometry.Parse(text)
		if flags.Has(geometry.HasWidth) {
			r.X, r.Y = v.Rho, v.Rho
		}
		if flags.Has(geometry.HasHeight) {
			r.Y = v.Sigma
		}
	}
	if r.Unit == raster.PixelsPerCentimeter {
		inch := func(v float64) float64 {
			v = float64(100.0*2.54*v) + 0.5
			if rules.Truncate {
				v = float64(int(v))
			}
			return v / 100
		}
		r.X, r.Y, r.Unit = inch(r.X), inch(r.Y), raster.PixelsPerInch
	}
	return r
}

// scale changes a number of pixels to the units of the page.
//
// Parameters:
//   - size: the number of pixels.
//   - resolution: the number of pixels in an inch.
//   - rules: the rules of the format.
func scale(size int, resolution float64, rules Rules) float64 {
	if rules.Divide {
		return float64(size) * Points / resolution
	}
	return number.Reciprocal(resolution) * float64(size) * Points
}

// LabelY returns the height of a line of the label above the image.
//
// Parameters:
//   - line: the number of the line.
func (l *Layout) LabelY(line int) float64 { return float64(float64(line)*l.FontSize) + LabelMargin }

// Number returns a number as text, with six digits.
func Number(v float64) string { return number.Format(v, 6) }

// Exact returns a number as text, with all digits.
func Exact(v float64) string { return number.Format(v, 17) }

// Escape puts the character "\" before parentheses, because these characters are the start and the end of a text.
//
// Parameters:
//   - text: the text.
//   - limit: the largest number of bytes in the result, or 0 if there is no limit.
func Escape(text string, limit int) string {
	var b strings.Builder
	for _, r := range strings.Split(text, "") { // A character with several bytes stays complete.
		special := r == `\` || r == "(" || r == ")"
		size := len(r)
		if special {
			size++
		}
		if limit > 0 && b.Len()+size > limit {
			break
		}
		if special {
			b.WriteByte('\\')
		}
		b.WriteString(r)
	}
	return b.String()
}

// Title makes a title from the name of a file. The result has only characters that are permitted in the comments of PostScript.
//
// Parameters:
//   - name: the name of the file.
func Title(name string) string {
	if name == "" {
		return "Untitled"
	}
	title, depth := []byte(name), 0
	for i, c := range title {
		switch {
		case c < ' ' || c > '~' || c == '%' || c == ')' && depth == 0:
			title[i] = '_'
		case c == '(':
			depth++
		case c == ')':
			depth--
		}
	}
	return string(title) + strings.Repeat(")", depth)
}

// Pixels returns the pixels of an image as bytes.
//
// Parameters:
//   - m: the image. Its colors are red, green and blue, or gray, or CMYK.
//   - indexed: the result has the number of the color in the palette.
//   - gray: the result has one byte for the brightness. If both parameters are false, it has three bytes, or four for CMYK.
func Pixels(m *raster.Image, indexed, gray bool) []byte {
	width, count, step := m.Width(), 3, len(m.Channels())
	red, green, blue := m.ColorOffsets()
	offsets := []int{red, green, blue}
	switch {
	case indexed || gray:
		count = 1
	case m.Space == raster.CMYK:
		count = 4
		offsets = append(offsets, m.Offset(raster.Black))
	}
	data := make([]byte, 0, width*m.Height()*count)
	index := m.Offset(raster.Index)
	for y := range m.Height() {
		row := m.Row(y)
		for x := range width {
			p := row[x*step:][:step]
			switch {
			case indexed:
				data = append(data, byte(int(p[index])))
			case gray:
				data = append(data, raster.To8(float32(raster.Luma(p[red], p[green], p[blue]))))
			default:
				for _, i := range offsets {
					data = append(data, raster.To8(p[i]))
				}
			}
		}
	}
	return data
}

// Palette returns the colors of an indexed image as bytes, with the sequence red, green, blue.
func Palette(m *raster.Image) []byte {
	data := make([]byte, 0, 3*len(m.Palette))
	for _, c := range m.Palette {
		data = append(data, raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue))
	}
	return data
}
