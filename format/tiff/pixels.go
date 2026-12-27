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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// loader puts the samples of a file into an image.
type loader struct {
	*page
	image *raster.Image
	space raster.Colorspace
	more  []raster.Channel // The channels after the colors.

	sources    []int // For each channel of the image, the number of the sample in the file, or -1 if there is none.
	alphaName  string
	associated bool
	unpack     func(dst []float32, src []byte)
	video      *video // The conversion of YCbCr, or nil.
}

// newLoader selects the channels of the image, and the samples of the file for them.
//
// Parameters:
//   - p: the information from the directory.
//   - defines: the settings of the caller.
func newLoader(p *page, defines *raster.Properties) (*loader, error) {
	l := &loader{page: p, space: raster.SRGB}
	colors := p.samples - len(p.extras) // The number of samples with colors.
	needed := 3
	switch p.photometric {
	case whiteIsZero, blackIsZero, photoLogL:
		l.space, needed = raster.GRAY, 1
	case photoInks:
		l.space, needed = raster.CMYK, 4
	case photoIndex:
		needed = 1
	case photoLab:
		l.space = raster.Lab
	case photoYCbCr:
		if p.toRGB {
			break
		}
		var err error
		if l.video, err = newVideo(p); err != nil {
			return nil, err
		}
	}
	// ImageMagick also reads color images with only one or two samples. Then only the first component is there.
	if colors < needed && p.samples > 2 || colors < 1 {
		return nil, corrupt("the number of the samples")
	}
	if colors < needed && l.video != nil {
		return nil, corrupt("the number of the samples")
	}
	if p.isLog() && (p.photometric != photoLogL && p.photometric != photoLogLuv || p.blockSamples() != needed) ||
		p.photometric == photoLogLuv && !p.isLog() {
		return nil, fmt.Errorf("these samples for the logarithm of the luminance: %w", format.ErrUnsupported)
	}
	for i := range l.space.Channels() {
		switch {
		case p.photometric == photoIndex:
			l.sources = append(l.sources, -1) // The colors come from the palette.
		case i < colors && (i == 0 || colors >= needed):
			l.sources = append(l.sources, i)
		default:
			l.sources = append(l.sources, -1)
		}
	}
	l.findAlpha(colors, defines)
	if p.photometric == photoIndex {
		l.more, l.sources = append(l.more, raster.Index), append(l.sources, 0)
	}
	l.unpack = l.unpacker()
	if p.format == formatFloat {
		l.unpack = withoutNaN(l.unpack)
	}
	return l, nil
}

// findAlpha finds the first sample with an alpha channel.
//
// Parameters:
//   - colors: the number of the first sample after the colors.
//   - defines: the settings of the caller. The setting "tiff:assume-alpha" uses a sample whose function is not known.
func (l *loader) findAlpha(colors int, defines *raster.Properties) {
	i := slices.IndexFunc(l.extras, func(v int) bool { return v == extraAssociated || v == extraUnassociated })
	assume, _ := defines.Get("tiff:assume-alpha")
	switch {
	case i >= 0 && l.extras[i] == extraAssociated:
		l.alphaName, l.associated = "associated", true
	case i >= 0:
		l.alphaName = "unassociated"
	case len(l.extras) > 0 && isTrue(assume):
		i, l.alphaName = 0, "unspecified"
	default:
		return
	}
	l.more, l.sources = append(l.more, raster.Alpha), append(l.sources, colors+i)
}

// isTrue tells if a setting has one of the words for "yes".
func isTrue(text string) bool {
	return slices.Contains([]string{"true", "on", "yes", "1"}, strings.ToLower(text))
}

// isFalse tells if a setting has one of the words for "no".
func isFalse(text string) bool {
	return slices.Contains([]string{"false", "off", "no", "0"}, strings.ToLower(text))
}

// hasAlpha tells if the image has an alpha channel.
func (l *loader) hasAlpha() bool { return l.alphaName != "" }

// imageType returns the type for [raster.Image.Type].
func (l *loader) imageType() raster.Type {
	switch {
	case l.space == raster.GRAY && l.bits == 1:
		return raster.Bilevel
	case l.space == raster.GRAY:
		return raster.Grayscale
	case l.photometric == photoIndex:
		return raster.Paletted
	case l.space == raster.CMYK:
		return raster.ColorSeparation
	default:
		return raster.TrueColor
	}
}

