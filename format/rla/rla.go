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

// Changed: ported to Go from coders/rla.c in ImageMagick 7.1.2-39.

// Package rla reads the images of Alias and Wavefront programs.
//
// As in ImageMagick, the reader accepts only samples with 8 bits.
package rla

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{Name: "RLA", Description: "Alias/Wavefront image", Single: true, Decode: decode})
}

const mostChannels = 3 // The highest number of color channels, and of alpha channels.

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	s = format.NewSource(data)
	s.Next(8) // The size of the full window.
	left, right := int16(s.Big16()), int16(s.Big16())
	bottom, top := int16(s.Big16()), int16(s.Big16())
	s.Next(4) // The frame and the type of the samples.
	channels, alphas := int(int16(s.Big16())), int(int16(s.Big16()))
	s.Next(4 + 16 + 4*24 + 4 + 128) // From the other channels to the name.
	description, _, _ := strings.Cut(string(s.Next(128)), "\x00")
	s.Next(64 + 32 + 32 + 20 + 24 + 8 + 32 + 2 + 12 + 32 + 10 + 32 + 36 + 4) // From the program to the position of the next image.
	switch {
	case s.Short():
		return nil, corrupt("the header")
	case channels < 0 || alphas < 0:
		return nil, corrupt("the number of channels")
	case channels > mostChannels || alphas > mostChannels:
		return nil, fmt.Errorf("the number of channels: %w", format.ErrUnsupported)
	case right < left || top < bottom:
		return nil, corrupt("the size of the image")
	}
	if channels == 0 {
		channels = mostChannels
	}
	width, height := int(right)-int(left)+1, int(top)-int(bottom)+1
	if height > s.Left()/4 {
		return nil, corrupt("the end of the file is missing")
	}
	var more []raster.Channel
	if alphas > 0 {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(width, height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	for i := range m.Pix {
		m.Pix[i] = raster.Max // The usual background. A row does not always have all pixels.
	}
	m.Depth = 16 // The value of ImageMagick.
	if len(description) > 127 {
		description = description[:127]
	}
	if description != "" {
		m.SetProperty("comment", description)
	}
	for y := height - 1; y >= 0; y-- {
		position := int(int32(s.Big32()))
		if position < 0 || position > len(data) {
			return nil, corrupt("the position of a row")
		}
		if err := readRow(m, y, format.NewSource(data[position:]), channels+alphas); err != nil {
			return nil, err
		}
	}
	return []*raster.Image{m}, nil
}

// readRow reads all channels of a row.
//
// Parameters:
//   - m: the image.
//   - y: the number of the row.
//   - s: the data of the row.
//   - channels: the number of channels in the file. All channels after the third channel are alpha.
func readRow(m *raster.Image, y int, s *format.Source, channels int) error {
	row, n, width := m.Row(y), len(m.Channels()), m.Width()
	pixels := 0
	for channel := range channels {
		samples := row[min(channel, n-1):]
		set := func(b byte) {
			samples[pixels%width*n] = raster.From8(b)
			pixels++
		}
		for left := int(int16(s.Big16())); left > 0; {
			b, _ := s.Byte()
			if left--; left == 0 {
				break
			}
			if count := int(int8(b)); count < 0 { // The samples are different.
				for range -count {
					b, _ := s.Byte()
					set(b)
				}
				left += count
			} else {
				b, _ := s.Byte()
				for range count + 1 {
					set(b)
				}
				left--
			}
		}
	}
	if pixels/channels > width {
		return corrupt("the number of samples in a row")
	}
	if s.Short() {
		return corrupt("the end of the file is missing")
	}
	return nil
}
