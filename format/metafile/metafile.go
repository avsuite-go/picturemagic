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

// Package metafile reads the drawings of Windows: the formats WMF, WMZ and EMF.
//
// A file is a list of calls to the drawing functions of Windows. The package changes them to a drawing in the language MVG, and the package
// mvg makes the image from it. Refer to DETAILS.md for the limits.
package metafile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"unicode/utf16"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/gzipped"
	"github.com/avsuite-go/picturemagic/format/mvg"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// usualDensity is the number of pixels for an inch if the options do not give it.
const usualDensity = 72

// The drawing has the positions of the pixels. This is the usual resolution of the language MVG, but the size of texts is in points.
const (
	drawingDensity = 96
	pointsInInch   = 72
)

func init() {
	for _, f := range []*format.Format{
		{Name: "WMF", Description: "Windows Meta File", MIME: "image/x-wmf", Detect: isWMF, Single: true, Decode: decodeWMF},
		{Name: "WMZ", Description: "Compressed Windows Meta File", MIME: "image/x-wmz", Module: "WMF", Single: true, Decode: decodeWMF},
		{Name: "EMF", Description: "Windows Enhanced Meta File", MIME: "image/x-emf", Detect: isEMF, Single: true, Decode: decodeEMF},
	} {
		format.Register(f)
	}
}

// fields has the bytes of a record. A field after the end of the record has the value 0.
type fields []byte

// from returns the bytes after a position.
func (f fields) from(position int) fields {
	if position < 0 || position > len(f) {
		return nil
	}
	return f[position:]
}

// part returns a number of bytes from a position, or nil if there are not sufficient bytes.
func (f fields) part(position, count int) fields {
	if rest := f.from(position); count >= 0 && count <= len(rest) {
		return rest[:count:count]
	}
	return nil
}

// word returns the 16 bits at a position.
func (f fields) word(position int) uint16 {
	if b := f.part(position, 2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

// long returns the 32 bits at a position.
func (f fields) long(position int) uint32 {
	if b := f.part(position, 4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

// integer returns the number with 32 bits and a sign at a position.
func (f fields) integer(position int) int { return int(int32(f.long(position))) }

// float returns the number with a decimal point at a position.
func (f fields) float(position int) float64 { return float64(math.Float32frombits(f.long(position))) }

// point returns the position with two numbers of 32 bits.
func (f fields) point(position int) draw.Point {
	return draw.Point{X: float64(f.integer(position)), Y: float64(f.integer(position + 4))}
}

// shortPoint returns the position with two numbers of 16 bits.
func (f fields) shortPoint(position int) draw.Point {
	return draw.Point{X: float64(int16(f.word(position))), Y: float64(int16(f.word(position + 2)))}
}

// box returns the area with four numbers of 32 bits.
func (f fields) box(position int) rectangle {
	return newRectangle(f.point(position), f.point(position+8))
}

// points returns a list of positions. If the record is too short, the list is shorter.
//
// Parameters:
//   - position: the start of the list.
//   - count: the number of positions.
//   - short: the numbers have 16 bits.
func (f fields) points(position, count int, short bool) []draw.Point {
	read, size := f.point, 8
	if short {
		read, size = f.shortPoint, 4
	}
	result := make([]draw.Point, 0, min(max(count, 0), len(f.from(position))/size))
	for i := range cap(result) {
		result = append(result, read(position+i*size))
	}
	return result
}

// text returns the characters of a text with two bytes for each unit. The text ends at the byte 0.
func (f fields) text() []rune {
	units := make([]uint16, len(f)/2)
	for i := range units {
		if units[i] = f.word(2 * i); units[i] == 0 {
			units = units[:i]
			break
		}
	}
	return utf16.Decode(units)
}

// density returns the number of pixels for an inch in the options.
func density(o *format.DecodeOptions) draw.Point {
	text, _ := o.Defines.Get("density")
	g, flags := geometry.Parse(text)
	if flags&geometry.HasHeight == 0 {
		g.Sigma = g.Rho
	}
	if !(g.Rho > 0) || !(g.Sigma > 0) {
		g.Rho, g.Sigma = usualDensity, usualDensity
	}
	return draw.Point{X: g.Rho, Y: g.Sigma}
}

// render makes the image from the drawing of a player.
func (p *player) render() ([]*raster.Image, error) {
	p.closeClip()
	if p.drawing.Len() > maxText {
		return nil, format.ErrLimit
	}
	options := *p.DecodeOptions
	options.Defines = p.Defines.Clone()
	options.Defines.Set("size", fmt.Sprintf("%.0fx%.0f", p.size.X, p.size.Y))
	options.Defines.Set("density", strconv.Itoa(drawingDensity))
	m, err := mvg.Render("push graphic-context\n"+p.drawing.String()+"pop graphic-context\n", &options, mvg.Reader(&options))
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// open decompresses a file.
func open(s *format.Source) (fields, error) {
	data, err := gzipped.Expand(s.Next(s.Left()))
	return data, err
}

// tolerate returns nil for an error that only has an effect on one record, such as a bitmap that is not correct.
func tolerate(err error) error {
	if errors.Is(err, format.ErrLimit) || errors.Is(err, draw.ErrText) {
		return err
	}
	return nil
}

// keep puts an object into the table of the file.
//
// Parameters:
//   - number: the position. A negative number selects the first empty position.
//   - o: the object.
func (p *player) keep(number int, o object) {
	const largest = 1 << 16
	if number < 0 {
		if number = slices.Index(p.objects, nil); number < 0 {
			number = len(p.objects)
		}
	}
	if number >= largest {
		return
	}
	for len(p.objects) <= number {
		p.objects = append(p.objects, nil)
	}
	p.objects[number] = o
}

// object returns an object from the table, or nil.
func (p *player) object(number int) object {
	if number < 0 || number >= len(p.objects) {
		return nil
	}
	return p.objects[number]
}

// split changes a list of points to outlines.
//
// Parameters:
//   - points: the points of all contours.
//   - counts: the number of points of each contour.
//   - closed: adds a line from the last point of each contour to the first one.
func split(points []draw.Point, counts []int, closed bool) (o outline) {
	for _, n := range counts {
		if n < 0 || n > len(points) {
			break
		}
		o = append(o, polygon(points[:n], closed)...)
		points = points[n:]
	}
	return o
}

// curves returns the curves for a list of control points and ends.
func curves(points []draw.Point) (parts []part) {
	for ; len(points) >= 3; points = points[3:] {
		parts = append(parts, part(points[:3:3]))
	}
	return parts
}

// lines returns lines to the points.
func lines(points []draw.Point) []part {
	parts := make([]part, len(points))
	for i := range points {
		parts[i] = part(points[i : i+1 : i+1])
	}
	return parts
}
