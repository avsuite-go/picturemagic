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

// Changed: ported to Go from MagickCore/pixel.h and MagickCore/option.c in ImageMagick 7.1.2-39.

package raster

import (
	"slices"
	"strings"
)

// Selection is a group of channels that an operation changes. The value 0 selects all channels, and the operation then uses the same
// calculation for all of them. If the group is smaller, some operations do a separate calculation for each channel.
type Selection uint8

// Synced selects no channel, but lets an operation use the same calculation for all channels of a group.
const Synced Selection = 1 << 7

// Select returns a group with some channels.
func Select(channels ...Channel) Selection {
	var s Selection
	for _, c := range channels {
		s |= 1 << c
	}
	return s
}

// selections has the names for the option "-channel".
var selections = map[string]Selection{
	"all": Select(Red, Green, Blue, Black, Alpha), "sync": Synced, "default": 0,
	"alpha": Select(Alpha), "matte": Select(Alpha),
	"red": Select(Red), "cyan": Select(Red), "gray": Select(Red), "hue": Select(Red), "h": Select(Red),
	"green": Select(Green), "magenta": Select(Green), "chroma": Select(Green), "saturation": Select(Green), "s": Select(Green),
	"blue": Select(Blue), "yellow": Select(Blue), "lightness": Select(Blue), "luminance": Select(Blue), "luminosity": Select(Blue),
	"l": Select(Blue), "black": Select(Black),
}

// letters has the channels for the short form, such as "RGB".
var letters = map[rune]Channel{
	'r': Red, 'c': Red, 'g': Green, 'm': Green, 'b': Blue, 'y': Blue, 'k': Black, 'a': Alpha, 'o': Alpha,
}

// ParseSelection reads the argument of the option "-channel", such as "RGB", "red,blue" or "RGB,sync". The second result tells if the
// text is correct. The function ignores the case of the letters.
func ParseSelection(text string) (Selection, bool) {
	var result Selection
	for i, part := range strings.Split(strings.ToLower(text), ",") {
		group, ok := selections[strings.TrimSpace(part)]
		if ok && group == 0 {
			return 0, true
		}
		if !ok && part != "" {
			for _, letter := range part {
				c, known := letters[letter]
				if !known {
					return 0, false
				}
				group |= Select(c)
			}
		}
		if group == 0 && i == 0 {
			return 0, false
		}
		result |= group
	}
	return result, true
}

// All tells if the selection is the usual one, which has all channels.
func (s Selection) All() bool { return s == 0 }

// Synced tells if an operation uses the same calculation for all channels.
func (s Selection) Synced() bool { return s == 0 || s&Synced != 0 }

// Has tells if an operation changes a channel. The result is always false for [Index].
func (s Selection) Has(c Channel) bool { return c < Index && (s == 0 || s&(1<<c) != 0) }

// Changes tells if an operation changes a channel of the image. The mode [AlphaCopy] protects the alpha channel.
//
// Parameters:
//   - s: the selection of the user.
//   - c: the channel.
func (m *Image) Changes(s Selection, c Channel) bool {
	return s.Has(c) && (c != Alpha || m.AlphaMode != AlphaCopy)
}

// IsOpaque tells if no pixel of the image is transparent.
func (m *Image) IsOpaque() bool {
	if !m.Has(Alpha) {
		return true
	}
	for i, n := m.Offset(Alpha), len(m.channels); i < len(m.Pix); i += n {
		if m.Pix[i] != Max {
			return false
		}
	}
	return true
}

// Offsets returns the positions in a pixel of the channels that an operation changes.
func (m *Image) Offsets(s Selection) []int {
	var offsets []int
	for i, c := range m.channels {
		if m.Changes(s, c) {
			offsets = append(offsets, i)
		}
	}
	return offsets
}

// Clone returns a separate copy of the image, without its masks.
func (m *Image) Clone() *Image {
	c := *m
	c.Pix, c.Palette, c.Metadata = slices.Clone(m.Pix), slices.Clone(m.Palette), m.Metadata.Clone()
	c.ReadMask, c.WriteMask = nil, nil
	return &c
}
