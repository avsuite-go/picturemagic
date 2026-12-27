// Copyright (c) 1988-1997 Sam Leffler
// Copyright (c) 1991-1997 Silicon Graphics, Inc.
// The libtiff notice is in the file NOTICE.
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

// Changed: ported to Go from tif_dirread.c, tif_strip.c, tif_tile.c and tif_aux.c in libtiff 4.5.1.

package tiff

import (
	"fmt"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
)

// maxSamples is the highest number of samples in a pixel. ImageMagick has the same limit.
const maxSamples = 64

// chopSize is the number of bytes in a strip that libtiff makes from one large strip without compression.
const chopSize = 8192

// These limits prevent products that do not fit into an integer.
const (
	maxWidth = 1 << 28 // The highest number of pixels in a row.
	maxBlock = 1 << 40 // The highest number of bytes in a strip or a tile without compression.
)

// page has the information of a directory that the reader needs for the pixels.
type page struct {
	file *ifd.File
	dir  *ifd.Directory

	width, height int
	bits          int // The number of bits of a sample.
	samples       int // The number of samples of a pixel.
	extras        []int
	format        int // The value of the tag SampleFormat.
	method        codec.Method
	photometric   int
	separate      bool // Each block has only one of the samples of the pixels.
	colorMap      *ifd.Tag

	// The subsampling of the colors in YCbCr. The other images have the value 1.
	subX, subY int
	// toRGB tells that the decoder for JPEG changes YCbCr to RGB. Then the blocks have no subsampling.
	toRGB bool

	tiled                   bool
	blockWidth, blockHeight int // The size of a strip or a tile.
	rowsPerStrip            int // The value for the property, or 0 if there is none.
	offsets, counts         []uint64
}

// corrupt returns an error for a damaged file.
//
// Parameters:
//   - problem: the part of the file that has the problem.
func corrupt(problem string) error { return fmt.Errorf("%s: %w", problem, format.ErrCorrupt) }

// integer returns the first value of a tag, or another value if the directory does not have the tag.
//
// Parameters:
//   - d: the directory.
//   - id: the number of the tag.
//   - usual: the value for a missing tag.
func integer(d *ifd.Directory, id uint16, usual int) int {
	if v, ok := d.Find(id).Integer(0); ok && v <= math.MaxInt32 {
		return int(v)
	}
	return usual
}

// uniform returns the value of a tag that has one value for each sample. The values must be equal.
//
// Parameters:
//   - id: the number of the tag.
//   - usual: the value for a missing tag.
func (p *page) uniform(id uint16, usual int) (int, error) {
	t := p.dir.Find(id)
	if t == nil {
		return usual, nil
	}
	first, _ := t.Integer(0)
	for i := range min(t.Count, p.samples) {
		if v, ok := t.Integer(i); !ok || v != first {
			return 0, fmt.Errorf("the samples of a pixel are different in the tag %d: %w", id, format.ErrUnsupported)
		}
	}
	return int(first), nil
}

// newPage reads the information about the pixels of an image.
//
// Parameters:
//   - f: the file.
//   - d: the directory of the image.
func newPage(f *ifd.File, d *ifd.Directory) (*page, error) {
	p := &page{
		file: f, dir: d,
		width: integer(d, tagWidth, 0), height: integer(d, tagHeight, 0),
		samples:     integer(d, tagSamplesPerPixel, 1),
		method:      codec.Method(integer(d, tagCompression, int(codec.None))),
		photometric: integer(d, tagPhotometric, -1),
		subX:        1, subY: 1,
	}
	if p.width == 0 || p.height == 0 || p.samples == 0 || p.photometric < 0 {
		return nil, corrupt("the directory")
	}
	if p.samples > maxSamples {
		return nil, fmt.Errorf("%d samples in a pixel: %w", p.samples, format.ErrUnsupported)
	}
	p.separate = p.samples > 1 && integer(d, tagPlanarConfig, 1) == 2
	var err error
	if p.bits, err = p.uniform(tagBitsPerSample, 1); err != nil {
		return nil, err
	}
	if p.format, err = p.uniform(tagSampleFormat, formatUnsigned); err != nil {
		return nil, err
	}
	if p.bits < 1 || p.bits > 32 && (p.bits != 64 || p.format != formatFloat) {
		return nil, fmt.Errorf("%d bits in a sample: %w", p.bits, format.ErrUnsupported)
	}
	p.readExtras()
	if err := p.checkColors(); err != nil {
		return nil, err
	}
	return p, p.readBlocks()
}

