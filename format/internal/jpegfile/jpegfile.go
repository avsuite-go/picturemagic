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

// Package jpegfile divides JPEG files into their segments. Formats with many small JPEG pictures use it, because such a format can keep the
// common tables of the pictures in one place.
package jpegfile

import (
	"bytes"
	"encoding/binary"
)

// These are markers of JPEG.
const (
	DHT   = 0xc4 // Huffman tables.
	SOI   = 0xd8 // The start of the file.
	EOI   = 0xd9 // The end of the file.
	SOS   = 0xda // The start of a scan.
	DQT   = 0xdb // Quantization tables.
	APP0  = 0xe0 // The marker of JFIF.
	APP14 = 0xee // The marker of Adobe.
)

// Segments divides the start of a JPEG file into its segments. A segment starts with its marker. The segment SOS and all bytes after it are
// not in the list, but in the second result.
//
// Parameters:
//   - data: the file.
func Segments(data []byte) (list [][]byte, scan []byte) {
	for len(data) >= 2 && data[0] == 0xff {
		n := 2
		switch data[1] {
		case 0xff: // A byte without a function before the marker.
			data = data[1:]
			continue
		case SOS:
			return list, data
		case SOI, EOI:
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

// Join returns a complete JPEG file. It puts the common tables at the start of the picture.
//
// Parameters:
//   - tables: a JPEG file that has only tables, or nil.
//   - picture: the picture.
func Join(tables, picture []byte) []byte {
	segments, _ := Segments(tables)
	if len(segments) == 0 || len(picture) < 2 {
		return picture
	}
	file := []byte{0xff, SOI}
	for _, s := range segments {
		if s[1] != SOI && s[1] != EOI {
			file = append(file, s...)
		}
	}
	return append(file, picture[2:]...)
}

// Split is the opposite of [Join]. It also removes the markers of JFIF and Adobe.
//
// Parameters:
//   - file: a complete JPEG file.
//   - isCommon: tells if the segments with a marker are common tables.
func Split(file []byte, isCommon func(marker byte) bool) (tables, picture []byte) {
	var common, own bytes.Buffer
	common.Write([]byte{0xff, SOI})
	segments, scan := Segments(file)
	for _, s := range segments {
		switch marker := s[1]; {
		case isCommon(marker):
			common.Write(s)
		case marker != APP0 && marker != APP14:
			own.Write(s)
		}
	}
	common.Write([]byte{0xff, EOI})
	own.Write(scan)
	return common.Bytes(), own.Bytes()
}
