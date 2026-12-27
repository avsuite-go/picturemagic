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

// Changed: ported to Go from coders/pict.c in ImageMagick 7.1.2-39.

package pict

import (
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// readTile reads an image, and puts it on the canvas if it has a description of its pixels.
//
// Parameters:
//   - op: the number of the command.
func (d *decoder) readTile(op int) error {
	direct := op == opDirect || op == opDirectRegion
	rowSize := 0
	if direct {
		d.skip(6)
	} else {
		rowSize = int(d.Big16())
	}
	described := direct || rowSize&hasPalette != 0
	var err error
	if d.frame, err = d.readRectangle(); err != nil {
		return err
	}
	pixels := pixmap{bits: 1, components: 1, depth: d.canvas.Depth}
	if described {
		if pixels, err = d.readPixmap(); err != nil {
			return err
		}
	}
	var palette []raster.Color
	if !direct {
		palette = d.readPalette(described)
	}
	if d.Short() {
		return corrupt("the description of an image")
	}
	source, err := d.readRectangle()
	if err != nil {
		return err
	}
	destination, err := d.readRectangle()
	if err != nil {
		return err
	}
	d.Big16()
	if op == opBitsRegion || op == opPackedRegion || op == opDirectRegion {
		n, err := d.readLength()
		if err != nil {
			return err
		}
		d.skip(n - 2)
	}
	width, height := d.frame.width(), d.frame.height()
	if width == 0 || height == 0 {
		width, height = d.canvas.Width(), d.canvas.Height() // ImageMagick then makes a copy of the canvas.
	}
	if width*height/8 > d.Size() {
		return corrupt("the size of an image")
	}
	tile, err := d.newTile(width, height, &pixels, palette)
	if err != nil {
		return err
	}
	data, err := d.unpack(tile, rowSize&^hasPalette, pixels.bits)
	if err != nil {
		return err
	}
	if d.hasJPEG || d.Short() || !described {
		return nil
	}
	fill(tile, data, &pixels)
	if source.width() != destination.width() || source.height() != destination.height() {
		if destination.width() == 0 || destination.height() == 0 {
			return corrupt("the size of an image")
		}
		if err := d.options.Reserve(1, destination.width(), destination.height(), len(tile.Channels())); err != nil {
			return err
		}
		if tile, err = transform.Resize(tile, destination.width(), destination.height(), transform.FilterOptions{}); err != nil {
			return err
		}
	}
	return d.draw(tile, destination)
}

// gray returns an opaque color with equal components.
func gray(v float32) raster.Color { return raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max} }

// readPalette reads the colors of an image.
//
// Parameters:
//   - described: tells that the file has a palette. If not, the colors are white and black.
func (d *decoder) readPalette(described bool) []raster.Color {
	if !described {
		return []raster.Color{raster.White, gray(0)}
	}
	d.Big32()
	ordered := d.Big16()&0x8000 != 0
	palette := make([]raster.Color, int(d.Big16())+1)
	for i := range palette {
		palette[i] = gray(float32(float64(i) * (raster.Max / float64(max(len(palette)-1, 1)))))
	}
	for i := range palette {
		k := int(d.Big16()) % len(palette)
		if ordered {
			k = i
		}
		c := &palette[k]
		c.Red, c.Green, c.Blue = raster.From16(d.Big16()), raster.From16(d.Big16()), raster.From16(d.Big16())
	}
	return palette
}

// newTile makes an empty image.
//
// Parameters:
//   - width, height: the size.
//   - p: the description of the pixels.
//   - palette: the colors, or nil if each pixel has its own color.
func (d *decoder) newTile(width, height int, p *pixmap, palette []raster.Color) (*raster.Image, error) {
	var more []raster.Channel
	if p.components == 4 {
		more = append(more, raster.Alpha)
	}
	if palette != nil {
		more = append(more, raster.Index)
	}
	tile, err := d.options.NewImage(width, height, d.canvas.Space, more...)
	if err != nil {
		return nil, err
	}
	tile.Depth, tile.Resolution, tile.Palette = p.depth, p.resolution, palette
	if p.components == 4 {
		tile.FillAlpha(raster.Max, true)
	}
	return tile, nil
}

