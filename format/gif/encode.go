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

// Changed: ported to Go from coders/gif.c in ImageMagick 7.1.2-39.

package gif

import (
	"bytes"
	"encoding/binary"
	"io"
	"maps"
	"math"
	"math/bits"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes all images to one file. It is the function [format.Format.Encode].
//
// The file is interlaced if the setting "interlace" has a value other than "none".
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	e := encoder{interlace: isInterlaced(o)}
	for i, m := range images {
		if err := e.image(m, i == 0, len(images) > 1); err != nil {
			return err
		}
		// Each image goes to the file at once, thus a long animation does not need much memory.
		if _, err := w.Write(e.out); err != nil {
			return err
		}
		e.out = e.out[:0]
	}
	_, err := w.Write([]byte{blockEnd})
	return err
}

// encode87 writes the images one after the other in the older version. It is the function [format.Format.Encode].
func encode87(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		e := encoder{interlace: isInterlaced(o), old: true}
		if err := e.image(m, true, false); err != nil {
			return err
		}
		if _, err := w.Write(append(e.out, blockEnd)); err != nil {
			return err
		}
	}
	return nil
}

// isInterlaced tells if the setting "interlace" selects an interlaced file.
func isInterlaced(o *format.EncodeOptions) bool {
	value, found := o.Defines.Get("interlace")
	return found && !strings.EqualFold(value, "none")
}

// encoder writes one file.
type encoder struct {
	out       []byte
	interlace bool
	old       bool
	palette   []byte // The palette for all images: red, green and blue for each color. All images can use it.
}

// image adds one image to the file.
//
// Parameters:
//   - m: the image. It does not change.
//   - first: tells if it is the first image. Then the function also writes the header.
//   - animation: tells if the file has more than one image.
func (e *encoder) image(m *raster.Image, first, animation bool) error {
	if m.Width() > math.MaxUint16 || m.Height() > math.MaxUint16 {
		return format.ErrLimit
	}
	page := raster.Page{Width: max(m.Page.Width, m.Width()), Height: max(m.Page.Height, m.Height())}
	m, transparent, err := reduce(m)
	if err != nil {
		return err
	}
	palette := slices.Clone(m.Palette)
	if transparent != opaque {
		var c raster.Color
		if m.Transparent != nil {
			c = *m.Transparent
		}
		p := &palette[transparent]
		p.Red, p.Green, p.Blue = c.Red, c.Green, c.Blue
	}
	size := max(bits.Len(uint(len(palette)-1)), 1)
	table := make([]byte, 0, 3<<size)
	for _, c := range palette {
		table = append(table, raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue))
	}
	used := table
	table = table[:cap(table)]
	if first {
		e.header(page, size, background(m, palette))
		e.out = append(e.out, table...)
		e.palette = table
	}
	if !e.old {
		if first && animation && m.Animation.Iterations != 1 {
			e.loop(m.Animation.Iterations)
		}
		e.control(m, transparent)
		e.information(m)
	}
	le := binary.LittleEndian
	e.out = append(e.out, blockImage)
	for _, v := range []int{max(m.Page.X, 0), max(m.Page.Y, 0), m.Width(), m.Height()} {
		e.out = le.AppendUint16(e.out, uint16(v))
	}
	flags := byte(0)
	if e.interlace {
		flags = 0x40
	}
	if len(table) <= len(e.palette) && bytes.HasPrefix(e.palette, used) {
		e.out = append(e.out, flags)
	} else {
		e.out = append(e.out, flags|0x80|byte(size-1))
		e.out = append(e.out, table...)
	}
	numbers := make([]byte, m.Width()*m.Height())
	rest := numbers
	for y := range order(m.Height(), e.interlace) {
		indexed.Numbers(rest[:m.Width()], m, y)
		rest = rest[m.Width():]
	}
	size = max(size, 2) // This is the smallest size that the compression permits.
	e.out = compress(append(e.out, byte(size)), numbers, size)
	return nil
}

// reduce returns the image with not more than 256 colors. The second result is the number of the transparent color, or [opaque].
func reduce(m *raster.Image) (*raster.Image, int, error) {
	var err error
	if !m.Space.IsSRGBCompatible() {
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return nil, opaque, err
		}
	}
	ready := m.Has(raster.Index) && len(m.Palette) <= 256
	if isOpaque(m) {
		if !ready {
			m, err = colors.SetType(m, raster.Paletted, colors.Riemersma)
		}
		return m, opaque, err
	}
	transparent := opaque
	if ready {
		transparent = clearest(m.Palette)
	}
	if transparent == opaque {
		if m, err = colors.SetType(m, raster.PalettedBilevelAlpha, colors.Riemersma); err != nil {
			return nil, opaque, err
		}
		transparent = clearest(m.Palette)
	}
	return m, transparent, nil
}

