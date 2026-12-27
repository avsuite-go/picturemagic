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
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the images in a picture.
	"github.com/avsuite-go/picturemagic/raster"
)

// lengths has the number of bytes that follow each of the first commands. The value -1 is for a command with two bytes, which some
// programs use as the number of bytes that follow. ImageMagick ignores this number.
var lengths = [...]int{
	0x00: 0, 0, 8, 2, 1, 2, 4, 4, 2, 8, 8, 4, 4, 2, 4, 4,
	0x10: 8, 1, 0, 0, 0, 2, 2, 0, 0, 0, 6, 6, 0, 6, 0, 6,
	0x20: 8, 4, 6, 2, -1, -1, -1, -1, 0, 0, 0, 0, -1, -1, -1, -1,
	0x30: 8, 8, 8, 8, 8, 8, 8, 8, 0, 0, 0, 0, 0, 0, 0, 0,
	0x40: 8, 8, 8, 8, 8, 8, 8, 8, 0, 0, 0, 0, 0, 0, 0, 0,
	0x50: 8, 8, 8, 8, 8, 8, 8, 8, 0, 0, 0, 0, 0, 0, 0, 0,
	0x60: 12, 12, 12, 12, 12, 12, 12, 12, 4, 4, 4, 4, 4, 4, 4, 4,
	0x92: -1, -1, -1, -1, -1, -1,
	0x9c: -1, -1, -1, -1,
	0xa0: 2, 0,
}

// decoder reads a picture.
type decoder struct {
	*format.Source
	options *format.DecodeOptions
	canvas  *raster.Image
	version byte
	frame   rectangle // The last rectangle of a command.
	hasJPEG bool      // The canvas has a JPEG image. ImageMagick then ignores the other images.
}

// skip goes to a later position. If there are not sufficient bytes, it goes to the end.
//
// Parameters:
//   - n: the number of bytes. The function ignores a negative number.
func (d *decoder) skip(n int) { d.Next(max(n, 0)) }

// readLength reads the number of bytes of a part of the file.
func (d *decoder) readLength() (int, error) {
	n := int(d.Big16())
	if n > d.Size() {
		return 0, corrupt("the size of a command")
	}
	return n, nil
}

// readRectangle reads a rectangle. Negative positions are errors.
func (d *decoder) readRectangle() (rectangle, error) {
	next := func() int { return int(int16(d.Big16())) }
	r := rectangle{next(), next(), next(), next()}
	if d.Short() || r.top|r.left|r.bottom|r.right < 0 || r.width() < 0 || r.height() < 0 {
		return r, corrupt("a rectangle")
	}
	return r, nil
}

// readPixmap reads the description of the pixels of an image.
func (d *decoder) readPixmap() (pixmap, error) {
	d.skip(8) // The version, and the type and the size of the compression.
	x := d.Big32() >> 16
	y := d.Big32() >> 16
	d.Big16()
	p := pixmap{
		resolution: raster.Resolution{X: float64(x), Y: float64(y), Unit: raster.PixelsPerInch},
		bits:       int(d.Big16()), components: int(d.Big16()), depth: int(d.Big16()),
	}
	d.skip(12) // The distance between the planes, the table, and a reserved number.
	if d.Short() || p.bits < 1 || p.bits > 32 || p.components < 1 || p.components > 4 || p.depth < 1 || p.depth > 32 {
		return p, corrupt("the description of an image")
	}
	return p, nil
}

// decode reads the picture. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	d := decoder{Source: s, options: o}
	if err := d.readHeader(); err != nil {
		return nil, err
	}
	for !d.Short() {
		if done, err := d.command(); err != nil {
			return nil, err
		} else if done {
			break
		}
	}
	return []*raster.Image{d.canvas}, nil
}

