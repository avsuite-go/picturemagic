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

// Changed: ported to Go from coders/wmf.c in ImageMagick 7.1.2-39. The functions of the library libwmf are new code.

package metafile

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/raster"
)

// object is a tool that a file makes and then selects, such as a pen.
type object interface {
	// use selects the object.
	use(c *context)
}

// color is a color of a file: red in the lowest 8 bits, then green, then blue, and then a type.
type color uint32

// These are the colors that have a name here.
const (
	black color = 0
	white color = 0xffffff
)

// indexType is the type of a color that is the number of a color in the palette.
const indexType = 1

// name returns the color as a text for the drawing.
//
// Parameters:
//   - p: the current palette.
func (c color) name(p palette) string {
	if i := int(c & 0xffff); c>>24 == indexType && i < len(p) {
		c = p[i]
	}
	return fmt.Sprintf("#%02x%02x%02x", byte(c), byte(c>>8), byte(c>>16))
}

// palette is a list of colors.
type palette []color

func (p palette) use(c *context) { c.palette = p }

// These are the styles of a pen.
const (
	solidPen = iota
	dashPen
	dotPen
	dashDotPen
	dashDotDotPen
	noPen
	insidePen // A solid line inside of the shape.
	userPen   // The file gives the lengths of the dashes.
	alternatePen
)

// dashes has the lengths of the lines and gaps for the styles, in pixels.
var dashes = map[uint32][]float64{dashPen: {18, 7}, dotPen: {3, 3}, alternatePen: {3, 3}, dashDotPen: {9, 6, 3, 6},
	dashDotDotPen: {9, 3, 3, 3, 3, 3}}

// pen draws lines.
type pen struct {
	style     uint32
	width     float64 // In units of the file. The value 0 is one pixel.
	cap, join uint32
	color     color
	lengths   []float64 // The dashes for the style userPen, in units of the file.
	isWide    bool      // The file has a value for the ends of the dashes, and the dashes become larger with the width.
}

func (p *pen) use(c *context) { c.pen = p }

// newPen makes a pen.
//
// Parameters:
//   - style: the style, with the types of the ends and corners in the higher bits.
//   - width: the width.
//   - color: the color.
func newPen(style uint32, width float64, color color) *pen {
	return &pen{style: style & 15, cap: style >> 8 & 15, join: style >> 12 & 15, width: width, color: color}
}

// These are the styles of a brush.
const (
	solidBrush = iota
	noBrush
	hatchBrush
	tileBrush
)

// hatches has the lines of the hatches in a tile with 8×8 pixels.
var hatches = [][]string{{"0,3 7,3"}, {"3,0 3,7"}, {"0,0 7,7"}, {"0,7 7,0"}, {"0,3 7,3", "3,0 3,7"}, {"0,0 7,7", "0,7 7,0"}}

// brush fills areas.
type brush struct {
	style uint32
	color color
	hatch uint32
	tile  *raster.Image
}

func (b *brush) use(c *context) { c.brush = b }

// font draws texts.
type font struct {
	height            float64 // In units of the file. A negative height is without the space above the letters.
	width             float64 // The mean width of a letter. The value 0 is the usual width of the font.
	angle             float64 // In degrees. The text turns to the left.
	weight            int
	italic            bool
	underline, strike bool
	charset           byte
	kind              int // The list with similar fonts. Refer to substitutes.
	name              string
}

func (f *font) use(c *context) { c.font = f }

// region is an area that is not a tool for shapes.
type region []rectangle

func (r region) use(*context) {}

// stock returns an object that is always there, or nil.
//
// Parameters:
//   - number: the number in a file of the type EMF.
func stock(number uint32) object {
	const whiteBrush, lightBrush, grayBrush, darkBrush, blackBrush, nullBrush, whitePen, blackPen, nullPen = 0, 1, 2, 3, 4, 5, 6, 7, 8
	switch number {
	case whiteBrush:
		return &brush{color: white}
	case lightBrush:
		return &brush{color: 0xc0c0c0}
	case grayBrush:
		return &brush{color: 0x808080}
	case darkBrush:
		return &brush{color: 0x404040}
	case blackBrush:
		return &brush{color: black}
	case nullBrush:
		return &brush{style: noBrush}
	case whitePen:
		return &pen{color: white}
	case blackPen:
		return &pen{color: black}
	case nullPen:
		return &pen{style: noPen}
	case 10, 11, 12, 13, 14, 16, 17: // The fonts of the system.
		return &font{name: "Arial", kind: 1}
	}
	return nil
}

// context has the settings for the shapes. A file can save it and restore it later.
type context struct {
	mapping
	pen           *pen
	brush         *brush
	font          *font
	palette       palette
	textColor     color
	backColor     color
	isTransparent bool // The gaps of hatches and texts have no color.
	align         uint32
	winding       bool   // The rule for shapes that cross themselves.
	operation     uint32 // The binary operation between a shape and the image.
	place         draw.Point
	clip          clip
}

// newContext returns the settings for the start of a file.
func newContext() context {
	return context{pen: &pen{}, brush: &brush{color: white}, font: &font{name: "Arial", kind: 1}, backColor: white, operation: copyPen,
		mapping: mapping{mode: pixelMode, world: draw.Identity}}
}
