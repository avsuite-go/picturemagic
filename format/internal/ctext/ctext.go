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

// Changed: ported to Go from MagickCore/blob.c in ImageMagick 7.1.2-39.

// Package ctext reads the lines of the formats that are C source code, and the headers with names and values.
package ctext

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/format"
)

// maxLine is the largest number of bytes of a line. A longer line gives more than one part.
const maxLine = 4094

// Next reads the next line. The result does not have the characters at the end of the line, and it stops at a byte 0. The second
// result is false at the end of the file.
func Next(s *format.Source) (line []byte, found bool) {
	rest := *s
	data := rest.Next(rest.Left())
	if len(data) == 0 {
		return nil, false
	}
	line = data[:min(len(data), maxLine)]
	if end := bytes.IndexByte(line, '\n'); end >= 0 {
		line = line[:end+1]
	}
	s.Next(len(line))
	isLast := s.Left() == 0 && line[len(line)-1] != '\n'
	line, _, _ = bytes.Cut(bytes.TrimRight(line, "\r\n"), []byte{0})
	return line, len(line) > 0 || !isLast
}
