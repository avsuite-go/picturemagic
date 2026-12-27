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

// Changed: ported to Go from coders/pcd.c in ImageMagick 7.1.2-39.

// Package pcd reads and writes images of the Kodak Photo CD.
//
// A file has the same image with several sizes. The setting "size" or the number after the name of the file selects one of them, for
// example "image.pcd[4]". The number 1 is for 192x128 pixels, and each higher number doubles the width and the height. Usually, the
// package reads 768x512 pixels. The large sizes have only the differences from the next smaller size.
package pcd

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the formats.
func init() {
	format.Register(
		&format.Format{
			Name: "PCD", Description: "Photo CD", Single: true, Encode: encode, Detect: detect,
			Decode: func(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
				return decode(s, o, raster.YCC)
			},
		},
		&format.Format{
			Name: "PCDS", Module: "PCD", Description: "Photo CD", Single: true, ByName: true, Encode: encode,
			Decode: func(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
				return decode(s, o, raster.SRGB)
			},
		},
	)
}

const (
	sector        = 0x800 // The number of bytes of a part of the file. All images start at a new sector.
	headerSectors = 3
	turnPosition  = 0xe02 // The position of the orientation in the header.
	smallWidth    = 192   // The size with the number 1.
	smallHeight   = 128
	usualScene    = 3
	largestScene  = 6
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// hasText tells if the data starts with a text. The function ignores the case of the letters.
func hasText(data []byte, text string) bool {
	return len(data) >= len(text) && strings.EqualFold(string(data[:len(text)]), text)
}

// detect tells if a file has this format. It is the function [format.Format.Detect].
func detect(start []byte) bool { return len(start) >= sector+4 && hasText(start[sector:], "PCD_") }

// photo has the components of an image. All components have the same distance between two rows. The colors have only half of the
// columns and rows until the function [photo.image] expands them.
type photo struct {
	width, height int // The size of the result.
	luma          []byte
	chroma        [2][]byte
}

// sceneOf returns the number of the size that the user selected.
//
// Parameters:
//   - o: the options.
func sceneOf(o *format.DecodeOptions) int {
	if digits := strings.IndexFunc(o.Scenes+" ", func(c rune) bool { return c < '0' || c > '9' }); digits > 0 {
		number, err := strconv.Atoi(o.Scenes[:digits])
		if err != nil {
			number = math.MaxInt
		}
		return min(number, largestScene)
	}
	text, _ := o.Defines.Get("size")
	var size geometry.Rect
	geometry.Absolute(text, &size)
	if size.Width == 0 || size.Height == 0 {
		return usualScene
	}
	scene := 1
	for scene < largestScene && (smallWidth<<(scene-1) < size.Width || smallHeight<<(scene-1) < size.Height) {
		scene++
	}
	return scene
}

// decode reads one size of an image, or all images of an overview file.
//
// Parameters:
//   - s: the file.
//   - o: the options.
//   - space: the color space of the result. ImageMagick does not change the samples for the format PCDS.
func decode(s *format.Source, o *format.DecodeOptions, space raster.Colorspace) ([]*raster.Image, error) {
	header := s.Next(headerSectors * sector)
	overview := hasText(header, "PCD_OPA")
	if header == nil || !overview && !hasText(header[sector:], "PCD") {
		return nil, corrupt("the header")
	}
	if overview {
		s.Next(2 * sector)
		return decodeOverview(s, o, space, int(header[10])<<8|int(header[11]))
	}
	scene := sceneOf(o)
	switch { // The position of the image for this scene.
	case scene <= 1:
		s.Next(sector)
	case scene == 2:
		s.Next(20 * sector)
	default:
		s.Next(93 * sector)
	}
	p, m, err := newPhoto(s, o, space, scene)
	if err != nil {
		return nil, err
	}
	p.read(s, min(scene, usualScene))
	if scene > usualScene {
		if err := p.enlarge(s, scene); err != nil {
			return nil, err
		}
	}
	p.fill(m)
	switch header[turnPosition] & 3 {
	case 1:
		m, err = transform.Rotate(m, -90, transform.DistortOptions{})
	case 3:
		m, err = transform.Rotate(m, 90, transform.DistortOptions{})
	}
	return []*raster.Image{m}, err
}

// decodeOverview reads the small images of an overview file. ImageMagick makes one image from them with the program montage, but this
// function returns separate images.
//
// Parameters:
//   - s, o, space: refer to [decode].
//   - count: the number of images.
func decodeOverview(s *format.Source, o *format.DecodeOptions, space raster.Colorspace, count int) ([]*raster.Image, error) {
	if count == 0 {
		return nil, corrupt("the number of images")
	}
	var images []*raster.Image
	for range count {
		p, m, err := newPhoto(s, o, space, 1)
		if err != nil {
			return nil, err
		}
		p.read(s, 1)
		p.fill(m)
		images = append(images, m)
	}
	return images, nil
}

// newPhoto makes an empty image. It returns an error if the file is too short for the image without the differences.
//
// Parameters:
//   - s, o, space: refer to [decode].
//   - scene: the number of the size.
func newPhoto(s *format.Source, o *format.DecodeOptions, space raster.Colorspace, scene int) (*photo, *raster.Image, error) {
	shift := max(scene, 1) - 1
	stored := min(shift, usualScene-1)
	if s.Left() < smallWidth*smallHeight*3/2<<(2*stored) {
		return nil, nil, corrupt("the size of the file")
	}
	p := &photo{width: smallWidth << shift, height: smallHeight << shift}
	m, err := o.NewImage(p.width, p.height, space)
	if err != nil {
		return nil, nil, err
	}
	m.Depth, m.Gamma = 8, 1/2.2
	p.luma = make([]byte, p.width*p.height)
	for i := range p.chroma {
		p.chroma[i] = make([]byte, p.width*p.height)
	}
	return p, m, nil
}

// read reads the components of an image without compression.
//
// Parameters:
//   - s: the file.
//   - scene: the number of the size in the file, from 0 to 3.
func (p *photo) read(s *format.Source, scene int) {
	width, height := smallWidth<<(max(scene, 1)-1), smallHeight<<(max(scene, 1)-1)
	for y := 0; y < height; y += 2 {
		copy(p.luma[y*p.width:], s.Next(width))
		copy(p.luma[(y+1)*p.width:], s.Next(width))
		for _, c := range p.chroma {
			copy(c[y/2*p.width:], s.Next(width/2))
		}
	}
}

// enlarge makes a large size from the size with 768x512 pixels.
//
// Parameters:
//   - s: the file.
//   - scene: the number of the size, from 4 to 6. The files have no differences for the largest size.
func (p *photo) enlarge(s *format.Source, scene int) error {
	s.Next(min(4*sector, s.Left()))
	for i := usualScene + 1; i <= scene; i++ {
		width, height := smallWidth<<(i-2), smallHeight<<(i-2)
		p.expand(p.luma, width, height)
		for _, c := range p.chroma {
			p.expand(c, width/2, height/2)
		}
		if i == largestScene {
			break
		}
		if i > usualScene+1 {
			s.Next(min(12*sector, s.Left()))
		}
		if err := p.addDifferences(s, 2*height); err != nil {
			return err
		}
	}
	return nil
}

// expand doubles the width and the height of a component. The new pixels are the mean values of the pixels near them.
//
// Parameters:
//   - data: the samples.
//   - width, height: the size before the change.
func (p *photo) expand(data []byte, width, height int) {
	mean := func(a, b byte) byte { return byte((int(a) + int(b) + 1) / 2) }
	for y := height - 1; y >= 0; y-- { // This order permits the function to use the same memory for the result.
		from, to := data[y*p.width:][:width], data[2*y*p.width:][:2*width]
		to[2*width-2], to[2*width-1] = from[width-1], from[width-1]
		for x := width - 2; x >= 0; x-- {
			to[2*x] = from[x] // For x = 1 and y = 0, this changes from[2]. ImageMagick does the same.
			to[2*x+1] = mean(from[x], from[x+1])
		}
	}
	for y := range height - 1 {
		above, to, below := data[2*y*p.width:][:2*width], data[(2*y+1)*p.width:][:2*width], data[(2*y+2)*p.width:][:2*width]
		last := 2*width - 2
		for x := 0; x < last; x += 2 {
			to[x] = mean(above[x], below[x])
			to[x+1] = byte((int(above[x]) + int(above[x+2]) + int(below[x]) + int(below[x+2]) + 2) / 4)
		}
		to[last], to[last+1] = mean(above[last], below[last]), mean(above[last+1], below[last+1])
	}
	copy(data[(2*height-1)*p.width:][:2*width], data[(2*height-2)*p.width:])
}

// fill copies the components to an image.
//
// Parameters:
//   - m: the image.
func (p *photo) fill(m *raster.Image) {
	for _, c := range p.chroma {
		p.expand(c, p.width/2, p.height/2)
	}
	for i, v := range p.luma {
		pixel := m.Pix[3*i : 3*i+3]
		pixel[0], pixel[1], pixel[2] = raster.From8(v), raster.From8(p.chroma[0][i]), raster.From8(p.chroma[1][i])
	}
}
