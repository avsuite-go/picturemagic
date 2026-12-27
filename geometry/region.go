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

// Changed: ported to Go from MagickCore/geometry.c in ImageMagick 7.1.2-39.

package geometry

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Gravity is the side or the corner of an image where a position starts.
type Gravity uint8

// These are the values of [Gravity].
const (
	GravityUnknown Gravity = iota // The same position as NorthWest, but some options use the page of the image.
	NorthWest
	North
	NorthEast
	West
	Center
	East
	SouthWest
	South
	SouthEast
)

// gravities has the names that ImageMagick uses.
var gravities = [...]string{"None", "NorthWest", "North", "NorthEast", "West", "Center", "East", "SouthWest", "South", "SouthEast"}

// String returns the name that ImageMagick uses.
func (g Gravity) String() string { return gravities[g] }

// ParseGravity returns the gravity with a name. The second result tells if the name is known. The function ignores the case of the
// letters, and the characters "-" and "_".
func ParseGravity(text string) (Gravity, bool) {
	text = strings.NewReplacer("-", "", "_", "").Replace(text)
	if strings.EqualFold(text, "Undefined") || strings.EqualFold(text, "Forget") {
		return GravityUnknown, true
	}
	for i, name := range gravities {
		if strings.EqualFold(name, text) {
			return Gravity(i), true
		}
	}
	return GravityUnknown, false
}

// Place changes a position from the side of the gravity to the usual position from the top left corner.
//
// Parameters:
//   - width, height: the size of the image. It replaces a size of 0 in the area.
//   - r: the area.
func (g Gravity) Place(width, height int, r Rect) Rect {
	if r.Height == 0 {
		r.Height = height
	}
	if r.Width == 0 {
		r.Width = width
	}
	switch g {
	case NorthEast, East, SouthEast:
		r.X = toInt(float64(width) - float64(r.Width) - float64(r.X))
	case North, South, Center:
		r.X = toInt(float64(width)/2 - float64(r.Width)/2 + float64(r.X))
	}
	switch g {
	case SouthWest, South, SouthEast:
		r.Y = toInt(float64(height) - float64(r.Height) - float64(r.Y))
	case East, West, Center:
		r.Y = toInt(float64(height)/2 - float64(r.Height)/2 + float64(r.Y))
	}
	return r
}

// invalid returns [ErrInvalid] with the text of the geometry.
func invalid(text string) error { return fmt.Errorf("%q: %w", text, ErrInvalid) }

// Region reads the new size of an image, for example for the option -resize. The result keeps the proportions of the image if the
// text does not have the character !.
//
// Parameters:
//   - text: the geometry.
//   - width, height: the size of the image.
func Region(text string, width, height int) (Rect, Flags, error) {
	r := Rect{Width: width, Height: height}
	flags := meta(text, &r)
	if flags == 0 {
		return r, 0, invalid(text)
	}
	return r, flags, nil
}

// page returns the area of the page of an image, or of the image if it has no page.
func page(m *raster.Image) Rect {
	r := Rect{Width: m.Width(), Height: m.Height()}
	if m.Page.Width != 0 {
		r.Width = m.Page.Width
	}
	if m.Page.Height != 0 {
		r.Height = m.Page.Height
	}
	return r
}

// Page reads a size and a position on the page of an image, for example for the option -border. If the text has only one number, it
// is the width and the height.
//
// Parameters:
//   - text: the geometry.
//   - m: the image. The size of the image is the reference for a percentage.
func Page(text string, m *raster.Image) (Rect, Flags, error) {
	r := page(m)
	flags := Absolute(text, &r)
	if flags == 0 {
		return r, 0, invalid(text)
	}
	if flags.Has(Percent) {
		r.Width, r.Height = m.Width(), m.Height()
	}
	flags = meta(text, &r)
	if flags.Has(HasWidth|HasHeight) && (flags.Has(Percent) || !flags.Has(Separator)) {
		if !flags.Has(HasWidth) {
			r.Width = r.Height
		}
		if !flags.Has(HasHeight) {
			r.Height = r.Width
		}
	}
	return r, flags, nil
}

