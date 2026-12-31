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

package pcl

import (
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// paintSource is a color or a pattern for the areas or for the lines.
type paintSource struct {
	none  bool
	color [3]byte
	tile  *tile
	at    shape.Point // The position of the pattern on the PDF page.
}

// average returns the color that represents the source.
func (s paintSource) average() [3]byte {
	if s.tile == nil {
		return s.color
	}
	sum := [3]int{}
	for _, c := range s.tile.colors {
		for i, v := range c {
			sum[i] += int(v)
		}
	}
	n := max(len(s.tile.colors), 1)
	return [3]byte{byte(sum[0] / n), byte(sum[1] / n), byte(sum[2] / n)}
}

// source returns the color for an area. The second result is false if nothing is visible.
func (x *stream) source(s paintSource) (ink, bool) {
	if s.none {
		return ink{}, false
	}
	i := ink{color: s.color, alpha: 1}
	if s.tile != nil {
		i = x.tileInk(s.tile, i, s.at, x.patternOpaque)
	}
	return operate(x.operation, i)
}

// readSource reads the color of an operator.
//
// Parameters:
//   - a: the attributes.
//   - none: the number of the attribute for areas or lines that are not visible.
func (x *stream) readSource(a attributes, none int) paintSource {
	if v, found := a[attrRGBColor]; found {
		return paintSource{color: colorOf(v)}
	}
	if v, found := a[attrPrimaryArray]; found {
		return paintSource{color: colorOf(v)}
	}
	if v, found := a[attrGrayLevel]; found {
		return paintSource{color: colorOf(v)}
	}
	if _, found := a[attrPatternSelect]; found {
		t := x.tiles[a.integer(attrPatternSelect, 0)]
		if t == nil {
			return paintSource{}
		}
		s := paintSource{tile: t, at: x.matrix.Apply(shape.Point{})}
		if v := a[attrPatternOrigin].numbers; len(v) >= 2 {
			s.at = x.matrix.Apply(shape.Pt(v[0], v[1]))
		}
		if v := a[attrNewDestination].numbers; len(v) >= 2 {
			s.tile = t.sized(v[0]*x.unit.X, v[1]*x.unit.Y)
		}
		return s
	}
	_, found := a[none]
	return paintSource{none: found}
}

// sized returns a pattern with a different size.
//
// Parameters:
//   - width, height: the size in points.
func (t *tile) sized(width, height float64) *tile {
	if width <= 0 || height <= 0 {
		return t
	}
	other := *t
	other.resolution = shape.Pt(float64(t.width)*points/width, float64(t.height)*points/height)
	return &other
}

// colorOf changes the components of a color to bytes.
func colorOf(v value) (c [3]byte) {
	for i := range c {
		if len(v.numbers) == 0 {
			break
		}
		c[i] = byte(math.Round(min(max(v.numbers[min(i, len(v.numbers)-1)]/v.most, 0), 1) * math.MaxUint8))
	}
	return c
}

// setSpace is the operator "SetColorSpace".
func (x *stream) setSpace(a attributes) {
	x.space = streamGray
	if n := a.integer(attrColorSpace, a.integer(attrOldColorSpace, streamGray)); n != streamGray {
		x.space = streamRGB
	}
	x.palette = nil
	if data := a[attrPaletteData].bytes; len(data) > 0 {
		step := 1
		if x.space == streamRGB {
			step = 3
		}
		for ; len(data) >= step; data = data[step:] {
			c := [3]byte{data[0], data[0], data[0]}
			if step == 3 {
				c = [3]byte(data)
			}
			x.palette = append(x.palette, c)
		}
	}
}

// streamImage is a picture or a pattern that is not complete.
type streamImage struct {
	width, height int
	bits          int // For each component.
	components    int
	palette       [][3]byte
	pix           []byte      // The rows without the bytes that fill them.
	rows          int         // The number of complete rows.
	size          shape.Point // The size in the units of the user.
	pattern       int         // The number of the pattern, or a negative number for a picture.
}

// stride returns the number of bytes in a row.
func (i *streamImage) stride() int { return (i.width*i.bits*i.components + 7) / 8 }

// startImage is the operators "BeginImage" and "BeginRastPattern".
//
// Parameters:
//   - a: the attributes.
//   - pattern: the number of the pattern, or a negative number.
func (x *stream) startImage(a attributes, pattern int) error {
	i := &streamImage{width: a.integer(attrSourceWidth, 0), height: a.integer(attrSourceHeight, 0), pattern: pattern,
		bits: [4]int{1, 4, 8, 8}[a.integer(attrColorDepth, 0)&3], components: 1}
	x.image = nil
	if a.integer(attrColorMapping, 0) == 1 {
		i.palette = x.palette
	} else if x.space == streamRGB {
		i.components = 3
	}
	const longest = 1 << 16
	if i.width == 0 || i.height == 0 || i.width > longest || i.height > longest {
		return nil
	}
	if i.width*i.height > maxOutput/4 {
		return ErrSize
	}
	v := a[attrDestinationSize].numbers
	if len(v) < 2 {
		return nil
	}
	i.size = shape.Pt(v[0], v[1])
	x.image = i
	return nil
}

// readRows is the operators "ReadImage" and "ReadRastPattern".
//
// Parameters:
//   - a: the attributes.
//   - data: the rows.
func (x *stream) readRows(a attributes, data []byte) error {
	const (
		plain, runs, picture, delta = 0, 1, 2, 3
	)
	i := x.image
	if i == nil {
		return nil
	}
	i.rows = max(i.rows, min(a.integer(attrStartLine, i.rows), i.height))
	stride := i.stride()
	i.pix = append(i.pix, make([]byte, max(i.rows*stride-len(i.pix), 0))...)
	count := min(a.integer(attrBlockHeight, 0), i.height-i.rows)
	pad := max(a.integer(attrPadBytes, 4), 1)
	padded := (stride + pad - 1) / pad * pad
	switch a.integer(attrCompressMode, plain) {
	case runs:
		data, _ = unpackBits(data, padded*count)
	case picture:
		p, err := samples.JPEG(data, -1)
		if err != nil {
			return nil // A printer leaves the area white.
		}
		data = data[:0:0]
		for y := range min(count, p.Height) {
			row := make([]byte, padded)
			for at := range min(i.width*i.components, stride) {
				if column := at / i.components; column < p.Width {
					row[at] = p.Pix[(y*p.Width+column)*p.Components+min(at%i.components, p.Components-1)]
				}
			}
			data = append(data, row...)
		}
	case delta:
		var rows []byte
		row := make([]byte, padded)
		for range count {
			if len(data) < 2 {
				break
			}
			size := min(int(x.order.Uint16(data)), len(data)-2)
			row = append(unpackDelta(data[2:2+size], row), make([]byte, padded)...)[:padded]
			rows, data = append(rows, row...), data[2+size:]
		}
		data = rows
	}
	for ; count > 0 && len(data) >= stride; count-- {
		i.pix = append(i.pix, data[:stride]...)
		data = data[min(padded, len(data)):]
		i.rows++
	}
	return nil
}

// color returns the color of a pixel.
//
// Parameters:
//   - column, row: the position.
func (i *streamImage) color(column, row int) [3]byte {
	line := i.pix[row*i.stride():]
	if i.components == 3 && i.bits == 8 {
		return [3]byte(line[3*column:])
	}
	var c [3]byte
	for k := range i.components {
		at := (column*i.components + k) * i.bits
		v := int(line[at/8]) >> (8 - i.bits - at%8) & (1<<i.bits - 1)
		if i.palette != nil {
			return i.palette[min(v, len(i.palette)-1)]
		}
		c[k] = byte(v * math.MaxUint8 / (1<<i.bits - 1))
	}
	if i.components == 1 {
		c[1], c[2] = c[0], c[0]
	}
	return c
}

// blend changes the colors of pictures with a logical operation.
type blend struct {
	levels      [3][256]byte // The new intensity for each component and each intensity of the picture.
	clearWhite  bool         // A white pixel does not change the page.
	clearBlack  bool
	clearOthers bool
}

// newBlend calculates the effect of an operation. The colors are for a white page.
//
// Parameters:
//   - operation: the number of the operation.
//   - pattern: the color of the pattern.
//   - opaque: the white pixels of the picture hide the page.
func newBlend(operation int, pattern [3]byte, opaque bool) *blend {
	b := &blend{clearWhite: true, clearBlack: true}
	bit := func(pattern, source, page int) float64 {
		return float64(operation >> (pattern<<2 | source<<1 | page) & 1)
	}
	for c, t := range pattern {
		share := float64(t) / math.MaxUint8
		for v := range b.levels[c] {
			s := float64(v) / math.MaxUint8
			result := (1-share)*((1-s)*bit(0, 0, 1)+s*bit(0, 1, 1)) + share*((1-s)*bit(1, 0, 1)+s*bit(1, 1, 1))
			b.levels[c][v] = byte(math.Round(result * math.MaxUint8))
		}
		for source, clear := range []*bool{&b.clearBlack, &b.clearWhite} {
			for value := range 2 {
				if value == 0 && t < math.MaxUint8 || value == 1 && t > 0 {
					*clear = *clear && bit(value, source, 0) == 0 && bit(value, source, 1) == 1
				}
			}
		}
	}
	b.clearOthers = b.clearBlack && b.clearWhite
	b.clearWhite = b.clearWhite || !opaque
	return b
}

// apply returns the new color of a pixel. The second result is false if the pixel does not change the page.
func (b *blend) apply(c [3]byte) ([3]byte, bool) {
	if c == white && b.clearWhite || c == black && b.clearBlack || b.clearOthers {
		return white, false
	}
	return [3]byte{b.levels[0][c[0]], b.levels[1][c[1]], b.levels[2][c[2]]}, true
}

// endImage is the operators "EndImage" and "EndRastPattern".
func (x *stream) endImage() error {
	i := x.image
	x.image = nil
	if i == nil || i.rows == 0 || i.palette != nil && len(i.palette) == 0 {
		return nil
	}
	if i.pattern >= 0 {
		const largest = 1 << 20
		if i.width*i.rows > largest {
			return nil
		}
		t := &tile{width: i.width, height: i.rows, colors: make([][3]byte, 0, i.width*i.rows)}
		for y := range i.rows {
			for column := range i.width {
				t.colors = append(t.colors, i.color(column, y))
			}
		}
		if t = t.sized(i.size.X*x.unit.X, i.size.Y*x.unit.Y*float64(i.rows)/float64(i.height)); t.resolution.X > 0 && t.resolution.Y > 0 {
			x.tiles[i.pattern] = t
		}
		return nil
	}
	b := newBlend(x.operation, x.brush.average(), x.sourceOpaque)
	colors := &samples.Picture{Width: i.width, Height: i.rows, Components: 3, Pix: make([]byte, 3*i.width*i.rows)}
	var masks *samples.Picture
	for y := range i.rows {
		for column := range i.width {
			at := y*i.width + column
			c, visible := b.apply(i.color(column, y))
			copy(colors.Pix[3*at:], c[:])
			if !visible && masks == nil {
				masks = &samples.Picture{Width: i.width, Height: i.rows, Components: 1, Pix: make([]byte, i.width*i.rows)}
				for k := range at {
					masks.Pix[k] = math.MaxUint8
				}
			}
			if visible && masks != nil {
				masks.Pix[at] = math.MaxUint8
			}
		}
	}
	x.area = x.clip.area
	height := i.size.Y * float64(i.rows) / float64(i.height)
	return x.picture(colors, masks, shape.Matrix{i.size.X, 0, 0, -height, x.cursor.X, x.cursor.Y + height}.Then(x.matrix))
}
