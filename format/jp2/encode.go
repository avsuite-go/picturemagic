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

// Changed: ported to Go from coders/jp2.c in ImageMagick 7.1.2-39.

package jp2

import (
	"fmt"
	"image"
	"io"
	"strings"

	codec "github.com/avsuite-go/imagelibs/openjpeg"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes one image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > 1 {
		return fmt.Errorf("%d images in one file: %w", len(images), format.ErrUnsupported)
	}
	m := images[0]
	options, err := encodeOptions(m, o)
	if err != nil {
		return err
	}
	space, channels := codec.ColorSRGB, []raster.Channel{raster.Red, raster.Green, raster.Blue}
	switch {
	case m.Space == raster.YUV: // Without the alpha values.
		space = codec.ColorSYCC
	case m.Space.IsGray():
		space, channels = codec.ColorGray, []raster.Channel{raster.Gray}
	case !m.Space.IsSRGBCompatible():
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return err
		}
	}
	if m.Has(raster.Alpha) && space != codec.ColorSYCC {
		channels = append(channels, raster.Alpha)
	}
	options.Transform = codec.TransformOff
	if len(channels) == 3 {
		options.Transform = codec.TransformOn
	}
	precision := m.Depth
	if precision == 1 && o.Name == "JP2" {
		precision++ // ImageMagick does this because of a defect in earlier versions of OpenJPEG.
	}
	if precision > 31 {
		return fmt.Errorf("%d bits for each sample: %w", precision, format.ErrUnsupported)
	}
	dx, dy := sampling(&o.Defines)
	picture := &codec.Image{Bounds: image.Rect(0, 0, (m.Width()-1)*dx+1, (m.Height()-1)*dy+1), ColorSpace: space}
	for _, channel := range channels {
		c := codec.Component{Width: m.Width(), Height: m.Height(), Stride: m.Width(), DX: dx, DY: dy, Precision: precision}
		if channel == raster.Alpha {
			c.Kind = codec.ChannelOpacity
		}
		c.Samples = integers(m, channel, &c)
		picture.Components = append(picture.Components, c)
	}
	data, err := codec.Encode(picture, options)
	if err != nil {
		// The transform of a picture with strong noise can give numbers that are too large for the usual 2 guard bits. ImageMagick then
		// writes a damaged file.
		options.GuardBits = 4
		data, err = codec.Encode(picture, options)
	}
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// encodeOptions returns the options for the library.
//
// Parameters:
//   - m: the image.
//   - o: the options of the caller.
func encodeOptions(m *raster.Image, o *format.EncodeOptions) (*codec.EncodeOptions, error) {
	defines := &o.Defines
	// ImageMagick writes a code stream only for the name J2K. The other names give a JP2 file.
	options := &codec.EncodeOptions{Raw: o.Name == "J2K", Profile: profile(m)}
	options.Comment, _ = m.Properties.Get("comment")
	var found bool
	if options.Resolutions, found = format.Integer(defines, "jp2:number-resolutions"); !found {
		options.Resolutions = resolutions(m.Width(), m.Height())
	}
	if text, found := defines.Get("extract"); found {
		r := geometry.Rect{}
		if flags := geometry.Absolute(text, &r); !flags.Has(geometry.HasHeight) {
			r.Height = r.Width
		}
		options.TileSize, options.TileOrigin = image.Pt(r.Width, r.Height), image.Pt(r.X, r.Y)
		options.Resolutions = resolutions(r.Width, r.Height)
		if r.Width == 0 || r.Height == 0 {
			return nil, fmt.Errorf("tiles with the size %q: %w", text, raster.ErrSize)
		}
	}
	if options.Resolutions < 1 {
		return nil, fmt.Errorf("%d resolutions are not possible", options.Resolutions)
	}
	order, _ := defines.Get("jp2:progression-order")
	for _, p := range []codec.Progression{codec.LRCP, codec.RLCP, codec.RPCL, codec.PCRL, codec.CPRL} {
		if strings.EqualFold(order, p.String()) {
			options.Progression = p
		}
	}
	setLayers(options, o)
	return options, nil
}

