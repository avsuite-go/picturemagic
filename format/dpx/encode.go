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

// Changed: ported to Go from coders/dpx.c in ImageMagick 7.1.2-39.

package dpx

import (
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/film"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/filetime"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// block is the size of the header and of the space for the profile, or a part of it.
const block = 0x2000

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	profile, _ := m.Profiles.Get(profileName)
	const longest = 1 << 20
	if m.Width() > math.MaxUint32 || m.Height() > math.MaxUint32 || len(profile) > longest {
		return format.ErrLimit
	}
	horizontal, vertical, err := sampling(o)
	if err != nil {
		return err
	}
	hasYCbCr := isYCbCr(m.Space)
	shared := hasYCbCr && (horizontal == 2 || vertical == 2)
	if shared && m.Width()%2 != 0 {
		return fmt.Errorf("an odd width with the sampling factor 2: %w", format.ErrUnsupported)
	}

	r := film.Rows{Filled: m.Depth == 10 || m.Depth == 12}
	r.Encoding = samples.NewEncoding(&o.Defines, m.Depth, m.LittleEndian)
	descriptor := describe(m, o)
	r.Components, _ = components(descriptor)
	stride := film.Stride(len(r.Components)*m.Width(), r.Depth, r.Filled)
	if len(r.Components) == 1 && !(m.Type.IsGray() && !m.Has(raster.Alpha)) {
		// For these images, ImageMagick puts all components of a pixel in a row that has only space for one of them. The end of the row
		// is not in the file.
		descriptor := byte(rgba)
		switch {
		case hasYCbCr:
			descriptor = ycbcr
		case m.Has(raster.Alpha):
			descriptor = rgb
		}
		r.Components, _ = components(descriptor)
		if hasYCbCr && m.Has(raster.Alpha) {
			r.Components = append(r.Components, samples.Alpha)
		}
		r.Shared = shared
	}

	file := make([]byte, (block+len(profile)+block-1)/block*block)
	writeHeader(file, m, o, r.LittleEndian, descriptor)
	copy(file[atProfile:], profile)
	if _, err := w.Write(file); err != nil {
		return err
	}
	_, err = w.Write(r.Write(m, stride))
	return err
}

// sampling returns the numbers of pixels that use the same colors, from the setting "sampling-factor".
//
// Parameters:
//   - o: the options.
func sampling(o *format.EncodeOptions) (horizontal, vertical int, err error) {
	horizontal, vertical = 4, 4
	if text, found := o.Defines.Get("sampling-factor"); found {
		v, flags := geometry.Parse(text)
		if flags.Has(geometry.HasWidth) {
			horizontal = int(v.Rho)
		}
		if vertical = horizontal; flags.Has(geometry.HasHeight) {
			vertical = int(v.Sigma)
		}
	}
	possible := func(factor int) bool { return factor == 1 || factor == 2 || factor == 4 }
	if !possible(horizontal) && !possible(vertical) {
		return 0, 0, fmt.Errorf("unexpected sampling factor %dx%d", horizontal, vertical)
	}
	return horizontal, vertical, nil
}

// isYCbCr tells if a color space has brightness and two colors.
func isYCbCr(space raster.Colorspace) bool {
	return space == raster.YCbCr || space == raster.Rec601YCbCr || space == raster.Rec709YCbCr
}

// describe returns the number for the components of an image.
//
// Parameters:
//   - m: the image.
//   - o: the options.
func describe(m *raster.Image, o *format.EncodeOptions) byte {
	alpha := m.Has(raster.Alpha)
	switch {
	case isYCbCr(m.Space) && alpha:
		return ycbcra
	case isYCbCr(m.Space):
		return ycbcr
	case alpha && m.AlphaMode == raster.AlphaBlend:
		return rgba
	case o.Type() != raster.TrueColor && rows.IsGray(m):
		return luma
	case alpha:
		return rgba
	}
	return rgb
}

// writeHeader writes the header of a file.
//
// Parameters:
//   - file: the space before the samples.
//   - m: the image.
//   - o: the options.
//   - littleEndian: the order of the bytes in a number.
//   - descriptor: the number for the components.
func writeHeader(file []byte, m *raster.Image, o *format.EncodeOptions, littleEndian bool, descriptor byte) {
	order := order(littleEndian)
	put := func(at, v int) { order.PutUint32(file[at:], uint32(v)) }
	copy(file, bigEndianMark)
	if littleEndian {
		copy(file, littleEndianMark)
	}
	channels := 3
	if m.Type.IsGray() {
		channels = 1
	}
	if m.Has(raster.Alpha) {
		channels++
	}
	const generic, industry = 0x680, 0x180 // The sizes of the two parts of the header.
	put(atSamples, len(file))
	copy(file[atVersion:], "V2.0")
	put(atFileSize, channels*m.Width()*m.Height()+len(file))
	put(atDitto, 1)
	put(atGeneric, generic)
	put(atIndustry, industry)
	put(atUserSize, len(file)-block)
	copy(file[atTime:], filetime.Now().Format("2006-01-02T15:04:05+00:")) // The space is too small for the last two digits.
	copy(file[atCreator:], "https://imagemagick.org")
	put(atEncryption, math.MaxUint32)

	order.PutUint16(file[atOrientation:], uint16(film.OrientationNumber(m.Orientation)))
	order.PutUint16(file[atElementCount:], 1)
	put(atWidth, m.Width())
	put(atHeight, m.Height())
	file[atElements+atDescriptor], file[atElements+atDepth] = descriptor, byte(m.Depth)
	if m.Space == raster.Log {
		file[atElements+atTransfer] = density
	}
	if m.Depth == 10 || m.Depth == 12 {
		for i := range greatestElement { // ImageMagick also sets it for the elements that are not in the file.
			order.PutUint16(file[atElements+i*elementSize+atPacking:], 1)
		}
	}
	put(atElements+atPosition, len(file))
	if o.BaseWidth != 0 && (o.BaseWidth != m.Width() || o.BaseHeight != m.Height()) {
		m = withoutPlace(m)
	}
	film.Write(file, order, fields, m, o)
}

// withoutPlace returns the image without the properties for its place in a larger image. They are not correct after a change of the
// size.
func withoutPlace(m *raster.Image) *raster.Image {
	changed := *m
	changed.Properties = m.Properties.Clone()
	for _, name := range []string{"x_offset", "y_offset", "x_center", "y_center", "x_size", "y_size"} {
		changed.Properties.Delete("dpx:orientation." + name)
	}
	return &changed
}