// readHeader reads the start of the picture and makes the canvas.
func (d *decoder) readHeader() error {
	// Some files start directly with the lower 16 bits of their size.
	if start := d.Next(2); start != nil && int(binary.BigEndian.Uint16(start)) != d.Size()&0xffff {
		if rest := d.Next(2); string(start)+string(rest) != shortName {
			d.skip(headerSize - len(shortName))
		}
		d.Big16()
	}
	var err error
	if d.frame, err = d.readRectangle(); err != nil {
		return err
	}
	op := byte(0)
	for found := true; op == 0 && found; {
		op, found = d.Byte()
	}
	d.version, _ = d.Byte()
	if op != 0x11 || d.version != 1 && d.version != 2 {
		return corrupt("the version")
	}
	if d.version == 2 {
		if b, _ := d.Byte(); b != 0xff {
			return corrupt("the version")
		}
	}
	if d.canvas, err = d.newCanvas(d.frame); err != nil {
		return err
	}
	d.canvas.Depth = 8
	d.canvas.Resolution = raster.Resolution{X: usualDensity, Y: usualDensity}
	return nil
}

// newCanvas makes a black canvas. It keeps the information of the canvas before it.
//
// Parameters:
//   - r: has the size of the canvas.
func (d *decoder) newCanvas(r rectangle) (*raster.Image, error) {
	if r.width() == 0 || r.height() == 0 {
		return nil, corrupt("the size of the picture")
	}
	if d.canvas == nil {
		return d.options.NewImage(r.width(), r.height(), raster.SRGB)
	}
	if err := d.options.Reserve(1, r.width(), r.height(), len(d.canvas.Channels())); err != nil {
		return nil, err
	}
	return d.canvas.NewLike(r.width(), r.height())
}

// command reads one command. The first result tells if the picture is complete.
func (d *decoder) command() (bool, error) {
	op := 0
	if (d.Size()-d.Left())%2 != 0 || d.version == 1 {
		b, found := d.Byte()
		if op = int(b); !found {
			return true, nil
		}
	}
	if d.version == 2 { // The commands start at an even position.
		op = int(d.Big16())
	}
	switch {
	case op <= opComment:
		return false, d.basicCommand(op)
	case op == opEnd, op == 0xffff:
		return true, nil
	case op == opHeader:
		d.skip(24)
	case op == opJPEG:
		return false, d.readJPEG()
	case op >= 0x100 && op < 0x8000:
		d.skip(op >> 7)
	case op >= 0xd0 && op < 0x100, op > 0x80ff:
		n, err := d.readLength()
		d.skip(n)
		return false, err
	}
	return false, nil
}

// basicCommand reads the data of a command with a number up to [opComment].
//
// Parameters:
//   - op: the number.
func (d *decoder) basicCommand(op int) error {
	switch {
	case op == opClip:
		return d.clip()
	case op >= opBackPattern && op <= opFillPattern:
		return d.skipPattern()
	case op == opBackColor:
		b := &d.canvas.Background
		b.Red, b.Green, b.Blue = raster.From16(d.Big16()), raster.From16(d.Big16()), raster.From16(d.Big16())
	case op >= opFramePolygon && op <= opLastPolygon:
		n, err := d.readLength()
		d.skip(n - 2)
		return err
	case op == opBits, op == opBitsRegion, op >= opPacked && op <= opDirectRegion:
		return d.readTile(op)
	case op == opComment:
		return d.readComment()
	case lengths[op] < 0:
		d.Big16()
	default:
		d.skip(lengths[op])
	}
	return nil
}

// clip reads the region that the picture uses. If it is a rectangle, the canvas gets its size.
func (d *decoder) clip() error {
	n, err := d.readLength()
	if err != nil {
		return err
	}
	if n != 10 {
		d.skip(n - 2)
		return nil
	}
	if d.frame, err = d.readRectangle(); err != nil {
		return err
	}
	d.canvas, err = d.newCanvas(d.frame)
	return err
}

