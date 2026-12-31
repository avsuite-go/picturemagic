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

// Changed: ported to Go from coders/sixel.c in ImageMagick 7.1.2-39.

// Package sixel reads and writes the pictures that some terminals show. A character has six pixels, one below the other.
package sixel

import (
	"bytes"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the numbers of the pixels in a character, and of the colors that a file can define.
const (
	band      = 6
	maxColors = 1024
)

// These are limits for damaged files: a small file can have a width or height of smallExtent, and a larger file that of its size.
const smallExtent = 4096

// These control characters start and stop the picture. Each of them has a form with 7 bits, and one with 8 bits.
const (
	escape = 0x1b
	start  = 0x90
	stop   = 0x9c
)

// init registers the names.
func init() {
	for _, name := range []string{"SIXEL", "SIX"} {
		format.Register(&format.Format{Name: name, Module: "SIXEL", Description: "DEC SIXEL Graphics Format", Single: true, Detect: detect,
			Decode: decode, Encode: encode})
	}
}

// detect tells if a file has this format. The parameter is the start of the file.
func detect(data []byte) bool {
	if len(data) > 0 && data[0] == start {
		data = data[1:]
	} else if bytes.HasPrefix(data, []byte{escape, 'P'}) {
		data = data[2:]
	} else {
		return false
	}
	return bytes.HasPrefix(bytes.TrimLeft(data, "0123456789;"), []byte("q"))
}

// percent makes a color from components from 0 to 100.
func percent(r, g, b int) [3]byte {
	scale := func(v int) byte { return byte((v*255 + 50) / 100) }
	return [3]byte{scale(r), scale(g), scale(b)}
}

// usualColors returns the colors that a terminal has before the file changes them.
func usualColors() [maxColors][3]byte {
	list := [maxColors][3]byte{percent(0, 0, 0), percent(20, 20, 80), percent(80, 13, 13), percent(20, 80, 20), percent(80, 20, 80),
		percent(20, 80, 80), percent(80, 80, 20), percent(53, 53, 53), percent(26, 26, 26), percent(33, 33, 60), percent(60, 26, 26),
		percent(33, 60, 33), percent(60, 33, 60), percent(33, 60, 60), percent(60, 60, 33), percent(80, 80, 80)}
	const cube, grays = 16, 16 + 6*6*6
	for i := cube; i < maxColors; i++ {
		switch n := i - cube; {
		case i < grays:
			list[i] = [3]byte{byte(n / 36 * 51), byte(n / 6 % 6 * 51), byte(n % 6 * 51)}
		case i < 256:
			v := byte((i - grays) * 11)
			list[i] = [3]byte{v, v, v}
		default:
			list[i] = [3]byte{255, 255, 255}
		}
	}
	return list
}

// fromHLS changes a color with integers, as ImageMagick does.
//
// Parameters:
//   - hue, light, saturation: the color, from 0 to 100.
func fromHLS(hue, light, saturation int) [3]byte {
	const largest = 100
	if saturation == 0 {
		v := byte(light * 255 / largest)
		return [3]byte{v, v, v}
	}
	high := light + saturation - (light*saturation+largest/2)/largest
	if light <= largest/2 {
		high = (light*(largest+saturation) + largest/2) / largest
	}
	low := 2*light - high
	component := func(hue int) byte {
		if hue < 0 {
			hue += largest
		}
		if hue > largest {
			hue -= largest
		}
		v := low
		switch {
		case hue < largest/6:
			v += ((high-low)*hue + largest/12) / (largest / 6)
		case hue < largest/2:
			v = high
		case hue < largest*2/3:
			v += ((high-low)*(largest*2/3-hue) + largest/12) / (largest / 6)
		}
		return byte((v*255 + largest/2) / largest)
	}
	return [3]byte{component(hue), component(hue - largest/3), component(hue + largest/3)}
}

// canvas has the number of the color for each pixel. The value 0 is a pixel without a color, and thus the numbers start at 1.
type canvas struct {
	numbers       []uint16
	width, height int
	limit         int // The largest width and height.
	o             *format.DecodeOptions
}

// grow makes the canvas larger, if necessary.
//
// Parameters:
//   - width, height: the size that is necessary.
//   - exact: do not reserve more memory for subsequent pixels.
func (c *canvas) grow(width, height int, exact bool) error {
	if width <= c.width && height <= c.height {
		return nil
	}
	if max(width, height) > c.limit {
		return fmt.Errorf("size: %w", format.ErrCorrupt)
	}
	larger := func(now, wanted int) int {
		if wanted <= now || exact {
			return max(now, wanted)
		}
		return max(2*now, wanted)
	}
	next := canvas{width: larger(c.width, width), height: larger(c.height, height), limit: c.limit, o: c.o}
	if err := c.o.Reserve(1, next.width, next.height, 1); err != nil {
		return err
	}
	next.numbers = make([]uint16, next.width*next.height)
	for y := range c.height {
		copy(next.numbers[y*next.width:], c.numbers[y*c.width:][:c.width])
	}
	*c = next
	return nil
}

// decoder has the state of a terminal that shows the picture.
type decoder struct {
	canvas
	data          []byte
	colors        [maxColors][3]byte
	color         int // The selected color.
	largest       int // The largest number of a color that the picture uses.
	x, y          int
	right, bottom int  // The size of the area with pixels.
	clear         bool // Pixels without a color are transparent.
}

// peek returns a byte of the file, or 0 after its end.
//
// Parameters:
//   - i: the number of bytes after the current position.
func (d *decoder) peek(i int) byte {
	if i < len(d.data) {
		return d.data[i]
	}
	return 0
}

// numbers reads the numbers after a command. There is a semicolon between two numbers. It returns not more than ten numbers.
//
// Parameters:
//   - skip: the number of bytes of the command.
func (d *decoder) parameters(skip int) []int {
	const most, limit = 10, 1<<31 - 1
	var list []int
	d.data = d.data[skip:]
	for {
		d.data = bytes.TrimLeft(d.data, " \t")
		value, digits := 0, 0
		for ; d.peek(digits) >= '0' && d.peek(digits) <= '9'; digits++ {
			value = min(value*10+int(d.data[digits]-'0'), limit)
		}
		if digits == 0 && d.peek(0) != ';' {
			return list
		}
		if len(list) < most {
			list = append(list, value)
		}
		d.data = bytes.TrimLeft(d.data[digits:], " \t")
		if d.peek(0) == ';' {
			d.data = d.data[1:]
		}
	}
}

// run does the commands of the file.
func (d *decoder) run() error {
	repeat := 1
	for d.peek(0) != 0 {
		c := d.data[0]
		short := c == escape // The command has two characters.
		switch {
		case short && d.peek(1) == 'P' || c == start:
			skip := 1
			if short {
				skip = 2
			}
			p := d.parameters(skip)
			if d.peek(0) == 'q' {
				d.data = d.data[1:]
				d.clear = len(p) > 1 && p[1] == 1
			}
		case short && d.peek(1) == '\\' || c == stop:
			return nil
		case c == '"': // The size of the picture.
			p := append(d.parameters(1), 0, 0, 0, 0)
			width, height := p[2]&0xffff, p[3]&0xffff
			if err := d.grow(width, height, true); err != nil {
				return err
			}
			if width > 0 {
				d.right = max(d.right, width)
			}
			if height > 0 {
				d.bottom = max(d.bottom, height)
			}
		case c == '!': // The subsequent character repeats.
			if p := d.parameters(1); len(p) > 0 && p[0] > 0 {
				repeat = p[0]
			}
		case c == '#':
			d.selectColor(d.parameters(1))
		case c == '$', c == '-': // The start of this row or of the subsequent row.
			d.data = d.data[1:]
			d.x, repeat = 0, 1
			if c == '-' {
				d.y += band
			}
		case c >= '?' && c < 0x80:
			d.data = d.data[1:]
			if err := d.draw(c-'?', repeat); err != nil {
				return err
			}
			repeat = 1
		default:
			d.data = d.data[1:]
		}
	}
	return nil
}

// selectColor selects a color, and changes it if there are components.
//
// Parameters:
//   - p: the number of the color, the type of the components, and the components.
func (d *decoder) selectColor(p []int) {
	if len(p) > 0 {
		d.color = min(p[0], maxColors-1)
	}
	if len(p) < 5 {
		return
	}
	first, second, third := p[2], min(p[3], 100), min(p[4], 100)
	switch p[1] {
	case 1:
		d.colors[d.color] = fromHLS(min(first, 360)*100/360, second, third)
	case 2:
		d.colors[d.color] = percent(min(first, 100), second, third)
	}
}

// draw shows a character.
//
// Parameters:
//   - bits: the pixels. The lowest bit is the pixel at the top.
//   - repeat: the number of equal characters.
func (d *decoder) draw(bits byte, repeat int) error {
	if err := d.grow(d.x+repeat, d.y+band, false); err != nil {
		return err
	}
	d.largest = max(d.largest, d.color)
	for i := range band {
		if bits>>i&1 == 0 {
			continue
		}
		row := d.canvas.numbers[(d.y+i)*d.width+d.x:]
		for x := range repeat {
			row[x] = uint16(d.color + 1)
		}
		d.right, d.bottom = max(d.right, d.x+repeat), max(d.bottom, d.y+i+1)
	}
	d.x += repeat
	return nil
}

// decode reads the picture. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Size() == 0 {
		return nil, fmt.Errorf("header: %w", format.ErrCorrupt)
	}
	const smallest = 2 // There are three colors or more.
	d := decoder{canvas: canvas{limit: max(s.Size(), smallExtent), o: o}, data: s.Next(s.Left()), colors: usualColors(), largest: smallest}
	if err := d.grow(1, 1, true); err != nil {
		return nil, err
	}
	if err := d.run(); err != nil {
		return nil, err
	}
	return d.image()
}

