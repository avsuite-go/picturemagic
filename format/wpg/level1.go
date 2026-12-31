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

// Changed: ported to Go from coders/wpg.c in ImageMagick 7.1.2-39.

package wpg

import (
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the types of the records in files of level 1.
const (
	recordBitmap         = 0x0b
	recordPalette        = 0x0e
	recordStart          = 0x0f
	recordEnd            = 0x10
	recordPostScript     = 0x11
	recordTurnedBitmap   = 0x14
	recordPostScriptMore = 0x1b
)

// postScriptHeader has the number of bytes before the program in the records with PostScript.
var postScriptHeader = map[byte]int{recordPostScript: 8, recordPostScriptMore: 60}

// These are the bits in the angle of a turned bitmap.
const (
	angleFlop    = 0x8000
	angleFlip    = 0x2000
	angleDegrees = 0x0fff
)

// unitsPerCentimeter is the number of units of the format in one centimeter.
const unitsPerCentimeter = 470

// level1 reads the files of WordPerfect 5.
type level1 struct{ *reader }

// record reads one record. The result is the position of the next record.
func (r *level1) record() (int, error) {
	kind, _ := r.Byte()
	size := r.length()
	next := r.Position() + size
	if next > r.Size() {
		return 0, invalid("record")
	}
	switch kind {
	case recordPalette:
		return next, r.readPalette(size, 3)
	case recordBitmap:
		return next, r.bitmap(0, raster.Page{})
	case recordTurnedBitmap:
		angle, left, bottom := int(r.Little16()), int(r.Little16()), int(r.Little16())
		right, top := int(r.Little16()), int(r.Little16())
		return next, r.bitmap(angle, raster.Page{Width: max(left-right, 0) / unitsPerCentimeter, Height: max(bottom-top, 0) / unitsPerCentimeter,
			X: left / unitsPerCentimeter, Y: bottom / unitsPerCentimeter})
	case recordPostScript, recordPostScriptMore:
		if size > postScriptHeader[kind] {
			return next, unsupported("PostScript in a file of WordPerfect")
		}
	}
	return next, nil
}

// bitmap reads a picture.
//
// Parameters:
//   - angle: the bits for the changes after that.
//   - page: the position of the picture after these changes.
func (r *level1) bitmap(angle int, page raster.Page) error {
	width, height, bits := int(r.Little16()), int(r.Little16()), int(r.Little16())
	x, y := float64(r.Little16()), float64(r.Little16())
	switch bits {
	case 1: // These pictures do not use the palette.
		r.palette = indexed.Ramp(2)
	case 2, 4, 8, trueColor:
	default:
		return invalid("number of bits")
	}
	c, err := r.newCanvas(width, height, bits, usualPalette)
	if err != nil {
		return err
	}
	if x != 0 && y != 0 {
		c.Resolution = raster.Resolution{X: x / unitsPerCentimeter, Y: y / unitsPerCentimeter, Unit: raster.PixelsPerCentimeter}
	}
	if err := unpack1(r.Source, c); err != nil {
		return err
	}
	if err := r.finish(c.Image, angle&angleFlop != 0, angle&angleFlip != 0, angle&angleDegrees); err != nil {
		return err
	}
	if page != (raster.Page{}) {
		r.images[len(r.images)-1].Page = page
	}
	return nil
}

// highBit selects the instructions that repeat a byte. The other bits are a number.
const highBit = 0x80

// unpack1 removes the compression of level 1.
//
// Parameters:
//   - s: the file.
//   - c: receives the bytes.
func unpack1(s *format.Source, c *canvas) error {
	for !c.full() {
		instruction, _ := s.Byte()
		count := int(instruction &^ highBit)
		switch {
		case instruction == highBit:
			white, _ := s.Byte()
			c.repeat(0xff, int(white))
		case instruction > highBit:
			b, _ := s.Byte()
			c.repeat(b, count)
		case count > 0:
			c.put(s.Next(count)...)
		default: // This repeats the last row.
			lines, _ := s.Byte()
			if c.x != 0 || c.y+int(lines) > c.Height() {
				return invalid("row")
			}
			for range lines {
				c.paint()
			}
		}
		if s.Short() {
			return invalid("pixels")
		}
	}
	return nil
}