// put copies the pixels of a block into the image.
//
// Parameters:
//   - data: the block without compression.
//   - row: memory for the samples of one row.
//   - x, y: the position of the block in the image.
//   - plane: the number of the first sample in the block.
func (l *loader) put(data []byte, row []float32, x, y, plane int) {
	width, height := min(l.blockWidth, l.width-x), min(l.blockHeight, l.height-y)
	n, samples := len(l.sources), l.blockSamples()
	if l.video != nil && !l.separate {
		l.video.put(l.image, data, x, y, width, height, l.blockWidth)
		return
	}
	rowBytes := l.size(l.blockWidth, 1)
	// If the image has the same samples as the file, no copy is necessary.
	direct := samples == n
	for i, s := range l.sources {
		direct = direct && i == s
	}
	for ; height > 0; height, y, data = height-1, y+1, data[rowBytes:] {
		out := l.image.Row(y)[x*n : (x+width)*n]
		if direct {
			l.unpack(out, data)
			continue
		}
		in := row[:width*samples]
		l.unpack(in, data)
		for to, from := range l.sources {
			if from -= plane; from < 0 || from >= samples {
				continue
			}
			for ; from < len(in); from, to = from+samples, to+n {
				out[to] = in[from]
			}
		}
	}
}

// unpacker returns the function that changes the bytes of a block to samples.
func (l *loader) unpacker() func(dst []float32, src []byte) {
	if l.photometric == photoIndex {
		return func(dst []float32, src []byte) {
			eachInteger(l.bits, src, len(dst), func(i int, v uint32) { dst[i] = float32(v) })
		}
	}
	switch float := l.format == formatFloat; {
	case l.isLog():
		return raster.Layout{Depth: 8}.Unpacker()
	case float && l.bits == 24:
		return func(dst []float32, src []byte) {
			for i := range dst {
				v := uint32(src[3*i]) | uint32(src[3*i+1])<<8 | uint32(src[3*i+2])<<16
				dst[i] = limited(raster.Max * from24(v))
			}
		}
	case float && l.bits == 64:
		return func(dst []float32, src []byte) {
			for i := range dst {
				dst[i] = float32(raster.Max * math.Float64frombits(binary.LittleEndian.Uint64(src[8*i:])))
			}
		}
	case l.bits == 8 || l.bits == 16 || l.bits == 32:
		return raster.Layout{Depth: l.bits, Float: float && l.bits > 8, LittleEndian: true}.Unpacker()
	}
	limit := raster.DepthMax(l.bits)
	return func(dst []float32, src []byte) {
		eachInteger(l.bits, src, len(dst), func(i int, v uint32) { dst[i] = raster.FromRange(uint64(v), limit) })
	}
}

// withoutNaN returns a function that gives 0 for a sample that is not a number.
//
// Parameters:
//   - unpack: the function that gives the samples.
func withoutNaN(unpack func(dst []float32, src []byte)) func(dst []float32, src []byte) {
	return func(dst []float32, src []byte) {
		unpack(dst, src)
		for i, v := range dst {
			if v != v {
				dst[i] = 0
			}
		}
	}
}

// limited returns a number in the range of the floating-point numbers with 32 bits.
func limited(v float64) float32 { return float32(max(-math.MaxFloat32, min(v, math.MaxFloat32))) }

// from24 returns the value of a floating-point number with 24 bits. It has 1 bit for the sign, 7 bits for the exponent, and 16 bits
// for the fraction.
func from24(v uint32) float64 {
	sign, exponent, fraction := v>>23<<31, v>>16&0x7f, v&0xffff
	switch exponent {
	case 0:
		if fraction == 0 {
			break
		}
		// The number is too small for the usual exponents. Move the first bit with the value 1 out of the fraction.
		exponent = 127 - 62
		for ; fraction&0x10000 == 0; fraction <<= 1 {
			exponent--
		}
		fraction &= 0xffff
	case 0x7f:
		exponent = 0xff
	default:
		exponent += 127 - 63
	}
	return float64(math.Float32frombits(sign | exponent<<23 | fraction<<7))
}

