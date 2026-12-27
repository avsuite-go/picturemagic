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

// Changed: ported to Go from MagickCore/property.c in ImageMagick 7.1.2-39.

package raster

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// readOnlyProperties has the names of values that the program calculates. A file cannot set them.
var readOnlyProperties = []string{"channels", "delay_units", "height", "kurtosis", "magick", "max", "mean", "min", "opaque",
	"scenes", "size", "skewness", "standard-deviation", "version", "width"}

// ignoredProperties has the names of settings that are not in [Metadata]. They are for operations, and not for the image.
var ignoredProperties = []string{"colorspace", "compose", "depth", "gravity", "intensity", "interpolate", "page", "tile-offset", "type"}

// SetProperty sets the property of an image from a text. A reader must use this function for names that come from a file. Some
// names, such as "density", are not properties. For them the function changes the applicable field, and it ignores a value that is
// not correct.
//
// Parameters:
//   - name: the name of the property.
//   - value: the text.
func (m *Metadata) SetProperty(name, value string) {
	key := strings.ToLower(name)
	if len(name) <= 1 || slices.Contains(readOnlyProperties, key) || slices.Contains(ignoredProperties, key) {
		return
	}
	switch key {
	case "compress":
		setNamed(&m.Compression, value, CompressionZstd)
	case "delay":
		m.setDelay(value)
	case "density":
		if x, rest, ok := leadingNumber(value); ok {
			m.Resolution.X, m.Resolution.Y = x, x
			if y, _, ok := secondNumber(rest); ok {
				m.Resolution.Y = y
			}
		}
	case "dispose":
		setNamed(&m.Animation.Dispose, value, DisposePrevious)
	case "gamma":
		m.Gamma, _, _ = leadingNumber(value)
	case "intent", "rendering-intent":
		setNamed(&m.Intent, value, Relative)
	case "loop":
		n, _, _ := leadingNumber(value)
		m.Animation.Iterations = int(max(0, min(n, math.MaxInt32)))
	case "units":
		setNamed(&m.Resolution.Unit, value, PixelsPerCentimeter)
	default:
		m.Properties.Set(name, value)
	}
}

// setDelay sets the time of an image in an animation. The text is the number of ticks, and then optionally "x" and the number of
// ticks in a second. With the character ">" the value can only become smaller, and with "<" only larger.
func (m *Metadata) setDelay(value string) {
	n, rest, _ := leadingNumber(value)
	delay := int(max(0, min(math.Floor(n+0.5), math.MaxInt32)))
	switch old := m.Animation.Delay; {
	case strings.Contains(value, ">"):
		delay = min(delay, old)
	case strings.Contains(value, "<"):
		delay = max(delay, old)
	}
	m.Animation.Delay = delay
	if ticks, _, ok := secondNumber(rest); ok && ticks >= 0.5 && ticks <= math.MaxInt32 {
		m.Animation.Ticks = int(math.Floor(ticks + 0.5))
	}
}

// setNamed sets a field to the constant with a name. It does nothing if there is no such name.
//
// Parameters:
//   - field: the field.
//   - value: the name.
//   - last: the last constant.
func setNamed[T interface {
	~uint8
	String() string
}](field *T, value string, last T) {
	for c := T(0); c <= last; c++ {
		if strings.EqualFold(c.String(), value) {
			*field = c
			return
		}
	}
}

// secondNumber returns the number after the character "x" or ",". The results are the same as those of [leadingNumber].
func secondNumber(text string) (value float64, rest string, ok bool) {
	if text == "" || !strings.ContainsRune("xX,", rune(text[0])) {
		return 0, text, false
	}
	return leadingNumber(text[1:])
}

// leadingNumber returns the number at the start of a text, the text after it, and if there is a number.
func leadingNumber(text string) (value float64, rest string, ok bool) {
	text = strings.TrimLeft(text, " \t\r\n")
	// The longest start that is a number is the correct one, because a letter can be an exponent or the start of other text.
	end := 0
	for end < min(len(text), 64) && strings.IndexByte("+-.0123456789eE", text[end]) >= 0 {
		end++
	}
	for ; end > 0; end-- {
		if v, err := strconv.ParseFloat(text[:end], 64); err == nil {
			return v, text[end:], true
		}
	}
	return 0, text, false
}
