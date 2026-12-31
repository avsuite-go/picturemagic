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

package metafile

import (
	"encoding/binary"
	"math"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/bmp" // The bitmaps in a file have the format DIB.
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// These are the raster operations that this package can do. The operation tells how a bitmap, a brush and the image make the new pixels.
const (
	copySource         = 0x00cc0020
	copyInvertedSource = 0x00330008
	andSource          = 0x008800c6
	orSource           = 0x00ee0086
	xorSource          = 0x00660046
	copyBrush          = 0x00f00021
	setBlack           = 0x00000042
	setWhite           = 0x00ff0062
	invertImage        = 0x00550009
)

// methods has the method of the command "image" for each operation with a bitmap.
var methods = map[uint32]string{copySource: "Over", copyInvertedSource: "Over", andSource: "Multiply", orSource: "Screen", xorSource: "Exclusion"}

// blend has the settings for a bitmap that is partially transparent.
type blend struct {
	opacity  float32 // From 0 to 1.
	hasAlpha bool    // The bitmap has an alpha channel, and its colors include the alpha.
	key      color   // This color is transparent.
	hasKey   bool
}

// usePalette tells that the color table of a bitmap has the numbers of colors in the current palette.
const usePalette = 1

// bitmap reads a bitmap.
//
// Parameters:
//   - header: the header and the color table.
//   - pixels: the pixels. If they are nil, they come after the color table.
//   - usage: the type of the color table.
//   - b: the settings for transparent pixels, or nil.
func (p *player) bitmap(header, pixels []byte, usage uint32, b *blend) (*raster.Image, error) {
	const coreSize, usualSize = 12, 40
	const bitfields = 3
	little := binary.LittleEndian
	if len(header) < coreSize {
		return nil, format.ErrCorrupt
	}
	size, fresh, step := int(little.Uint32(header)), make([]byte, usualSize), 4
	switch {
	case size == coreSize: // The version for OS/2 has shorter fields and three bytes for a color.
		little.PutUint32(fresh[4:], uint32(little.Uint16(header[4:])))
		little.PutUint32(fresh[8:], uint32(little.Uint16(header[6:])))
		copy(fresh[12:16], header[8:12])
		step = 3
	case size >= usualSize && len(header) >= size:
		copy(fresh, header[:usualSize])
	default:
		return nil, format.ErrCorrupt
	}
	little.PutUint32(fresh, usualSize)
	depth, position := int(little.Uint16(fresh[14:])), size
	if little.Uint32(fresh[16:]) == bitfields {
		if len(header) < usualSize+12 {
			return nil, format.ErrCorrupt
		}
		fresh = append(fresh, header[usualSize:usualSize+12]...)
		position = max(position, usualSize+12)
	}
	colors := int(little.Uint32(fresh[32:]))
	if depth < 16 && (colors <= 0 || colors > 1<<depth) {
		colors = 1 << depth
	}
	if usage == usePalette {
		step = 2
	}
	if colors < 0 || colors > 1<<8 || position+colors*step > len(header) {
		if depth < 16 {
			return nil, format.ErrCorrupt
		}
		colors = 0
	}
	if depth < 16 {
		little.PutUint32(fresh[32:], uint32(colors))
		for i := range colors {
			entry := header[position+i*step:]
			if usage != usePalette {
				fresh = append(fresh, entry[0], entry[1], entry[2], 0)
				continue
			}
			c := color(0)
			if n := int(little.Uint16(entry)); n < len(p.palette) {
				c = p.palette[n]
			}
			fresh = append(fresh, byte(c>>16), byte(c>>8), byte(c), 0)
		}
	}
	if pixels == nil {
		pixels = header[position+colors*step:]
	}
	options := *p.DecodeOptions
	options.Defines = raster.Properties{}
	images, err := format.Decode(append(fresh, pixels...), "DIB:", &options)
	if err != nil {
		return nil, err
	}
	return blended(images[0], depth, b)
}

// blended changes the alpha channel of a bitmap.
//
// Parameters:
//   - m: the bitmap.
//   - depth: the number of bits for a pixel.
//   - b: the settings, or nil for a bitmap without transparent pixels.
func blended(m *raster.Image, depth int, b *blend) (*raster.Image, error) {
	hasAlpha := b != nil && b.hasAlpha && depth == 32
	m, err := m.Direct(true, true)
	if err != nil {
		return nil, err
	}
	if !hasAlpha {
		m.FillAlpha(raster.Max, false)
	}
	if b == nil {
		return m, nil
	}
	red, green, blue := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	key := [3]float32{raster.From8(byte(b.key)), raster.From8(byte(b.key >> 8)), raster.From8(byte(b.key >> 16))}
	m.EachPixel(func(pixel []float32) {
		if b.hasKey && [3]float32{pixel[red], pixel[green], pixel[blue]} == key {
			pixel[alpha] = 0
			return
		}
		if v := pixel[alpha]; hasAlpha && v > 0 {
			for _, i := range [...]int{red, green, blue} {
				pixel[i] = min(pixel[i]*raster.Max/v, raster.Max)
			}
		}
		pixel[alpha] *= b.opacity
	})
	return m, nil
}

// oldBitmap reads a bitmap without a color table, which is for a specified device. Only bitmaps with one, 24 or 32 bits are possible.
//
// Parameters:
//   - data: the bitmap with its header.
//   - skip: the number of bytes between the header and the pixels.
func (p *player) oldBitmap(data []byte, skip int) (*raster.Image, error) {
	const headerSize = 10
	little := binary.LittleEndian
	if len(data) < headerSize+skip {
		return nil, format.ErrCorrupt
	}
	width, height, stride := int(little.Uint16(data[2:])), int(little.Uint16(data[4:])), int(little.Uint16(data[6:]))
	planes, depth := data[8], int(data[9])
	data = data[headerSize+skip:]
	if planes != 1 || depth != 1 && depth != 24 && depth != 32 {
		return nil, format.ErrUnsupported
	}
	if stride < (width*depth+7)/8 || len(data) < stride*height {
		return nil, format.ErrCorrupt
	}
	header := make([]byte, 40, 48)
	for i, v := range []int{40, width, -height, 1 | depth<<16} {
		little.PutUint32(header[4*i:], uint32(int32(v)))
	}
	if depth == 1 {
		for _, c := range []color{p.textColor, p.backColor} {
			header = append(header, byte(c>>16), byte(c>>8), byte(c), 0)
		}
	}
	size := (width*depth + 31) / 32 * 4 // The rows of the other format have a multiple of 4 bytes.
	pixels := make([]byte, size*height)
	for y := range height {
		copy(pixels[y*size:(y+1)*size], data[y*stride:(y+1)*stride])
	}
	return p.bitmap(header, pixels, 0, nil)
}

// transfer has the parameters for the copy of a bitmap to the image.
type transfer struct {
	at, size       draw.Point // The area in the file. A negative size mirrors the bitmap.
	source         draw.Point // The top left corner of the part of the bitmap.
	sourceSize     draw.Point // The value 0 selects the full bitmap.
	operation      uint32
	fromBottom     bool // The position in the bitmap counts from the bottom.
	header, pixels []byte
	usage          uint32
	blend          *blend
	bitmap         *raster.Image // Replaces the header and the pixels.
}

// put copies a bitmap to the image, or fills an area if the operation does not use the bitmap.
func (p *player) put(t transfer) error {
	area := rectangle{t.at.X, t.at.Y, t.at.X + t.size.X, t.at.Y + t.size.Y}
	switch t.operation {
	case copyBrush:
		p.area([]rectangle{p.device(area)}, p.brush)
	case setBlack:
		p.area([]rectangle{p.device(area)}, &brush{color: black})
	case setWhite:
		p.area([]rectangle{p.device(area)}, &brush{color: white})
	}
	method, found := methods[t.operation]
	if !found || t.bitmap == nil && len(t.header) == 0 || t.size.X == 0 || t.size.Y == 0 {
		return nil
	}
	m, err := t.bitmap, error(nil)
	if m == nil {
		if m, err = p.bitmap(t.header, t.pixels, t.usage, t.blend); err != nil {
			return err
		}
	}
	if t.operation == copyInvertedSource {
		red, green, blue := m.ColorOffsets()
		m.EachPixel(func(pixel []float32) {
			for _, i := range [...]int{red, green, blue} {
				pixel[i] = raster.Max - pixel[i]
			}
		})
	}
	return p.stamp(m, &t, method)
}

// isTopDown tells if the first row of a bitmap is at the top. The height in the header is then negative.
func isTopDown(header fields) bool { return header.long(0) >= 40 && header.integer(8) < 0 }

// stamp writes a bitmap into the drawing.
//
// Parameters:
//   - m: the bitmap.
//   - t: the parameters.
//   - method: the method of the command "image".
func (p *player) stamp(m *raster.Image, t *transfer, method string) error {
	a := p.matrix()
	corner := a.Apply(t.at)
	x, y := draw.Point{X: float64(a.SX * t.size.X), Y: float64(a.RX * t.size.X)}, draw.Point{X: float64(a.RY * t.size.Y), Y: float64(a.SY * t.size.Y)}
	isTurned := math.Abs(x.Y) > 1e-6 || math.Abs(y.X) > 1e-6
	mirrorX, mirrorY := x.X < 0 && !isTurned, y.Y < 0 && !isTurned
	source := newRectangle(t.source, draw.Point{X: t.source.X + t.sourceSize.X, Y: t.source.Y + t.sourceSize.Y})
	if t.sourceSize.X == 0 || t.sourceSize.Y == 0 {
		source = rectangle{0, 0, float64(m.Width()), float64(m.Height())}
	}
	if t.fromBottom && !isTopDown(t.header) {
		source.top, source.bottom = float64(m.Height())-source.bottom, float64(m.Height())-source.top
	}
	end := draw.Point{X: corner.X + x.X + y.X, Y: corner.Y + x.Y + y.Y}
	r := newRectangle(corner, end)
	mirrorX, mirrorY = mirrorX != (t.sourceSize.X < 0), mirrorY != (t.sourceSize.Y < 0)
	if !isTurned {
		p.reduce(&r, &source, mirrorX, mirrorY)
	}
	m, err := piece(m, source, mirrorX, mirrorY)
	if m == nil || err != nil {
		return err
	}
	left, top := math.Round(r.left), math.Round(r.top)
	width, height := max(math.Round(r.right)-left, 1), max(math.Round(r.bottom)-top, 1)
	if !p.begin(polygon(r.corners(), true), 0) {
		return nil
	}
	defer p.end()
	address, err := dataAddress(m)
	if err != nil {
		return err
	}
	if isTurned {
		w, h := max(math.Round(math.Hypot(x.X, x.Y)), 1), max(math.Round(math.Hypot(y.X, y.Y)), 1)
		p.line("affine %g,%g,%g,%g,%s", x.X/w, y.X/h, x.Y/w, y.Y/h, position(corner))
		left, top, width, height = 0, 0, w, h
	}
	p.line("image %s %s,%s %s,%s \"%s\"", method, number(left), number(top), number(width), number(height), address)
	return nil
}

// reduce removes the invisible parts of a bitmap that is much larger than the image.
//
// Parameters:
//   - area: the area on the image.
//   - source: the area in the bitmap.
//   - mirrorX, mirrorY: the sides of the bitmap are exchanged.
func (p *player) reduce(area, source *rectangle, mirrorX, mirrorY bool) {
	const usual = 4
	width, height := area.right-area.left, area.bottom-area.top
	if width*height <= usual*p.size.X*p.size.Y {
		return
	}
	cut := func(low, high, from, to *float64, size float64, mirror bool) {
		step := (*high - *low) / (*to - *from) // The size of a pixel of the bitmap.
		before, after := math.Floor(max(-*low, 0)/step), math.Floor(max(*high-size, 0)/step)
		*low, *high = *low+float64(before*step), *high-float64(after*step)
		if mirror {
			before, after = after, before
		}
		*from, *to = *from+before, *to-after
	}
	cut(&area.left, &area.right, &source.left, &source.right, p.size.X, mirrorX)
	cut(&area.top, &area.bottom, &source.top, &source.bottom, p.size.Y, mirrorY)
}

// piece returns a part of a bitmap, or nil if the part is empty.
//
// Parameters:
//   - m: the bitmap.
//   - r: the area of the part.
//   - mirrorX, mirrorY: exchange the sides.
func piece(m *raster.Image, r rectangle, mirrorX, mirrorY bool) (*raster.Image, error) {
	width, height := float64(m.Width()), float64(m.Height())
	left, top := int(max(math.Floor(r.left), 0)), int(max(math.Floor(r.top), 0))
	right, bottom := int(min(math.Ceil(r.right), width)), int(min(math.Ceil(r.bottom), height))
	if left >= right || top >= bottom {
		return nil, nil
	}
	var err error
	if right-left != m.Width() || bottom-top != m.Height() {
		m, err = transform.Crop(m, right-left, bottom-top, left, top)
	}
	if err == nil && mirrorX {
		m, err = transform.Flop(m)
	}
	if err == nil && mirrorY {
		m, err = transform.Flip(m)
	}
	return m, err
}
