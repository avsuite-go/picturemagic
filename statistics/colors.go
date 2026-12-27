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

// Changed: ported to Go from MagickCore/histogram.c, SignatureImage in MagickCore/signature.c, IdentifyImageType in
// MagickCore/attribute.c and GetImageTotalInkDensity in MagickCore/prepress.c in ImageMagick 7.1.2-39.

package statistics

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxPalette is the largest number of colors in the type [raster.Paletted].
const maxPalette = 256

// Entry is one color of an image, with the number of its pixels.
type Entry struct {
	raster.Color
	Count int
}

// table counts equal colors. It is a hash table with open addresses. For an image with many colors, it is six times faster than a map.
type table struct {
	entries []Entry
	slots   []int32 // The positions in entries, plus one. The value 0 is an empty slot. The length is a power of two.
}

// add counts one more pixel with a color.
func (t *table) add(c raster.Color) {
	for _, v := range []*float32{&c.Red, &c.Green, &c.Blue, &c.Black, &c.Alpha} {
		if *v != *v {
			*v = 0 // A value that is not a number is not equal to itself, and each pixel would get its own entry.
		}
	}
	slot := t.find(&c)
	if t.slots[slot] == 0 {
		t.entries = append(t.entries, Entry{Color: c})
		t.slots[slot] = int32(len(t.entries))
		if 2*len(t.entries) > len(t.slots) {
			t.slots = make([]int32, 4*len(t.slots))
			for i := range t.entries {
				t.slots[t.find(&t.entries[i].Color)] = int32(i + 1)
			}
			t.entries[len(t.entries)-1].Count++
			return
		}
	}
	t.entries[t.slots[slot]-1].Count++
}

// find returns the slot of a color, or the empty slot for a new color.
func (t *table) find(c *raster.Color) uint64 {
	bits := func(v float32) uint64 { return uint64(math.Float32bits(v + 0)) } // The addition makes 0 and -0 equal.
	const factor = 0x9E3779B97F4A7C15
	hash := bits(c.Red)<<32 | bits(c.Green)
	hash = (hash ^ hash>>29) * factor
	hash = (hash ^ hash>>32 ^ bits(c.Blue)<<32 ^ bits(c.Black) ^ bits(c.Alpha)<<16) * factor
	mask := uint64(len(t.slots) - 1)
	slot := (hash ^ hash>>32) & mask
	for t.slots[slot] != 0 && t.entries[t.slots[slot]-1].Color != *c {
		slot = (slot + 1) & mask
	}
	return slot
}

// Histogram returns all colors of an image, with the lowest values of red first. The second result tells if the image has no more
// than the permitted number of colors. If it has more, there is no list.
//
// Parameters:
//   - m: the image.
//   - limit: the permitted number of colors.
func Histogram(m *raster.Image, limit int) ([]Entry, bool) {
	entries, few := count(m, limit)
	slices.SortFunc(entries, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Red, b.Red), cmp.Compare(a.Green, b.Green), cmp.Compare(a.Blue, b.Blue),
			cmp.Compare(b.Count, a.Count), cmp.Compare(a.Black, b.Black), cmp.Compare(a.Alpha, b.Alpha))
	})
	return entries, few
}

// count returns the same colors as [Histogram], in the order of the pixels.
func count(m *raster.Image, limit int) ([]Entry, bool) {
	red, green, blue := m.ColorOffsets()
	black, alpha, step := m.Offset(raster.Black), m.Offset(raster.Alpha), len(m.Channels())
	t := table{slots: make([]int32, 1024)}
	for p := m.Pix; len(p) >= step; p = p[step:] {
		c := raster.Color{Red: p[red], Green: p[green], Blue: p[blue], Alpha: raster.Max}
		if black >= 0 {
			c.Black = p[black]
		}
		if alpha >= 0 {
			c.Alpha = p[alpha]
		}
		if t.add(c); len(t.entries) > limit {
			return nil, false
		}
	}
	return t.entries, true
}

