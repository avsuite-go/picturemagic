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

// Changed: ported to Go from coders/heic.c in ImageMagick 7.1.2-39.

package heic

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/media/internal/heif"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the names of the special settings of the writer.
const (
	keepColor          = "heic:preserve-cicp"
	keepLight          = "heic:preserve-clli"
	chromaDownsampling = "heic:chroma-downsampling"
	chromaFormat       = "heic:chroma"
)

// These are the qualities with a special function.
const (
	usualQuality = 50
	bestQuality  = 100 // The encoder keeps all values.
)

// encode writes images. The first one is the primary image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	quality := o.Quality
	if quality == 0 {
		quality = usualQuality
	}
	encoder := heif.HEVC{Quality: quality, Lossless: quality >= bestQuality}
	if encoder.Lossless {
		encoder.Quality = usualQuality // The encoder does not use this value, but the file contains it.
	}
	method, err := downsampling(&o.Defines)
	if err != nil {
		return err
	}
	var file heif.Writer
	for _, m := range images {
		var info heif.Info
		if info.Color, err = colorMeaning(m, &o.Defines); err != nil {
			return err
		}
		if info.Light, err = light(m, &o.Defines); err != nil {
			return err
		}
		info.Turns = turns(m.Orientation)
		info.ICC, _ = m.Profiles.Get("icc")
		info.EXIF, _ = m.Profiles.Get("exif")
		info.XMP, _ = m.Profiles.Get("xmp")

		picture, kind, err := newPicture(m, info.Color)
		if err != nil {
			return err
		}
		way := method
		if kind == heif.YCbCr && !encoder.Lossless {
			way = heif.Nearest // The components need no conversion, and then the C program ignores the method.
		}
		if err := file.Add(picture.Subsampled(way), encoder, info); err != nil {
			return err
		}
	}
	return file.Write(w)
}

// downsampling returns the method for the color differences.
//
// Parameters:
//   - defines: the settings.
func downsampling(defines *raster.Properties) (heif.Downsampling, error) {
	if chroma, found := defines.Get(chromaFormat); found && chroma != "420" {
		return 0, fmt.Errorf("%w: the HEVC encoder can only write the chroma format 420", format.ErrUnsupported)
	}
	method, _ := defines.Get(chromaDownsampling)
	switch strings.ToLower(method) {
	case "average":
		return heif.AverageDifference, nil
	case "sharp-yuv":
		return 0, fmt.Errorf("%w: the method %s", format.ErrUnsupported, method)
	}
	return heif.AverageColor, nil
}

// setting returns the text of a special setting, or that of the property with the same name. The property comes from the file of the
// image.
//
// Parameters:
//   - m: the image.
//   - defines: the settings.
//   - name: the name of the setting and of the property.
//   - keep: the name of the setting that can prevent the use of the property.
//
// The second result tells if there is a text. The third one tells if it comes from the user.
func setting(m *raster.Image, defines *raster.Properties, name, keep string) (text string, found, user bool) {
	if text, found = defines.Get(name); found {
		return text, true, true
	}
	if !format.Disabled(defines, keep) {
		text, found = m.Properties.Get(name)
	}
	return text, found, false
}

