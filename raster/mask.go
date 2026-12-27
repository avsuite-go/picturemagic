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

// Changed: ported to Go from ClipPixelCacheNexus in MagickCore/cache.c, and from SetImageMask, SetImageRegionMask and
// CloneImageMaskChannels in MagickCore/image.c in ImageMagick 7.1.2-39.

package raster

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/parallel"
)

// SetMasks returns the image with other masks. The result uses the same samples as the image.
//
// Parameters:
//   - read, write: refer to [Image]. The value nil removes a mask.
func (m *Image) SetMasks(read, write []float32) *Image {
	if m.ReadMask == nil && m.WriteMask == nil && read == nil && write == nil {
		return m
	}
	c := *m
	c.ReadMask, c.WriteMask = read, write
	return &c
}

// withMasks returns the image with the masks of another image that has the same size.
func (m *Image) withMasks(from *Image) *Image { return m.SetMasks(from.ReadMask, from.WriteMask) }

// Mask makes a mask from the brightness of an image. The part of the mask outside of that image is black.
//
// Parameters:
//   - width, height: the size of the image that gets the mask.
//   - meter: returns the brightness of a pixel.
func (m *Image) Mask(width, height int, meter func(p []float32) float64) []float32 {
	mask, n := make([]float32, width*height), len(m.channels)
	for y := range min(height, m.height) {
		row := m.Row(y)
		for x := range min(width, m.width) {
			mask[y*width+x] = Sample(meter(row[x*n : x*n+n]))
		}
	}
	return mask
}

// Masks returns the number of the masks, from 0 to 2. ImageMagick counts them as channels.
func (m *Image) Masks() int {
	count := 0
	for _, mask := range [][]float32{m.ReadMask, m.WriteMask} {
		if mask != nil {
			count++
		}
	}
	return count
}

// Readable tells if a calculation that measures the image uses a pixel. This is the function of the read mask.
//
// Parameters:
//   - i: the number of the pixel. The first pixel has the number 0, and the first pixel of the second row has the number
//     [Image.Width].
func (m *Image) Readable(i int) bool { return m.ReadMask == nil || m.ReadMask[i] > Max/2 }

// Visible returns the image if it has no read mask. If not, it returns an image with only one row, which has the pixels that
// [Image.Readable] accepts. Thus a calculation for which the positions are not important does not need code for the mask. If the
// mask accepts no pixel, the result has a width of 0.
func (m *Image) Visible() *Image {
	if m.ReadMask == nil {
		return m
	}
	c, n := *m.SetMasks(nil, nil), len(m.channels)
	c.Pix = nil
	for i := range m.ReadMask {
		if m.Readable(i) {
			c.Pix = append(c.Pix, m.Pix[i*n:i*n+n]...)
		}
	}
	c.width, c.height = len(c.Pix)/n, 1
	return &c
}

// Protect completes an operation on an image that has a write mask. Where the mask is white, the result gets the colors and the
// alpha value of the image again. Where the mask is black, it keeps the new ones. Between them, the colors are a mix.
//
// The function changes the samples of the result, and also gives it the masks. An operation with several steps calls the function
// after each step. The function has no effect if the image has no masks, if the result already has them, or if the size is
// different. Refer to DETAILS.md for the mix where the image is not opaque.
//
// Parameters:
//   - before: the image before the operation. It can have a different color space. The function then uses its samples as they are.
//   - s: the channels that the operation changes.
//
// It returns the result. This is a new image if the operation made a palette, because a palette has no place for the mix.
func (m *Image) Protect(before *Image, s Selection) (*Image, error) {
	switch {
	case m.WriteMask != nil && &m.Pix[0] != &before.Pix[0]: // The operation used Restore, thus the palette is not correct now.
		return m.Direct(false, false)
	case before.ReadMask == nil && before.WriteMask == nil, m.ReadMask != nil:
		return m, nil
	case m.width != before.width || m.height != before.height:
		return m, nil
	case before.WriteMask == nil, &m.Pix[0] == &before.Pix[0]:
		return m.withMasks(before), nil
	}
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	m.Restore(before, before.WriteMask, s)
	return m.withMasks(before), nil
}