// Unique returns an image with one row that has each color of an image one time.
//
// The order of the colors is the same as in ImageMagick. It compares the most important bit of blue, green and red first, then the
// next bits. The function does not use the last bit of the 8 bits, thus some almost equal colors stay in the order of the pixels.
//
// Parameters:
//   - m: the image. It does not change.
func Unique(m *raster.Image) (*raster.Image, error) {
	entries, _ := count(m, math.MaxInt)
	key := func(e Entry) (result uint32) {
		red, green, blue, alpha := raster.To8(e.Red), raster.To8(e.Green), raster.To8(e.Blue), uint8(0)
		if m.Has(raster.Alpha) {
			alpha = raster.To8(e.Alpha)
		}
		for bit := 7; bit > 0; bit-- {
			for _, v := range [...]uint8{alpha, blue, green, red} {
				result = result<<1 | uint32(v>>bit&1)
			}
		}
		return result
	}
	slices.SortStableFunc(entries, func(a, b Entry) int { return cmp.Compare(key(a), key(b)) })
	result, err := m.NewLike(len(entries), 1)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	for i, e := range entries {
		for j, c := range m.Channels() {
			result.Pix[i*n+j] = [...]float32{e.Red, e.Green, e.Blue, e.Black, e.Alpha, 0}[c]
		}
	}
	return result.Direct(false, false)
}

// Colors returns the number of different colors in an image.
func Colors(m *raster.Image) int {
	entries, _ := count(m, math.MaxInt)
	return len(entries)
}

// Type returns the most simple type that can have all colors of an image.
func Type(m *raster.Image) raster.Type {
	alpha := m.Has(raster.Alpha)
	choose := func(without, with raster.Type) raster.Type {
		if alpha {
			return with
		}
		return without
	}
	if m.Space == raster.CMYK {
		return choose(raster.ColorSeparation, raster.ColorSeparationAlpha)
	}
	if t := m.GrayType(); t != raster.TypeUnknown {
		return t
	}
	few := len(m.Palette) <= maxPalette
	if !m.Has(raster.Index) {
		_, few = count(m, maxPalette)
	}
	if few {
		return choose(raster.Paletted, raster.PalettedAlpha)
	}
	return choose(raster.TrueColor, raster.TrueColorAlpha)
}

// Signature returns the SHA-256 value of the samples. Images with equal samples and channels have the same signature. The
// function uses only the pixels that the read mask accepts.
//
// Parameters:
//   - m: the image.
//   - selection: the channels to use.
func Signature(m *raster.Image, selection raster.Selection) string {
	m = m.Visible()
	sum := sha256.New()
	channels := m.Channels()
	buffer := make([]byte, 0, 4*len(m.Row(0)))
	for y := range m.Height() {
		buffer = buffer[:0]
		for i, v := range m.Row(y) {
			if selection.Has(channels[i%len(channels)]) {
				buffer = binary.LittleEndian.AppendUint32(buffer, math.Float32bits(float32((1.0/raster.Max)*float64(v))))
			}
		}
		sum.Write(buffer)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// Ink returns the largest sum of the four inks in a pixel. The value [raster.Max] is full intensity of one ink. The image must have
// the color space [raster.CMYK].
func Ink(m *raster.Image) float64 {
	largest, step := 0.0, len(m.Channels())
	for p := m.Pix; len(p) >= step; p = p[step:] {
		largest = max(largest, float64(p[0])+float64(p[1])+float64(p[2])+float64(p[3]))
	}
	return largest
}

// ListLimit is the largest number of colors that ImageMagick lists if the user does not ask for the list.
const ListLimit = 1024

// List returns a text with a line for each color of an image: the number of the pixels and three forms of the color.
//
// Parameters:
//   - m: the image.
//   - entries: the colors from [Histogram].
//   - precision: the number of digits in a number.
func List(m *raster.Image, entries []Entry, precision int) string {
	var b strings.Builder
	for _, e := range entries {
		c := colors.Spec{Color: e.Color, Space: m.Space, Depth: m.Depth, HasAlpha: m.Has(raster.Alpha)}
		fmt.Fprintf(&b, "    %10d: %s %s %s\n", e.Count, c.Tuple(false, precision), c.Hex(), c.Name(precision))
	}
	return b.String()
}
