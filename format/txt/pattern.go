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

// Changed: ported to Go from coders/ftxt.c in ImageMagick 7.1.2-39.

package txt

import (
	"errors"

	"github.com/avsuite-go/picturemagic/raster"
)

const (
	usualPattern   = `\x,\y:\c\n`
	usualSeparator = ","
	escape         = '\\' // The start of an escape in a pattern.
	literal        = 0    // The kind of an item that is only a character.
)

// These are the kinds of the escapes in a pattern.
const (
	column       = 'x'
	row          = 'y'
	samples      = 'c' // Numbers in all forms. The reader selects the form for each number.
	quantities   = 'v' // Numbers from 0 to 65535.
	percentages  = 'p'
	proportions  = 'o' // Numbers from 0 to 1.
	integers     = 'h' // Hexadecimal integers, such as "#ff".
	floats       = 'f' // Hexadecimal numbers with a fraction, such as "0x1.8p+3".
	colorText    = 's' // A color such as "srgb(1,2,3)".
	hexColorText = 'H' // A color such as "#FF0000".
	skipped      = 'j' // The reader ignores the text before the next item.
	newLine      = 'n'
)

// item is a part of a pattern.
type item struct {
	kind      byte
	character byte // Only for the kind literal.
}

// start returns the first character of the item in the pattern. The text for the item before stops there.
func (i item) start() byte {
	if i.kind == literal {
		return i.character
	}
	return escape
}

// pattern has the settings that describe the text of one pixel.
type pattern struct {
	items     []item
	separator byte // The character between two samples.
}

// newPattern reads the settings "ftxt:format" and "ftxt:chsep".
func newPattern(defines raster.Properties) (*pattern, error) {
	text, found := defines.Get("ftxt:format")
	if !found {
		text = usualPattern
	}
	separator, found := defines.Get("ftxt:chsep")
	if !found {
		separator = usualSeparator
	}
	if text == "" || separator == "" {
		return nil, errors.New("the pattern or the separator of the text format is empty")
	}
	p := &pattern{separator: separator[0]}
	if separator == `\n` || separator == `\N` {
		p.separator = '\n'
	}
	for i := 0; i < len(text); i++ {
		if text[i] != escape {
			p.items = append(p.items, item{character: text[i]})
			continue
		}
		if i++; i == len(text) {
			return nil, errors.New("the pattern of the text format ends with an incomplete escape")
		}
		if text[i] == newLine {
			p.items = append(p.items, item{character: '\n'})
		} else {
			p.items = append(p.items, item{kind: text[i]})
		}
	}
	return p, nil
}