// image makes the image from the canvas.
func (d *decoder) image() ([]*raster.Image, error) {
	width, height := max(d.right, 1), max(d.bottom, 1)
	palette := make([]raster.Color, d.largest+1, d.largest+2)
	for i := range palette {
		c := d.colors[i]
		palette[i] = raster.Color{Red: raster.From8(c[0]), Green: raster.From8(c[1]), Blue: raster.From8(c[2]), Alpha: raster.Max}
	}
	empty, isClear := uint16(0), false // The color for the pixels without a color.
	if d.clear {
		empty = uint16(len(palette))
	}
	rows := make([][]uint16, height)
	for y := range rows {
		rows[y] = d.canvas.numbers[y*d.width:][:width]
		for x, v := range rows[y] {
			if v == 0 {
				rows[y][x], isClear = empty, isClear || d.clear
			} else {
				rows[y][x] = v - 1
			}
		}
	}
	var more []raster.Channel
	if isClear {
		palette, more = append(palette, raster.Color{}), append(more, raster.Alpha)
	}
	m, painter, err := indexed.NewImage(d.o, width, height, palette, more...)
	if err != nil {
		return nil, err
	}
	for y, numbers := range rows {
		indexed.Paint(painter, m.Row(y), numbers)
	}
	return []*raster.Image{m}, nil
}
