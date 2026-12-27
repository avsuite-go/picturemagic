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

// Package heic reads the formats AVCI, AVIF, HEIC and HEIF. It writes AVIF, HEIC and HEIF.
//
// The file DETAILS.md of the module gives the technical information.
package heic

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/media/internal/heif"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the names of the properties and of the special settings.
const (
	propertyColor    = "heic:cicp"
	propertyLight    = "heic:clli"
	usePrimary       = "heic:primary-image"
	useDepth         = "heic:depth-image"
	keepOrientation  = "heic:preserve-orientation"
	chromaUpsampling = "heic:chroma-upsampling"
)

// startSize is the number of bytes with the names of the formats of a file.
const startSize = 128

func init() {
	const module = "HEIC"
	type writer = func(io.Writer, []*raster.Image, *format.EncodeOptions) error
	register := func(name, description, mime string, detect func(start []byte) bool, encode writer) {
		format.Register(&format.Format{Name: name, Module: module, Description: description, MIME: mime, SizeInFirst: true, Detect: detect,
			ByName: name != module, Decode: decode, Encode: encode})
	}
	writeHEVC := encodeWith(newHEVCPlan)
	register("HEIC", "High Efficiency Image Format", "image/heic", func(start []byte) bool { return detect(start) && !isAVIF(start) }, writeHEVC)
	register("AVIF", "AV1 Image File Format", "image/avif", func(start []byte) bool { return detect(start) && isAVIF(start) }, encodeWith(newAV1Plan))
	register("HEIF", "High Efficiency Image Format", "image/heif", nil, writeHEVC)
	register("AVCI", "AVC Image File Format", "image/avci", nil, nil)
}

// detect tells if a file has one of the formats.
//
// Parameters:
//   - start: the start of the file.
func detect(start []byte) bool {
	return len(start) >= 12 && string(start[4:8]) == "ftyp" &&
		slices.Contains([]string{"heic", "heix", "avif", "jpeg", "j2ki"}, string(start[8:12]))
}

// isAVIF tells if a file is compatible with the format AVIF.
//
// Parameters:
//   - start: the start of the file, with 12 bytes or more.
func isAVIF(start []byte) bool { return slices.Contains(brands(start)[1:], "avif") }

// brands returns the names of the formats with which a file is compatible. The first one is the major brand.
//
// Parameters:
//   - start: the start of the file, with 12 bytes or more. The function reads not more than [startSize] bytes.
func brands(start []byte) []string {
	list := []string{string(start[8:12])}
	size := min(uint64(binary.BigEndian.Uint32(start)), uint64(len(start)), startSize)
	for i := uint64(16); i+4 <= size; i += 4 {
		list = append(list, string(start[i:i+4]))
	}
	return list
}

// isCompatible tells if one of the names at the start of a file is a format that libheif knows.
//
// Parameters:
//   - start: the first [startSize] bytes of the file.
func isCompatible(start []byte) bool {
	known := []string{"avif", "heic", "heix", "j2ki", "jpeg", "miaf", "mif1", "mif2", "mif3", "msf1", "isom", "mp41", "mp42"}
	return string(start[4:8]) == "ftyp" && slices.ContainsFunc(brands(start), func(b string) bool { return slices.Contains(known, b) })
}

// reader makes images from the pictures in a file.
type reader struct {
	o      *format.DecodeOptions
	file   *heif.File
	size   int // The size of the file.
	images []*raster.Image
}

