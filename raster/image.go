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

// Changed: ported to Go from MagickCore/image.h and MagickCore/pixel.h in ImageMagick 7.1.2-39.

// Package raster has the image type of PictureMagic, and the rules that change integers to samples.
package raster

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/parallel"
)

// Channel tells what a sample contains. The channels Red, Green and Blue also contain the first three components of the other
// color spaces, such as cyan, magenta and yellow.
type Channel uint8

// These are the channels.
const (
	Red Channel = iota
	Green
	Blue
	Black // The fourth component of CMYK.
	Alpha
	Index // The number of a color in [Image.Palette].
	MaskRead
	MaskWrite // The masks are channels only in an image from [Image.Join].
	channelCount
)

// Gray is the only color channel of an image with one component.
const Gray = Red

// Type is the group of colors that an image or a file has.
type Type uint8

// These are the values of [Type].
const (
	TypeUnknown Type = iota
	Bilevel          // Black and white.
	Grayscale
	GrayscaleAlpha
	Paletted
	PalettedAlpha
	PalettedBilevelAlpha // A palette, and each pixel is opaque or not visible.
	TrueColor
	TrueColorAlpha
	ColorSeparation // The inks of a printer.
	ColorSeparationAlpha
	Optimize // The writer of the file selects the type.
)

// types has the names that ImageMagick uses.
var types = [...]string{
	"Undefined", "Bilevel", "Grayscale", "GrayscaleAlpha", "Palette", "PaletteAlpha", "PaletteBilevelAlpha", "TrueColor",
	"TrueColorAlpha", "ColorSeparation", "ColorSeparationAlpha", "Optimize",
}

// String returns the name that ImageMagick uses.
func (t Type) String() string { return name(t, types[:]...) }

// ParseType returns the type with a name. The second result tells if the name is known. The function ignores the case of the
// letters. It also accepts the old names, which end with "Matte".
func ParseType(text string) (Type, bool) {
	const old = "matte"
	if n := len(text) - len(old); n > 0 && strings.EqualFold(text[n:], old) {
		text = text[:n] + "Alpha"
	}
	return parse[Type](text, types[:])
}

// IsGray tells if the type has only gray colors.
func (t Type) IsGray() bool { return t == Bilevel || t == Grayscale || t == GrayscaleAlpha }

// Image is a picture with floating-point samples.
//
// The samples of a pixel are adjacent, in the order of [Image.Channels]. A row has no padding. The value of a sample is usually
// from 0 to [Max].
type Image struct {
	Pix []float32 // The samples. Use [Image.Row] to get one row.

	Space   Colorspace
	Type    Type
	Depth   int     // The number of bits of a sample in the file.
	Palette []Color // The colors of an image with the channel [Index]. The other channels also have the colors.

	Metadata

	// ReadMask and WriteMask have one sample for each pixel, or they are nil. Refer to [Image.Protect] and [Image.Readable]. Do not
	// change the samples, because images can share a mask.
	ReadMask, WriteMask []float32

	width, height int
	channels      []Channel
	offsets       [channelCount]int8 // The position of each channel in a pixel, or a negative number.
}

// Color is a color with its alpha value. The components have the same range as the samples of an image.
type Color struct{ Red, Green, Blue, Black, Alpha float32 }

// White is an opaque white color.
var White = Color{Red: Max, Green: Max, Blue: Max, Alpha: Max}

// ErrSize is the error for an image that is empty or too large for the address range.
var ErrSize = errors.New("the size of the image is not possible")

// guard examines the size of each new image. It is nil if there are no limits.
var guard func(width, height int, bytes int64) error

// SetGuard sets a function that can prevent large images in all packages. Call it before other goroutines make images.
//
// Parameters:
//   - f: returns an error to prevent an image. Its parameters are the size in pixels, and the number of bytes for the samples. The
//     value nil removes the limits.
func SetGuard(f func(width, height int, bytes int64) error) { guard = f }

// New makes a black image. An image with an alpha channel is fully transparent.
//
// Parameters:
//   - width, height: the size in pixels.
//   - space: the color space. It selects the color channels.
//   - more: the channels after the color channels, such as [Alpha].
func New(width, height int, space Colorspace, more ...Channel) (*Image, error) {
	channels := slices.Concat(space.Channels(), more)
	if width <= 0 || height <= 0 || width > math.MaxInt/4/len(channels)/height {
		return nil, fmt.Errorf("%d×%d pixels: %w", width, height, ErrSize)
	}
	if guard != nil {
		if err := guard(width, height, 4*int64(width)*int64(height)*int64(len(channels))); err != nil {
			return nil, err
		}
	}
	m := &Image{Space: space, Depth: 16, width: width, height: height, channels: channels}
	m.Metadata = Metadata{Gamma: 1 / 2.2, Intent: Perceptual, Animation: Animation{Ticks: 100}, Background: White}
	if space.IsGray() {
		m.Intent = IntentUnknown
	}
	for i := range m.offsets {
		m.offsets[i] = int8(slices.Index(channels, Channel(i)))
	}
	m.Pix = make([]float32, width*height*len(channels))
	return m, nil
}

