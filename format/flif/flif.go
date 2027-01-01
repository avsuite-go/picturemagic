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

// Changed: ported to Go from coders/flif.c in ImageMagick 7.1.2-39.

// Package flif reads and writes the format "Free Lossless Image Format", with one picture or with an animation.
//
// The file DETAILS.md gives the technical information.
package flif

import (
	"bytes"
	"compress/flate"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/flif/internal/codec"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// mark is the start of a file.
const mark = "FLIF"

const (
	maxSize    = 0xffff  // The largest width and height that ImageMagick writes.
	maxDelay   = 60000   // The longest time of a frame, in ticks.
	maxRepeats = 100     // The largest number of times that an animation plays.
	ticks      = 1000    // The number of ticks in a second.
	maxProfile = 1 << 26 // The largest size of metadata. More data are only in damaged files.
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "FLIF", Description: "Free Lossless Image Format", MIME: "image/flif",
		Detect: isFLIF, Decode: decode, Encode: encode})
}

// isFLIF tells if a file has this format.
func isFLIF(start []byte) bool {
	return len(start) >= len(mark) && strings.EqualFold(string(start[:len(mark)]), mark)
}

// errSize tells that the frames of an animation do not have the same size.
var errSize = errors.New("the images do not have the same size")

// chunks has the names of the metadata in a file, and the names of the profiles.
var chunks = []struct{ chunk, profile string }{{"iCCP", "icc"}, {"eXif", "exif"}, {"eXmp", "xmp"}}

// decode reads all frames. It is the function [format.Format.Decode]. If the setting "quality" is smaller than 100, it reads only a part of
// the pixels, and calculates the others.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	quality := 100
	if text, found := o.Defines.Get("quality"); found {
		if q, err := strconv.Atoi(text); err == nil && q > 0 {
			quality = min(q, quality)
		}
	}
	m, err := codec.Decode(s.Next(s.Left()), quality, o.Reserve)
	if err != nil {
		return nil, err
	}
	var images []*raster.Image
	for _, f := range m.Frames {
		var more []raster.Channel
		if len(f.Planes) > 3 {
			more = append(more, raster.Alpha)
		}
		image, err := o.NewImage(m.Width, m.Height, raster.SRGB, more...)
		if err != nil {
			return nil, err
		}
		unpack(image, f.Planes, 0xffff/m.Max)
		image.Depth = 8
		if m.Max > 255 {
			image.Depth = 16
		}
		image.Animation = raster.Animation{Delay: f.Delay, Ticks: ticks, Dispose: raster.DisposeBackground, Iterations: m.Repeats}
		for _, c := range chunks {
			if data, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(m.Chunks[c.chunk])), maxProfile)); err == nil {
				image.SetProfile(c.profile, data)
			}
		}
		images = append(images, image)
	}
	return images, nil
}

// unpack puts the samples of a frame into an image.
//
// Parameters:
//   - m: the image.
//   - planes: the planes of gray, of RGB, or of RGB and alpha.
//   - scale: the number of 16-bit steps in one step of a sample.
func unpack(m *raster.Image, planes [][]int32, scale int32) {
	channels := len(m.Channels())
	for c := range channels {
		offset, plane := c, planes[min(c, len(planes)-1)]
		if len(planes) > 3 && c == 3 {
			offset = m.Offset(raster.Alpha)
		}
		for y := range m.Height() {
			row := m.Row(y)
			for x, v := range plane[y*m.Width() : (y+1)*m.Width()] {
				row[x*channels+offset] = raster.From16(uint16(v * scale))
			}
		}
	}
}

// encode writes the images as one file. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	first := images[0]
	if first.Width() > maxSize || first.Height() > maxSize {
		return format.ErrLimit
	}
	m := &codec.Movie{Width: first.Width(), Height: first.Height(), Max: 255, Repeats: min(first.Animation.Iterations, maxRepeats), Chunks: map[string][]byte{}}
	channels := 1
	images = append([]*raster.Image(nil), images...)
	for i, image := range images {
		if image.Width() != m.Width || image.Height() != m.Height {
			return errSize
		}
		if image.Depth > 8 {
			m.Max = 0xffff
		}
		image, err := rows.Color(image)
		if err != nil {
			return err
		}
		images[i] = image
		if !rows.IsGray(image) {
			channels = max(channels, 3)
		}
		if isTransparent(image) {
			channels = 4
		}
	}
	for _, image := range images {
		delay := 0
		if a := image.Animation; a.Ticks > 0 {
			delay = min(ticks*a.Delay/a.Ticks, maxDelay)
		}
		m.Frames = append(m.Frames, &codec.Frame{Planes: pack(image, channels, m.Max), Delay: delay})
	}
	for _, c := range chunks {
		if data, found := first.Profiles.Get(c.profile); found {
			var b bytes.Buffer
			z, err := flate.NewWriter(&b, flate.BestCompression)
			if err != nil {
				return err
			}
			if _, err = z.Write(data); err == nil {
				err = z.Close()
			}
			if err != nil {
				return err
			}
			m.Chunks[c.chunk] = b.Bytes()
		}
	}
	options := &codec.Options{Interlaced: o.Interlace > raster.InterlaceNone}
	if o.Quality > 0 {
		options.Loss = int(int32(100-min(o.Quality, 100))*(m.Max/255)) / 10
	}
	data, err := codec.Encode(m, options)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// isTransparent tells if an image has pixels that are not opaque.
//
// Parameters:
//   - m: the image.
func isTransparent(m *raster.Image) bool {
	offset, channels := m.Offset(raster.Alpha), len(m.Channels())
	if offset < 0 {
		return false
	}
	for i := offset; i < len(m.Pix); i += channels {
		if m.Pix[i] < raster.Max {
			return true
		}
	}
	return false
}

// pack returns the samples of an image in planes.
//
// Parameters:
//   - m: the image. It has the colors red, green and blue, or gray.
//   - channels: the number of planes: 1, 3 or 4.
//   - most: the value of a sample with the full intensity: 255 or 65535.
func pack(m *raster.Image, channels int, most int32) [][]int32 {
	planes := make([][]int32, channels)
	red, green, blue := m.ColorOffsets()
	offsets, size := [4]int{red, green, blue, m.Offset(raster.Alpha)}, len(m.Channels())
	for c := range planes {
		plane, offset := make([]int32, m.Width()*m.Height()), offsets[c]
		for i := range plane {
			switch {
			case offset < 0:
				plane[i] = most
			case most > 255:
				plane[i] = int32(raster.To16(m.Pix[i*size+offset]))
			default:
				plane[i] = int32(raster.To8(m.Pix[i*size+offset]))
			}
		}
		planes[c] = plane
	}
	return planes
}
