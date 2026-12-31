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

// Changed: ported to Go from coders/ase.c in ImageMagick 7.1.2-39.

package ase

import (
	"bytes"
	"io"
	"slices"

	"github.com/klauspost/compress/zlib"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the largest numbers of frames and layers, and the largest size of a side.
const (
	maxFrames = 4096
	maxLayers = 65536
	maxSide   = 16384
)

// layer has the settings of a layer.
type layer struct {
	flags   byte
	opacity float64
}

// cel is the picture of a layer in one frame.
type cel struct {
	x, y    int
	opacity float64
	kind    uint16
	data    []byte // The size and the pixels.
}

// place is the position of a picture in the sprite.
type place struct{ frame, layer int }

// reader has the state for a sprite.
type reader struct {
	*format.DecodeOptions
	width, height int
	pixelSize     int  // The number of bytes of a pixel.
	transparent   byte // The number of the color for the pixels without a picture.
	hasOpacity    bool // The opacity of the layers is correct.

	canvas  []byte // The pixels of the frame.
	palette [256]raster.Color
	colors  int
	layers  []layer
	cels    map[place]cel
}

// decode reads all frames. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	header := s.Next(headerSize)
	if header == nil || !hasMark(header) {
		return nil, invalid("header")
	}
	depth := int(little.Uint16(header[12:]))
	r := &reader{DecodeOptions: o, width: int(little.Uint16(header[8:])), height: int(little.Uint16(header[10:])), pixelSize: depth / 8,
		transparent: header[28], hasOpacity: header[14]&1 != 0, cels: map[place]cel{}}
	frames := int(little.Uint16(header[6:]))
	if min(r.width, r.height, frames) == 0 || max(r.width, r.height) > maxSide || frames > maxFrames ||
		depth != indexedDepth && depth != grayDepth && depth != colorDepth || int64(little.Uint32(header)) > int64(s.Size()) {
		return nil, invalid("header")
	}
	r.colors = copy(r.palette[:], indexed.Ramp(len(r.palette)))
	r.canvas = make([]byte, r.width*r.height*r.pixelSize)
	images := make([]*raster.Image, 0, min(frames, s.Left()/frameSize))
	for i := range frames {
		frame := s.Next(frameSize)
		if frame == nil || little.Uint16(frame[4:]) != frameMark {
			return nil, invalid("frame")
		}
		if err := r.frame(s, i, frame); err != nil {
			return nil, err
		}
		m, err := r.image()
		if err != nil {
			return nil, err
		}
		m.Animation = raster.Animation{Delay: int(little.Uint16(frame[8:])), Ticks: milliseconds, Dispose: raster.DisposeBackground}
		images = append(images, m)
	}
	return images, nil
}

// frame reads the chunks of a frame, and puts its pictures on the canvas.
//
// Parameters:
//   - s: the file after the header of the frame.
//   - number: the number of the frame.
//   - header: the header of the frame.
func (r *reader) frame(s *format.Source, number int, header []byte) error {
	clear(r.canvas)
	if r.pixelSize == 1 && r.transparent != 0 {
		for i := range r.canvas {
			r.canvas[i] = r.transparent
		}
	}
	count := little.Uint32(header[12:]) // Old programs have only the number with 16 bits.
	if count == 0 {
		count = uint32(little.Uint16(header[6:]))
	}
	for range count {
		start := s.Next(chunkSize)
		if start == nil {
			return invalid("chunk")
		}
		size := little.Uint32(start)
		if size < chunkSize || int64(size-chunkSize) > int64(s.Left()) {
			return invalid("chunk")
		}
		data := s.Next(int(size - chunkSize))
		switch little.Uint16(start[4:]) {
		case layerChunk:
			r.addLayer(data)
		case paletteChunk:
			r.readPalette(data)
		case celChunk:
			if len(data) == 0 {
				continue
			}
			if err := r.addCel(number, data); err != nil {
				return err
			}
		}
	}
	return nil
}

// addLayer reads a chunk with the settings of a layer.
func (r *reader) addLayer(data []byte) {
	if len(data) == 0 || len(r.layers) >= maxLayers {
		return
	}
	l := layer{flags: visibleLayer, opacity: 1} // A chunk that is too short is also a layer. Then the numbers of the subsequent layers are correct.
	if len(data) >= 18 {
		l.flags = data[0]
		if r.hasOpacity {
			l.opacity = float64(data[12]) / 255
		}
	}
	r.layers = append(r.layers, l)
}

// readPalette changes some or all colors.
func (r *reader) readPalette(data []byte) {
	const start = 20
	if len(data) < start {
		return
	}
	count, first, last := int64(little.Uint32(data)), int64(little.Uint32(data[4:])), int64(little.Uint32(data[8:]))
	if last < int64(len(r.palette)) {
		count = max(count, last+1)
	}
	if count > 0 && count <= int64(len(r.palette)) {
		r.colors = int(count)
	}
	data = data[start:]
	for i := first; i <= min(last, int64(len(r.palette))-1) && len(data) >= 6; i++ {
		r.palette[i] = raster.Color{Red: raster.From8(data[2]), Green: raster.From8(data[3]), Blue: raster.From8(data[4]), Alpha: raster.From8(data[5])}
		hasName := data[0]&1 != 0
		if data = data[6:]; hasName {
			if len(data) < 2 {
				return
			}
			data = data[min(2+int(little.Uint16(data)), len(data)):]
		}
	}
}

