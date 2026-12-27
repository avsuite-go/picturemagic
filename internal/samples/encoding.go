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

// Changed: ported to Go from MagickCore/quantum.c, quantum-import.c and quantum-export.c in ImageMagick 7.1.2-39.

package samples

import (
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Component is one value that a file has for each pixel.
type Component uint8

// These components are the same as the channels of an image. Cyan, magenta and yellow are red, green and blue.
const (
	Red   = Component(raster.Red)
	Green = Component(raster.Green)
	Blue  = Component(raster.Blue)
	Black = Component(raster.Black)
	Alpha = Component(raster.Alpha)
)

// These components are not channels of an image.
const (
	Gray    Component = iota + 0x40 // The light of a color.
	Opacity                         // The opposite of alpha.
)

// Channel returns the channel that gets the component from a file.
func (c Component) Channel() raster.Channel {
	switch c {
	case Gray:
		return raster.Red
	case Opacity:
		return raster.Alpha
	}
	return raster.Channel(c)
}

// Encoding is a [Layout] with the settings of the user.
type Encoding struct {
	Layout
	Inverted bool // The gray samples are opposite: 0 is white.
}

// NewEncoding reads the settings "endian" and "quantum:...".
//
// Parameters:
//   - defines: the settings.
//   - depth: the wanted number of bits of a sample. Floating-point samples can get more bits.
//   - littleEndian: the order of the bytes, if there is no setting for it.
func NewEncoding(defines *raster.Properties, depth int, littleEndian bool) Encoding {
	value := func(name string, usual float64) float64 {
		if text, found := defines.Get(name); found {
			usual, _ = number.Parse(text)
		}
		return usual
	}
	polarity, _ := defines.Get("quantum:polarity")
	e := Encoding{Inverted: strings.EqualFold(polarity, "min-is-white")}
	e.Depth, e.LittleEndian = min(max(depth, 1), 64), littleEndian
	switch endian, _ := defines.Get("endian"); {
	case strings.EqualFold(endian, "LSB"):
		e.LittleEndian = true
	case strings.EqualFold(endian, "MSB"):
		e.LittleEndian = false
	}
	kind, _ := defines.Get(FormatSetting)
	if e.Float = IsFloat(kind); e.Float {
		e.Depth = FloatDepth(e.Depth)
	}
	low, high := value("quantum:minimum", 0), value("quantum:maximum", 1)
	switch {
	case low == 0 && high == 0:
	case low == high:
		e.Scale = raster.Max / low
	default:
		e.Minimum, e.Scale = low, raster.Max/(high-low)
	}
	e.Scale = value("quantum:scale", e.Scale)
	return e
}

// FormatSetting is the name of the setting that selects floating-point samples.
const FormatSetting = "quantum:format"

// IsFloat tells if a value of [FormatSetting] selects floating-point samples.
func IsFloat(kind string) bool {
	return strings.EqualFold(strings.ReplaceAll(kind, "-", ""), "FloatingPoint")
}

// Gather copies one component of a row of an image.
//
// Parameters:
//   - to: the destination.
//   - m: the image. If it has no alpha channel, all pixels are opaque.
//   - y: the number of the row.
//   - c: the component.
//   - step: the distance between two samples in the destination.
func (e *Encoding) Gather(to []float32, m *raster.Image, y int, c Component, step int) {
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	offset := m.Offset(c.Channel())
	switch c {
	case Gray:
		for i := 0; r < len(row); i += step {
			v := raster.Luma(row[r], row[g], row[b])
			if e.Inverted {
				v = raster.Max - v
			}
			to[i] = float32(v)
			r, g, b = r+n, g+n, b+n
		}
		return
	case Green:
		offset = g // A gray image has only the channel red.
	case Blue:
		offset = b
	}
	if offset < 0 { // There is no alpha channel.
		v := float32(raster.Max)
		if c == Opacity {
			v = 0
		}
		for i := range m.Width() {
			to[i*step] = v
		}
		return
	}
	for i := 0; offset < len(row); i, offset = i+step, offset+n {
		v := row[offset]
		if c == Opacity {
			v = raster.Max - v
		}
		to[i] = v
	}
}

// Scatter copies one component from a file to a row of an image.
//
// Parameters:
//   - to: the destination. It starts at the channel of the component.
//   - from: the samples from the file.
//   - c: the component.
//   - count: the number of pixels.
//   - toStep, fromStep: the distance between two samples of the component in the destination and in the source.
func (e *Encoding) Scatter(to, from []float32, c Component, count, toStep, fromStep int) {
	opposite := c == Opacity || c == Gray && e.Inverted
	for x := range count {
		v := from[x*fromStep]
		if opposite {
			v = raster.Max - v
		}
		to[x*toStep] = v
	}
}
