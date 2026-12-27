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

// Changed: ported to Go from coders/jp2.c in ImageMagick 7.1.2-39.

// Package jp2 reads and writes the JPEG 2000 formats: JP2, J2C, J2K, JPC and JPM.
//
// The file DETAILS.md gives the technical information.
package jp2

import (
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the bytes at the start of a file.
const (
	fileStart   = "\x00\x00\x00\x0cjP  \r\n\x87\n"
	streamStart = "\xff\x4f\xff\x51" // A code stream without the boxes of a JP2 file.
)

// isFile tells if a file is a JP2 file.
func isFile(start []byte) bool {
	return strings.HasPrefix(string(start[:min(len(start), len(fileStart))]), fileStart)
}

// isStream tells if a file is a code stream.
func isStream(start []byte) bool {
	return strings.HasPrefix(string(start[:min(len(start), len(streamStart))]), streamStart)
}

func init() {
	const file, stream = "JPEG-2000 File Format Syntax", "JPEG-2000 Code Stream Syntax"
	for _, f := range []format.Format{
		{Name: "JP2", Description: file, Detect: isFile},
		{Name: "J2C", Description: stream},
		{Name: "J2K", Description: stream, Detect: isStream},
		{Name: "JPC", Description: stream},
		{Name: "JPM", Description: file},
	} {
		f.Module, f.MIME, f.ByName, f.Single, f.Decode, f.Encode = "JP2", "image/jp2", true, true, decode, encode
		format.Register(&f)
	}
	format.Register(&format.Format{Name: "JPT", Module: "JP2", Description: file, MIME: "image/jp2", ByName: true, Single: true,
		Decode: func(*format.Source, *format.DecodeOptions) ([]*raster.Image, error) { return nil, errInteractive },
		Encode: func(io.Writer, []*raster.Image, *format.EncodeOptions) error { return errInteractive },
	})
}

// errInteractive is the error for JPT, the format for a transfer in parts. ImageMagick has this name, but OpenJPEG does not have the
// format, thus the C program also gives an error for each file.
var errInteractive = fmt.Errorf("the stream for a transfer in parts: %w", format.ErrUnsupported)
