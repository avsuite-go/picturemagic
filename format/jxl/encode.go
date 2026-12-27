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

// Changed: ported to Go from coders/jxl.c in ImageMagick 7.1.2-39.

package jxl

import (
	"bytes"
	"fmt"
	"io"
	"math"

	codec "github.com/avsuite-go/imagelibs/jxl"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes one image, or an animation if there are more. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	width, height := images[0].Width(), images[0].Height()
	if len(images) > 1 {
		width, height = canvasSize(images)
	}
	list, err := prepare(images, width, height)
	if err != nil {
		return err
	}
	first := list[0]
	kind, layout := sampleLayout(first.Depth, &first.Properties)
	options := newOptions(first, o)
	options.Width, options.Height = width, height
	options.Format = codec.PixelFormat{Channels: len(first.Channels()), Type: kind}
	if len(list) > 1 {
		options.Animation = newAnimation(first.Animation)
	}
	to, err := newEncoder(w, first, options)
	if err != nil {
		return err
	}
	pack := packer{layout: layout, format: options.Format}
	if len(list) == 1 {
		if err := to.WriteFrame(pack.image(first, 0)); err != nil {
			return failure(err)
		}
		return to.Close()
	}
	c, err := newCanvas(first, width, height)
	if err != nil {
		return err
	}
	for i, m := range list {
		if err := to.WriteFrame(pack.image(c.draw(m), duration(m.Animation, options.Animation, i == len(list)-1))); err != nil {
			return failure(err)
		}
		c.dispose(m)
	}
	return to.Close()
}

// prepare changes the images to the same color space, depth and channels. A single image keeps them, if the format permits this.
//
// Parameters:
//   - images: the images. They do not change.
//   - width, height: the size of the animation.
func prepare(images []*raster.Image, width, height int) ([]*raster.Image, error) {
	space, depth := images[0].Space, 0
	if !space.IsSRGBCompatible() {
		space = raster.SRGB
	}
	for _, m := range images {
		if m.Space != space {
			space = raster.SRGB
		}
		depth = max(depth, m.Depth)
	}
	var more []raster.Channel
	if needsAlpha(images, width, height) {
		more = []raster.Channel{raster.Alpha}
	}
	list := make([]*raster.Image, len(images))
	for i, m := range images {
		var err error
		if m.Space != space {
			if m, err = colors.Convert(m, space, colors.Options{}); err != nil {
				return nil, err
			}
		}
		// This also removes a palette.
		if list[i], err = m.Arrange(space, more...); err != nil {
			return nil, err
		}
		list[i].Depth = depth
	}
	return list, nil
}

// newOptions reads the settings, and the metadata that the file can contain.
//
// Parameters:
//   - m: the first image.
//   - o: the options of the caller.
func newOptions(m *raster.Image, o *format.EncodeOptions) codec.EncodeOptions {
	options := codec.EncodeOptions{Distance: distance(o), Orientation: max(1, int(m.Orientation))}
	if v, found := setting(&o.Defines, "jxl:effort", 100); found && v >= 1 && v < 11 {
		options.Effort = int(v)
	}
	if exif, _ := m.Profiles.Get("exif"); len(exif) > len(exifName) {
		options.Exif = bytes.TrimPrefix(exif, []byte(exifName))
	}
	options.XMP, _ = m.Profiles.Get("xmp")
	const linear, curved = 8, 13 // The numbers of the transfer characteristics in ITU-T H.273.
	options.Color = codec.ColorSpace{Primaries: 1, Transfer: curved}
	if m.Space == raster.RGB || m.Space == raster.SCRGB || m.Space == raster.LinearGRAY {
		options.Color.Transfer = linear
	}
	return options
}

// distance returns the permitted loss: 0 for a file without loss, or up to 25.
//
// Parameters:
//   - o: the options of the caller.
func distance(o *format.EncodeOptions) float32 {
	const usual = 1
	if _, found := o.Defines.Get("jxl:distance"); found {
		if v, found := setting(&o.Defines, "jxl:distance", 25); found {
			return float32(v)
		}
	} else if v, found := setting(&o.Defines, "jxl:quality", 100); found {
		return codec.DistanceFromQuality(float32(v))
	}
	if o.Quality == 0 {
		return usual
	}
	return codec.DistanceFromQuality(float32(o.Quality))
}

