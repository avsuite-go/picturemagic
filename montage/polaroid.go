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

// Changed: ported to Go from MagickCore/visual-effects.c in ImageMagick 7.1.2-39.

package montage

import (
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/effects"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// PolaroidOptions has the settings for [Polaroid].
type PolaroidOptions struct {
	Caption     string        // The text on the white border below the picture. The function divides long lines.
	Text        draw.Settings // The settings for the text.
	BorderColor raster.Color
	Angle       float64 // The angle of the result in degrees.

	Compose composite.Options
	Effects effects.Options
	Rotate  transform.DistortOptions
	Trim    transform.TrimOptions

	// Warn gets the errors of the text, which do not stop the work. It can be nil.
	Warn func(error)
}

// Polaroid makes an image look like a photo from an instant camera: it has a border with a text, and the paper is bent and has a shadow.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Polaroid(m *raster.Image, o PolaroidOptions) (*raster.Image, error) {
	edge := int(max(float64(max(m.Width(), m.Height()))/25, 10))
	caption, err := o.caption(m)
	if err != nil {
		return nil, err
	}
	height := m.Height() + 2*edge
	if caption != nil {
		height += caption.Height()
	}
	photo, err := m.NewFilled(m.Width()+2*edge, height, o.BorderColor)
	if err != nil {
		return nil, err
	}
	photo.Page = transform.ScalePage(m, photo.Width(), height)
	if photo, err = o.put(photo, m, edge, edge); err != nil {
		return nil, err
	}
	if caption != nil {
		if photo, err = o.put(photo, caption, edge, m.Height()+3*edge/2); err != nil {
			return nil, err
		}
	}
	if photo, err = o.bend(photo); err != nil {
		return nil, err
	}

	photo.Background = m.Background
	shadow, err := effects.Shadow(photo, 80, 2, edge/3, edge/3, o.Effects)
	if err != nil {
		return nil, err
	}
	if shadow, err = transform.Flop(shadow); err != nil { // Then the shadow bends to the other side.
		return nil, err
	}
	result, err := o.put(shadow, photo, int(float64(-0.01*float64(photo.Width()))/2), 0)
	if err != nil {
		return nil, err
	}
	result.Background = raster.Color{}
	if result, err = transform.Rotate(result, o.Angle, o.Rotate); err != nil {
		return nil, err
	}
	return transform.Trim(result, o.Trim)
}

// caption makes an image with the text, or returns nil if there is no text.
//
// Parameters:
//   - m: the image above the text.
func (o *PolaroidOptions) caption(m *raster.Image) (*raster.Image, error) {
	if o.Caption == "" {
		return nil, nil
	}
	warn := func(err error) {
		if err != nil && o.Warn != nil {
			o.Warn(err)
		}
	}
	w := draw.Wrapper{Width: m.Width(), Split: true}
	text, err := w.Wrap(o.Caption, &o.Text)
	warn(err)
	height := int(float64(float64(draw.CountLines(text))*(w.Size.Ascent-w.Size.Descent)) + 0.5)
	if height <= 0 { // There is no font.
		return nil, nil
	}
	paper, err := m.NewFilled(m.Width(), height, o.BorderColor)
	if err != nil {
		return nil, err
	}
	paper.Page = raster.Page{}
	at := draw.Point{}
	if o.Text.Gravity == geometry.GravityUnknown {
		at.Y = w.Size.Ascent
	}
	result, err := draw.Annotate(paper, text, at, o.Text)
	warn(err)
	if result == nil {
		return paper, nil
	}
	return result, nil
}

// put puts an image on a canvas.
//
// Parameters:
//   - canvas: the image below. The function can change it.
//   - m: the image.
//   - x, y: its position.
func (o *PolaroidOptions) put(canvas, m *raster.Image, x, y int) (*raster.Image, error) {
	c := o.Compose
	c.X, c.Y, c.Area = x, y, composite.SourceArea
	return composite.Draw(canvas, m, composite.Over, c)
}

// bend moves the rows of a photo along a wave.
//
// Parameters:
//   - photo: the photo.
func (o *PolaroidOptions) bend(photo *raster.Image) (*raster.Image, error) {
	photo, err := composite.SetAlpha(photo, composite.AlphaOpaque, 0)
	if err != nil {
		return nil, err
	}
	if photo, err = transform.Quarter(photo, 1); err != nil {
		return nil, err
	}
	photo.Background = raster.Color{}
	if photo, err = effects.Wave(photo, 0.01*float64(photo.Height()), 2*float64(photo.Width()), o.Effects); err != nil {
		return nil, err
	}
	return transform.Quarter(photo, -1)
}