// isOpaque tells if all pixels are fully opaque.
func isOpaque(m *raster.Image) bool {
	alpha, n := m.Offset(raster.Alpha), len(m.Channels())
	if alpha < 0 {
		return true
	}
	for i := alpha; i < len(m.Pix); i += n {
		if m.Pix[i] != raster.Max {
			return false
		}
	}
	return true
}

// clearest returns the number of the color with the lowest alpha value, or [opaque] if all colors are opaque.
func clearest(palette []raster.Color) int {
	result := opaque
	for i, c := range palette {
		if c.Alpha != raster.Max && (result == opaque || c.Alpha < palette[result].Alpha) {
			result = i
		}
	}
	return result
}

// background returns the number of the background color in the palette, or 0 if it is not there.
//
// Parameters:
//   - m: the image.
//   - palette: the palette for the file.
func background(m *raster.Image, palette []raster.Color) int {
	return max(slices.IndexFunc(palette, func(c raster.Color) bool {
		if c.Alpha != m.Background.Alpha {
			return false
		}
		// All transparent colors are equal.
		return c.Alpha == 0 || c == m.Background
	}), 0)
}

// header writes the first bytes of the file.
//
// Parameters:
//   - page: the size of the page.
//   - size: the number of bits of a color.
//   - background: the number of the background color.
func (e *encoder) header(page raster.Page, size, background int) {
	mark := "GIF89a"
	if e.old {
		mark = "GIF87a"
	}
	e.out = append(e.out, mark...)
	e.out = binary.LittleEndian.AppendUint16(e.out, uint16(page.Width))
	e.out = binary.LittleEndian.AppendUint16(e.out, uint16(page.Height))
	const colorResolution = 7 << 4 // 8 bits.
	e.out = append(e.out, 0x80|colorResolution|byte(size-1), byte(background), 0)
}

// application writes an application block.
//
// Parameters:
//   - name: the name of the application. The function adds zeros to a short name.
//   - data: the data of the block.
func (e *encoder) application(name string, data []byte) {
	var field [nameSize]byte
	copy(field[:], name)
	e.out = append(e.out, blockExtension, extensionApplication, nameSize)
	e.out = append(e.out, field[:]...)
	e.blocks(data)
}

// blocks writes data blocks and the empty block after them.
func (e *encoder) blocks(data []byte) {
	for block := range slices.Chunk(data, maxBlock) {
		e.out = append(e.out, byte(len(block)))
		e.out = append(e.out, block...)
	}
	e.out = append(e.out, 0)
}

// loop writes how many times the animation plays.
//
// Parameters:
//   - iterations: the number of times, or 0 for an animation without an end.
func (e *encoder) loop(iterations int) {
	repetitions := max(iterations-1, 0)
	e.application(applicationLoop, binary.LittleEndian.AppendUint16([]byte{1}, uint16(repetitions)))
}

// control writes the transparent color and the time of an image.
//
// Parameters:
//   - m: the image.
//   - transparent: the number of the transparent color, or [opaque].
func (e *encoder) control(m *raster.Image, transparent int) {
	flags := byte(m.Animation.Dispose) << 2
	if transparent != opaque {
		flags |= 1
	}
	delay := 100*float64(m.Animation.Delay)/float64(max(m.Animation.Ticks, 1)) + 0.5
	e.out = append(e.out, blockExtension, extensionControl, 4, flags)
	e.out = binary.LittleEndian.AppendUint16(e.out, uint16(max(0, min(delay, math.MaxUint16))))
	e.out = append(e.out, byte(max(transparent, 0)), 0)
}

// information writes the gamma, the comment and the profiles of an image.
func (e *encoder) information(m *raster.Image) {
	if math.Abs(m.Gamma-1/2.2) > 1e-12 {
		e.application(applicationGamma, []byte("gamma="+number.Format(m.Gamma, 6)))
	}
	if comment, found := m.Properties.Get("comment"); found {
		comment, _, _ = strings.Cut(comment, "\x00")
		e.out = append(e.out, blockExtension, extensionComment)
		e.blocks([]byte(comment))
	}
	// ImageMagick keeps the profiles in the order of their names.
	blocks := map[string][]byte{}
	for name, data := range m.Profiles.All {
		blocks[strings.ToLower(name)] = data
	}
	for _, name := range slices.Sorted(maps.Keys(blocks)) {
		id, found := profiles[name]
		if !found {
			if name == "icm" {
				id = profiles["icc"]
			} else if id, found = strings.CutPrefix(name, otherProfile); !found {
				continue // The format has no place for this profile.
			}
		}
		e.application(id, blocks[name])
	}
}