// readExtras finds the samples that are not colors. A file can have more samples than the tags tell. Then the last samples have an
// unknown function.
func (p *page) readExtras() {
	t := p.dir.Find(tagExtraSamples)
	for i := 0; t != nil && i < min(t.Count, p.samples); i++ {
		v, _ := t.Integer(i)
		p.extras = append(p.extras, int(v))
	}
	colors := map[int]int{
		whiteIsZero: 1, blackIsZero: 1, photoIndex: 1, photoRGB: 3, photoYCbCr: 3, photoLab: 3, photoLogLuv: 3, photoInks: 4,
		photoMask: 4,
	}[p.photometric]
	for colors > 0 && p.samples-len(p.extras) > colors {
		p.extras = append(p.extras, extraUnknown)
	}
}

// checkColors completes the information about the colors. It changes an image without the necessary palette to a different type.
func (p *page) checkColors() error {
	switch p.photometric {
	case photoIndex:
		p.colorMap = p.dir.Find(tagColorMap)
		if p.bits <= 16 && p.colorMap != nil && p.colorMap.Count >= 3<<p.bits {
			return nil
		}
		switch {
		case p.bits < 8:
			return corrupt("the palette")
		case p.samples == 3:
			p.photometric, p.extras = photoRGB, nil
		default:
			p.photometric = blackIsZero
		}
	case photoYCbCr:
		p.subX, p.subY = 2, 2
		if t := p.dir.Find(tagYCbCrSubsampling); t != nil {
			x, _ := t.Integer(0)
			y, ok := t.Integer(1)
			if !ok || !slices.Contains([]uint64{1, 2, 4}, x) || !slices.Contains([]uint64{1, 2, 4}, y) {
				return corrupt("the subsampling")
			}
			p.subX, p.subY = int(x), int(y)
		}
		p.toRGB = p.method == codec.JPEG && !p.separate
		if p.separate || p.toRGB {
			p.subX, p.subY = 1, 1
		}
	}
	return nil
}

// rowBytes returns the number of bytes in a row of a block. If several rows have common colors, it is the mean value.
func (p *page) rowBytes() int { return p.size(p.blockWidth, p.subY) / p.subY }

// size returns the number of bytes for a part of a block without compression.
//
// Parameters:
//   - width: the number of pixels in a row.
//   - rows: the number of rows.
func (p *page) size(width, rows int) int {
	samples := p.blockSamples()
	if p.subX*p.subY > 1 {
		// Each group of pixels has a luminance for each pixel, and two colors.
		groups := (width + p.subX - 1) / p.subX
		return (groups*(p.subX*p.subY+2)*p.bits + 7) / 8 * ((rows + p.subY - 1) / p.subY)
	}
	bits := p.bits
	if p.isLog() {
		bits = 8 // The decoder of these methods gives 8 bits.
	}
	return (width*samples*bits + 7) / 8 * rows
}

// blockSamples returns the number of samples that a pixel has in a block.
func (p *page) blockSamples() int {
	if p.separate {
		return 1
	}
	return p.samples
}

// isLog tells if the file has the logarithm of the luminance.
func (p *page) isLog() bool { return p.method == codec.SGILog || p.method == codec.SGILog24 }

// planes returns the number of blocks that are necessary for all samples of a pixel.
func (p *page) planes() int { return p.samples / p.blockSamples() }

// across returns the number of blocks in a row, and down returns the number of blocks in a column.
func (p *page) across() int { return (p.width-1)/p.blockWidth + 1 }
func (p *page) down() int   { return (p.height-1)/p.blockHeight + 1 }

// readBlocks finds the strips or the tiles.
func (p *page) readBlocks() error {
	offsets, counts := p.dir.Find(tagStripOffsets), p.dir.Find(tagStripByteCounts)
	p.blockWidth, p.blockHeight = p.width, p.height
	if p.dir.Find(tagTileWidth) != nil || p.dir.Find(tagTileHeight) != nil {
		p.tiled = true
		p.blockWidth, p.blockHeight = integer(p.dir, tagTileWidth, 0), integer(p.dir, tagTileHeight, 0)
		if t := p.dir.Find(tagTileOffsets); t != nil {
			offsets = t
		}
		if t := p.dir.Find(tagTileByteCounts); t != nil {
			counts = t
		}
		if p.blockWidth == 0 || p.blockHeight == 0 {
			return corrupt("the size of the tiles")
		}
	}
	if t := p.dir.Find(tagRowsPerStrip); t != nil {
		v, _ := t.Integer(0)
		p.rowsPerStrip = int(min(v, math.MaxUint32))
		if p.rowsPerStrip == 0 {
			return corrupt("the size of the strips")
		}
		if !p.tiled {
			p.blockHeight = min(p.rowsPerStrip, p.height)
		}
	}
	if max(p.width, p.blockWidth) > maxWidth || p.size(p.blockWidth, p.subY) > maxBlock/p.blockHeight {
		return fmt.Errorf("a block with %d×%d pixels: %w", p.blockWidth, p.blockHeight, format.ErrLimit)
	}
	// The division makes sure that the product is not too large.
	if offsets == nil || p.across() > offsets.Count/p.down()/p.planes() {
		return corrupt("the positions of the strips")
	}
	n := p.across() * p.down() * p.planes()
	p.offsets, p.counts = make([]uint64, n), make([]uint64, n)
	for i := range n {
		p.offsets[i], _ = offsets.Integer(i)
		p.counts[i], _ = counts.Integer(i)
	}
	if counts == nil && n > p.planes() {
		return corrupt("the lengths of the strips")
	}
	if counts == nil || p.lengthsAreWrong() {
		p.estimate()
	}
	p.chop()
	return nil
}

// lengthsAreWrong tells if the lengths of the strips are not possible. Some old programs wrote such files.
func (p *page) lengthsAreWrong() bool {
	size := uint64(p.file.Size())
	switch n := len(p.offsets); {
	case p.tiled:
		return false
	case n == 1:
		offset, count := p.offsets[0], p.counts[0]
		if offset == 0 {
			return false
		}
		if count == 0 {
			return true
		}
		if p.method != codec.None {
			return false
		}
		return offset <= size && count > size-offset || count < uint64(p.size(p.blockWidth, p.height))
	default:
		return n > 2 && !p.separate && p.method == codec.None && p.counts[0] != p.counts[1] && p.counts[0] != 0 && p.counts[1] != 0
	}
}

// estimate replaces the lengths of the strips. With compression, the length is all that comes after the start of the strip.
func (p *page) estimate() {
	for i, offset := range p.offsets {
		if p.method == codec.None {
			p.counts[i] = uint64(p.size(p.blockWidth, p.rows(i)))
		} else {
			p.counts[i] = math.MaxUint64
		}
		if size := uint64(p.file.Size()); offset <= size {
			p.counts[i] = min(p.counts[i], size-offset)
		}
	}
}

// rows returns the number of rows in a block.
//
// Parameters:
//   - i: the number of the block. All tiles have the same size.
func (p *page) rows(i int) int {
	if p.tiled {
		return p.blockHeight
	}
	return min(p.blockHeight, p.height-i%p.down()*p.blockHeight)
}

// chop calculates the number of rows that libtiff puts into a strip if the file has only one strip without compression. The number
// is visible as a property of the image. The function does not change the strip.
func (p *page) chop() {
	if p.separate || p.tiled || p.method != codec.None || len(p.offsets) != 1 || p.offsets[0] == 0 || p.counts[0] == 0 {
		return
	}
	rows := max(1, chopSize/max(1, p.size(p.width, p.subY))) * p.subY
	if p.rowsPerStrip == 0 || rows < p.rowsPerStrip {
		p.rowsPerStrip = rows
	}
}