// Restore does the calculation of [Image.Protect], and changes the image itself.
//
// Parameters:
//   - before, s: refer to [Image.Protect].
//   - mask: the write mask.
func (m *Image) Restore(before *Image, mask []float32, s Selection) {
	pairs, n, step := m.sources(before, s), len(m.channels), len(before.channels)
	alpha, old := m.Offset(Alpha), before.Offset(Alpha)
	parallel.Rows(m.height, func(y, end int) {
		for i := y * m.width; i < end*m.width; i++ {
			part := float64(mask[i]) / Max
			if math.Abs(part) < 1e-12/Max {
				continue
			}
			p, q := before.Pix[i*step:i*step+step], m.Pix[i*n:i*n+n]
			opacity, opacityNew := float32(Max), 1.0
			if old >= 0 {
				opacity = p[old]
			} else if alpha >= 0 {
				opacity = 0 // A new alpha channel is transparent until the operation changes it.
			}
			if alpha >= 0 {
				opacityNew = float64(q[alpha]) / Max
				q[alpha] = opacity
			}
			keep := part * float64(opacity) / Max
			for _, c := range pairs {
				v := opacityNew * float64(q[c.to]) * (1 - keep)
				if c.from >= 0 {
					v += float64(keep * float64(p[c.from]))
				}
				q[c.to] = float32(v)
			}
		}
	})
}

// Steps does the steps of an operation, and protects the image after each of them. Refer to [Image.Protect].
//
// Parameters:
//   - s: the channels that the operation changes.
//   - steps: the functions. Each one gets the result of the function before it.
func (m *Image) Steps(s Selection, steps ...func(*Image) (*Image, error)) (*Image, error) {
	for _, step := range steps {
		next, err := step(m)
		if err != nil {
			return nil, err
		}
		if m, err = next.Protect(m, s); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// source is the position of a channel in a pixel of two images. The first position is negative if that image does not have the
// channel. The samples are then 0.
type source struct{ from, to int }

// sources returns the positions of the selected color channels. If one image is gray, refer to [Image.Arrange].
//
// Parameters:
//   - before: the image that gives the samples.
//   - s: the selected channels.
func (m *Image) sources(before *Image, s Selection) []source {
	red, green, blue := before.ColorOffsets()
	from := [...]int{Red: red, Green: green, Blue: blue, Black: before.Offset(Black)}
	var pairs []source
	for to, c := range m.Space.Channels() {
		if m.Changes(s, c) {
			pairs = append(pairs, source{from[c], to})
		}
	}
	return pairs
}

// Together does an operation that moves pixels, and moves the masks in the same way.
//
// Parameters:
//   - operation: gets the image from [Image.JoinMasks]. It must return an image with the same channels.
func (m *Image) Together(operation func(*Image) (*Image, error)) (*Image, error) {
	if m.ReadMask == nil && m.WriteMask == nil {
		return operation(m)
	}
	joined, err := m.JoinMasks()
	if err != nil {
		return nil, err
	}
	joined, problem := operation(joined)
	if joined == nil {
		return nil, problem
	}
	result, err := joined.SeparateMasks()
	if err != nil {
		return nil, err
	}
	return result, problem
}

// JoinMasks returns an image that has the masks as more channels at the end of each pixel, or the image itself if it has no masks. The
// channels are [MaskRead] and [MaskWrite].
func (m *Image) JoinMasks() (*Image, error) {
	if m.ReadMask == nil && m.WriteMask == nil {
		return m, nil
	}
	more := slices.Clone(m.channels[len(m.Space.Channels()):])
	if m.ReadMask != nil {
		more = append(more, MaskRead)
	}
	if m.WriteMask != nil {
		more = append(more, MaskWrite)
	}
	joined, err := m.Arrange(m.Space, more...)
	if err != nil {
		return nil, err
	}
	joined.Type = m.Type
	for c, plane := range map[Channel][]float32{MaskRead: m.ReadMask, MaskWrite: m.WriteMask} {
		for from, to := 0, joined.Offset(c); from < len(plane); from, to = from+1, to+len(joined.channels) {
			joined.Pix[to] = plane[from]
		}
	}
	return joined, nil
}

// SeparateMasks is the opposite of [Image.JoinMasks].
func (m *Image) SeparateMasks() (*Image, error) {
	if !m.Has(MaskRead) && !m.Has(MaskWrite) {
		return m, nil
	}
	more := slices.DeleteFunc(slices.Clone(m.channels[len(m.Space.Channels()):]), func(c Channel) bool { return c > Index })
	result, err := m.Arrange(m.Space, more...)
	if err != nil {
		return nil, err
	}
	result.Type, result.ReadMask, result.WriteMask = m.Type, m.Plane(MaskRead), m.Plane(MaskWrite)
	return result, nil
}

// Plane returns the samples of one channel, or nil if the image does not have it.
func (m *Image) Plane(c Channel) []float32 {
	if !m.Has(c) {
		return nil
	}
	samples := make([]float32, m.width*m.height)
	for i, j := 0, m.Offset(c); i < len(samples); i, j = i+1, j+len(m.channels) {
		samples[i] = m.Pix[j]
	}
	return samples
}
