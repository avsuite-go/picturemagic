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

// Changed: ported to Go from jpeg_embed in coders/meta.c in ImageMagick 7.1.2-39.

package meta

import (
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/format"
)

// These are the markers of a JPEG file that have an effect here.
const (
	markerEnd       = 0xd9
	markerScan      = 0xda
	markerFirst     = 0xe0 // Almost all files have this part at the start.
	markerPhotoshop = 0xed
)

// photoshopName is at the start of the part for Photoshop.
const photoshopName = "Photoshop 3.0\x00"

// readJPEG puts the IPTC profile of an image in a JPEG file, and gives the file as the profile "app1". It replaces the parts for
// Photoshop that are in the file.
func readJPEG(file []byte, o *format.DecodeOptions) (string, []byte, error) {
	if len(o.IPTC) == 0 {
		return "", nil, ErrMissing
	}
	if len(file) < 2 || file[0] != 0xff || file[1] != 0xd8 || len(o.IPTC) > 0xffff-17 {
		return "", nil, ErrEmbed
	}
	result, rest, iptc := file[:2:2], file[2:], o.IPTC
	for {
		start := 0
		for start < len(rest) && rest[start] != 0xff {
			start++
		}
		result, rest = append(result, rest[:start]...), rest[start:]
		for len(rest) > 0 && rest[0] == 0xff {
			rest = rest[1:]
		}
		if len(rest) == 0 || rest[0] == markerEnd {
			return "app1", result, nil
		}
		marker := rest[0]
		rest = rest[1:]
		size := partSize(rest)
		switch marker {
		case markerScan:
			return "app1", append(append(result, 0xff, marker), rest...), nil
		case markerPhotoshop:
		default:
			result = append(append(result, 0xff, marker), rest[:size]...)
			if marker == markerFirst {
				result = appendIPTC(result, iptc, len(o.IPTC))
				iptc = nil // As in ImageMagick, only the first of these parts gets the profile.
			}
		}
		rest = rest[size:]
	}
}

// partSize returns the number of bytes of a part of a JPEG file.
//
// Parameters:
//   - data: the file after the marker.
func partSize(data []byte) int {
	if len(data) < 2 {
		return len(data)
	}
	return min(max(int(binary.BigEndian.Uint16(data)), 2), len(data))
}

// appendIPTC adds the part for Photoshop with an IPTC profile. As in ImageMagick, the size is that of a part with the header "8BIM",
// but the header is not there.
//
// Parameters:
//   - file: the JPEG file before the part.
//   - iptc: the profile, or nil.
//   - size: the size of the profile, also if it is nil here.
func appendIPTC(file, iptc []byte, size int) []byte {
	even := size + size&1
	file = binary.BigEndian.AppendUint16(append(file, 0xff, markerPhotoshop), uint16(even+16))
	file = append(append(file, photoshopName...), iptc...)
	return append(file, make([]byte, even-size)...)
}
