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

// Changed: ported to Go from coders/hdr.c in ImageMagick 7.1.2-39.

package hdr

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/format"
)

// hasRuns tells if the rows can have runs. If they have none, the four bytes of a pixel are adjacent.
//
// Parameters:
//   - width: the number of pixels in a row.
func hasRuns(width int) bool { return width >= 8 && width <= 0x7fff }

const (
	repeat     = 128 // A length above this number is for one byte that repeats.
	minRun     = 4
	maxRun     = 127
	maxLiteral = 128
)

// readRuns reads one component of a row.
//
// Parameters:
//   - dst: receives a byte for each pixel.
//   - s: the file.
func readRuns(dst []byte, s *format.Source) error {
	for len(dst) > 0 {
		length, _ := s.Byte()
		count := int(length)
		if count > repeat {
			value, found := s.Byte()
			if count -= repeat; !found || count > len(dst) {
				return invalid("run")
			}
			for i := range count {
				dst[i] = value
			}
		} else if count == 0 || count > len(dst) || copy(dst, s.Next(count)) != count {
			return invalid("run")
		}
		dst = dst[count:]
	}
	return nil
}

// appendRuns adds one component of a row to a file. It writes equal bytes as a run, if there are sufficient of them.
//
// Parameters:
//   - file: the file.
//   - src: a byte for each pixel.
func appendRuns(file, src []byte) []byte {
	for len(src) > 0 {
		// Find the next long run. The bytes before it are literals.
		start, run := 0, 0
		for start < len(src) {
			run = 1
			for limit := min(len(src)-start, maxRun); run < limit && src[start+run] == src[start]; {
				run++
			}
			if run >= minRun {
				break
			}
			start += run
		}
		if start > 1 && start < minRun && bytes.Count(src[:start], src[:1]) == start {
			// All literals are equal, thus a short run is smaller.
			file = append(file, byte(repeat+start), src[0])
			src, start = src[start:], 0
		}
		for start > 0 {
			count := min(start, maxLiteral)
			file = append(append(file, byte(count)), src[:count]...)
			src, start = src[count:], start-count
		}
		if len(src) > 0 {
			file = append(file, byte(repeat+run), src[0])
			src = src[run:]
		}
	}
	return file
}
