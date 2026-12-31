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

// Changed: ported to Go from MagickCore/compress.c, coders/pdf.c and coders/ps2.c in ImageMagick 7.1.2-39.

// Package filter compresses the pixels of images for PostScript and PDF files.
package filter

import (
	"bytes"
	"compress/zlib"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/lzw"
	"github.com/avsuite-go/picturemagic/raster"
)

// Name returns the name of the PostScript filter that reads the compressed data, such as "LZWDecode".
//
// Parameters:
//   - c: the compression. The methods that PostScript does not have give the name of the usual filter, "RunLengthDecode".
func Name(c raster.Compression) string {
	switch c {
	case raster.CompressionNone:
		return "ASCII85Decode"
	case raster.CompressionJPEG:
		return "DCTDecode"
	case raster.CompressionJPEG2000:
		return "JPXDecode"
	case raster.CompressionLZW:
		return "LZWDecode"
	case raster.CompressionZip:
		return "FlateDecode"
	case raster.CompressionFax, raster.CompressionGroup4:
		return "CCITTFaxDecode"
	}
	return "RunLengthDecode"
}

// IsFax tells if a compression is for images that are only black and white.
func IsFax(c raster.Compression) bool {
	return c == raster.CompressionFax || c == raster.CompressionGroup4
}

// Encode compresses data without a loss.
//
// Parameters:
//   - data: the data.
//   - c: the compression. The methods that are not for all data select [RunLength].
//   - quality: the quality of the image, which selects the level of the method Zip, or 0.
func Encode(data []byte, c raster.Compression, quality int) []byte {
	switch c {
	case raster.CompressionNone:
		return ASCII85(data)
	case raster.CompressionLZW:
		return lzw.Encode(nil, data, lzw.Limit)
	case raster.CompressionZip:
		return deflate(data, quality)
	}
	return RunLength(data)
}

// lineLength is the number of characters on the first line of the method ASCII 85. The other lines have one more.
const lineLength = 72

// ASCII85 changes data to printable characters. The result has the mark "~>" and a line end at its end.
//
// Parameters:
//   - data: the data.
func ASCII85(data []byte) []byte {
	out := make([]byte, 0, len(data)*5/4+len(data)/50+16)
	left := lineLength
	for ; len(data) >= 4; data = data[4:] {
		tuple, n := tuple85(data)
		for _, c := range tuple[:n] {
			// A line must not start with the character "%", because it starts a comment.
			if left--; left < 0 && c != '%' {
				out = append(out, '\n')
				left = lineLength
			}
			out = append(out, c)
		}
	}
	if len(data) > 0 {
		last := [4]byte{}
		copy(last[:], data)
		tuple, n := tuple85(last[:])
		if n == 1 { // The short form is not permitted here.
			tuple = [5]byte{'!', '!', '!', '!', '!'}
		}
		out = append(out, tuple[:len(data)+1]...)
	}
	return append(out, "~>\n"...)
}

// tuple85 changes four bytes to characters. The second result is the number of characters.
//
// Parameters:
//   - data: the data.
func tuple85(data []byte) (tuple [5]byte, n int) {
	code := uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3])
	if code == 0 {
		return [5]byte{'z'}, 1
	}
	for i := 4; i >= 0; i-- {
		tuple[i] = byte(code%85) + '!'
		code /= 85
	}
	return tuple, 5
}

// These are the limits of the method RunLength.
const (
	longestRun = 127
	endOfRuns  = 128
)

// RunLength compresses data with the method of the filter RunLengthDecode, which is almost the same as PackBits.
//
// Parameters:
//   - data: the data.
func RunLength(data []byte) []byte {
	out := make([]byte, 0, len(data)+len(data)/longestRun+2)
	for len(data) > 0 {
		n := 1
		for n < min(len(data), longestRun) && data[n] == data[0] {
			n++
		}
		if n >= 3 {
			out = append(out, byte(257-n), data[0])
			data = data[n:]
			continue
		}
		n = literals(data)
		out = append(append(out, byte(n-1)), data[:n]...)
		data = data[n:]
	}
	return append(out, endOfRuns)
}

// literals returns the number of bytes before the next run of three equal bytes.
//
// Parameters:
//   - data: the data. It does not start with a run.
func literals(data []byte) int {
	if len(data) <= 3 {
		return len(data)
	}
	n := 1
	// ImageMagick always keeps the last three bytes for the next part.
	for n < min(len(data)-3, longestRun) && (data[n] != data[n+1] || data[n+1] != data[n+2]) {
		n++
	}
	return n
}

// usualLevel is the level of the method Zip for images without a quality.
const usualLevel = 7

// deflate compresses data with the method Zip.
//
// Parameters:
//   - data: the data.
//   - quality: the quality of the image, or 0.
func deflate(data []byte, quality int) []byte {
	level := usualLevel
	if quality != 0 {
		level = max(0, min(quality/10, zlib.BestCompression))
	}
	var out bytes.Buffer
	z, _ := zlib.NewWriterLevel(&out, level) // The level is always correct, and the memory has no errors.
	z.Write(data)
	z.Close()
	return out.Bytes()
}

// WritePixels writes an image with a compression that needs the image and not only its bytes: JPEG, JPEG 2000 or a fax method.
//
// Parameters:
//   - w: the destination.
//   - m: the image.
//   - c: the compression.
//   - o: the options for the PostScript or PDF file.
func WritePixels(w io.Writer, m *raster.Image, c raster.Compression, o *format.EncodeOptions) error {
	name := "GROUP4"
	switch c {
	case raster.CompressionJPEG:
		name = "JPEG"
	case raster.CompressionJPEG2000:
		name = "JP2"
	}
	options := *o
	options.Compression = c
	return format.Encode(w, []*raster.Image{m}, name, &options)
}
