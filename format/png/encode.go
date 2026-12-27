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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// errChoice is the error for a type and a depth that the user wants, but that is not possible for the image.
var errChoice = errors.New("the image cannot have this type and depth in a PNG file")

// encode writes a file. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > 1 {
		return fmt.Errorf("%d images in one file: %w", len(images), format.ErrUnsupported)
	}
	if err := checkDefines(o); err != nil {
		return err
	}
	if _, err := io.WriteString(w, signature); err != nil {
		return err
	}
	s := parseSettings(images[0], o)
	return writeImage(w, images[0], &s)
}

// checkDefines returns an error if the user wants something that the writer does not have.
func checkDefines(o *format.EncodeOptions) error {
	if _, found := o.Defines.Get("png:preserve-colormap"); found {
		return fmt.Errorf("the define png:preserve-colormap: %w", format.ErrUnsupported)
	}
	return nil
}

// writeImage writes the chunks of an image, from IHDR to IEND.
//
// Parameters:
//   - w: the destination.
//   - m: the image. It does not change.
//   - s: the settings for the image.
func writeImage(w io.Writer, m *raster.Image, s *settings) error {
	m, err := prepare(m, s)
	if err != nil {
		return err
	}
	p, readers, err := planImages([]*raster.Image{m}, s)
	if err != nil {
		return err
	}
	e := encoder{chunkWriter: chunkWriter{w: w}, m: m, settings: s, plan: p}
	e.metadata()
	if e.err != nil {
		return e.err
	}
	if err := p.rows(readers[0], s).write(w); err != nil {
		return err
	}
	return writeChunk(w, "IEND")
}

// planImages selects one type and one depth for all images of a file. It also returns the readers for their pixels.
//
// Parameters:
//   - images: the images. They have the same size and the same channels.
//   - s: the settings.
func planImages(images []*raster.Image, s *settings) (*plan, []*pixelReader, error) {
	depth := 8
	if s.variant {
		depth = s.depth
	}
	readers := make([]*pixelReader, len(images))
	for i, m := range images {
		r := newPixelReader(m, false)
		if !s.variant && depth == 8 && m.Depth > 8 && (s.depth == 16 || !fits8(&r)) {
			depth = 16
		}
		readers[i] = &r
	}
	for _, r := range readers {
		r.round = depth == 8 && s.colorType != typeRGBA
	}
	p, err := makePlan(readers, s, depth)
	return p, readers, err
}

// rows returns the writer for the pixels of an image. The image has the size of the plan.
//
// Parameters:
//   - r: the reader for the pixels.
//   - s: the settings.
func (p *plan) rows(r *pixelReader, s *settings) *rowWriter {
	return &rowWriter{
		header: &p.header, level: s.level, packer: func() packer { return p.packer(r) },
		adaptive: s.filter == filterAlways || s.filter == filterUsual && p.colorType != typePalette && p.depth >= 8,
	}
}

// prepare changes the color space to one that a file can have. For PNG8, it also decreases the number of colors.
//
// Parameters:
//   - m: the image. It does not change.
//   - s: the settings.
func prepare(m *raster.Image, s *settings) (*raster.Image, error) {
	if s.indexed {
		return reduce(m)
	}
	if m.Space.IsSRGBCompatible() {
		return m, nil
	}
	return colors.Convert(m, raster.SRGB, colors.Options{})
}

// reduce returns a copy with 256 colors or fewer. There is at most one transparent color, and the other colors are opaque.
//
// Parameters:
//   - m: the image. It does not change.
func reduce(m *raster.Image) (*raster.Image, error) {
	kind := raster.Paletted
	if m.Has(raster.Alpha) {
		kind = raster.PalettedAlpha
	}
	if kind != raster.Paletted || !usesTable(m) { // ImageMagick keeps the colors if there is a table.
		var err error
		if m, err = colors.SetType(m, kind, colors.Riemersma); err != nil {
			return nil, err
		}
	}
	var more []raster.Channel
	if m.Has(raster.Alpha) {
		more = append(more, raster.Alpha)
	}
	m, err := m.Arrange(m.Space, more...) // The palette has no more use.
	if err != nil {
		return nil, err
	}
	r := newPixelReader(m, false)
	for i := range m.Pix {
		m.Pix[i] = raster.FromRange(raster.ToRange(m.Pix[i], math.MaxUint8), math.MaxUint8)
	}
	for _, masks := range [][3]uint8{{0xf0, 0xf0, 0xf0}, {0xe0, 0xe0, 0xe0}, {0xe0, 0xe0, 0xc0}, {}} {
		c := countColors(&r)
		if len(c.partial.pixels) > 0 || len(c.transparent.pixels) > 1 {
			r.removePartial()
			c = countColors(&r)
		}
		if c.palette {
			return m, nil
		}
		if masks[red] == 0 {
			break
		}
		r.maskColors(masks)
	}
	r.mergeDark()
	return m, nil
}

// removePartial makes each pixel opaque or transparent. The transparent pixels get the color of the background.
func (r *pixelReader) removePartial() {
	b := &r.m.Background
	background := pixel{b.Red, b.Green, b.Blue}
	for row := r.m.Pix; len(row) >= r.size; row = row[r.size:] {
		if row[r.offsets[alpha]] >= raster.Max/2.0 {
			row[r.offsets[alpha]] = raster.Max
			continue
		}
		for i := alpha; i >= red; i-- { // With one color channel, the value of red stays.
			row[r.offsets[i]] = background[i]
		}
	}
}

// maskColors keeps only the first bits of the background and of the opaque pixels.
//
// Parameters:
//   - masks: the bits of red, green and blue.
func (r *pixelReader) maskColors(masks [3]uint8) {
	mask := func(v float32, mask uint8) float32 {
		// The first bits repeat, thus the highest value stays the highest value.
		high := raster.To8(v) & mask
		result := high
		for n := bits.OnesCount8(mask); n < 8; n *= 2 {
			result |= result >> n
		}
		return raster.From8(result)
	}
	b := &r.m.Background
	b.Red, b.Green, b.Blue = mask(b.Red, masks[red]), mask(b.Green, masks[green]), mask(b.Blue, masks[blue])
	components := 3
	if !r.m.Has(raster.Green) {
		components = 1
	}
	for row := r.m.Pix; len(row) >= r.size; row = row[r.size:] {
		if o := r.offsets[alpha]; o >= 0 && row[o] != raster.Max {
			continue
		}
		for i, o := range r.offsets[:components] {
			row[o] = mask(row[o], masks[i])
		}
	}
}

// mergeDark replaces the second red color with the first one. This is necessary if there are 256 opaque colors and a transparent
// one.
func (r *pixelReader) mergeDark() {
	from, to := pixel{raster.From8(0x49), 0, 0, raster.Max}, raster.From8(0x24)
	if b := &r.m.Background; b.Red == from[red] && b.Green == 0 && b.Blue == 0 {
		b.Red = to
	}
	p := pixel{alpha: raster.Max}
	for row := r.m.Pix; len(row) >= r.size; row = row[r.size:] {
		if r.read(&p, row); p == from {
			row[r.offsets[red]] = to
		}
	}
}