// setLayers sets the quality or the size of the layers. Without a setting, the file has no loss.
//
// Parameters:
//   - options: the options that get the layers.
//   - o: the options of the caller.
func setLayers(options *codec.EncodeOptions, o *format.EncodeOptions) {
	quality, hasQuality := o.Defines.Get("jp2:quality")
	rate, hasRate := o.Defines.Get("jp2:rate")
	first := float32(0)
	if o.Quality != 0 && o.Quality != 100 {
		first = float32(o.Quality)
	}
	if hasQuality {
		options.Quality = layers(quality, first)
	} else if first != 0 {
		options.Quality = []float32{first}
	}
	if !hasRate || options.Profile != codec.ProfileNone { // The profiles have a fixed rate.
		return
	}
	rates := layers(rate, 0)
	if options.Quality == nil {
		options.Rates = rates
		return
	}
	// The quality has priority, but the rates give the number of layers.
	list := make([]float32, len(rates))
	copy(list, options.Quality)
	options.Quality = list
}

// layers reads the numbers for the layers. An incorrect number stops the list, but it still makes a layer.
//
// Parameters:
//   - text: the numbers with commas between them.
//   - first: the value of the first layer if there is no number.
func layers(text string, first float32) []float32 {
	const most = 99
	result := []float32{}
	for {
		v, n := number.Parse(text)
		if n == 0 {
			if len(result) > 0 {
				first = 0
			}
			return append(result, first)
		}
		result = append(result, float32(v))
		_, rest, more := strings.Cut(text, ",")
		if !more {
			return result
		}
		if len(result) == most {
			return append(result, 0)
		}
		text = rest
	}
}

// resolutions returns the number of resolutions for a size, from 1 to 6.
//
// Parameters:
//   - width, height: the size of the picture or of a tile.
func resolutions(width, height int) int {
	n := 1
	for n < 6 && min(width, height) >= 1<<n {
		n++
	}
	return n
}

// profile returns the profile for digital cinema if the image has one of its sizes and 12 bits for each sample.
func profile(m *raster.Image) codec.Profile {
	switch {
	case m.Depth != 12:
		return codec.ProfileNone
	case m.Width() == 4096 || m.Height() == 2160:
		return codec.Cinema4K
	case m.Width() == 2048 || m.Height() == 1080:
		return codec.Cinema2K
	default:
		return codec.ProfileNone
	}
}

// sampling returns the distances between two samples on the reference grid. The setting "sampling-factor" has them.
//
// Parameters:
//   - defines: the settings.
func sampling(defines *raster.Properties) (dx, dy int) {
	text, _ := defines.Get("sampling-factor")
	v, flags := geometry.Parse(text)
	dx = 1
	if flags.Has(geometry.HasWidth) {
		dx = int(max(v.Rho, 1))
	}
	dy = dx
	if flags.Has(geometry.HasHeight) {
		dy = int(max(v.Sigma, 1))
	}
	return dx, dy
}

// integers returns the integers for the samples of a channel. The function removes the fraction, as ImageMagick does.
//
// Parameters:
//   - m: the image.
//   - channel: the channel.
//   - c: the component that gets the integers.
func integers(m *raster.Image, channel raster.Channel, c *codec.Component) []int32 {
	n, offset, width := len(m.Channels()), m.Offset(channel), m.Width()
	scale := float64(raster.DepthMax(c.Precision)) / raster.Max
	result := make([]int32, width*m.Height())
	if c.DX == 1 && c.DY == 1 {
		parallel.Rows(m.Height(), func(y, end int) {
			for ; y < end; y++ {
				row, to := m.Row(y)[offset:], result[y*width:][:width]
				for x := range to {
					to[x] = int32(scale * float64(row[x*n]))
				}
			}
		})
		return result
	}
	// ImageMagick uses only the start of the component if there is a distance between the samples. The other integers are 0.
	stepX, stepY := number.Reciprocal(float64(c.DX)), number.Reciprocal(float64(c.DY))
	for y := range m.Height() {
		row, start := m.Row(y)[offset:], float64(y)*stepY*float64(width)*stepX
		for x := range width {
			result[int(start+float64(float64(x)*stepX))] = int32(scale * float64(row[x*n]))
		}
	}
	return result
}
