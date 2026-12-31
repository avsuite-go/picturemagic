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

// Package typeface gives the shapes of the letters in font files.
package typeface

import (
	"errors"

	"github.com/avsuite-go/imagelibs/freetype"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// Face is an open font.
type Face struct {
	Font   *freetype.Font
	scale  float64 // Changes the units of the shapes to those of the user.
	shapes map[int]*Glyph
}

// Glyph is the shape of a letter. The vertical positions increase from the bottom to the top.
type Glyph struct {
	Path  shape.Path
	Width float64
}

// Open opens a font.
//
// Parameters:
//   - file: the font file.
//   - index: the number of the font in a file that contains many.
//   - size: the size of the square of a letter in the units of the user. The value 0 selects the units of the file.
func Open(file []byte, index int, size float64) (*Face, error) {
	font, err := freetype.Open(file, index)
	if err != nil {
		return nil, err
	}
	units := font.Info().UnitsPerEM
	if units <= 0 || units > 1<<15 {
		return nil, errors.New("the font has no usual size")
	}
	// With this size, a unit of the font is a pixel. The positions keep the fractions of a unit.
	if _, err := font.SetSize(units*64, units*64, 72, 72); err != nil {
		return nil, err
	}
	f := &Face{Font: font, scale: 1, shapes: map[int]*Glyph{}}
	if size != 0 {
		f.scale = size / float64(units)
	}
	return f, nil
}

// tracer copies the shape of a letter to a path. It is a [freetype.Sink].
type tracer struct {
	*shape.Path
	scale float64
}

// at changes a position of the font library.
func (t tracer) at(v freetype.Vector) shape.Point {
	return shape.Pt(float64(v.X)*t.scale, float64(v.Y)*t.scale)
}

// MoveTo starts a line.
func (t tracer) MoveTo(to freetype.Vector) {
	t.CloseLine()
	t.Move(t.at(to))
}

// LineTo adds a straight line.
func (t tracer) LineTo(to freetype.Vector) { t.Line(t.at(to)) }

// ConicTo adds a curve with one control point.
func (t tracer) ConicTo(control, to freetype.Vector) {
	a, b, c := t.Current, t.at(control), t.at(to)
	t.Curve(shape.Pt((a.X+2*b.X)/3, (a.Y+2*b.Y)/3), shape.Pt((c.X+2*b.X)/3, (c.Y+2*b.Y)/3), c)
}

// CubicTo adds a curve with two control points.
func (t tracer) CubicTo(a, b, to freetype.Vector) { t.Curve(t.at(a), t.at(b), t.at(to)) }

// Shape returns the shape of a letter. A letter that the font does not have is empty.
//
// Parameters:
//   - index: the number of the letter in the font.
func (f *Face) Shape(index int) *Glyph {
	if s, found := f.shapes[index]; found {
		return s
	}
	s := &Glyph{}
	if g, err := f.Font.Load(index, freetype.LoadOptions{NoHinting: true, NoAutoHint: true, NoBitmap: true}); err == nil {
		s.Width = float64(g.Metrics.Advance) / 64 * f.scale
		if len(g.Outline.Points) > 0 && len(g.Outline.Contours) > 0 {
			if g.Outline.Decompose(tracer{&s.Path, f.scale / 64}) != nil {
				s.Path = shape.Path{}
			}
			s.Path.CloseLine()
		}
	}
	f.shapes[index] = s
	return s
}
