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

// Changed: ported to Go from coders/fits.c in ImageMagick 7.1.2-39.

package fits

import (
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/internal/number"
)

// header has the information of the text records. If a subsequent image in the file does not have a record, the last value applies.
type header struct {
	simple                bool // The file agrees with the standard.
	bits                  int  // The number of bits of a sample. It is negative for floating-point numbers.
	axes                  int  // The number of dimensions of the data.
	width, height, planes int
	low, high             float64 // The numbers for black and white. If both are 0, the reader finds them.
	zero, factor          float64
	littleEndian          bool
}

// newHeader returns the values for a file without records.
func newHeader() *header {
	return &header{bits: 8, width: 1, height: 1, planes: 1, factor: 1}
}

// isFITS tells if a file has this format.
func isFITS(start []byte) bool {
	const longest = 6
	return len(start) >= longest && (strings.EqualFold(string(start[:3]), "IT0") || strings.EqualFold(string(start[:longest]), "SIMPLE"))
}

// read reads blocks with records until there is a header for an image. The result has the names and the values for the image.
//
// Parameters:
//   - s: the file, at the first record.
func (h *header) read(s *format.Source) (properties [][2]string, err error) {
	comment, hasComment := "", false
	for {
		for {
			record := s.Next(recordSize)
			if record == nil {
				return nil, invalid("records")
			}
			name, value := split(record)
			if name == "end" {
				break
			}
			if name == "comment" {
				comment, hasComment = comment+value, true
			}
			h.set(name, value)
			properties = append(properties, [2]string{"fits:" + name, value})
		}
		if !skipBlock(s) {
			return nil, invalid("records")
		}
		switch h.bits {
		case 8, 16, 32, 64, -32, -64:
		default:
			return nil, invalid("BITPIX")
		}
		if h.width <= 0 || h.height <= 0 || h.axes < 0 || h.planes <= 0 {
			return nil, invalid("size")
		}
		if h.simple && h.axes >= 1 && h.axes <= 4 {
			break
		}
	}
	if hasComment {
		properties = append(properties, [2]string{"comment", comment})
	}
	return properties, nil
}

// split returns the name in lower case and the value of a record.
func split(record []byte) (name, value string) {
	name = string(record[:nameSize])
	if end := strings.IndexFunc(name, func(c rune) bool { return c < 0x80 && ctext.IsSpace(byte(c)) }); end >= 0 {
		name = name[:end]
	}
	text := record[nameSize:]
	if text[0] == '=' {
		for text = text[2:]; len(text) > 0 && ctext.IsSpace(text[0]); {
			text = text[1:]
		}
	}
	return strings.ToLower(ctext.String([]byte(name))), ctext.String(text)
}

// set uses the value of a record.
//
// Parameters:
//   - name: the name in lower case.
//   - value: the text of the value.
func (h *header) set(name, value string) {
	integer := func() int { return int(int32(ctext.Integer(value))) }
	real := func() float64 {
		v, _ := number.Parse(value)
		return v
	}
	switch name {
	case "simple":
		h.simple = strings.HasPrefix(value, "T") || strings.HasPrefix(value, "t")
	case "bitpix":
		h.bits = integer()
	case "naxis":
		h.axes = integer()
	case "naxis1":
		h.width = integer()
	case "naxis2":
		h.height = integer()
	case "naxis3":
		h.planes = integer()
	case "datamax":
		h.high = real()
	case "datamin":
		h.low = real()
	case "bzero":
		h.zero = real()
	case "bscale":
		h.factor = real()
	case "xendian":
		h.littleEndian = !strings.EqualFold(value[:min(len(value), len("big"))], "big")
	}
}