// eachInteger calls a function for the integers in a row. An integer with 8, 16 or 32 bits has its low bits first. All other
// integers have no space between them, and their high bits are first.
//
// Parameters:
//   - bits: the number of bits of an integer, from 1 to 32.
//   - src: the bytes.
//   - n: the number of integers.
//   - f: the function. It gets the number of the integer and its value.
func eachInteger(bits int, src []byte, n int, f func(i int, v uint32)) {
	switch bits {
	case 8:
		for i, v := range src[:n] {
			f(i, uint32(v))
		}
	case 16:
		for i := range n {
			f(i, uint32(binary.LittleEndian.Uint16(src[2*i:])))
		}
	case 32:
		for i := range n {
			f(i, binary.LittleEndian.Uint32(src[4*i:]))
		}
	default:
		var window uint64
		filled, mask := 0, uint64(1)<<bits-1
		for i := range n {
			for filled < bits {
				window = window<<8 | uint64(src[0])
				src = src[1:]
				filled += 8
			}
			filled -= bits
			f(i, uint32(window>>filled&mask))
		}
	}
}

// finish changes the samples to the values that an image has. It gets the colors from the palette, changes the sign of a gray image
// where 0 is white, and removes the alpha value from the colors.
func (l *loader) finish() {
	m := l.image
	var steps []func(p []float32)
	n, alpha, index := len(m.Channels()), m.Offset(raster.Alpha), m.Offset(raster.Index)
	switch {
	case l.photometric == photoIndex:
		m.Palette = l.palette()
		steps = append(steps, func(p []float32) {
			c := &m.Palette[int(p[index])]
			p[0], p[1], p[2] = c.Red, c.Green, c.Blue
		})
		if alpha >= 0 { // Only the index keeps the integer of the file.
			limit := raster.DepthMax(l.bits)
			steps = append(steps, func(p []float32) { p[alpha] = raster.FromRange(uint64(p[alpha]), limit) })
		}
	case l.photometric == whiteIsZero:
		steps = append(steps, func(p []float32) { p[0] = raster.Max - p[0] })
	case l.video != nil && l.separate:
		steps = append(steps, l.video.change)
	}
	if l.associated {
		colors := len(m.Space.Channels())
		steps = append(steps, func(p []float32) {
			factor := reciprocal(1.0 / raster.Max * float64(p[alpha]))
			for i := range p[:colors] {
				p[i] = float32(factor * float64(p[i]))
			}
		})
	}
	if l.photometric == photoLab {
		steps = append(steps, func(p []float32) { p[1], p[2] = fromSigned(p[1]), fromSigned(p[2]) })
	}
	if len(steps) == 0 {
		return
	}
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			for row := m.Row(y); len(row) >= n; row = row[n:] {
				for _, step := range steps {
					step(row[:n:n])
				}
			}
		}
	})
}

// reciprocal returns 1/v. A value near 0 gives a large number, but not infinity.
func reciprocal(v float64) float64 {
	const epsilon = 1e-12
	if math.Abs(v) >= epsilon {
		return 1 / v
	}
	return math.Copysign(1/epsilon, v)
}

// fromSigned changes a color component of Lab. In the file, the high bit is a sign. In an image, the value for no color is in the
// middle of the range.
func fromSigned(v float32) float32 {
	r := 1.0/raster.Max*float64(v) + 0.5
	if r > 1 {
		r--
	}
	return float32(raster.Max * r)
}

// palette returns the colors of the tag ColorMap. Some old files have only values with 8 bits.
func (l *loader) palette() []raster.Color {
	n := 1 << l.bits
	limit := uint64(255)
	for i := range 3 * n {
		if v, _ := l.colorMap.Integer(i); v > limit {
			limit = 65535
		}
	}
	component := func(i int) float32 {
		v, _ := l.colorMap.Integer(i)
		return float32(raster.Max * float64(v) / float64(limit))
	}
	colors := make([]raster.Color, n)
	for i := range colors {
		colors[i] = raster.Color{Red: component(i), Green: component(n + i), Blue: component(2*n + i), Alpha: raster.Max}
	}
	return colors
}
