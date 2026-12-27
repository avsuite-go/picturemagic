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

// Changed: ported to Go from coders/xcf.c in ImageMagick 7.1.2-39.

// Package xcf reads the files of the program GIMP.
//
// The reader gives each layer as an image, and the first image is the lowest layer. As in ImageMagick, the samples must have 8 bits, and the
// reader does not know palettes, the compression with zlib, masks of layers, and groups.
package xcf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{
		Name: "XCF", Description: "GIMP image", Decode: decode,
		Detect: func(start []byte) bool {
			return len(start) >= len(signature) && bytes.EqualFold(start[:len(signature)], []byte(signature))
		},
	})
}

// signature is the start of a file. The version follows.
const signature = "gimp xcf"

// headerSize is the number of bytes of the signature and the version.
const headerSize = len(signature) + 6

// These are the types of an image.
const (
	typeRGB = iota
	typeGray
	typePalette
)

// These are the methods of compression that the reader knows.
const (
	compressNone = iota
	compressRuns
)

// These are the numbers of the properties. The reader ignores all other properties.
const (
	propertyEnd          = 0
	propertyPalette      = 1
	propertyOpacity      = 6
	propertyMode         = 7
	propertyVisible      = 8
	propertyOffsets      = 15
	propertyCompression  = 17
	propertyResolution   = 19
	propertyFloatOpacity = 33
)

const (
	gammaBytes = 150 // The code for samples with 8 bits and the usual curve.
	tile       = 64  // The number of columns and rows of a tile.
	largest    = 262144
)

// composeMethods has the composite methods for the modes of a layer. Modes that are not here use the method "Over".
var composeMethods = map[uint32]string{
	1: "Dissolve", 2: "DstOver", 3: "Multiply", 4: "Screen", 5: "Overlay", 6: "Difference", 7: "Add", 8: "ModulusSubtract", 9: "Darken",
	10: "Lighten", 11: "Hue", 12: "Saturate", 13: "Colorize", 15: "DivideDst", 16: "ColorDodge", 17: "ColorBurn", 18: "HardLight",
	19: "SoftLight", 23: "Overlay", 29: "DstOver", 30: "Multiply", 31: "Screen", 32: "Difference", 33: "Add", 34: "ModulusSubtract",
	35: "Darken", 36: "Lighten", 37: "Hue", 38: "Saturate", 39: "Colorize", 41: "DivideDst", 42: "ColorDodge", 43: "ColorBurn",
	44: "HardLight", 45: "SoftLight", 48: "VividLight", 49: "PinLight", 50: "LinearLight", 52: "Exclusion", 53: "LinearBurn", 54: "Darken",
	55: "Lighten",
}

// reader reads a file.
type reader struct {
	o           *format.DecodeOptions
	data        []byte
	version     int
	space       raster.Colorspace
	compression byte
	resolution  raster.Resolution
}

// part reads the data from a position in the file.
type part struct {
	*format.Source
	long bool // A position has 64 bits.
}

// at returns the part of the file that starts at a position.
func (r *reader) at(position int64) (part, error) {
	if position <= 0 || position >= int64(len(r.data)) {
		return part{}, corrupt("the position of the data")
	}
	return part{format.NewSource(r.data[position:]), r.version >= 11}, nil
}

// position reads a position in the file.
func (p part) position() int64 {
	if !p.long {
		return int64(p.Big32())
	}
	high := int64(p.Big32())
	return high<<32 | int64(p.Big32())
}

// float reads a number with 32 bits.
func (p part) float() float32 { return math.Float32frombits(p.Big32()) }

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// unsupported returns the error for a file that ImageMagick also does not read.
func unsupported(text string) error { return fmt.Errorf("%s: %w", text, format.ErrUnsupported) }

// decode reads all layers of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r := &reader{o: o, data: s.Next(s.Left())}
	if len(r.data) < headerSize || !bytes.EqualFold(r.data[:len(signature)], []byte(signature)) {
		return nil, corrupt("the header")
	}
	p := part{Source: format.NewSource(r.data[len(signature):])}
	for _, c := range p.Next(headerSize - len(signature))[2:] { // The text is " v" and three digits, or " file" for the version 0.
		if c < '0' || c > '9' {
			break
		}
		r.version = 10*r.version + int(c-'0')
	}
	p.long = r.version >= 11
	width, height, err := r.header(p)
	if err != nil {
		return nil, err
	}
	if err := r.properties(p); err != nil {
		return nil, err
	}
	var images []*raster.Image
	for {
		position := p.position()
		if p.Short() {
			return nil, corrupt("the list of layers")
		}
		if position == 0 {
			break
		}
		m, err := r.layer(position)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	if len(images) == 0 {
		m, err := r.image(width, height)
		if err != nil {
			return nil, err
		}
		fill(m, raster.Max)
		return []*raster.Image{m}, nil
	}
	slices.Reverse(images) // The file starts with the highest layer.
	return images, nil
}