// decode reads the images of a file.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	if len(data) < startSize {
		return nil, fmt.Errorf("%w: the file is too short", format.ErrCorrupt)
	}
	if !isCompatible(data[:startSize]) {
		return nil, fmt.Errorf("%w: the file has a brand that is not known", format.ErrUnsupported)
	}
	r := &reader{o: o, size: len(data)}
	var err error
	if r.file, err = heif.Open(data, r.fits); err != nil {
		return nil, err
	}
	track := slices.IndexFunc(r.file.Tracks, (*heif.Track).IsImages)
	if track >= 0 && !r.prefersPrimary(string(data[8:12])) {
		return r.images, r.readFrames(r.file.Tracks[track])
	}
	primary := r.file.Primary
	if primary == nil {
		return nil, fmt.Errorf("%w: the file has no image", format.ErrCorrupt)
	}
	list := []*heif.Item{primary}
	if !format.Enabled(&o.Defines, usePrimary) {
		for _, item := range r.file.Images {
			if item != primary {
				list = append(list, item)
			}
		}
		if primary.Depth != nil && format.Enabled(&o.Defines, useDepth) {
			list = append(list, primary.Depth)
		}
	}
	for _, item := range list {
		if err := r.readItem(item); err != nil {
			return nil, err
		}
	}
	return r.images, nil
}

// fits returns an error if a picture has more pixels than the limits permit. The size can be 0 if it is not known.
//
// Parameters:
//   - width, height: the size.
func (r *reader) fits(width, height int) error {
	if width == 0 || height == 0 {
		return nil
	}
	trial := *r.o // The caller counts only the pictures that stay in memory.
	return trial.Reserve(1, width, height, 3)
}

// prefersPrimary tells if a file with an image sequence is an image for the user.
//
// Parameters:
//   - brand: the major brand of the file.
func (r *reader) prefersPrimary(brand string) bool {
	if format.Enabled(&r.o.Defines, usePrimary) {
		return true
	}
	return r.file.Primary != nil && slices.Contains([]string{"avif", "heic", "heix", "mif1"}, brand)
}

// readItem adds one image to the result.
//
// Parameters:
//   - item: the image in the file.
func (r *reader) readItem(item *heif.Item) error {
	if item.Width < 1 || item.Height < 1 {
		return fmt.Errorf("%w: the file does not give the size of an image", format.ErrCorrupt)
	}
	preserve := format.Enabled(&r.o.Defines, keepOrientation)
	picture, err := item.Decode(preserve)
	if err != nil {
		return err
	}
	options := heif.Options{Interleaved: true}
	if method, _ := r.o.Defines.Get(chromaUpsampling); strings.EqualFold(method, "bilinear") {
		options.Bilinear = true
	}
	if picture, err = picture.RGB(options); err != nil {
		return err
	}
	if !item.HasAlpha() {
		picture.Alpha = nil
	}
	view := orientation{width: picture.Width, height: picture.Height}
	if preserve {
		view = findOrientation(item)
		if view.width == 0 || view.x+view.width > picture.Width || view.y+view.height > picture.Height {
			view.x, view.y, view.width, view.height = 0, 0, picture.Width, picture.Height
		}
	}
	m, err := r.newImage(picture, view)
	if err != nil {
		return err
	}
	m.Orientation = view.value
	if !preserve {
		m.Properties.Set("exif:Orientation", "1")
	}
	if c := item.Color; c != nil && c.IsKnown() {
		full := 0
		if c.Full {
			full = 1
		}
		m.Properties.Set(propertyColor, fmt.Sprintf("%d/%d/%d/%d", c.Primaries, c.Transfer, c.Matrix, full))
	}
	if light, found := item.Light(); found {
		m.Properties.Set(propertyLight, strconv.Itoa(light.MaxContent)+","+strconv.Itoa(light.MaxAverage))
	}
	return r.addProfiles(m, item)
}

// addProfiles copies the metadata of an item to an image.
//
// Parameters:
//   - m: the image.
//   - item: the item.
func (r *reader) addProfiles(m *raster.Image, item *heif.Item) error {
	const least = 8 // Shorter metadata has no information.
	m.SetProfile("icc", item.ICC)
	exif, err := item.EXIF()
	if err != nil && !errors.Is(err, format.ErrCorrupt) {
		return err
	}
	if len(exif) > r.size {
		return fmt.Errorf("%w: the metadata is larger than the file", format.ErrCorrupt)
	}
	if len(exif) > least {
		offset := int(exif[0])<<24 | int(exif[1])<<16 | int(exif[2])<<8 | int(exif[3])
		if exif = exif[4:]; exif[0] == 0xff && (exif[1] == 0xd8 || exif[1] == 0xe1) {
			exif = []byte(strings.TrimSuffix(string(exif), "\xff\xd9"))
		}
		if offset < len(exif) {
			m.SetProfile("exif", exif[offset:])
		}
	}
	xmp, err := item.XMP()
	if err != nil && !errors.Is(err, format.ErrCorrupt) {
		return err
	}
	if len(xmp) > r.size {
		return fmt.Errorf("%w: the metadata is larger than the file", format.ErrCorrupt)
	}
	if len(xmp) > least {
		m.SetProfile("xmp", xmp)
	}
	return nil
}

