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

// Changed: ported to Go from coders/exr.c in ImageMagick 7.1.2-39.

// Package exr reads and writes OpenEXR files, which have a very large range of brightness. The module openexr of imagelibs handles the
// file. This package connects its channels with the channels of an image.
package exr

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/avsuite-go/imagelibs/openexr"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "EXR", Description: "High Dynamic-range (HDR)", Single: true, Detect: isEXR, Decode: decode, Encode: encode})
}

// isEXR tells if a file has this format.
func isEXR(start []byte) bool { return bytes.HasPrefix(start, []byte("\x76\x2f\x31\x01")) }

// compressions has the methods that ImageMagick knows, and their names in the module openexr.
var compressions = map[openexr.Compression]raster.Compression{
	openexr.RLE: raster.CompressionRLE, openexr.ZIPS: raster.CompressionZipS, openexr.ZIP: raster.CompressionZip,
	openexr.PIZ: raster.CompressionPiz, openexr.PXR24: raster.CompressionPxr24, openexr.B44: raster.CompressionB44,
	openexr.B44A: raster.CompressionB44A, openexr.DWAA: raster.CompressionDWAA, openexr.DWAB: raster.CompressionDWAB,
}

// translate changes an error of the module openexr to an error of the package format.
func translate(err error) error {
	for from, to := range map[error]error{
		openexr.ErrCorrupt: format.ErrCorrupt, openexr.ErrLimit: format.ErrLimit,
		openexr.ErrUnsupported: format.ErrUnsupported, openexr.ErrInvalid: format.ErrUnsupported,
	} {
		if errors.Is(err, from) {
			return fmt.Errorf("%w: %w", err, to)
		}
	}
	return err
}
