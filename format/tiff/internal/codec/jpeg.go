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

// Changed: ported to Go from tif_jpeg.c in libtiff 4.5.1.

package codec

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/bitio"
)

// JPEGOptions has the settings that only the JPEG method uses.
type JPEGOptions struct {
	// Tables is the value of the tag JPEGTables, or nil. It has the tables that are the same for all blocks.
	Tables []byte
	// ToRGB tells the reader to change YCbCr to RGB.
	ToRGB bool
	// YCbCr tells the writer that the samples are YCbCr.
	YCbCr bool
	// Quality is from 1 to 100. Only the writer uses it.
	Quality int
	// CommonQuantTables and CommonHuffmanTables tell the writer to put these tables into the tag JPEGTables, and not into each block.
	CommonQuantTables, CommonHuffmanTables bool
}

// These are markers of JPEG.
const (
	markerDHT   = 0xc4
	markerSOI   = 0xd8
	markerEOI   = 0xd9
	markerSOS   = 0xda
	markerDQT   = 0xdb
	markerAPP0  = 0xe0
	markerAPP14 = 0xee
)

// ycck is the number in the marker of Adobe for the color space YCCK.
const ycck = 2

// maxScans is the limit for the scans of a progressive picture. More scans only waste time.
const maxScans = 200

// jpegSegments divides the start of a JPEG file into its segments. A segment starts with its marker. The segment SOS and all bytes
// after it are not in the list, but in the second result.
//
// Parameters:
//   - data: the file.
func jpegSegments(data []byte) (list [][]byte, scan []byte) {
	for len(data) >= 2 && data[0] == 0xff {
		n := 2
		switch data[1] {
		case 0xff: // A byte without a function before the marker.
			data = data[1:]
			continue
		case markerSOS:
			return list, data
		case markerSOI, markerEOI:
		default:
			if len(data) < 4 {
				return list, nil
			}
			n = min(2+int(binary.BigEndian.Uint16(data[2:])), len(data))
		}
		list, data = append(list, data[:n]), data[n:]
	}
	return list, nil
}

// jpegFile returns a complete JPEG file. It puts the common tables at the start of the block.
//
// Parameters:
//   - tables: the value of the tag JPEGTables, or nil.
//   - src: the data of the block.
func jpegFile(tables, src []byte) []byte {
	segments, _ := jpegSegments(tables)
	if len(segments) == 0 || len(src) < 2 {
		return src
	}
	file := []byte{0xff, markerSOI}
	for _, s := range segments {
		if s[1] != markerSOI && s[1] != markerEOI {
			file = append(file, s...)
		}
	}
	return append(file, src[2:]...)
}

// decodeJPEG reads a JPEG file. It gives the samples as they are in the file, or changes YCbCr to RGB.
func decodeJPEG(b *Block, dst, src []byte) error {
	failed := func(err error) error { return fmt.Errorf("the JPEG data: %w (%v)", format.ErrCorrupt, err) }
	d := jpeg.NewDecoder(jpegFile(b.JPEG.Tables, src))
	h, err := d.ReadHeader()
	if err != nil {
		return failed(err)
	}
	rows := len(dst) / b.RowBytes
	// The last strip can have more rows than the image.
	if h.Width != b.Width || h.Height < rows || len(h.Components) != b.Samples {
		return corrupt("the size of the JPEG data")
	}
	if h.Precision != b.Bits || b.Bits != 8 && b.Bits != 12 {
		return fmt.Errorf("JPEG data with %d bits: %w", h.Precision, format.ErrUnsupported)
	}
	o := jpeg.DecodeOptions{MaxScans: maxScans}
	// If the two color spaces are equal, the decoder does not change the samples.
	switch b.Samples {
	case 1:
		o.SourceColorSpace, o.ColorSpace = jpeg.ColorGray, jpeg.ColorGray
	case 3:
		o.SourceColorSpace, o.ColorSpace = jpeg.ColorRGB, jpeg.ColorRGB
		if b.JPEG.ToRGB {
			o.SourceColorSpace = jpeg.ColorYCbCr
		}
	case 4:
		o.SourceColorSpace, o.ColorSpace = jpeg.ColorCMYK, jpeg.ColorCMYK
	}
	if _, err := d.Start(o); err != nil {
		return failed(err)
	}
	if b.Bits == 8 {
		_, err = d.ReadRows(dst, b.RowBytes, rows)
	} else {
		n := b.Width * b.Samples
		samples := make([]uint16, n*rows)
		if _, err = d.ReadRows16(samples, n, rows); err == nil {
			pack12(dst, samples, n, b.RowBytes)
		}
	}
	if err != nil {
		return failed(err)
	}
	if b.Samples == 4 && b.Bits == 8 && h.HasAdobe && h.AdobeTransform == ycck {
		ycckToCMYK(dst)
	}
	return nil
}