// readFrames adds the images of a sequence to the result.
//
// Parameters:
//   - track: the sequence.
func (r *reader) readFrames(track *heif.Track) error {
	for frame, err := range track.Frames() {
		if err != nil {
			r.images = nil
			return err
		}
		picture, err := frame.RGB(heif.Options{})
		if err != nil {
			return err
		}
		m, err := r.newImage(picture, orientation{width: picture.Width, height: picture.Height})
		if err != nil {
			return err
		}
		m.SetProfile("icc", frame.ICC)
		m.Animation = raster.Animation{Delay: frame.Duration, Ticks: max(track.Scale, 1)}
		if picture.Alpha != nil {
			m.Animation.Dispose = raster.DisposeBackground
		}
	}
	return nil
}

// newImage makes an image from a part of a picture, and adds it to the result.
//
// Parameters:
//   - p: the picture. It must have red, green and blue planes with the same number of bits.
//   - view: the part.
func (r *reader) newImage(p *heif.Picture, view orientation) (*raster.Image, error) {
	planes := p.Color
	var more []raster.Channel
	if p.Alpha != nil {
		planes, more = append(planes[:3:3], p.Alpha), []raster.Channel{raster.Alpha}
	}
	m, err := r.o.NewImage(view.width, view.height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	bits := planes[0].Bits
	m.Depth, m.Interlace = bits, raster.InterlaceNone
	table := make([]float32, 1<<bits)
	for i := range table {
		table[i] = raster.FromRange(uint64(i), raster.DepthMax(bits))
	}
	parallel.Rows(view.height, func(from, to int) {
		for y := from; y < to; y++ {
			for c, plane := range planes {
				row := m.Row(y)[c:]
				for x, v := range plane.Row(view.y + y)[view.x:][:view.width] {
					row[x*len(planes)] = table[v]
				}
			}
		}
	})
	r.images = append(r.images, m)
	return m, nil
}

// orientation has the part of a stored picture that a program shows, and its direction.
type orientation struct {
	x, y, width, height int
	value               raster.Orientation
}

// findOrientation changes the transformations of an image to one of the eight usual orientations. A clean aperture before the other
// transformations gives the part of the image.
//
// Parameters:
//   - item: the image.
func findOrientation(item *heif.Item) orientation {
	var o orientation
	angle, mirror, oriented := 0, false, false
	for _, t := range item.Transformations() {
		switch t := t.(type) {
		case heif.Aperture:
			if oriented || o.width != 0 {
				continue
			}
			left, top, right, bottom := t.Bounds(item.StoredWidth, item.StoredHeight)
			if left >= 0 && top >= 0 && right < item.StoredWidth && bottom < item.StoredHeight && left <= right && top <= bottom {
				o.x, o.y, o.width, o.height = left, top, right-left+1, bottom-top+1
			}
		case heif.Rotation:
			if oriented = true; mirror {
				angle += 360 - int(t)
			} else {
				angle += int(t)
			}
		case heif.Mirror:
			if !t { // Up and down is the same as a rotation of 180 degrees, and then left and right.
				angle += 180
			}
			mirror, oriented = !mirror, true
		}
	}
	if oriented {
		values := [4][2]raster.Orientation{{raster.TopLeft, raster.TopRight}, {raster.LeftBottom, raster.RightBottom},
			{raster.BottomRight, raster.BottomLeft}, {raster.RightTop, raster.LeftTop}}[angle%360/90]
		if o.value = values[0]; mirror {
			o.value = values[1]
		}
	}
	return o
}