// colorMeaning returns the meaning of the color components for the file, or nil.
//
// Parameters:
//   - m: the image.
//   - defines: the settings.
func colorMeaning(m *raster.Image, defines *raster.Properties) (*heif.Color, error) {
	text, found, user := setting(m, defines, propertyColor, keepColor)
	if _, profile := m.Profiles.Get("icc"); !found || profile && !user {
		return nil, nil
	}
	c := heif.Color{Primaries: 1, Transfer: 13, Matrix: 6} // A text without the fourth number selects the limited range.
	v, flags := geometry.Parse(text)
	for _, number := range []struct {
		flag  geometry.Flags
		value float64
		to    *uint16
		known []uint16
	}{
		{geometry.HasWidth, v.Rho, &c.Primaries, []uint16{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 22}},
		{geometry.HasHeight, v.Sigma, &c.Transfer, []uint16{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}},
		{geometry.HasX, v.Xi, &c.Matrix, []uint16{0, 1, 2, 4, 5, 6, 7, 9, 10, 12, 13}},
	} {
		if !flags.Has(number.flag) {
			continue
		}
		*number.to = uint16(number.value)
		if !slices.Contains(number.known, *number.to) {
			return nil, fmt.Errorf("%w: %s=%s has a number that the encoder cannot use", format.ErrUnsupported, propertyColor, text)
		}
	}
	c.Full = flags.Has(geometry.HasY) && uint8(v.Psi) != 0
	// The matrix 0 tells that the file has RGB components. The encoder cannot write them.
	if c.Matrix == 0 {
		if user {
			return nil, fmt.Errorf("%w: the HEVC encoder cannot write RGB components for %s=%s", format.ErrUnsupported, propertyColor, text)
		}
		c.Matrix = 6
	}
	return &c, nil
}

// light returns the brightness for the file, or nil.
//
// Parameters:
//   - m: the image.
//   - defines: the settings.
func light(m *raster.Image, defines *raster.Properties) (*heif.Light, error) {
	text, found, _ := setting(m, defines, propertyLight, keepLight)
	if !found {
		return nil, nil
	}
	first, second, _ := strings.Cut(text, ",")
	var numbers [2]int
	for i, part := range []string{first, second} {
		n, err := strconv.ParseUint(strings.TrimSpace(part), 10, 16)
		if err != nil {
			return nil, fmt.Errorf("%s=%s: %w", propertyLight, text, err)
		}
		numbers[i] = int(n)
	}
	return &heif.Light{MaxContent: numbers[0], MaxAverage: numbers[1]}, nil
}

// turns returns the transformations that a program must do to show an image with an orientation.
//
// Parameters:
//   - o: the orientation.
func turns(o raster.Orientation) []any {
	const leftRight, upDown = heif.Mirror(true), heif.Mirror(false)
	switch o {
	case raster.TopRight:
		return []any{leftRight}
	case raster.BottomRight:
		return []any{heif.Rotation(180)}
	case raster.BottomLeft:
		return []any{upDown}
	case raster.LeftTop:
		return []any{heif.Rotation(270), leftRight}
	case raster.RightTop:
		return []any{heif.Rotation(270)}
	case raster.RightBottom:
		return []any{heif.Rotation(270), upDown}
	case raster.LeftBottom:
		return []any{heif.Rotation(90)}
	}
	return nil
}

// newPicture copies the samples of an image to a picture with 8 bits. The second result tells what the picture contains.
//
// Parameters:
//   - m: the image.
//   - meaning: the meaning of the colors, or nil.
func newPicture(m *raster.Image, meaning *heif.Color) (*heif.Picture, heif.Kind, error) {
	kind, alpha := heif.RGB, m.Has(raster.Alpha)
	space := raster.SRGB
	if !m.Space.IsSRGBCompatible() {
		if !alpha {
			kind, space = heif.YCbCr, raster.YCbCr
		}
		if m.Space != space {
			var err error
			if m, err = colors.Convert(m, space, colors.Options{}); err != nil {
				return nil, 0, err
			}
		}
	} else if len(m.Channels()) == 1 {
		kind = heif.Gray
	}
	picture := heif.NewPicture(kind, m.Width(), m.Height(), alpha, meaning)
	red, green, blue := m.ColorOffsets()
	planes, offsets := picture.Color, []int{red, green, blue}[:len(picture.Color)]
	if alpha {
		planes, offsets = append(planes[:3:3], picture.Alpha), append(offsets, m.Offset(raster.Alpha))
	}
	step := len(m.Channels())
	parallel.Rows(m.Height(), func(from, to int) {
		for y := from; y < to; y++ {
			for i, plane := range planes {
				samples := m.Row(y)[offsets[i]:]
				row := plane.Row(y)
				for x := range row {
					row[x] = uint16(raster.To8(samples[x*step]))
				}
			}
		}
	})
	return picture, kind, nil
}