// NewLike makes an image with the channels, the color space and a copy of the metadata of another image. The samples are 0. The new
// image has no masks.
//
// Parameters:
//   - width, height: the size in pixels.
func (m *Image) NewLike(width, height int) (*Image, error) {
	return m.newAs(width, height, m.Space, m.channels[len(m.Space.Channels()):], slices.Clone(m.Palette))
}

// NewSpace returns an empty image with the same size, alpha channel and metadata, but with a different color space. It has no
// palette.
//
// Parameters:
//   - space: the color space.
//   - more: other channels, such as [Index].
func (m *Image) NewSpace(space Colorspace, more ...Channel) (*Image, error) {
	if m.Has(Alpha) {
		more = append([]Channel{Alpha}, more...)
	}
	return m.newAs(m.width, m.height, space, more, nil)
}

// newAs returns an empty image with the type, the depth and the metadata of the image.
//
// Parameters:
//   - width, height: the size in pixels.
//   - space: the color space.
//   - more: the channels that are not colors.
//   - palette: the palette of the new image.
func (m *Image) newAs(width, height int, space Colorspace, more []Channel, palette []Color) (*Image, error) {
	result, err := New(width, height, space, more...)
	if err != nil {
		return nil, err
	}
	result.Type, result.Depth, result.Palette = m.Type, m.Depth, palette
	result.Metadata = m.Metadata.Clone()
	return result, nil
}

// Width returns the number of pixels in a row.
func (m *Image) Width() int { return m.width }

// Height returns the number of rows.
func (m *Image) Height() int { return m.height }

// Channels returns the channels of a pixel, in the order of the samples. The caller must not change the result.
func (m *Image) Channels() []Channel { return m.channels }

// Offset returns the position of a channel in a pixel, or a negative number if the image does not have the channel.
func (m *Image) Offset(c Channel) int { return int(m.offsets[c]) }

// Has tells if the image has a channel.
func (m *Image) Has(c Channel) bool { return m.offsets[c] >= 0 }

// ColorOffsets returns the positions of red, green and blue in a pixel. If the image has only one color channel, the three
// positions are the same.
func (m *Image) ColorOffsets() (red, green, blue int) {
	if !m.Has(Green) {
		return 0, 0, 0
	}
	return m.Offset(Red), m.Offset(Green), m.Offset(Blue)
}

// Row returns the samples of a row. A change to the result changes the image.
//
// Parameters:
//   - y: the number of the row. The first row is at the top.
func (m *Image) Row(y int) []float32 {
	n := m.width * len(m.channels)
	return m.Pix[y*n : (y+1)*n : (y+1)*n]
}

// EachPixel calls a function for the samples of each pixel. Several goroutines make the calls at the same time.
//
// Parameters:
//   - f: the function. It can change the samples.
func (m *Image) EachPixel(f func(p []float32)) {
	n := len(m.channels)
	parallel.Rows(m.height, func(y, end int) {
		for ; y < end; y++ {
			for row := m.Row(y); len(row) >= n; row = row[n:] {
				f(row[:n:n])
			}
		}
	})
}

// Map changes the samples and the colors of the palette with a function. The function gets calls from several goroutines at the same
// time.
//
// Parameters:
//   - channels: the channels that change.
//   - f: the function for one sample.
func (m *Image) Map(channels Selection, f func(float32) float32) {
	n, offsets := len(m.channels), m.Offsets(channels)
	parallel.Rows(m.height, func(y, end int) {
		for ; y < end; y++ {
			for row := m.Row(y); len(row) >= n; row = row[n:] {
				for _, i := range offsets {
					row[i] = f(row[i])
				}
			}
		}
	})
	for i := range m.Palette {
		c := &m.Palette[i]
		for channel, v := range []*float32{Red: &c.Red, Green: &c.Green, Blue: &c.Blue, Black: &c.Black, Alpha: &c.Alpha} {
			if m.Changes(channels, Channel(channel)) {
				*v = f(*v)
			}
		}
	}
}