// pack12 writes samples with 12 bits, without space between them. Each row starts with a new byte.
//
// Parameters:
//   - dst: the bytes.
//   - samples: the samples.
//   - n: the number of samples in a row.
//   - rowBytes: the number of bytes in a row.
func pack12(dst []byte, samples []uint16, n, rowBytes int) {
	for row := range slices.Chunk(samples, n) {
		w := bitio.Writer{Out: dst[:0]}
		for _, v := range row {
			w.Put(uint32(v), 12)
		}
		w.Align(8)
		dst = dst[rowBytes:]
	}
}

// ycckToCMYK changes the colors of pixels with 8 bits. The formula is that of ImageMagick, and not that of libjpeg.
//
// Parameters:
//   - pixels: the samples. The function changes them.
func ycckToCMYK(pixels []byte) {
	inverse := func(v float64) byte { return byte(max(0, min(255-v, 255))) }
	for p := range slices.Chunk(pixels, 4) {
		y, cb, cr := float64(p[0]), float64(p[1]), float64(p[2])
		p[0] = inverse(y + float64(1.402*cr) - 179.456)
		p[1] = inverse(y - float64(0.34414*cb) - float64(0.71414*cr) + 135.45984)
		p[2] = inverse(y + float64(1.772*cb) - 226.816)
	}
}

// isCommon tells if a segment has tables that the writer puts into the tag JPEGTables.
//
// Parameters:
//   - marker: the marker of the segment.
func (o *JPEGOptions) isCommon(marker byte) bool {
	return marker == markerDQT && o.CommonQuantTables || marker == markerDHT && o.CommonHuffmanTables
}

// compressJPEG returns a complete JPEG file for some rows of samples.
//
// Parameters:
//   - b: the settings.
//   - width: the number of pixels in a row.
//   - src: the samples.
func compressJPEG(b *Block, width int, src []byte) ([]byte, error) {
	if b.Bits != 8 || b.Float {
		return nil, fmt.Errorf("JPEG data with samples of %d bits: %w", b.Bits, format.ErrUnsupported)
	}
	if b.Samples > 4 {
		return nil, fmt.Errorf("JPEG data with %d samples in a pixel: %w", b.Samples, format.ErrUnsupported)
	}
	space := jpeg.ColorUnknown
	switch {
	case b.Samples == 1:
		space = jpeg.ColorGray
	case b.Samples == 3 && b.JPEG.YCbCr:
		space = jpeg.ColorYCbCr
	case b.Samples == 3:
		space = jpeg.ColorRGB
	case b.Samples == 4:
		space = jpeg.ColorCMYK
	}
	rowBytes := width * b.Samples
	o := jpeg.EncodeOptions{
		Width: width, Height: len(src) / rowBytes, Components: b.Samples, InputColor: space, ColorSpace: space,
		Quality: b.JPEG.Quality, WideQuantTables: true, Optimize: !b.JPEG.CommonHuffmanTables,
		Sampling: slices.Repeat([][2]int{{1, 1}}, b.Samples),
	}
	var file bytes.Buffer
	e, err := jpeg.NewEncoder(&file, o)
	if err == nil {
		err = e.WriteRows(src, rowBytes, o.Height)
	}
	if err == nil {
		err = e.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("the writer for JPEG: %w", err)
	}
	return file.Bytes(), nil
}

// encodeJPEG writes a JPEG file without the common tables and without application markers.
func encodeJPEG(b *Block, dst *bytes.Buffer, src []byte) error {
	file, err := compressJPEG(b, b.Width, src)
	if err != nil {
		return err
	}
	segments, scan := jpegSegments(file)
	for _, s := range segments {
		if m := s[1]; m != markerAPP0 && m != markerAPP14 && !b.JPEG.isCommon(m) {
			dst.Write(s)
		}
	}
	dst.Write(scan)
	return nil
}

// JPEGTables returns the value for the tag JPEGTables, or nil if the blocks have all tables.
func (b *Block) JPEGTables() ([]byte, error) {
	if !b.JPEG.CommonQuantTables && !b.JPEG.CommonHuffmanTables {
		return nil, nil
	}
	const size = 8
	file, err := compressJPEG(b, size, make([]byte, size*size*b.Samples)) // The contents have no effect on the tables.
	if err != nil {
		return nil, err
	}
	tables := []byte{0xff, markerSOI}
	segments, _ := jpegSegments(file)
	for _, s := range segments {
		if b.JPEG.isCommon(s[1]) {
			tables = append(tables, s...)
		}
	}
	return append(tables, 0xff, markerEOI), nil
}
