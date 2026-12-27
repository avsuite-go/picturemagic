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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the methods that make an image larger. The names tell what occurs between two pixels.
const (
	magnifyNone         = iota
	magnifyCopy         // Repeat the first pixel.
	magnifyLinear       // Mix the two pixels.
	magnifyNear         // Repeat the nearest pixel.
	magnifyLinearColor  // Mix the colors, but repeat the nearest alpha value.
	magnifyLinearAlpha  // Mix the alpha values, but repeat the nearest color.
	magnifyMethodsCount // The number of methods.
)

// side tells how the width or the height becomes larger.
type side struct {
	method              int
	first, middle, last int // The number of pixels for the first interval, for those in the middle, and for the last one.
}

// magnification has the contents of the chunk MAGN.
type magnification struct{ columns, rows side }

// setMagnification reads the chunk MAGN. All its values are optional.
func (g *magnification) setMagnification(data []byte) error {
	number := func(i, other int) int {
		if i+2 > len(data) {
			return other
		}
		return int(binary.BigEndian.Uint16(data[i:]))
	}
	first := number(0, 0)
	last := number(2, first)
	if first != 0 || last != 0 {
		return fmt.Errorf("a magnification of the object %d: %w", max(first, last), format.ErrUnsupported)
	}
	columns, rows := side{}, side{}
	if len(data) > 4 {
		columns.method = int(data[4])
	}
	rows.method = columns.method
	if len(data) > 17 {
		rows.method = int(data[17])
	}
	if max(columns.method, rows.method) >= magnifyMethodsCount {
		return fmt.Errorf("the magnification method %d: %w", max(columns.method, rows.method), format.ErrUnsupported)
	}
	x := max(1, number(5, 1))
	y := max(1, number(7, x))
	columns.middle, columns.first, columns.last = x, max(1, number(9, x)), max(1, number(11, x))
	rows.middle, rows.first, rows.last = y, max(1, number(13, y)), max(1, number(15, y))
	g.columns, g.rows = columns, rows
	return nil
}

// count returns the number of pixels that a pixel makes, together with a part of the interval to the next pixel.
//
// Parameters:
//   - i: the number of the pixel.
//   - n: the number of all pixels.
func (s *side) count(i, n int) int {
	end := n - 1
	if s.method != magnifyCopy {
		if i == end && i > 0 {
			return 1
		}
		end--
	}
	switch i {
	case 0:
		return s.first
	case end:
		return s.last
	}
	return s.middle
}

// size returns the new number of pixels.
//
// Parameters:
//   - n: the old number of pixels.
func (s *side) size(n int) int64 {
	total := int64(s.count(0, n))
	if n > 1 {
		total += int64(s.count(n-1, n))
	}
	if n > 2 {
		total += int64(s.count(n-2, n))
	}
	if n > 3 {
		total += int64(n-3) * int64(s.middle)
	}
	return total
}

// between is the position of a new pixel between two old pixels.
type between struct{ pixel, step, steps int }

// positions returns the positions of all new pixels.
//
// Parameters:
//   - n: the old number of pixels.
func (s *side) positions(n int) []between {
	list := make([]between, 0, s.size(n))
	for i := range n {
		steps := s.count(i, n)
		for step := range steps {
			list = append(list, between{i, step, steps})
		}
	}
	return list
}

// mix makes one new pixel.
//
// Parameters:
//   - dst: the new pixel.
//   - a, b: the two old pixels. The function uses the second one only after the first step.
//   - p: the position between them.
//   - alpha: the position of alpha in a pixel, or a negative number.
func (s *side) mix(dst, a, b []float32, p between, alpha int) {
	copy(dst, a[:len(dst)])
	if s.method == magnifyCopy || p.step == 0 {
		return
	}
	for i := range dst {
		linear := s.method == magnifyLinear || s.method == magnifyLinearColor
		if i == alpha {
			linear = s.method == magnifyLinear || s.method == magnifyLinearAlpha
		}
		if linear {
			dst[i] = float32(float64(a[i]) + float64(p.step)*(float64(b[i])-float64(a[i]))/float64(p.steps))
		} else if p.step >= (p.steps+1)/2 {
			dst[i] = b[i]
		}
	}
}

// magnify returns the image with its new size, or the image itself if there is no change.
//
// Parameters:
//   - o: the options with the limits.
//   - m: the image.
func (g *magnification) magnify(o *format.DecodeOptions, m *raster.Image) (*raster.Image, error) {
	if g.columns.method == magnifyNone || g.rows.method == magnifyNone {
		return m, nil
	}
	if m.Width() == 1 { // As in ImageMagick, this applies also to the next images.
		g.columns.method = magnifyCopy
	}
	if m.Height() == 1 {
		g.rows.method = magnifyCopy
	}
	width, height := g.columns.size(m.Width()), g.rows.size(m.Height())
	if width <= int64(m.Width()) && height <= int64(m.Height()) {
		return m, nil
	}
	if max(width, height) > math.MaxInt32 {
		return nil, fmt.Errorf("%d×%d pixels: %w", width, height, format.ErrLimit)
	}
	var more []raster.Channel
	if m.Has(raster.Alpha) {
		more = append(more, raster.Alpha)
	}
	gray := m.Space.IsGray()
	m, err := m.Arrange(raster.SRGB, more...) // ImageMagick always makes a color image.
	if err != nil {
		return nil, err
	}
	result, err := o.NewImage(int(width), int(height), m.Space, more...)
	if err != nil {
		return nil, err
	}
	old := &m.Metadata
	result.Compression, result.Interlace = raster.CompressionZip, raster.InterlaceNone
	result.Page, result.Animation, result.Resolution, result.Background = old.Page, old.Animation, old.Resolution, old.Background
	result.Intent, result.Gamma, result.Chromaticities = old.Intent, old.Gamma, old.Chromaticities
	if gray && old.Chromaticities == nil {
		result.Chromaticities = &raster.Primaries{} // For a color image, nil has a different meaning.
	}
	n, alpha := len(m.Channels()), m.Offset(raster.Alpha)
	columns, rows := g.columns.positions(m.Width()), g.rows.positions(m.Height())
	parallel.Rows(len(rows), func(y, end int) {
		line := make([]float32, m.Width()*n) // A row with the old width.
		for ; y < end; y++ {
			p := rows[y]
			next := m.Row(min(p.pixel+1, m.Height()-1))
			for x := 0; x < len(line); x += n {
				g.rows.mix(line[x:][:n], m.Row(p.pixel)[x:], next[x:], p, alpha)
			}
			dst := result.Row(y)
			for x, p := range columns {
				g.columns.mix(dst[x*n:][:n], line[p.pixel*n:], line[min(p.pixel+1, m.Width()-1)*n:], p, alpha)
			}
		}
	})
	return result, nil
}
