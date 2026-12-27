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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

package psd

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the resources of a file that the reader examines.
const (
	resourceResolution = 0x03ed
	resourceICC        = 0x040f
	resourceVersion    = 0x0421 // It tells if the file has the full picture, and not only the layers.
)

// decoder reads a file.
type decoder struct {
	reader
	document
	*format.DecodeOptions

	width, height int
	channels      int
	merged        bool          // The file has the full picture.
	base          *raster.Image // An image with one pixel. It has the color space, the palette and the metadata of the file.
	resources     []byte        // The profile "8bim".
}

// decode reads the full picture and the layers. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	d := &decoder{reader: reader{data: s.Next(s.Left()), order: binary.BigEndian}, DecodeOptions: o, merged: true}
	if err := d.header(); err != nil {
		return nil, err
	}
	if err := d.palette(); err != nil {
		return nil, err
	}
	if err := d.readResources(); err != nil {
		return nil, err
	}
	size := d.size()
	if size == 8 {
		d.uint32()
		size = d.uint32()
	}
	var list []*raster.Image
	alpha := false
	if size != 0 {
		r := newLayerReader(d.reader, d.document, d.base, o)
		var err error
		if list, err = r.read(); err != nil {
			return nil, err
		}
		alpha = r.alpha
		if list == nil { // The number of the channels tells if there is an alpha channel.
			alpha = alpha || d.channels > d.colors && (d.mode == modeGray || d.mode == modeRGB || d.mode == modeCMYK)
		}
		d.seek(d.at + size)
	}
	if d.short {
		return nil, corrupt("the size of the layers")
	}
	picture, err := d.picture(alpha, list)
	if err != nil {
		return nil, err
	}
	d.setProfiles(picture, list)
	return append([]*raster.Image{picture}, list...), nil
}

// header reads the size and the type of the file, and makes the base image.
func (d *decoder) header() error {
	mark, version := string(d.next(4)), d.uint16()
	d.next(6)
	d.channels, d.height, d.width, d.depth, d.mode = d.uint16(), d.uint32(), d.uint32(), d.uint16(), mode(d.uint16())
	if d.short || !strings.EqualFold(mark, signature) || version != 1 && version != 2 {
		return corrupt("the header")
	}
	d.large = version == 2
	if d.channels < 1 || d.channels > maxChannels {
		return corrupt("the number of channels")
	}
	limit := maxSmallSide
	if d.large {
		limit = maxLargeSide
	}
	if d.width > limit || d.height > limit {
		return fmt.Errorf("%d×%d pixels: %w", d.width, d.height, format.ErrLimit)
	}
	if d.width == 0 || d.height == 0 {
		return corrupt("the size of the image")
	}
	switch d.depth {
	case 1, 8, 16, 32:
	default:
		return corrupt("the number of bits")
	}
	space, intent := raster.SRGB, raster.Perceptual
	d.colors = 3
	switch d.mode {
	case modeRGB:
	case modeLab:
		space = raster.Lab
	case modeCMYK:
		space, d.colors = raster.CMYK, 4
	case modeBitmap, modeGray, modeDuotone:
		space, d.colors = raster.GRAY, 1
	case modeIndexed:
		d.colors = 1
		if d.channels > 3 {
			return corrupt("the number of channels")
		}
	case modeMultichannel:
		if d.channels < 3 {
			space, d.colors = raster.GRAY, d.channels
		}
	default:
		return corrupt("the type of the colors")
	}
	if d.channels < d.colors || d.depth == 1 && d.colors > 1 {
		return corrupt("the number of channels")
	}
	var more []raster.Channel
	if d.mode == modeIndexed && d.depth != 32 {
		more = append(more, raster.Index)
	}
	var err error
	if d.base, err = raster.New(1, 1, space, more...); err != nil {
		return err
	}
	d.base.Depth, d.base.Interlace = d.depth, raster.InterlaceNone
	if d.base.Intent = intent; space == raster.GRAY {
		d.base.Intent = raster.IntentUnknown
	}
	if text, found := d.Defines.Get("background"); found {
		if spec, err := colors.Parse(text); err == nil {
			d.base.Background = colors.ConvertColor(spec.Color, spec.Space, raster.SRGB, colors.Options{})
		}
	}
	return nil
}

// palette reads the colors of a file with a palette. The information for other types has no effect.
func (d *decoder) palette() error {
	data := d.next(d.uint32())
	if d.short {
		return corrupt("the palette")
	}
	if !d.base.Has(raster.Index) {
		return nil
	}
	n := len(data) / 3
	if n < 1 || n > 1<<16 {
		return corrupt("the palette")
	}
	d.base.Palette = make([]raster.Color, n)
	for i := range d.base.Palette {
		d.base.Palette[i] = raster.Color{Red: raster.From8(data[i]), Green: raster.From8(data[n+i]), Blue: raster.From8(data[2*n+i]), Alpha: raster.Max}
	}
	return nil
}

// readResources reads the resources. A damaged resource has no effect on the image, but the file then has no profile "8bim".
func (d *decoder) readResources() error {
	data := d.next(d.uint32())
	if d.short || len(data) > 0 && (len(data) < 4 || !strings.EqualFold(string(data[:4]), blockMark)) {
		return corrupt("the resources")
	}
	if len(data) < 16 {
		return nil
	}
	d.resources = data
	for r := (reader{data: data, order: binary.BigEndian}); len(data)-r.at > 7 && strings.EqualFold(r.key(), blockMark); {
		id, name := r.uint16(), int(r.byte())
		if r.next(name | 1); r.short || len(data)-r.at < 4 {
			break
		}
		size := r.uint32()
		contents := r.next(size)
		if r.short {
			d.resources = nil
			break
		}
		switch {
		case id == resourceResolution && size >= 16:
			d.resolution(int(binary.BigEndian.Uint16(contents)), int(binary.BigEndian.Uint16(contents[8:])))
		case id == resourceVersion && size > 4:
			d.merged = d.merged && contents[4] != 0
		}
		r.next(min(size&1, len(data)-r.at))
	}
	return nil
}