// skipPattern reads a pattern for lines or areas. Only the resolution has an effect.
func (d *decoder) skipPattern() error {
	kind := d.Big16()
	d.skip(8)
	switch kind {
	case 1:
	case 2: // A dithered color.
		d.skip(5)
		return nil
	default:
		return corrupt("the type of a pattern")
	}
	if _, err := d.readLength(); err != nil {
		return err
	}
	var err error
	if d.frame, err = d.readRectangle(); err != nil {
		return err
	}
	p, err := d.readPixmap()
	if err != nil {
		return err
	}
	d.canvas.Depth, d.canvas.Resolution = p.depth, p.resolution
	d.skip(6)
	size, err := d.readLength()
	if err != nil {
		return err
	}
	d.skip(4 * (size + 1))
	// ImageMagick uses the number of colors as the number of bytes in a row, and exchanges the width and the height.
	width, height := d.frame.height(), d.frame.width()
	if p.bits <= 8 {
		size &= 0x7fff
	} else if p.bits == 16 {
		width *= 2
	}
	if size == 0 {
		size = width
	}
	if size < narrow {
		d.skip(size * height)
		return nil
	}
	for y := 0; y < height && !d.Short(); y++ {
		n := d.rowLength(size)
		if n < 0 || n > d.Size() {
			return corrupt("the size of a row")
		}
		d.skip(n)
	}
	return nil
}

// rowLength reads the number of bytes of a compressed row. The result is -1 if there is only one byte for the number and it is
// missing.
//
// Parameters:
//   - size: the number of bytes of the row without compression.
func (d *decoder) rowLength(size int) int {
	if size > wide {
		return int(d.Big16())
	}
	if b, found := d.Byte(); found {
		return int(b)
	}
	return -1
}

// readComment reads a comment, which can have a profile.
func (d *decoder) readComment() error {
	kind := d.Big16()
	n, err := d.readLength()
	if err != nil || n == 0 {
		return err
	}
	d.Big32()
	if n <= 4 {
		return nil
	}
	data := d.Next(n - 4)
	if data == nil {
		return corrupt("a comment")
	}
	switch kind {
	case commentICC:
		d.canvas.SetProfile("icc", data)
	case commentIPTC:
		d.canvas.SetProfile("iptc", data)
	}
	return nil
}

// readJPEG puts a JPEG image on the canvas. If the canvas is too small, it becomes larger.
func (d *decoder) readJPEG() error {
	d.hasJPEG = true
	n := int(d.Big32())
	if n > d.Size() {
		return corrupt("the size of a JPEG image")
	}
	if n <= jpegDescription {
		return nil
	}
	d.skip(24)
	var err error
	if d.frame, err = d.readRectangle(); err != nil {
		return err
	}
	d.skip(122)
	data := d.Next(n - jpegDescription)
	if data == nil {
		return corrupt("the size of a JPEG image")
	}
	images, err := format.Find("JPEG").Decode(format.NewSource(data), &format.DecodeOptions{Limits: d.options.Limits})
	if err != nil {
		return fmt.Errorf("a JPEG image: %w", err)
	}
	tile, before := images[0], d.canvas
	size := rectangle{
		right:  max(before.Width(), d.frame.left+tile.Width()),
		bottom: max(before.Height(), d.frame.top+tile.Height()),
	}
	if size.right != before.Width() || size.bottom != before.Height() {
		if d.canvas, err = d.newCanvas(size); err != nil {
			return err
		}
		if d.canvas, err = composite.Apply(d.canvas, before, composite.Copy, composite.Options{}); err != nil {
			return err
		}
	}
	if d.canvas.Space != tile.Space {
		if d.canvas, err = colors.Convert(d.canvas, tile.Space, colors.Options{}); err != nil {
			return err
		}
	}
	if err := d.draw(tile, d.frame); err != nil {
		return err
	}
	d.canvas.Compression = tile.Compression
	return nil
}

// draw puts an image on the canvas.
//
// Parameters:
//   - tile: the image.
//   - to: has the position on the canvas.
func (d *decoder) draw(tile *raster.Image, to rectangle) error {
	m, err := composite.Apply(d.canvas, tile, composite.Copy, composite.Options{X: to.left, Y: to.top})
	if err == nil {
		d.canvas = m
	}
	return err
}
