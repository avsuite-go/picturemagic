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

package fits_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/fits"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/raster"
)

// block fills the last block of a file.
//
// Parameters:
//   - fill: the byte for the unused space.
//   - parts: the parts of the file.
func block(fill byte, parts ...[]byte) []byte {
	data := slices.Concat(parts...)
	for len(data)%2880 != 0 {
		data = append(data, fill)
	}
	return data
}

// header returns the records of a file.
//
// Parameters:
//   - records: the records with "|" between them. The function adds the first and the last record.
func header(records string) []byte {
	var b strings.Builder
	for record := range strings.SplitSeq("SIMPLE  =                    T|"+records+"|END", "|") {
		fmt.Fprintf(&b, "%-80s", record)
	}
	return block(' ', []byte(b.String()))
}

// file returns a file with 3×2 pixels.
//
// Parameters:
//   - bits: the value of BITPIX.
//   - records: more records.
//   - samples: the samples.
func file(bits int, records string, samples []byte) []byte {
	return block(0, header(fmt.Sprintf("BITPIX  = %d|NAXIS   = 2|NAXIS1  = 3|NAXIS2  = 2|%s", bits, records)), samples)
}

// floats returns numbers with 32 bits.
func floats(values ...float32) []byte {
	data, _ := binary.Append(nil, binary.BigEndian, values)
	return data
}

// doubles returns numbers with 64 bits.
func doubles(values ...float64) []byte {
	data, _ := binary.Append(nil, binary.BigEndian, values)
	return data
}

var (
	nan     = math.NaN()
	bytes   = file(8, "COMMENT one|COMMENT = two|OBJECT  = 'M 31'   / text|", formattest.Random(6))
	numbers = file(-32, "", floats(-3, 4.5, 0, 100, 7, 1e-3))
)

// suite has the files for the tests.
var suite = formattest.Suite{
	Multiple: true,
	Files: []formattest.File{
		{Name: "bytes", Format: "FITS", Data: bytes},
		{Name: "bytes with a range", Format: "FITS", Data: file(8, "DATAMAX = 100|DATAMIN = 10", formattest.Random(6))},
		{Name: "16 bits", Format: "FITS", Data: file(16, "", formattest.Random(12))},
		{Name: "16 bits with a zero", Format: "FTS", Data: file(16, "BZERO = 32768.0|BSCALE= 1.0", formattest.Random(12))},
		{Name: "16 bits low", Format: "FITS", Data: file(16, "XENDIAN = 'SMALL'", formattest.Random(12))},
		{Name: "32 bits", Format: "FITS", Data: file(32, "BSCALE = 0.5|BZERO = 1E3", formattest.Random(24))},
		{Name: "32 bits low", Format: "FITS", Data: file(32, "XENDIAN = 'SMALL'", formattest.Random(24))},
		{Name: "64 bits", Format: "FITS", Data: file(64, "", formattest.Random(48))},
		{Name: "64 bits low", Format: "FITS", Data: file(64, "XENDIAN = small", formattest.Random(48))},
		{Name: "floats", Format: "FITS", Data: numbers},
		{Name: "floats with a range", Format: "FITS", Data: file(-32, "DATAMIN = 1|DATAMAX = 5.5|XENDIAN = BIG", floats(-3, 4.5, 0, 100, 7, 1e-3))},
		{Name: "equal floats", Format: "FITS", Data: file(-32, "", floats(2, 2, 2, 2, 2, 2))},
		{Name: "doubles", Format: "FITS", Data: file(-64, "", doubles(1, 2, 3.5, -8, nan, 0))},
		{Name: "doubles low", Format: "FITS", Data: file(-64, "XENDIAN = 'SMALL'|DATAMAX = 1", formattest.Random(48))},
		{Name: "planes", Format: "FITS", Data: file(8, "NAXIS = 3|NAXIS3 = 3", formattest.Random(18))},
		{Name: "planes of floats", Format: "FITS", Data: file(-32, "NAXIS = 3|NAXIS3 = 2", floats(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12))},
		{Name: "no axes in the first header", Format: "FITS", Data: slices.Concat(header("BITPIX = 8|NAXIS = 0|COMMENT a"), bytes)},
		{Name: "two images", Format: "FITS", Data: slices.Concat(numbers, bytes)},
		{Name: "one axis", Format: "FITS", Data: block(0, header("BITPIX = 8|NAXIS = 1|NAXIS1 = 5"), []byte("abcde"))},
		{Name: "no space after the samples", Format: "FITS", Data: bytes[:2886]},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "FITS"},
		{Name: "no end", Format: "FITS", Data: make([]byte, 2880)},
		{Name: "not simple", Format: "FITS", Data: file(8, "SIMPLE = F", formattest.Random(6))},
		{Name: "bits", Format: "FITS", Data: file(12, "", formattest.Random(12))},
		{Name: "no width", Format: "FITS", Data: file(8, "NAXIS1 = 0", formattest.Random(6))},
		{Name: "negative height", Format: "FITS", Data: file(8, "NAXIS2 = -5", formattest.Random(6))},
		{Name: "no planes", Format: "FITS", Data: file(8, "NAXIS3 = 0", formattest.Random(6))},
		{Name: "axes", Format: "FITS", Data: file(8, "NAXIS = 5", formattest.Random(6))},
		{Name: "large", Format: "FITS", Data: file(-64, "NAXIS1 = 2000000000|NAXIS2 = 2000000000", formattest.Random(6))},
		{Name: "many planes", Format: "FITS", Data: file(8, "NAXIS = 3|NAXIS1 = 1000|NAXIS3 = 9", formattest.Random(3000))},
		{Name: "no samples", Format: "FITS", Data: bytes[:2880]},
		{Name: "other bytes at the end", Format: "FITS", Data: slices.Concat(bytes, []byte("abc"))},
	},
	Writers: []string{"FITS", "FTS"},
	Options: []format.EncodeOptions{{}, formattest.Settings(raster.CompressionUnknown, "quantum:format", "floating-point")},
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	usual := suite
	usual.Options = nil // With floating-point numbers, ImageMagick writes a wrong BITPIX for images with 8 or 16 bits.
	usual.Fuzz(f)
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }
