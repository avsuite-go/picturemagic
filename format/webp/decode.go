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

// Changed: ported to Go from coders/webp.c in ImageMagick 7.1.2-39.

package webp

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	codec "github.com/avsuite-go/imagelibs/webp"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data, err := contents(s.Next(s.Left()))
	if err != nil {
		return nil, err
	}
	features, err := codec.GetFeatures(data)
	if err != nil {
		return nil, corrupt(err)
	}
	var images []*raster.Image
	if features.HasAnimation {
		images, err = decodeAnimation(data, o)
	} else {
		var m *raster.Image
		m, err = decodePicture(data, nil, o)
		images = []*raster.Image{m}
	}
	if err != nil {
		return nil, err
	}
	setProfiles(images, data)
	return images, nil
}

// corrupt returns the error for a file that the library refuses.
func corrupt(err error) error {
	if errors.Is(err, format.ErrLimit) {
		return err
	}
	return fmt.Errorf("%w: %v", format.ErrCorrupt, err)
}

// contents returns the part of a file that its header describes. Some programs write a size that is 12 or 20 bytes too large. The
// function corrects it.
func contents(data []byte) ([]byte, error) {
	if !isWebP(data) {
		return nil, fmt.Errorf("start of the file: %w", format.ErrCorrupt)
	}
	size := int64(binary.LittleEndian.Uint32(data[4:])) + 8
	switch size - int64(len(data)) {
	case 12, 12 + 8:
		data = slices.Clone(data)
		binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
		return data, nil
	}
	if size < headerSize || size > int64(len(data)) {
		return nil, fmt.Errorf("the size in the header is %d, but the file has %d bytes: %w", size, len(data), format.ErrCorrupt)
	}
	return data[:size], nil
}

// canvas is the area for the first image of an animation.
type canvas struct {
	width, height int
	x, y          int // The position of the image in the area.
}

// decodePicture reads one picture.
//
// Parameters:
//   - data: a file with one picture, or the data of an image in an animation.
//   - c: the area for the picture, or nil. The pixels outside of the picture are transparent.
//   - o: the options.
func decodePicture(data []byte, c *canvas, o *format.DecodeOptions) (*raster.Image, error) {
	features, err := codec.GetFeatures(data)
	if err != nil {
		return nil, corrupt(err)
	}
	width, height := features.Width, features.Height
	if c == nil {
		c = &canvas{width: width, height: height}
	}
	hasAlpha := features.HasAlpha || c.width != width || c.height != height
	var more []raster.Channel
	if hasAlpha {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(c.width, c.height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Interlace = 8, raster.InterlaceNone
	if features.Format == codec.FormatLossless {
		m.Quality = 100
	}
	// The picture can have a large size and a small file, because an area with one color needs almost no data.
	stride := 4 * width
	pixels := make([]byte, stride*height)
	if err := codec.DecodeRGBA(data, pixels, stride, &codec.DecodeOptions{Threads: true}); err != nil {
		return nil, corrupt(err)
	}
	n := len(m.Channels())
	columns := max(min(width, c.width-c.x), 0)
	parallel.Rows(max(min(height, c.height-c.y), 0), func(y, end int) {
		for ; y < end; y++ {
			from, to := pixels[y*stride:][:4*columns], m.Row(y + c.y)[min(c.x, c.width)*n:]
			for ; len(from) >= 4; from, to = from[4:], to[n:] {
				to[0], to[1], to[2] = raster.From8(from[0]), raster.From8(from[1]), raster.From8(from[2])
				if hasAlpha {
					to[3] = raster.From8(from[3])
				}
			}
		}
	})
	return m, nil
}

// decodeAnimation reads the images of an animation. As in ImageMagick, the first image has the size of the animation, and each other
// image has only the area that the file gives.
//
// Parameters:
//   - data: the file.
//   - o: the options.
func decodeAnimation(data []byte, o *format.DecodeOptions) ([]*raster.Image, error) {
	d, err := codec.NewDemuxer(data)
	if err != nil {
		return nil, corrupt(err)
	}
	if len(d.Frames) == 0 {
		return nil, fmt.Errorf("there is no image: %w", format.ErrCorrupt)
	}
	images := make([]*raster.Image, len(d.Frames))
	for i, f := range d.Frames {
		var area *canvas
		if i == 0 {
			area = &canvas{d.Width, d.Height, f.X, f.Y}
		}
		m, err := decodePicture(f.Data, area, o)
		if err != nil {
			return nil, fmt.Errorf("image %d: %w", i, err)
		}
		m.Page = raster.Page{Width: d.Width, Height: d.Height}
		if i > 0 {
			m.Page.X, m.Page.Y = f.X, f.Y
		}
		m.Animation = raster.Animation{Delay: f.Duration, Ticks: ticks, Dispose: raster.DisposeNone, Iterations: d.LoopCount}
		if f.Dispose == codec.DisposeBackground {
			m.Animation.Dispose = raster.DisposeBackground
		}
		blend := "AtopPreviousAlphaBlend"
		if f.Blend == codec.BlendAlpha {
			blend = "AtopBackgroundAlphaBlend"
		}
		m.SetProperty(blendProperty, blend)
		images[i] = m
		m.Quality = cmp.Or(m.Quality, images[0].Quality) // As in ImageMagick, a lossless first image has an effect on all images.
	}
	return images, nil
}

// setProfiles adds the metadata of a file to all images. An error in the metadata has no effect.
//
// Parameters:
//   - images: the images.
//   - data: the file.
func setProfiles(images []*raster.Image, data []byte) {
	mux, err := codec.ReadMux(data)
	if err != nil {
		return
	}
	flags, _ := mux.Flags()
	for _, p := range []struct {
		flag        codec.Flags // The flag in the header that is necessary, or 0.
		chunk, name string
	}{{codec.FlagICCP, "ICCP", "icc"}, {codec.FlagEXIF, "EXIF", "exif"}, {codec.FlagXMP, "XMP ", "xmp"}, {0, "XMP\x00", "xmp"}} {
		if p.flag != 0 && flags&p.flag == 0 {
			continue
		}
		chunk, err := mux.Chunk(p.chunk)
		if err != nil {
			continue
		}
		for _, m := range images {
			m.SetProfile(p.name, chunk)
		}
	}
}