// resolution sets the resolution of all images.
//
// Parameters:
//   - x, y: the number of pixels per inch.
func (d *decoder) resolution(x, y int) {
	d.base.Resolution = raster.Resolution{X: float64(x), Y: float64(y), Unit: raster.PixelsPerInch}
	d.base.Properties.Set("tiff:XResolution", fmt.Sprintf("%6d", x))
	d.base.Properties.Set("tiff:YResolution", fmt.Sprintf("%6d", y))
}

// picture reads the full picture. If the file does not have it, the function makes it from the layers.
//
// Parameters:
//   - alpha: the picture has an alpha channel.
//   - list: the layers.
func (d *decoder) picture(alpha bool, list []*raster.Image) (*raster.Image, error) {
	if d.merged || len(list) == 0 {
		m, err := d.readPicture(alpha)
		if err == nil || len(list) == 0 {
			return m, err
		}
	}
	m, err := d.image(true)
	if err != nil {
		return nil, err
	}
	m.Background.Alpha = 0
	back, err := m.NewFilled(m.Width(), m.Height(), m.Background)
	if err != nil {
		return nil, err
	}
	stack := []layers.Layer{{Image: back, Method: composite.Over}}
	for _, l := range list {
		method, _ := composite.ParseMethod(l.Layer.Compose)
		stack = append(stack, layers.Layer{Image: l, Method: method})
	}
	return layers.Merge(stack, layers.FirstPage, composite.Options{})
}

// image makes an empty image for the full picture.
//
// Parameters:
//   - alpha: the image has an alpha channel.
func (d *decoder) image(alpha bool) (*raster.Image, error) {
	var more []raster.Channel
	if alpha {
		more = append(more, raster.Alpha)
	}
	if d.base.Has(raster.Index) {
		more = append(more, raster.Index)
	}
	m, err := d.NewImage(d.width, d.height, d.base.Space, more...)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Palette, m.Metadata = d.depth, d.base.Palette, d.base.Metadata.Clone()
	if m.Space == raster.GRAY && !alpha {
		m.Type = raster.Grayscale
	}
	return m, nil
}

// readPicture reads the samples of the full picture.
//
// Parameters:
//   - alpha: the picture has an alpha channel.
func (d *decoder) readPicture(alpha bool) (*raster.Image, error) {
	bits := d.sampleBits(d.base)
	// A row with the compression RLE has at least two bytes for 128 bytes of samples.
	if (d.height*rowSize(d.width, bits)+63)/64 > (len(d.data)-d.at)/min(d.channels, d.colors) {
		return nil, corrupt("the size of the image")
	}
	method := d.uint16()
	if method != compressNone && method != compressRLE {
		return nil, corrupt("the compression")
	}
	m, err := d.image(alpha)
	if err != nil {
		return nil, err
	}
	var sizes []int
	if method == compressRLE {
		sizes = d.readRowSizes(d.channels * d.height)
	}
	var planes []target
	for id := range d.channels {
		var p *plane
		if method == compressRLE {
			p = &plane{rowSize: rowSize(d.width, bits)}
			err = d.readPacked(p, sizes[min(id*d.height, len(sizes)):min((id+1)*d.height, len(sizes))])
		} else {
			p, err = d.readPlane(d.width, d.height, bits, method, 0)
		}
		if err != nil {
			return nil, err
		}
		if offset := d.offset(m, id); offset >= 0 {
			planes = append(planes, target{p, offset})
		}
	}
	if err := d.store(m, planes); err != nil {
		return nil, err
	}
	m.Compression = compressions[method]
	d.finish(m)
	return m, nil
}

// finish inverts the inks of the full picture. Photoshop blends transparent pixels with white, and the function also removes this
// effect. The setting "psd:alpha-unblend=off" prevents this.
func (d *decoder) finish(m *raster.Image) {
	alpha := m.Offset(raster.Alpha)
	setting, found := d.Defines.Get("psd:alpha-unblend")
	keep := found && isFalse(setting)
	switch {
	case m.Space == raster.CMYK:
		m.EachPixel(func(p []float32) { invert(p[:4]) })
	case m.Space == raster.SRGB && alpha >= 0 && !keep:
		m.EachPixel(func(p []float32) {
			if gamma := 1.0 / raster.Max * float64(p[alpha]); gamma != 0 && gamma != 1 {
				for i, v := range p[:3] {
					p[i] = float32((float64(v) - float64((1-gamma)*raster.Max)) / gamma)
				}
			}
		})
	}
}

// isFalse tells if a setting has one of the words for "no".
func isFalse(text string) bool {
	switch strings.ToLower(text) {
	case "false", "off", "no", "0":
		return true
	}
	return false
}

// setProfiles adds the profiles of the file.
//
// Parameters:
//   - picture: the full picture.
//   - list: the layers. They get only the color profile, but the setting "psd:replicate-profile" gives them all profiles.
func (d *decoder) setProfiles(picture *raster.Image, list []*raster.Image) {
	picture.SetProfile("8bim", d.resources)
	icc, _ := picture.Profiles.Get("icc")
	all := format.Enabled(&d.Defines, "psd:replicate-profile")
	for _, m := range list {
		if all {
			m.SetProfile("8bim", d.resources)
		} else {
			m.SetProfile("icc", icc)
		}
	}
}
