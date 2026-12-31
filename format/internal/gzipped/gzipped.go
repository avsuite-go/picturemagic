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

// Package gzipped reads files that can be compressed with the format GZIP.
package gzipped

import (
	"bytes"
	"compress/gzip"
	"io"

	"github.com/avsuite-go/picturemagic/format"
)

// maxFile is the largest size of a file after the decompression.
const maxFile = 1 << 28

// IsCompressed tells if a file has the format GZIP.
func IsCompressed(data []byte) bool { return bytes.HasPrefix(data, []byte{0x1f, 0x8b}) }

// Expand decompresses a file with the format GZIP. It does not change other files.
func Expand(data []byte) ([]byte, error) {
	if !IsCompressed(data) {
		return data, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	data, err = io.ReadAll(io.LimitReader(r, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = format.ErrLimit
	}
	return data, err
}
