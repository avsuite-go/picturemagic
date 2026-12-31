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

// Changed: ported to Go from coders/fpx.c in ImageMagick 7.1.2-39.

// Package fpx reads and writes FlashPix files. Such a file has the same image with several sizes, and divides each of them into tiles.
//
// The file DETAILS.md gives the technical information.
package fpx

import (
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/compound"
	"github.com/avsuite-go/picturemagic/format/internal/jpegfile"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

func init() {
	format.Register(&format.Format{Name: "FPX", Description: "FlashPix Format", Decode: decode, Encode: encode, Single: true})
}

const (
	tileSize   = 64
	maxSamples = 4
	maxLevels  = 32

	// These are the methods for the compression of a tile.
	methodNone  = 0
	methodColor = 1 // All pixels of the tile have the same color.
	methodJPEG  = 2

	// These are the color spaces in the high bytes of the number for a channel. The low bytes have the number of the channel.
	spaceGray  = 1
	spacePhoto = 2 // The color space of the Photo CD.
	spaceRGB   = 3
	alphaName  = 0x7ffe
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads one size of an image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	root, err := compound.Read(s.Next(s.Left()))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	var store *compound.Entry
	for i := 1; i <= 2 && store == nil; i++ { // The second object is the result of the settings for the view.
		store = root.Find(fmt.Sprintf("Data Object Store %06d", i))
	}
	if store == nil {
		return nil, corrupt("there is no image")
	}
	contents := parseProperties(store.Find(contentsName))
	width, height := int(contents.number(propertyWidth)), int(contents.number(propertyHeight))
	levels := int(contents.number(propertyResolutions))
	if width <= 0 || height <= 0 || levels <= 0 || levels > maxLevels {
		return nil, corrupt("the size of the image")
	}
	width, height, smaller := selectSize(width, height, o)
	l, err := newLevel(store, contents, max(levels-1-smaller, 0))
	if err != nil {
		return nil, err
	}
	m, err := l.image(o)
	if err != nil {
		return nil, err
	}
	if m, err = fit(m, width, height); err != nil {
		return nil, err
	}
	summary := parseProperties(root.Find(summaryName))
	for name, id := range map[string]uint32{"label": propertyTitle, "comment": propertyComments} {
		if text := summary.text(id); text != "" {
			m.Properties.Set(name, text)
		}
	}
	return []*raster.Image{m}, nil
}

// selectSize calculates the size of the result, and how often the size of the image is divided by two.
//
// The number after the name of the file selects one size. The number 0 is for the smallest one. The setting "size" gives the largest size.
//
// Parameters:
//   - width, height: the size of the image.
//   - o: the options.
func selectSize(width, height int, o *format.DecodeOptions) (columns, rows, smaller int) {
	scene := 1
	for width>>scene >= tileSize && height>>scene >= tileSize {
		scene++
	}
	if number, found := o.FirstScene(); found {
		smaller = max(scene-number, 0)
	}
	size := o.TargetSize()
	for size.Width > 0 && width>>smaller > size.Width || size.Height > 0 && height>>smaller > size.Height {
		smaller++
	}
	return max(width>>smaller, 1), max(height>>smaller, 1), smaller
}

// fit changes the size of an image. A size in the file can be one pixel larger than the size that ImageMagick calculates.
//
// Parameters:
//   - m: the image.
//   - width, height: the new size.
func fit(m *raster.Image, width, height int) (*raster.Image, error) {
	switch dx, dy := m.Width()-width, m.Height()-height; {
	case dx == 0 && dy == 0:
		return m, nil
	case (dx == 0 || dx == 1) && (dy == 0 || dy == 1):
		return transform.Crop(m, width, height, 0, 0)
	default:
		return transform.Resize(m, width, height, transform.FilterOptions{Filter: transform.FilterTriangle})
	}
}

// level is one size of an image.
type level struct {
	width, height int
	space         uint32 // The color space.
	colors        int    // The number of colors in a pixel.
	samples       int    // The number of colors, and one more if there is an alpha channel.
	contents      properties
	tiles, data   []byte // The contents of the two streams.
}

// newLevel reads the description of an image.
//
// Parameters:
//   - store: the directory with all sizes.
//   - contents: the properties of the images.
//   - number: the number of the size. The number 0 is for the smallest one.
func newLevel(store *compound.Entry, contents properties, number int) (*level, error) {
	name := fmt.Sprintf("Resolution %04d", number)
	tiles, data := store.Find(name, tilesName), store.Find(name, dataName)
	if tiles == nil || data == nil || len(tiles.Data) < streamHeaderSize+36 || len(data.Data) < streamHeaderSize {
		return nil, corrupt("the tiles are missing")
	}
	l := &level{contents: contents, tiles: tiles.Data[streamHeaderSize:], data: data.Data[streamHeaderSize:]}
	l.width, l.height = int(l.word(4)), int(l.word(8))
	if l.width <= 0 || l.height <= 0 || l.word(16) != tileSize || l.word(20) != tileSize {
		return nil, corrupt("the size of the tiles")
	}
	// The list has the number of images, the number of channels, and a number for each channel.
	list := words(contents[propertyColors|uint32(number)<<16].data)
	if len(list) < 3 || list[1] < 1 || list[1] > maxSamples || len(list) < 2+int(list[1]) {
		return nil, corrupt("the channels")
	}
	list = list[2:][:list[1]]
	l.samples, l.colors = len(list), len(list)
	if l.samples > 1 && list[l.samples-1]&0x7fff == alphaName {
		l.colors--
	}
	l.space = list[0] >> 16 & 0x7fff
	if l.colors != 1 && l.colors != 3 || l.colors == 3 && l.space != spaceRGB && l.space != spacePhoto {
		return nil, fmt.Errorf("%d colors in the color space %d: %w", l.colors, l.space, format.ErrUnsupported)
	}
	return l, nil
}

// words returns the numbers in some bytes.
func words(data []byte) []uint32 {
	var result []uint32
	for ; len(data) >= 4; data = data[4:] {
		result = append(result, binary.LittleEndian.Uint32(data))
	}
	return result
}

// word returns a number from the header of the tiles.
func (l *level) word(offset int) uint32 { return binary.LittleEndian.Uint32(l.tiles[offset:]) }

// image reads all tiles.
func (l *level) image(o *format.DecodeOptions) (*raster.Image, error) {
	columns, rows := (l.width+tileSize-1)/tileSize, (l.height+tileSize-1)/tileSize
	from, size := int64(l.word(28)), int64(l.word(32))
	if size < 16 || from+int64(columns)*int64(rows)*size > int64(len(l.tiles)) {
		return nil, corrupt("the list of the tiles")
	}
	var more []raster.Channel
	if l.samples > l.colors {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(l.width, l.height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	pixels := make([]byte, tileSize*tileSize*l.samples)
	for i := range columns * rows {
		if err := l.tile(pixels, l.tiles[from+int64(i)*size:]); err != nil {
			return nil, fmt.Errorf("the tile %d: %w", i, err)
		}
		if l.space == spacePhoto {
			fromPhoto(pixels, l.samples)
		}
		l.place(m, i%columns*tileSize, i/columns*tileSize, pixels)
	}
	return m, nil
}

// tile reads one tile.
//
// Parameters:
//   - pixels: receives the samples of the tile. A tile always has its full size.
//   - record: the description of the tile. It has the position, the size, the method and its settings.
func (l *level) tile(pixels, record []byte) error {
	from, size := int64(binary.LittleEndian.Uint32(record)), int64(binary.LittleEndian.Uint32(record[4:]))
	method, settings := binary.LittleEndian.Uint32(record[8:]), record[12:16]
	if method == methodColor {
		for ; len(pixels) > 0; pixels = pixels[l.samples:] {
			copy(pixels[:l.samples], settings)
		}
		return nil
	}
	if from+size > int64(len(l.data)) {
		return corrupt("the position")
	}
	data := l.data[from:][:size]
	switch method {
	case methodNone:
		if copy(pixels, data) < len(pixels) {
			return corrupt("the end of the samples is missing")
		}
		return nil
	case methodJPEG:
		// The settings are the sequence of the samples, the size of the colors, the conversion and the number of the tables.
		return l.decodeJPEG(pixels, data, settings[2] != 0, settings[3])
	}
	return fmt.Errorf("the compression %d: %w", method, format.ErrUnsupported)
}

// decodeJPEG reads a tile with JPEG compression.
//
// Parameters:
//   - pixels: receives the samples.
//   - data: the JPEG picture.
//   - converted: the colors in the picture are YCbCr.
//   - table: the number of the tables for the picture. The number 0 tells that the picture has its own tables.
func (l *level) decodeJPEG(pixels, data []byte, converted bool, table byte) error {
	const maxScans = 200 // More scans only waste time.
	if table != 0 {
		data = jpegfile.Join(l.contents[propertyTable|uint32(table)<<16].data, data)
	}
	d := jpeg.NewDecoder(data)
	h, err := d.ReadHeader()
	if err != nil {
		return fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	if h.Width != tileSize || h.Height != tileSize || len(h.Components) != l.samples || h.Precision != 8 {
		return corrupt("the size of the JPEG data")
	}
	_, err = d.Start(jpeg.DecodeOptions{SourceColorSpace: jpegSpace(l.samples, converted), ColorSpace: jpegSpace(l.samples, false),
		MaxScans: maxScans})
	if err == nil {
		_, err = d.ReadRows(pixels, tileSize*l.samples, tileSize)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	return nil
}

// jpegSpace returns the color space for the JPEG library. An image with alpha has the inverse colors before the conversion to YCbCr. This
// is the same as the conversion from CMYK to YCCK.
//
// Parameters:
//   - samples: the number of samples in a pixel.
//   - converted: the colors are YCbCr.
func jpegSpace(samples int, converted bool) jpeg.ColorSpace {
	switch {
	case samples == 1:
		return jpeg.ColorGray
	case samples == 3 && converted:
		return jpeg.ColorYCbCr
	case samples == 3:
		return jpeg.ColorRGB
	case samples == 4 && converted:
		return jpeg.ColorYCCK
	case samples == 4:
		return jpeg.ColorCMYK
	}
	return jpeg.ColorUnknown
}

// fromPhoto changes samples from the color space of the Photo CD to RGB.
//
// Parameters:
//   - pixels: the samples of a tile.
//   - samples: the number of samples in a pixel.
func fromPhoto(pixels []byte, samples int) {
	clip := func(v float64) byte { return byte(max(0, min(v+0.5, 255))) }
	for ; len(pixels) > 0; pixels = pixels[samples:] {
		luma := float64(1.3584 * float64(pixels[0]))
		blue, red := float64(2.2179*(float64(pixels[1])-156)), float64(1.8215*(float64(pixels[2])-137))
		pixels[0] = clip(luma + red)
		pixels[1] = clip(luma - float64(0.194*blue) - float64(0.509*red))
		pixels[2] = clip(luma + blue)
	}
}

// place copies a tile to the image.
//
// Parameters:
//   - m: the image.
//   - left, top: the position of the tile.
//   - pixels: the samples of the tile.
func (l *level) place(m *raster.Image, left, top int, pixels []byte) {
	n := len(m.Channels())
	r, g, b := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	green, blue := min(1, l.colors-1), min(2, l.colors-1)
	for y := top; y < min(top+tileSize, l.height); y++ {
		row, line := m.Row(y)[left*n:], pixels[(y-top)*tileSize*l.samples:]
		for range min(tileSize, l.width-left) {
			row[r], row[g], row[b] = raster.From8(line[0]), raster.From8(line[green]), raster.From8(line[blue])
			if alpha >= 0 {
				row[alpha] = raster.From8(line[l.samples-1])
			}
			row, line = row[n:], line[l.samples:]
		}
	}
}
