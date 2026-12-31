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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	stripSize       = 1 << 20 // The usual number of bytes in a strip without compression.
	smallStripSize  = 8192    // The number of bytes in a strip if the setting for the number of rows is 0.
	defaultTileSize = 256
)

// encode writes images. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if o.Name == "PTIF" {
		var err error
		if images, err = pyramid(images, o); err != nil {
			return err
		}
	}
	order, _ := o.Defines.Get("tiff:endian")
	if order == "" {
		order, _ = o.Defines.Get("endian")
	}
	big := len(order) >= 3 && strings.EqualFold(order[:3], "msb")
	file := ifd.NewWriter(big, o.Name == "TIFF64")
	var layers []byte
	if o.Name != "PTIF" && format.Enabled(&o.Defines, "tiff:write-layers") {
		m, data, err := packLayers(images, !big, o)
		if err != nil {
			return err
		}
		images, layers = []*raster.Image{m}, data
	}
	for i, m := range images {
		e := &encoder{EncodeOptions: o, file: file, bigEndian: big, layers: layers}
		if err := e.prepare(m); err != nil {
			return err
		}
		if err := e.write(i, len(images)); err != nil {
			return err
		}
	}
	_, err := w.Write(file.Data)
	return err
}

// encoder writes one image.
type encoder struct {
	*format.EncodeOptions
	file      *ifd.Writer
	bigEndian bool
	layers    []byte // The value of the tag with the layers of Photoshop, or nil. The image must then keep its type.

	image       *raster.Image
	method      codec.Method
	photometric int
	bits        int // The number of bits of a sample.
	format      int // The value of the tag SampleFormat, or 0 for no tag.
	extra       int // The value of the tag ExtraSamples. It is important only if the image has an alpha channel.
	predictor   int
	separate    bool // Each block has only one of the samples of the pixels.
	reversed    bool // The first pixel of a byte is in the low bits.

	tiled                   bool
	blockWidth, blockHeight int // The size of a strip or a tile.
	rowsPerStrip            int // The value of the tag RowsPerStrip. It can be larger than the height.
}

// methods has the numbers of the compressions that the port can write.
var methods = map[raster.Compression]codec.Method{
	raster.CompressionFax: codec.Fax3, raster.CompressionGroup4: codec.Fax4, raster.CompressionLZW: codec.LZW,
	raster.CompressionRLE: codec.PackBits, raster.CompressionZip: codec.Deflate, raster.CompressionLZMA: codec.LZMA,
	raster.CompressionZstd: codec.Zstd, raster.CompressionJPEG: codec.JPEG, raster.CompressionWebP: codec.WebP,
	raster.CompressionLERC: codec.LERC,
}

// prepare selects how the file stores an image. It can also convert the image.
//
// Parameters:
//   - m: the image. The function does not change it.
func (e *encoder) prepare(m *raster.Image) error {
	var err error
	text, _ := e.Defines.Get("type")
	kind, _ := raster.ParseType(text)
	if e.layers != nil {
		kind = layeredType(m)
	} else if kind != raster.TypeUnknown && kind != raster.Optimize && kind != m.Type {
		if m, err = colors.SetType(m, kind, colors.Riemersma); err != nil {
			return err
		}
	}
	compression := e.Compression
	if text, _ := e.Defines.Get("tiff:preserve-compression"); format.IsTrue(text) {
		compression = m.Compression
	}
	switch compression {
	case raster.CompressionJBIG1:
		return fmt.Errorf("the compression %v: %w", compression, format.ErrUnsupported)
	}
	e.method = codec.None
	if method, found := methods[compression]; found {
		e.method = method
	}
	e.image, e.bits = m, max(1, m.Depth)
	if e.isFax() {
		if m.Has(raster.Alpha) || !m.Type.IsGray() {
			if e.image, err = toBilevel(m); err != nil {
				return err
			}
		}
		e.bits = 1
	}
	if e.method == codec.JPEG {
		if e.bits = 8; m.Has(raster.Index) {
			if e.image, err = m.Direct(false, false); err != nil {
				return err
			}
		}
	}
	e.selectFormat()
	if err := e.selectColors(kind); err != nil {
		return err
	}
	if err := e.checkLayered(); err != nil {
		return err
	}
	e.selectAlpha()
	if text, _ := e.Defines.Get("tiff:fill-order"); len(text) >= 3 {
		e.reversed = strings.EqualFold(text[:3], "lsb")
	}
	e.separate = e.photometric == photoRGB &&
		(e.Interlace == raster.InterlacePlane || e.Interlace == raster.InterlacePartition)
	e.selectPredictor()
	return e.selectBlocks()
}

// isFax tells if the method is for black and white images.
func (e *encoder) isFax() bool { return e.method == codec.Fax3 || e.method == codec.Fax4 }

// selectFormat selects integers or floating-point numbers, and corrects the number of bits.
func (e *encoder) selectFormat() {
	text, _ := e.Defines.Get("quantum:format")
	switch strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(text)) {
	case "floatingpoint":
		e.format = formatFloat
	case "signed":
		e.format = formatSigned
	case "unsigned":
		e.format = formatUnsigned
	default:
		if !e.image.Has(raster.Index) && e.bits >= 32 && hasFractions(e.image) {
			e.format = formatFloat
		}
	}
	if e.isFax() && e.format == formatFloat {
		e.format = 0
	}
	if e.format != formatFloat {
		e.bits = min(e.bits, 32)
		return
	}
	switch {
	case e.bits > 32:
		e.bits = 64
	case e.bits > 24:
		e.bits = 32
	case e.bits > 16:
		e.bits = 24
	default:
		e.bits = 16
	}
}

// hasFractions tells if an image has samples that are not integers from 0 to [raster.Max].
func hasFractions(m *raster.Image) bool {
	for _, v := range m.Pix {
		if !(v >= 0 && v <= raster.Max) || float32(int(v)) != v {
			return true
		}
	}
	return false
}

// selectColors selects the value for the tag Photometric.
//
// Parameters:
//   - kind: the type that the caller wants, or [raster.TypeUnknown].
func (e *encoder) selectColors(kind raster.Type) error {
	m := e.image
	switch m.Space {
	case raster.CMYK:
		e.photometric = photoInks
		return nil
	case raster.Lab:
		e.photometric = photoLab
	case raster.YCbCr, raster.Rec601YCbCr, raster.Rec709YCbCr:
		e.photometric, e.bits = photoYCbCr, 8
		if e.format == formatFloat {
			e.format = 0
		}
	default:
		e.photometric = photoRGB
	}
	direct := kind == raster.TrueColor || kind == raster.TrueColorAlpha
	switch {
	case !direct && kind != raster.Paletted && m.GrayType() != raster.TypeUnknown:
		e.photometric = blackIsZero
		polarity, found := e.Defines.Get("quantum:polarity")
		if !found {
			polarity, _ = e.Defines.Get("tiff:photometric")
		}
		if strings.EqualFold(polarity, "min-is-white") {
			e.photometric = whiteIsZero
		}
	case !direct && e.format != formatFloat && m.Has(raster.Index) && !m.Has(raster.Alpha) && len(m.Palette) <= 1<<16:
		e.photometric, e.bits = photoIndex, 1
		if e.layers != nil {
			e.bits = m.Depth
		}
		for 1<<e.bits < len(m.Palette) {
			e.bits *= 2
		}
	case len(m.Space.Channels()) < 3:
		// The file gets three equal colors.
		var err error
		e.image, err = m.Direct(false, true)
		return err
	}
	if e.isFax() && e.photometric != blackIsZero && e.photometric != whiteIsZero {
		e.method = codec.None
	}
	return nil
}

// selectAlpha selects the value for the tag ExtraSamples.
func (e *encoder) selectAlpha() {
	e.extra = extraUnassociated
	text, _ := e.Defines.Get("tiff:alpha")
	switch strings.ToLower(text) {
	case "associated":
		e.extra = extraAssociated
	case "unspecified":
		e.extra = extraUnknown
	}
}

// selectPredictor selects if the file has the differences between the samples.
func (e *encoder) selectPredictor() {
	if !codec.CanPredict(e.method) {
		return
	}
	switch e.photometric {
	case photoRGB, photoInks, blackIsZero:
		if e.bits == 8 || e.bits == 16 {
			e.predictor = 2
		}
	}
	if e.format == formatFloat {
		e.predictor = 3
	}
	if text, found := e.Defines.Get("tiff:predictor"); found {
		e.predictor, _ = strconv.Atoi(text)
	}
}

// selectBlocks selects the size of the strips or of the tiles.
func (e *encoder) selectBlocks() error {
	width, height := e.image.Width(), e.image.Height()
	e.blockWidth, e.blockHeight, e.rowsPerStrip = width, height, height
	if width > maxWidth {
		return raster.ErrSize
	}
	if text, found := e.Defines.Get("tiff:tile-geometry"); found {
		var size geometry.Rect
		if flags := geometry.Absolute(text, &size); !flags.Has(geometry.HasHeight) {
			size.Height = size.Width
		}
		multiple := func(v int) int {
			if v < 1 {
				return defaultTileSize
			}
			return (min(v, maxWidth) + 15) / 16 * 16
		}
		e.tiled, e.blockWidth, e.blockHeight = true, multiple(size.Width), multiple(size.Height)
		return nil
	}
	if e.method == codec.Fax4 {
		return nil
	}
	row := e.rowBytes()
	rows := min((max(16, stripSize/row)+1)/16*16, height)
	if text, found := e.Defines.Get("tiff:rows-per-strip"); found {
		rows, _ = strconv.Atoi(text)
		if rows < 1 {
			rows = max(1, smallStripSize/row)
		}
	}
	if e.method == codec.JPEG && rows < height {
		rows = (rows + 7) / 8 * 8 // A strip must have complete blocks of JPEG.
	}
	e.blockHeight, e.rowsPerStrip = min(rows, height), rows
	return nil
}

// samples returns the number of samples of a pixel.
func (e *encoder) samples() int {
	n := 3
	switch e.photometric {
	case blackIsZero, whiteIsZero, photoIndex:
		n = 1
	case photoInks:
		n = 4
	}
	if e.image.Has(raster.Alpha) {
		n++
	}
	return n
}

// blockSamples returns the number of samples that a pixel has in a block.
func (e *encoder) blockSamples() int {
	if e.separate {
		return 1
	}
	return e.samples()
}

// rowBytes returns the number of bytes in a row of a block.
func (e *encoder) rowBytes() int { return (e.blockWidth*e.blockSamples()*e.bits + 7) / 8 }

// write writes the pixels and the directory.
//
// Parameters:
//   - index, count: the position of the image in the list, and the length of the list.
func (e *encoder) write(index, count int) error {
	m := e.image
	d := &ifd.Directory{}
	e.setPixelTags(d)
	e.setMetadata(d, index, count)
	across, down := (m.Width()-1)/e.blockWidth+1, (m.Height()-1)/e.blockHeight+1
	blocks := across * down
	n := blocks * (e.samples() / e.blockSamples())
	packed, failures := make([][]byte, n), make([]error, n)
	block := e.block()
	switch e.method {
	case codec.JPEG:
		tables, err := block.JPEGTables()
		if err != nil {
			return err
		}
		if tables != nil {
			d.Set(tagJPEGTables, ifd.Undefined, len(tables), tables)
		}
	case codec.LERC:
		e.file.SetIntegers(d, tagLercParameters, ifd.Long, codec.LERCVersion, uint64(block.LERC.Extra))
	}
	pack := e.packer()
	parallel.Tasks(n, func(i int) {
		plane, position := i/blocks, i%blocks
		data := e.pixels(position%across*e.blockWidth, position/across*e.blockHeight, plane, pack)
		packed[i], failures[i] = block.Encode(data)
	})
	if err := errors.Join(failures...); err != nil {
		return err
	}
	offsets, counts := make([]uint64, n), make([]uint64, n)
	for i, data := range packed {
		offsets[i], counts[i] = e.file.Append(data), uint64(len(data))
	}
	if e.tiled {
		e.file.SetOffsets(d, tagTileOffsets, offsets)
		e.file.SetOffsets(d, tagTileByteCounts, counts)
	} else {
		e.file.SetOffsets(d, tagStripOffsets, offsets)
		e.file.SetOffsets(d, tagStripByteCounts, counts)
	}
	return e.file.Finish(d)
}

// setPixelTags adds the tags that a reader needs for the pixels.
//
// Parameters:
//   - d: the directory.
func (e *encoder) setPixelTags(d *ifd.Directory) {
	m, samples := e.image, e.samples()
	short := func(id uint16, values ...int) {
		list := make([]uint64, len(values))
		for i, v := range values {
			list[i] = uint64(v)
		}
		e.file.SetIntegers(d, id, ifd.Short, list...)
	}
	// Some tags have the same value for each sample.
	each := func(id uint16, value int) {
		values := make([]int, samples)
		for i := range values {
			values[i] = value
		}
		short(id, values...)
	}
	e.file.SetSize(d, tagWidth, m.Width())
	e.file.SetSize(d, tagHeight, m.Height())
	each(tagBitsPerSample, e.bits)
	short(tagCompression, int(e.method))
	short(tagPhotometric, e.photometric)
	short(tagFillOrder, 1)
	if e.reversed {
		short(tagFillOrder, 2)
	}
	short(tagSamplesPerPixel, samples)
	short(tagPlanarConfig, 1)
	if e.separate {
		short(tagPlanarConfig, 2)
	}
	if m.Has(raster.Alpha) {
		short(tagExtraSamples, e.extra)
	}
	switch e.photometric {
	case photoInks:
		short(tagInkSet, 1)
	case photoYCbCr:
		short(tagYCbCrSubsampling, 1, 1)
		if e.method == codec.JPEG {
			e.file.SetRationals(d, tagReferenceBlack, 0, 255, 128, 255, 128, 255)
		}
	case photoIndex:
		short(tagColorMap, e.colorMap()...)
	}
	if e.format != 0 {
		each(tagSampleFormat, e.format)
	}
	if e.format == formatFloat {
		e.setRange(d, samples)
	}
	if e.method == codec.Fax3 {
		e.file.SetIntegers(d, tagGroup3Options, ifd.Long, 4) // The mark for the end of a row ends at the end of a byte.
	}
	if e.predictor != 0 {
		short(tagPredictor, e.predictor)
	}
	if e.tiled {
		e.file.SetSize(d, tagTileWidth, e.blockWidth)
		e.file.SetSize(d, tagTileHeight, e.blockHeight)
	} else {
		e.file.SetSize(d, tagRowsPerStrip, e.rowsPerStrip)
	}
}

// setRange adds the tags with the lowest and the highest sample. ImageMagick uses the range of its samples, and not that of the
// file.
//
// Parameters:
//   - d: the directory.
//   - samples: the number of samples of a pixel.
func (e *encoder) setRange(d *ifd.Directory, samples int) {
	low, high := float32(math.Inf(1)), float32(math.Inf(-1))
	n := len(e.image.Channels())
	for i, v := range e.image.Pix {
		if c := i % n; e.photometric == photoLab && (c == 1 || c == 2) {
			v = toSigned(v)
		}
		low, high = min(low, v), max(high, v)
	}
	kind := ifd.Float
	if e.bits > 32 {
		kind = ifd.Double
	}
	for id, v := range map[uint16]float32{tagMinSample: low, tagMaxSample: high} {
		values := make([]float64, samples)
		for i := range values {
			values[i] = float64(v)
		}
		e.file.SetReals(d, id, kind, values...)
	}
}

// colorMap returns the values for the tag ColorMap: all red components, then green, and then blue.
func (e *encoder) colorMap() []int {
	n := 1 << e.bits
	values := make([]int, 3*n)
	for i, c := range e.image.Palette {
		values[i], values[n+i], values[2*n+i] = int(raster.To16(c.Red)), int(raster.To16(c.Green)), int(raster.To16(c.Blue))
	}
	return values
}

// block returns the description of the strips or of the tiles for the compression.
func (e *encoder) block() *codec.Block {
	level := 7
	if e.Quality > 0 {
		level = min(e.Quality/10, 9)
	}
	quality := 75
	if e.Quality > 0 {
		quality = min(e.Quality, 100)
	}
	switch {
	case e.method == codec.WebP:
		level = quality
	case e.method == codec.Zstd && e.Quality > 0:
		level = max(1, min(22*e.Quality/100, 22))
	case e.method == codec.Zstd:
		level = 9
	}
	const quantTables, huffmanTables = 1, 2
	common := quantTables | huffmanTables
	if text, found := e.Defines.Get("tiff:jpeg-tables-mode"); found {
		if v, err := strconv.Atoi(text); err == nil && v >= 0 && v <= 3 {
			common = v
		}
	}
	return &codec.Block{
		JPEG: codec.JPEGOptions{
			YCbCr: e.photometric == photoYCbCr, Quality: quality,
			CommonQuantTables: common&quantTables != 0, CommonHuffmanTables: common&huffmanTables != 0,
		},
		LERC: codec.LERCOptions{
			Alpha:  !e.separate && e.image.Has(raster.Alpha) && e.extra == extraUnassociated,
			Signed: e.format == formatSigned,
		},
		Method: e.method, Predictor: e.predictor, Level: level,
		Width: e.blockWidth, Samples: e.blockSamples(), Bits: e.bits, Float: e.format == formatFloat, RowBytes: e.rowBytes(),
		BigEndian: e.bigEndian, Reversed: e.reversed, FillToByte: true,
	}
}

// toBilevel returns an image that is only black and white. It returns the same image if no change is necessary.
//
// Parameters:
//   - m: the image. It does not change.
func toBilevel(m *raster.Image) (*raster.Image, error) {
	if m.Space == raster.GRAY && !m.Has(raster.Alpha) && m.GrayType() == raster.Bilevel {
		return m, nil
	}
	return colors.SetType(m, raster.Bilevel, colors.Riemersma)
}
