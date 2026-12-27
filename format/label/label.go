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

// Changed: ported to Go from coders/label.c in ImageMagick 7.1.2-39.

// Package label makes images from texts. The names are LABEL, CAPTION and TEXT.
//
// LABEL keeps the lines of the text. CAPTION puts line ends into the text, so that it fits into the image. The setting "size" gives the
// size of the image, and "pointsize" the size of the letters. If one of them is not there, the package calculates it.
//
// TEXT makes pages from a text file. The setting "page" gives the size of a page and its margins, in points.
//
// The package draws the text with [format.DecodeOptions.Typesetter].
package label

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	format.Register(
		&format.Format{Name: "LABEL", Description: "Image label", Single: true, PrefixOnly: true, Generate: label},
		&format.Format{Name: "CAPTION", Description: "Caption", Single: true, Generate: caption},
		&format.Format{Name: "TEXT", Module: "TXT", Description: "Text", PrefixOnly: true, Decode: pages},
	)
}

// block is a text that becomes an image.
type block struct {
	*format.DecodeOptions
	draw.Settings
	draw.Wrapper // Its field Size is always the last size of the text.

	name          string // The name of the format in lowercase letters. The settings of the format start with it.
	text          string
	lines         string // The text with the new line ends.
	columns, rows int    // The size of the image. The value 0 tells that it is not known.
	automatic     bool   // The user did not give the size of the letters.
}

// settings returns the settings for a text. The options that only have an effect on drawings, such as "style", have no effect here.
func settings(o *format.DecodeOptions) (draw.Settings, error) {
	s, _ := draw.ReadSettings(&o.Defines) // The C program ignores an incorrect matrix here.
	if o.Typesetter == nil {
		return s, fmt.Errorf("a text: %w", format.ErrUnsupported)
	}
	s.Typesetter, s.Affine = o.Typesetter, draw.Identity
	s.Text.Style, s.Text.Stretch, s.Text.Weight, s.Text.Hidden = "", "", 0, false
	return s, nil
}

// newBlock makes a [block] from the settings of the user.
//
// Parameters:
//   - name: the name of the format.
//   - text: the text of the user.
//   - o: the options.
func newBlock(name, text string, o *format.DecodeOptions) (*block, error) {
	s, err := settings(o)
	if err != nil {
		return nil, err
	}
	b := &block{DecodeOptions: o, Settings: s, name: name, text: text}
	size, _ := o.Defines.Get("pointsize")
	if v, _ := number.Parse(size); math.Abs(v) < 1e-12 {
		b.automatic, b.Text.Size = true, draw.NewSettings().Text.Size
	}
	r := geometry.Rect{}
	if text, found := o.Defines.Get("size"); found {
		geometry.Absolute(text, &r)
	}
	b.columns, b.rows = max(r.Width, 0), max(r.Height, 0)
	if o.Expand != nil {
		if b.text, err = o.Expand(text); err != nil {
			return nil, err
		}
	}
	if 0.5*b.Text.Size*float64(len(b.text))+0.5 > float64(o.Limits.Width) {
		return nil, format.ErrLimit
	}
	b.lines = b.text
	return b, nil
}

// whole removes the fraction of a number. A negative number becomes 0.
func whole(v float64) int { return int(max(0, min(v, 1<<40))) }

// adjust makes the text wider if the first letter starts before the position of the text.
func (b *block) adjust() {
	if b.Size.Left >= 0 {
		b.Size.Left = 0
		return
	}
	b.Size.Left = math.Ceil(-b.Size.Left + 0.5)
	b.Size.Width += b.Size.Left + b.Size.Left
}

// measure calculates the size of all lines.
func (b *block) measure() (err error) {
	b.Size, err = draw.MeasureLines(b.lines, &b.Settings)
	b.adjust()
	return err
}

// rules has the differences between the formats when they look for the size of the letters.
type rules struct {
	measure func() error                 // Calculates the size of the text.
	height  func() float64               // Returns the height that the text needs.
	exceeds func(width, height int) bool // The letters are too large. This stops the search for the upper limit.
	fits    func(width, height int) bool // The letters are not too large.
}