// expand changes a group of bytes to one byte for each pixel or component.
//
// Parameters:
//   - to: the buffer for the result.
//   - from: the bytes.
//   - bits: the number of bits of a pixel. The result for an unusual number is zeros.
func expand(to, from []byte, bits int) []byte {
	switch bits {
	case 8, 16, 32:
		return from
	case 1, 2, 4:
		to = to[:0]
		for _, b := range from {
			for shift := 8 - bits; shift >= 0; shift -= bits {
				to = append(to, b>>shift&(1<<bits-1))
			}
		}
		return to
	}
	clear(to[:len(from)])
	return to[:len(from)]
}

// unpack decompresses the pixels of an image. The rows of the result are not always adjacent.
//
// Parameters:
//   - tile: the image.
//   - rowSize: the number of bytes of a row before the compression, or 0 if it is the smallest possible number.
//   - bits: the number of bits of a pixel.
func (d *decoder) unpack(tile *raster.Image, rowSize, bits int) ([]byte, error) {
	width, unit := tile.Width(), 1
	stored := width // The number of bytes of a row in the memory.
	if bits == 16 {
		width, unit = 2*width, 2
	} else if bits == 32 && tile.Has(raster.Alpha) {
		width *= 4
	} else if bits == 32 {
		width *= 3
	}
	if stored = max(width, stored); tile.Palette == nil {
		stored = max(stored, 4*tile.Width())
	}
	if rowSize == 0 {
		rowSize = width
	}
	pixels, buffer := make([]byte, stored*tile.Height()), make([]byte, 8*256)
	if rowSize < narrow {
		for y := range tile.Height() {
			row := d.Next(rowSize)
			if row == nil {
				return nil, corrupt("the pixels of an image")
			}
			copy(pixels[y*width:], expand(buffer, row, bits))
		}
		return pixels, nil
	}
	longest := 0xff
	if rowSize > wide {
		longest = 0xffff
	}
	packed := make([]byte, longest+2*256+2) // A run can use the bytes after the end of a row. They come from the rows before it.
	for y := range tile.Height() {
		n := d.rowLength(rowSize)
		row := d.Next(n)
		if n < 1 || row == nil {
			return nil, corrupt("the pixels of an image")
		}
		copy(packed, row)
		for at, offset := 0, y*width; at < n; {
			count := int(packed[at]) + 1
			at++
			if packed[at-1]&0x80 == 0 {
				part := expand(buffer, packed[at:at+count*unit], bits)
				copy(pixels[min(offset, len(pixels)):], part)
				offset += len(part)
				at += count * unit
				continue
			}
			part := expand(buffer, packed[at:at+unit], bits)
			for range 258 - count {
				copy(pixels[min(offset, len(pixels)):], part)
				offset += len(part)
			}
			at += unit
		}
	}
	return pixels, nil
}

// fill gives the pixels to an image.
//
// Parameters:
//   - tile: the image.
//   - data: the result of the function unpack.
//   - p: the description of the pixels.
func fill(tile *raster.Image, data []byte, p *pixmap) {
	width, at := tile.Width(), 0
	red, green, blue := tile.ColorOffsets()
	alpha, index := tile.Offset(raster.Alpha), tile.Offset(raster.Index)
	step := len(tile.Channels())
	for y := range tile.Height() {
		for row := tile.Row(y); len(row) > 0; row = row[step:] {
			switch {
			case index >= 0:
				number := int(data[at])
				if number >= len(tile.Palette) {
					number = 0
				}
				c := tile.Palette[number]
				row[index], row[red], row[green], row[blue] = float32(number), c.Red, c.Green, c.Blue
			case p.bits == 16: // Each component has five bits.
				high, low := data[at], data[at+1]
				row[red], row[green], row[blue] = raster.From8(high&0x7c<<1), raster.From8(high<<6|low&0xe0>>2), raster.From8(low&0x1f<<3)
				at++
			default: // The components of a row are not adjacent.
				first := at
				if alpha >= 0 {
					row[alpha] = raster.From8(data[at])
					first += width
				}
				row[red], row[green], row[blue] = raster.From8(data[first]), raster.From8(data[first+width]), raster.From8(data[first+2*width])
			}
			at++
		}
		if index < 0 && p.bits != 16 {
			at += (p.components - 1) * width
		}
	}
}