// Aligned reads an area of an image with a gravity, for example for the options -crop and -extent. The flags are 0 if the
// characters < and > do not permit a change. A part of the size that is 0 stays 0.
//
// Parameters:
//   - text: the geometry.
//   - m: the image.
//   - gravity: the side where the position starts.
func Aligned(text string, m *raster.Image, gravity Gravity) (Rect, Flags, error) {
	width, height := m.Width(), m.Height()
	r := page(m)
	flags := Absolute(text, &r)
	if flags == 0 {
		return r, 0, invalid(text)
	}
	if flags.Has(Percent|AspectRatio) && gravity != GravityUnknown {
		flags |= HasX | HasY
	}
	if flags.Has(Percent) {
		x, y := percentages(text)
		r.Width = toSize(float64(x*float64(width))/100 + 0.5)
		r.Height = toSize(float64(y*float64(height))/100 + 0.5)
	}
	if flags.Has(AspectRatio) {
		v, _ := Parse(text)
		r.Width, r.Height = proportions(v.Rho, width, height, flags.Has(Maximum))
	}
	size := r
	if r.Width == 0 {
		r.Width = page(m).Width
	}
	if r.Height == 0 {
		r.Height = page(m).Height
	}
	r = gravity.Place(width, height, r)
	if flags.Has(OnlySmaller) && r.Width < width && r.Height < height ||
		flags.Has(OnlyLarger) && r.Width > width && r.Height > height {
		return Rect{Width: width, Height: height}, 0, nil
	}
	r.Width, r.Height = size.Width, size.Height
	return r, flags, nil
}

// percentages returns the horizontal and the vertical percentage of a geometry.
func percentages(text string) (x, y float64) {
	v, flags := Parse(text)
	x, y = v.Rho, v.Sigma
	if !flags.Has(HasWidth) {
		x = 100
	}
	if !flags.Has(HasHeight) {
		y = x
	}
	return x, y
}

// proportions returns a size with the given proportions.
//
// Parameters:
//   - ratio: the width divided by the height.
//   - width, height: the size of the image.
//   - outside: the result contains the image. If it is false, the image contains the result.
func proportions(ratio float64, width, height int, outside bool) (int, int) {
	w, h := float64(width), float64(height)
	image := w * number.Reciprocal(h)
	// Only one side changes.
	if (ratio < image) == outside {
		return width, toSize(float64(h*image*number.Reciprocal(ratio)) + 0.5)
	}
	return toSize(float64(w*ratio*number.Reciprocal(image)) + 0.5), height
}

// meta reads a new size and a position for an area.
//
// Parameters:
//   - text: the geometry.
//   - r: the area to change.
func meta(text string, r *Rect) Flags {
	if text == "" {
		return 0
	}
	width, height := r.Width, r.Height
	flags := Absolute(text, r)
	if flags.Has(Percent) {
		x, y := percentages(text)
		width = toSize(float64(x*float64(width))/100 + 0.5)
		height = toSize(float64(y*float64(height))/100 + 0.5)
		r.Width, r.Height = width, height
	}
	if flags.Has(AspectRatio) {
		v, _ := Parse(text)
		w, h := float64(width), float64(height)
		image := w * number.Reciprocal(h)
		if v.Rho >= image {
			height = toSize(float64(number.Reciprocal(v.Rho)*h*image) + 0.5)
		} else {
			width = toSize(float64(number.Reciprocal(image)*w*v.Rho) + 0.5)
		}
		r.Width, r.Height = width, height
	}
	if flags.Has(Exact) || r.Width == width && r.Height == height {
		if !flags.Has(HasWidth) {
			r.Width = width
		}
		if !flags.Has(HasHeight) {
			r.Height = height
		}
	} else {
		fit(r, flags, width, height)
	}
	if flags.Has(OnlyLarger) {
		r.Width, r.Height = min(r.Width, width), min(r.Height, height)
	}
	if flags.Has(OnlySmaller) {
		r.Width, r.Height = max(r.Width, width), max(r.Height, height)
	}
	if flags.Has(Area) {
		v, _ := Parse(text)
		w, h := float64(width), float64(height)
		side := math.Sqrt(v.Rho + math.Sqrt(epsilon))
		scale := number.Reciprocal(math.Sqrt(w*h) * number.Reciprocal(side))
		if x, y := w*scale, h*scale; x < float64(r.Width) || y < float64(r.Height) {
			r.Width, r.Height = toSize(float64(w*scale)+0.5), toSize(float64(h*scale)+0.5)
		}
	}
	return flags
}

// fit changes a size so that it has the proportions of an image.
//
// Parameters:
//   - r: the size to change.
//   - flags: the flags of the geometry.
//   - width, height: the size of the image.
func fit(r *Rect, flags Flags, width, height int) {
	w, h := float64(width), float64(height)
	scale := 1.0
	switch hasWidth, hasHeight := flags.Has(HasWidth), flags.Has(HasHeight); {
	case width == 0 || height == 0:
	case hasWidth && hasHeight:
		scale = min(float64(r.Width)/w, float64(r.Height)/h)
		if flags.Has(Minimum) {
			scale = max(float64(r.Width)/w, float64(r.Height)/h)
		}
	default:
		// With the character ^, the number is for the shorter side.
		number, side, other := float64(r.Height), h, w
		if hasWidth {
			number, side, other = float64(r.Width), w, h
		}
		scale = number / side
		if flags.Has(Minimum) {
			scale = max(scale, number/other)
		}
	}
	r.Width = toSize(max(math.Floor(float64(scale*w)+0.5), 1))
	r.Height = toSize(max(math.Floor(float64(scale*h)+0.5), 1))
}
