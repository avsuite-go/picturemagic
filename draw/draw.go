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

// Changed: ported to Go from MagickCore/draw.c and draw.h in ImageMagick 7.1.2-39.

// Package draw puts lines, shapes, curves and other images on an image.
//
// [Commands] does the commands of a text in the language MVG, such as "fill red circle 20,20 20,5". [Floodfill] gives a new color to
// an area with one color.
package draw

import (
	"errors"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/token"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// These are the errors of the commands.
var (
	ErrSyntax  = errors.New("the drawing command is not correct")
	ErrNested  = errors.New("the drawing commands have too many levels")
	ErrLimit   = errors.New("the drawing is too large")
	ErrDenied  = errors.New("the drawing must not read a file")
	ErrLetters = errors.New("the text has too many letters")
	ErrText    = errors.New("the drawing has a text, but there is no typesetter")
)

// epsilon is the smallest length that is not 0. unit is the inverse of the full intensity.
const (
	epsilon = 1e-12
	unit    = 1.0 / raster.Max
)

// Point is a position. The point (0,0) is the middle of the first pixel.
type Point struct{ X, Y float64 }

// plus returns the sum of two vectors.
func (p Point) plus(q Point) Point { return Point{p.X + q.X, p.Y + q.Y} }

// minus returns the difference of two vectors.
func (p Point) minus(q Point) Point { return Point{p.X - q.X, p.Y - q.Y} }

// near tells if two positions are almost the same.
func (p Point) near(q Point) bool { return math.Abs(p.X-q.X) < epsilon && math.Abs(p.Y-q.Y) < epsilon }

// Affine moves, scales and turns positions. The position (x,y) becomes (SX·x+RY·y+TX, RX·x+SY·y+TY).
type Affine struct{ SX, RX, RY, SY, TX, TY float64 }

// Identity is the matrix that changes nothing.
var Identity = Affine{SX: 1, SY: 1}

// Rotation returns the matrix that turns positions clockwise.
//
// Parameters:
//   - degrees: the angle.
func Rotation(degrees float64) Affine {
	sin, cos := sinCos(radians(math.Mod(degrees, 360)))
	return Affine{SX: cos, RX: sin, RY: -sin, SY: cos}
}

// ParseAffine reads a matrix for the option "-affine". If there are less than six numbers, the others are those of [Identity].
//
// Parameters:
//   - text: the numbers SX, RX, RY, SY, TX and TY.
func ParseAffine(text string) (Affine, error) {
	a, t := Identity, token.Reader{Rest: text}
	for _, v := range [...]*float64{&a.SX, &a.RX, &a.RY, &a.SY, &a.TX, &a.TY} {
		if t.Rest == "" {
			break
		}
		*v, _ = t.Number()
	}
	if !(math.Abs(float64(a.SX*a.SY)-float64(a.RX*a.RY)) >= epsilon) {
		return a, fmt.Errorf("indeterminate matrix '%s'", text)
	}
	return a, nil
}

// Apply returns the new position of a point.
func (a Affine) Apply(p Point) Point {
	return Point{
		float64(a.SX*p.X) + float64(a.RY*p.Y) + a.TX,
		float64(a.RX*p.X) + float64(a.SY*p.Y) + a.TY,
	}
}

// Times returns the matrix that first applies b and then a.
func (a Affine) Times(b Affine) Affine {
	return Affine{
		SX: float64(a.SX*b.SX) + float64(a.RY*b.RX),
		RX: float64(a.RX*b.SX) + float64(a.SY*b.RX),
		RY: float64(a.SX*b.RY) + float64(a.RY*b.SY),
		SY: float64(a.RX*b.RY) + float64(a.SY*b.SY),
		TX: float64(a.SX*b.TX) + float64(a.RY*b.TY) + a.TX,
		TY: float64(a.RX*b.TX) + float64(a.SY*b.TY) + a.TY,
	}
}

// isIdentity tells if the matrix has almost no effect.
func (a Affine) isIdentity() bool {
	for _, v := range [...]float64{a.SX - 1, a.RX, a.RY, a.SY - 1, a.TX, a.TY} {
		if !(math.Abs(v) < epsilon) {
			return false
		}
	}
	return true
}

// Scale returns the mean factor for lengths.
func (a Affine) Scale() float64 { return math.Sqrt(math.Abs(float64(a.SX*a.SY) - float64(a.RX*a.RY))) }

// Rule tells which areas are inside of a shape that crosses itself.
type Rule uint8

// These are the values of [Rule].
const (
	EvenOdd Rule = iota // The areas where a line to the outside crosses an odd number of edges.
	NonZero             // The areas where the edges to the left and to the right are not in balance.
)

// Cap is the shape of the ends of a line.
type Cap uint8

// These are the values of [Cap].
const (
	ButtCap Cap = iota
	RoundCap
	SquareCap
)

// Join is the shape of the corners of a line.
type Join uint8

// These are the values of [Join].
const (
	MiterJoin Join = iota
	BevelJoin
	RoundJoin
	NoJoin // The line goes directly from its start to its end.
)

// Method selects the pixels for the commands "color" and "alpha".
type Method uint8

// These are the values of [Method].
const (
	OnePixel     Method = iota // The pixel at the position.
	SameColor                  // All pixels with the color of the pixel.
	SameArea                   // The adjacent pixels with the color of the pixel.
	InsideBorder               // The adjacent pixels up to the color of the border.
	AllPixels
)

// Settings has the values that a drawing starts with. Use [NewSettings] to get the usual values.
type Settings struct {
	Fill, Stroke               raster.Color  // The colors of areas and lines. Their components have no conversion to the color space of the image.
	FillPattern, StrokePattern *raster.Image // Tiles that replace the colors, or nil.

	StrokeWidth float64
	Dashes      []float64 // The lengths of lines and gaps, one after the other. Without a length, a line has no gaps.
	DashOffset  float64   // The position in the dashes where a line starts.
	Cap         Cap
	Join        Join
	MiterLimit  int // The largest length of a sharp corner, as a multiple of the width of the line.
	Rule        Rule
	Jagged      bool // The edges have no pixels with a mixture of colors.

	Affine      Affine
	Gravity     geometry.Gravity // The side where the positions of images and texts start.
	BorderColor raster.Color     // The limit for [InsideBorder].
	Compose     composite.Method // The method for images.
	Text        TextSettings

	Fuzz          float64                 // The distance between two colors that are the same, from 0 to [raster.Max].
	Filter        transform.FilterOptions // The filter that changes the size of images.
	Interpolation transform.Interpolation // The method that turns images.

	// Read returns the image with a name from the command "image". The name can also be an address that starts with "data:". Without
	// this function, the command gives the error [ErrDenied].
	Read func(name string) (*raster.Image, error)
	// Typesetter draws the texts. Without it, the command "text" gives an error.
	Typesetter Typesetter
}

// NewSettings returns the usual settings: black areas and no lines.
func NewSettings() Settings {
	return Settings{
		Fill: raster.Color{Alpha: raster.Max}, Stroke: raster.Color{Red: raster.Max, Green: raster.Max, Blue: raster.Max},
		StrokeWidth: 1, MiterLimit: 10, Affine: Identity, Compose: composite.Over,
		BorderColor: raster.Color{Red: 0xdfdf, Green: 0xdfdf, Blue: 0xdfdf, Alpha: raster.Max}, Text: TextSettings{Size: 12},
	}
}

// TextSettings has the values for texts. The names are those of ImageMagick in lowercase letters, and an empty text is the usual value.
type TextSettings struct {
	Font, Family, Style, Stretch  string
	Size                          float64 // The size of the letters in points.
	Weight                        int     // The thickness of the letters, from 100 to 900, or 0.
	Align, Direction, Decoration  string
	Kerning, LineSpace, WordSpace float64
	Undercolor                    raster.Color // The color behind the text.
	Density, Encoding             string
	Jagged                        bool   // The edges have no pixels with a mixture of colors.
	Hidden                        bool   // Draw only the decorations, and not the letters.
	WordBreak                     string // The value "breakword" lets a line end between all letters.
	MaxLetters                    int    // The largest number of letters of a text. The value 0 selects the usual limit.
	Unhinted                      bool   // The hints in the font have no effect.
}
