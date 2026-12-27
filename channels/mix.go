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

// Changed: ported to Go from ChannelFxImage in MagickCore/channel.c and GetNextToken in MagickCore/token.c in ImageMagick 7.1.2-39.

package channels

import (
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the errors for an expression that is not correct.
var (
	ErrUnknown = errors.New("unrecognized channel type")
	ErrMissing = errors.New("missing image channel")
)

// names has the channels for the names in an expression.
var names = map[string]raster.Channel{
	"undefined": raster.Red, "r": raster.Red, "red": raster.Red, "c": raster.Red, "cyan": raster.Red, "gray": raster.Red,
	"g": raster.Green, "green": raster.Green, "m": raster.Green, "magenta": raster.Green, "cb": raster.Green,
	"b": raster.Blue, "blue": raster.Blue, "y": raster.Blue, "yellow": raster.Blue, "cr": raster.Blue,
	"k": raster.Black, "bk": raster.Black, "black": raster.Black, "a": raster.Alpha, "alpha": raster.Alpha, "o": raster.Alpha,
	"index": raster.Index, ";": raster.Red, "|": raster.Red,
}

// parseChannel returns the channel with a name or a number. The names of masks and of more channels give [ErrUnknown].
func parseChannel(text string) (raster.Channel, error) {
	c, known := names[strings.ToLower(text)]
	if v, size := number.Parse(text); !known && size > 0 && v > -1 && v < float64(raster.Index)+1 {
		c, known = raster.Channel(v), true
	}
	if !known {
		return 0, fmt.Errorf("%w '%s'", ErrUnknown, text)
	}
	return c, nil
}

// operation is the work of one part of an expression.
type operation uint8

const (
	extract  operation = iota // "red" copies a channel to the next channel of the result.
	assign                    // "red=50%" sets a channel to a value.
	transfer                  // "red=>blue" copies a channel to a different channel.
	exchange                  // "red<=>blue" exchanges two channels.
)

// mixer has the data for [Mix].
type mixer struct {
	text   string // The remaining part of the expression.
	token  string // The current word. It is empty at the end of the expression.
	source *raster.Image
	result *raster.Image
	next   raster.Channel // The channel of the result for the next channel without a target.
	last   operation
	count  int // The number of changed channels in the result.
}

// Mix makes images from the channels of other images. The parts of the expression have a comma between them:
//
//   - "red" copies the channel to the next channel of the result, which is red for the first part.
//   - "red=50%" sets the channel to a value.
//   - "red=>blue" copies the channel to a different channel.
//   - "red<=>blue" exchanges the channels.
//
// The character "|" selects the next image as the source, and ";" starts the next result. A result with only one copied channel is gray.
//
// Parameters:
//   - images: the images. They do not change. The first is the first source.
//   - expression: the text. A space must be before "|".
func Mix(images []*raster.Image, expression string) ([]*raster.Image, error) {
	if len(images) == 0 {
		return nil, ErrNoImages
	}
	x := mixer{text: expression, source: images[0]}
	if err := x.start(); err != nil {
		return nil, err
	}
	var results []*raster.Image
	x.advance()
loop:
	for x.token != "" {
		switch x.token {
		case ",":
			x.advance()
		case "|":
			if len(images) > 1 {
				images = images[1:]
				x.source = images[0]
			}
			x.advance()
		case ";":
			if x.advance(); x.token == "" {
				break loop
			}
			if err := x.finish(); err != nil {
				return nil, err
			}
			results = append(results, x.result)
			if err := x.start(); err != nil {
				return nil, err
			}
		}
		if x.token == "" {
			break
		}
		if err := x.part(); err != nil {
			return nil, err
		}
	}
	if err := x.finish(); err != nil {
		return nil, err
	}
	return append(results, x.result), nil
}

// start makes the next result, which is a copy of the source.
func (x *mixer) start() (err error) {
	x.next, x.count = raster.Red, 0
	if x.source.Has(raster.Alpha) {
		x.result, err = colors.Relabel(x.source, x.source.Space, raster.Alpha)
	} else {
		x.result, err = colors.Relabel(x.source, x.source.Space)
	}
	return err
}

// finish changes the result to a gray image if it has only one copied channel.
func (x *mixer) finish() (err error) {
	if x.last != extract || x.count != 1 {
		return nil
	}
	if x.result.Has(raster.Alpha) {
		x.result, err = colors.Relabel(x.result, raster.GRAY, raster.Alpha)
	} else {
		x.result, err = colors.Relabel(x.result, raster.GRAY)
	}
	return err
}

// part does the work of one part of the expression.
func (x *mixer) part() error {
	from, err := parseChannel(x.token)
	if err != nil {
		return err
	}
	if offset(x.source, from) < 0 {
		return fmt.Errorf("%w '%s'", ErrMissing, x.token)
	}
	x.advance()
	x.last = extract
	for _, sign := range []struct {
		text string
		work operation
	}{{"<", exchange}, {"=", assign}, {">", transfer}} {
		if x.token == sign.text {
			if x.last != exchange {
				x.last = sign.work
			}
			x.advance()
		}
	}
	x.count++
	switch x.last {
	case extract:
		x.copy(x.next, from)
		x.next++
		return nil
	case assign:
		v, size := number.Parse(x.token)
		if strings.HasPrefix(x.token[size:], "%") {
			v *= (raster.Max + 1) / 100.0
		}
		if x.next = from; offset(x.result, from) >= 0 {
			fill(x.result, x.source.Width(), x.source.Height(), offset(x.result, from), float32(v))
		}
	default:
		to, err := parseChannel(x.token)
		if err != nil {
			return err
		}
		if to == raster.Alpha {
			if x.result, err = x.result.Direct(true, false); err != nil {
				return err
			}
		}
		x.copy(to, from)
		if x.next = to; x.last == exchange {
			x.copy(from, to)
			x.count++
		}
	}
	x.advance()
	return nil
}

// copy copies a channel of the source to a channel of the result. If one of the images does not have the channel, there is no change.
//
// Parameters:
//   - to, from: the channels.
func (x *mixer) copy(to, from raster.Channel) {
	if target, source := offset(x.result, to), offset(x.source, from); target >= 0 && source >= 0 {
		copyChannel(x.result, target, x.source, source)
	}
}

// offset returns the position of a channel in a pixel, or -1 if the image does not have the channel. In a gray image, red, green and
// blue are the same channel.
func offset(m *raster.Image, c raster.Channel) int {
	red, green, blue := m.ColorOffsets()
	switch {
	case c == raster.Red:
		return red
	case c == raster.Green:
		return green
	case c == raster.Blue:
		return blue
	case c > raster.Index:
		return -1
	}
	return m.Offset(c)
}

// advance reads the next word of the expression. A word is a number with an optional percent sign, a name, or one character.
func (x *mixer) advance() {
	const spaces = " \t\n\v\f\r"
	text := strings.TrimLeft(x.text, spaces)
	size := 0
	if text != "" {
		if _, size = number.Parse(text); size > 0 {
			size += len(text[size:]) - len(strings.TrimPrefix(text[size:], "%"))
		} else if letter := text[0] | 0x20; letter >= 'a' && letter <= 'z' || text[0] == '<' {
			// A name also contains the characters that are not in this list, thus "red|blue" is an unknown name.
			if size = strings.IndexAny(text[1:], spaces+"=,:;<") + 1; size == 0 {
				size = len(text)
			}
		} else {
			size = 1
		}
	}
	x.token, x.text = text[:size], strings.TrimLeft(text[size:], spaces)
}