// header reads the size and the type of the image.
func (r *reader) header(p part) (width, height int, err error) {
	width, height = int(p.Big32()), int(p.Big32())
	switch p.Big32() {
	case typeRGB:
		r.space = raster.SRGB
	case typeGray:
		r.space = raster.GRAY
	case typePalette:
		return 0, 0, unsupported("an image with a palette")
	default:
		return 0, 0, corrupt("the type of the image")
	}
	if r.version >= 4 {
		precision := p.Big32()
		if precision != gammaBytes && (precision != 0 || r.version != 4) && (precision != 100 || r.version >= 7) {
			return 0, 0, unsupported("samples that do not have 8 bits")
		}
	}
	if p.Short() || width > min(largest, len(r.data)) || height > min(largest, len(r.data)) {
		return 0, 0, corrupt("the size of the image")
	}
	return width, height, nil
}

// property reads the start of a property. The result is false after the last property, and at the end of the file.
func (p part) property() (kind, size uint32, more bool) {
	kind, size = p.Big32(), p.Big32()
	return kind, size, kind != propertyEnd && !p.Short()
}

// properties reads the properties of the file.
func (r *reader) properties(p part) error {
	for kind, size, more := p.property(); more; kind, size, more = p.property() {
		switch kind {
		case propertyPalette:
			p.Next(3 * int(p.Big32())) // Some versions of GIMP write an incorrect size for this property.
		case propertyCompression:
			if r.compression, _ = p.Byte(); r.compression > 3 {
				return corrupt("the method of compression")
			}
		case propertyResolution:
			x, y := p.float(), p.float()
			if correct := func(v float32) bool { return v >= 5e-3 && v <= 65536 }; correct(x) && correct(y) {
				r.resolution = raster.Resolution{X: float64(x), Y: float64(y), Unit: raster.PixelsPerInch}
			}
		default:
			p.Next(int(size))
		}
	}
	if p.Short() {
		return corrupt("the properties")
	}
	return nil
}

// image makes an image without contents.
func (r *reader) image(width, height int) (*raster.Image, error) {
	m, err := r.o.NewImage(width, height, r.space, raster.Alpha)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Compression, m.Resolution = 8, raster.CompressionNone, r.resolution
	if r.space == raster.GRAY {
		m.Type = raster.Grayscale
	}
	return m, nil
}

// fill sets all pixels to white.
//
// Parameters:
//   - m: the image.
//   - alpha: the alpha value.
func fill(m *raster.Image, alpha float32) {
	step := len(m.Channels())
	for i := range m.Pix {
		if m.Pix[i] = raster.Max; i%step == step-1 {
			m.Pix[i] = alpha
		}
	}
}

// layer reads a layer.
//
// Parameters:
//   - position: the position of its header.
func (r *reader) layer(position int64) (*raster.Image, error) {
	p, err := r.at(position)
	if err != nil {
		return nil, err
	}
	width, height := int(p.Big32()), int(p.Big32())
	p.Big32() // The type of the layer. The number of components below also tells this.
	name, _, _ := bytes.Cut(p.Next(int(p.Big32())), []byte{0})
	const longest = 1023
	name = name[:min(len(name), longest)]

	info, visible, opacity := &raster.Layer{Compose: "Over"}, false, 1.0
	page := raster.Page{Width: width, Height: height}
	for kind, size, more := p.property(); more; kind, size, more = p.property() {
		switch kind {
		case propertyOpacity:
			opacity = float64(p.Big32()) / 255
		case propertyFloatOpacity:
			opacity = float64(p.float())
		case propertyVisible:
			visible = p.Big32() != 0
		case propertyOffsets:
			page.X, page.Y = int(int32(p.Big32())), int(int32(p.Big32()))
		case propertyMode:
			if method, found := composeMethods[p.Big32()]; found {
				info.Compose = method
			}
		default:
			p.Next(int(size))
		}
	}
	tiles := p.position()
	if p.Short() || !(opacity >= 0 && opacity <= 1) || width > len(r.data) || height > len(r.data) {
		return nil, corrupt("the header of a layer")
	}
	m, err := r.image(width, height)
	if err != nil {
		return nil, err
	}
	if !visible {
		info.Compose = "None"
	}
	m.Layer, m.Page = info, page
	m.Properties.Set("label", string(name))
	if opacity != 1 {
		fill(m, float32(raster.Max*opacity))
	}
	return m, r.pixels(m, tiles, opacity)
}