// fit selects the size of the letters, so that the text fits into the image.
func (b *block) fit(r rules) error {
	extent := func() (width, height int, err error) {
		err = r.measure()
		return whole(b.Size.Width + b.StrokeWidth + 0.5), whole(r.height() + b.StrokeWidth + 0.5), err
	}
	low, high := 1.0, 0.0
	if text, found := b.Defines.Get(b.name + ":max-pointsize"); found {
		v, _ := number.Parse(text)
		high = max(v, 1) + 1
	} else {
		if text, found := b.Defines.Get(b.name + ":start-pointsize"); found {
			v, _ := number.Parse(text)
			b.Text.Size = max(v, 1)
		}
		for range 32 {
			width, height, err := extent()
			if err != nil {
				return err
			}
			if r.exceeds(width, height) {
				break
			}
			if b.columns != 0 && b.rows != 0 && width <= b.columns && height <= b.rows {
				low = b.Text.Size
			}
			b.Text.Size *= 2
		}
		high = b.Text.Size
	}
	for high-low > 0.5 {
		b.Text.Size = (low + high) / 2
		width, height, err := extent()
		if err != nil {
			return err
		}
		if r.fits(width, height) {
			low = b.Text.Size + 0.5
		} else {
			high = b.Text.Size - 0.5
		}
	}
	b.Text.Size = max(math.Floor(low-0.5), 1)
	return nil
}

// paint makes the image and writes the text on it.
func (b *block) paint() (*raster.Image, error) {
	m, err := canvas.Sized(canvas.Background(b.DecodeOptions), b.columns, b.rows, b.DecodeOptions)
	if err != nil {
		return nil, err
	}
	var at draw.Point
	if b.Gravity == geometry.GravityUnknown {
		at = draw.Point{X: b.Size.Left, Y: max(b.Size.Ascent, b.Size.Top)}
	}
	switch b.Gravity {
	case geometry.NorthWest, geometry.West, geometry.SouthWest:
		at.X = b.Size.Left
	}
	if b.Text.Direction == "righttoleft" {
		if at.X = float64(b.columns); b.Gravity == geometry.GravityUnknown {
			at.X -= b.Size.Right
		}
	}
	at.X, _ = number.Parse(number.Format(at.X, 6))
	at.Y, _ = number.Parse(number.Format(at.Y, 6))
	return draw.Annotate(m, b.lines, at, b.Settings)
}

// label makes an image with a text.
//
// Parameters:
//   - text: the text.
//   - o: the options.
func label(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
	b, err := newBlock("label", text, o)
	if err != nil {
		return nil, err
	}
	if err := b.measure(); err != nil {
		return nil, err
	}
	round := func(v float64) int { return whole(math.Floor(v + b.StrokeWidth + 0.5)) }
	if b.columns == 0 && b.rows == 0 {
		b.columns, b.rows = round(b.Size.Width), round(b.Size.Height)
	} else if b.columns == 0 || b.rows == 0 || b.automatic {
		err := b.fit(rules{
			measure: b.measure,
			height:  func() float64 { return b.Size.Height - b.Size.UnderlinePosition },
			exceeds: func(w, h int) bool { return b.columns != 0 && w > b.columns || b.rows != 0 && h > b.rows },
			fits: func(w, h int) bool {
				if b.columns != 0 && b.rows != 0 {
					return w < b.columns && h < b.rows
				}
				return b.columns != 0 && w < b.columns || b.rows != 0 && h < b.rows
			},
		})
		if err != nil {
			return nil, err
		}
	}
	if err := b.measure(); err != nil {
		return nil, err
	}
	for _, side := range []struct {
		length *int
		need   float64
	}{{&b.columns, b.Size.Width}, {&b.rows, b.Size.Height}} {
		if *side.length == 0 {
			*side.length = round(side.need)
		}
		if *side.length == 0 {
			*side.length = round(b.Text.Size)
		}
	}
	m, err := b.paint()
	if err != nil {
		return nil, err
	}
	m.Properties.Set("label", b.text)
	if b.automatic {
		m.Properties.Set("label:pointsize", number.Format(b.Text.Size, 17))
	}
	return []*raster.Image{m}, nil
}
