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

// Changed: ported to Go from coders/caption.c in ImageMagick 7.1.2-39.

package label

import (
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// wrap puts line ends into the text, and calculates the size of all lines.
func (b *block) wrap() (err error) {
	b.Width = b.columns
	if b.lines, err = b.Wrap(b.text, &b.Settings); err != nil {
		return err
	}
	b.adjust()
	return b.measure()
}

// caption makes an image with a text whose lines fit into the image.
//
// Parameters:
//   - text: the text.
//   - o: the options.
func caption(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
	b, err := newBlock("caption", text, o)
	if err != nil {
		return nil, err
	}
	b.Split = format.Enabled(&o.Defines, "caption:split")
	if b.columns == 0 {
		if err := b.wrap(); err != nil {
			return nil, err
		}
		b.columns = whole(b.Size.Width + b.StrokeWidth + 0.5)
	}
	if b.rows == 0 {
		b.Split = true
		if err := b.wrap(); err != nil {
			return nil, err
		}
		line := b.Size.Ascent - b.Size.Descent + b.Text.LineSpace + b.StrokeWidth
		b.rows = whole(float64(float64(draw.CountLines(b.lines))*line) + 0.5)
	}
	if b.automatic && b.text != "" {
		err := b.fit(rules{
			measure: b.wrap,
			height:  func() float64 { return b.Size.Height - b.Size.UnderlinePosition + b.Text.LineSpace },
			exceeds: func(w, h int) bool { return w > b.columns && h > b.rows },
			fits:    func(w, h int) bool { return w <= b.columns && h <= b.rows },
		})
		if err != nil {
			return nil, err
		}
	}
	b.Width = b.columns
	if b.lines, err = b.Wrap(b.text, &b.Settings); err != nil {
		return nil, err
	}
	b.adjust()
	m, err := b.paint()
	if err != nil {
		return nil, err
	}
	digits := 6
	if text, found := o.Defines.Get("precision"); found {
		digits = max(1, number.ParseInteger(text))
	}
	m.Properties.Set("caption", b.text)
	if b.automatic {
		m.Properties.Set("caption:pointsize", number.Format(b.Text.Size, digits))
	}
	m.Properties.Set("caption:lines", number.Format(float64(strings.Count(b.lines, "\n")+1), digits))
	return []*raster.Image{m}, nil
}