// pixels reads the pixels of a layer.
//
// Parameters:
//   - m: the image of the layer.
//   - position: the position of the header for the pixels.
//   - opacity: the opacity of the layer, from 0 to 1.
func (r *reader) pixels(m *raster.Image, position int64, opacity float64) error {
	p, err := r.at(position)
	if err != nil {
		return err
	}
	p.Next(8) // The size, again.
	components, color := int(p.Big32()), len(m.Channels())-1
	if components != color && components != color+1 {
		return corrupt("the number of components")
	}
	// The other positions are for smaller copies, which the reader ignores.
	if p, err = r.at(p.position()); err != nil {
		return err
	}
	width, height := int(p.Big32()), int(p.Big32())
	if width == 0 || height == 0 || width > m.Width() || height > m.Height() {
		return corrupt("the size of a layer")
	}
	start := p.position()
	if start == 0 && !p.Short() {
		return nil // The layer has no contents.
	}
	samples := make([]byte, tile*tile*components)
	for top := 0; top < height; top += tile {
		for left := 0; left < width; left += tile {
			next := p.position()
			end := next
			if next == 0 {
				const most = tile * tile * 6 // A tile cannot have more data.
				end = start + most
			}
			from, err := r.at(start)
			if err != nil || p.Short() || next >= int64(len(r.data)) || end < start {
				return corrupt("the position of a tile")
			}
			columns, rows := min(tile, width-left), min(tile, height-top)
			samples := samples[:columns*rows*components]
			switch data := from.Next(min(int(end-start), from.Left())); r.compression {
			case compressNone:
				if copy(samples, data) != len(samples) {
					return corrupt("the pixels are not complete")
				}
			case compressRuns:
				if !expand(samples, data, components, int(end-start)) {
					return corrupt("the pixels are not correct")
				}
			default:
				return unsupported("the method of compression")
			}
			for y := range rows {
				put(m.Row(top + y)[left*(color+1):], samples[y*columns*components:][:columns*components], components, color, opacity)
			}
			start = next
		}
	}
	if start != 0 {
		return corrupt("the number of tiles")
	}
	return nil
}

// put writes a row of a tile to the image.
//
// Parameters:
//   - row: receives the pixels. Each pixel has the color and alpha.
//   - samples: the samples from the file.
//   - components: the number of samples for each pixel in the file.
//   - color: the number of these samples that are colors.
//   - opacity: the opacity of the layer.
func put(row []float32, samples []byte, components, color int, opacity float64) {
	for ; len(samples) > 0; samples, row = samples[components:], row[color+1:] {
		for i := range color {
			row[i] = raster.From8(samples[i])
		}
		alpha := raster.From8(255)
		if components > color {
			alpha = raster.From8(samples[color])
		}
		row[color] = float32(opacity * float64(alpha))
	}
}

// expand decodes the runs of a tile. The data have all samples of the first component, then those of the second component, and so on. The
// result is false if the data are not correct.
//
// Parameters:
//   - out: receives the samples, with the components of a pixel together.
//   - data: the runs.
//   - components: the number of components.
//   - limit: the number of bytes for the tile in the file. It can be more than the size of data.
func expand(out, data []byte, components, limit int) bool {
	// long reads the length of a long run.
	long := func(n int) (int, bool) {
		if n != 128 {
			return n, true
		}
		if len(data) < 2 {
			return 0, false
		}
		n = int(binary.BigEndian.Uint16(data))
		data = data[2:]
		return n, true
	}
	for component := range components {
		for i := component; i < len(out); {
			if len(data) == 0 {
				return false
			}
			code := int(data[0])
			data = data[1:]
			if code >= 128 { // The samples follow.
				n, complete := long(256 - code)
				if !complete || n < 1 || n > min(limit, len(data), (len(out)-i+components-1)/components) {
					return false
				}
				for _, v := range data[:n] {
					out[i] = v
					i += components
				}
				data = data[n:]
				continue
			}
			n, complete := long(code + 1) // One sample, which occurs many times.
			if !complete || len(data) == 0 || n > (len(out)-i+components-1)/components {
				return false
			}
			for range n {
				out[i] = data[0]
				i += components
			}
			data = data[1:]
		}
	}
	return true
}