// setting returns the number in a special setting. The second result is false if there is no number, or if it is out of range.
//
// Parameters:
//   - defines: the settings.
//   - name: the name of the setting.
//   - limit: the highest number. The lowest number is 0.
func setting(defines *raster.Properties, name string, limit float64) (float64, bool) {
	text, _ := defines.Get(name)
	v, used := number.Parse(text)
	return v, used > 0 && v >= 0 && v <= limit
}

// newEncoder makes the encoder of the library. The file gets the ICC profile of the image, if it is applicable to the samples.
//
// Parameters:
//   - w: the destination.
//   - m: the first image.
//   - options: the options for the library.
func newEncoder(w io.Writer, m *raster.Image, options codec.EncodeOptions) (*codec.Encoder, error) {
	if icc, _ := m.Profiles.Get("icc"); matches(icc, m.Space) {
		with := options
		with.Color = codec.ColorSpace{ICC: icc}
		e, err := codec.NewEncoder(w, with)
		if err == nil {
			return e, nil
		}
		// If the profile is only a problem for a file with loss, a file without the profile has incorrect colors.
		if with.Distance = 0; options.Distance > 0 {
			if _, other := codec.NewEncoder(w, with); other == nil {
				return nil, fmt.Errorf("%w: a file with loss cannot have this color profile, but a file with the quality 100 can: %v",
					format.ErrUnsupported, err)
			}
		}
	}
	e, err := codec.NewEncoder(w, options)
	if err != nil {
		return nil, failure(err)
	}
	return e, nil
}

// matches tells if a profile is for the color channels of an image.
//
// Parameters:
//   - icc: the profile.
//   - space: the color space of the image.
func matches(icc []byte, space raster.Colorspace) bool {
	const headerSize = 128
	if len(icc) < headerSize || string(icc[36:40]) != "acsp" {
		return false
	}
	if space.IsGray() {
		return string(icc[16:20]) == "GRAY"
	}
	return string(icc[16:20]) == "RGB "
}

// packer changes the samples of images for the library.
type packer struct {
	layout raster.Layout
	format codec.PixelFormat
	pixels []byte // The result. The library copies it.
}

// image returns the frame for an image.
//
// Parameters:
//   - m: the image.
//   - ticks: the time of the frame.
func (p *packer) image(m *raster.Image, ticks uint32) codec.Image {
	stride := m.Width() * p.format.PixelSize()
	if p.pixels == nil {
		p.pixels = make([]byte, stride*m.Height())
	}
	pack := p.layout.Packer()
	parallel.Rows(m.Height(), func(from, to int) {
		for y := from; y < to; y++ {
			pack(p.pixels[y*stride:][:stride], m.Row(y))
		}
	})
	return codec.Image{Pixels: p.pixels, Stride: stride, Duration: ticks}
}

// newAnimation returns the time base of an animation. That of the first image is applicable to all images.
//
// Parameters:
//   - first: the time information of the first image.
func newAnimation(first raster.Animation) *codec.Animation {
	ticks := first.Ticks
	if ticks <= 0 {
		ticks = usualTicks
	}
	return &codec.Animation{TicksNumerator: uint32(ticks), TicksDenominator: 1, Loops: uint32(first.Iterations)}
}

// duration returns the time of a frame in ticks of the animation.
//
// Parameters:
//   - a: the time information of the image.
//   - base: the time base of the animation.
//   - last: this is the last frame.
func duration(a raster.Animation, base *codec.Animation, last bool) uint32 {
	ticks := float64(a.Delay)
	if a.Ticks > 0 && a.Ticks != int(base.TicksNumerator) {
		ticks = math.Floor(ticks*float64(base.TicksNumerator)/float64(a.Ticks) + 0.5)
	}
	if ticks < 1 && !last {
		ticks = 1 // A program does not show a frame without a duration, unless it is the last one.
	}
	return uint32(min(max(0, ticks), math.MaxUint32))
}