// addCel reads a chunk with a picture, and puts the picture on the canvas if its layer is visible.
//
// Parameters:
//   - frame: the number of the frame.
//   - data: the chunk.
func (r *reader) addCel(frame int, data []byte) error {
	if len(data) < 16 {
		return invalid("picture")
	}
	at := place{frame, int(little.Uint16(data))}
	c := cel{x: int(int16(little.Uint16(data[2:]))), y: int(int16(little.Uint16(data[4:]))), opacity: float64(data[6]) / 255,
		kind: little.Uint16(data[7:]), data: data[16:]}
	switch c.kind {
	case linkedCel:
		if len(c.data) < 2 {
			return invalid("picture")
		}
		found := false
		if c, found = r.cels[place{int(little.Uint16(c.data)), at.layer}]; !found {
			return nil
		}
	case rawCel, compressedCel:
		if len(c.data) < 4 {
			return invalid("picture")
		}
	default:
		return nil
	}
	if _, found := r.cels[at]; !found {
		r.cels[at] = c
	}
	l := layer{flags: visibleLayer, opacity: 1}
	if at.layer < len(r.layers) {
		l = r.layers[at.layer]
	}
	if l.flags&visibleLayer == 0 {
		return nil
	}
	return r.draw(c, l.opacity*c.opacity)
}

// draw puts a picture on the canvas.
//
// Parameters:
//   - c: the picture.
//   - opacity: the opacity of the picture and its layer, from 0 to 1.
func (r *reader) draw(c cel, opacity float64) error {
	width, height := int(little.Uint16(c.data)), int(little.Uint16(c.data[2:]))
	stride := width * r.pixelSize
	if stride*height == 0 {
		return invalid("picture")
	}
	var source io.Reader = bytes.NewReader(c.data[4:])
	if c.kind == compressedCel {
		z, err := zlib.NewReader(source)
		if err != nil {
			return invalid("compressed picture")
		}
		defer z.Close()
		source = z
	}
	// The part of each row that is on the canvas.
	left, right := max(-c.x, 0), min(width, r.width-c.x)
	line := make([]byte, stride)
	for y := range min(height, r.height-c.y) {
		if _, err := io.ReadFull(source, line); err != nil {
			return invalid("pixels")
		}
		if row := c.y + y; left < right && row >= 0 {
			target := r.canvas[(row*r.width+c.x+left)*r.pixelSize:]
			r.blend(target, line[left*r.pixelSize:right*r.pixelSize], opacity)
		}
	}
	return nil
}

// blend puts a part of a row in front of the canvas.
//
// Parameters:
//   - target: the pixels of the canvas.
//   - source: the pixels of the picture.
//   - opacity: the opacity of the picture.
func (r *reader) blend(target, source []byte, opacity float64) {
	if r.pixelSize == 1 {
		for i, v := range source { // A mix of two colors is not possible.
			if v != r.transparent && opacity >= 0.5 {
				target[i] = v
			}
		}
		return
	}
	colors := r.pixelSize - 1 // The last byte of a pixel is alpha.
	for ; len(source) > 0; source, target = source[r.pixelSize:], target[r.pixelSize:] {
		front, back := float64(float64(source[colors])/255)*opacity, float64(target[colors])/255
		switch front {
		case 0:
			continue
		case 1:
			copy(target, source[:r.pixelSize])
			continue
		}
		behind := float64(back * (1 - front))
		alpha := front + behind
		for c := range colors {
			target[c] = byte((float64(float64(source[c])*front)+float64(float64(target[c])*behind))/alpha + 0.5)
		}
		target[colors] = byte(float64(alpha*255) + 0.5)
	}
}

// hasBackground tells if a visible layer is the background. The transparent color is opaque in this layer.
func (r *reader) hasBackground() bool {
	for _, l := range r.layers {
		if l.flags&(visibleLayer|backgroundLayer) == visibleLayer|backgroundLayer {
			return true
		}
	}
	return false
}

// image makes an image from the canvas.
func (r *reader) image() (*raster.Image, error) {
	if r.pixelSize == 1 {
		colors := slices.Clone(r.palette[:r.colors])
		if int(r.transparent) < r.colors && !r.hasBackground() {
			colors[r.transparent].Alpha = 0
		}
		m, painter, err := indexed.NewImage(r.DecodeOptions, r.width, r.height, colors, raster.Alpha)
		if err != nil {
			return nil, err
		}
		for y := range r.height {
			indexed.Paint(painter, m.Row(y), r.canvas[y*r.width:(y+1)*r.width])
		}
		return m, nil
	}
	m, err := r.NewImage(r.width, r.height, raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	source := r.canvas
	for i := 0; i < len(m.Pix); i, source = i+4, source[r.pixelSize:] {
		red, green, blue, alpha := source[0], source[0], source[0], source[r.pixelSize-1]
		if r.pixelSize == 4 {
			green, blue = source[1], source[2]
		}
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = raster.From8(red), raster.From8(green), raster.From8(blue), raster.From8(alpha)
	}
	return m, nil
}
