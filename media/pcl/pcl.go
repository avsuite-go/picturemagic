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

// Changed: ported to Go from coders/pcl.c in ImageMagick 7.1.2-39. A package in this module draws the pages, and not GhostPCL.

// Package pcl adds a reader to the format PCL. The writer is in the package format/pcl of the main module.
package pcl

import (
	"bytes"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pcl" // It registers the format.
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/media/internal/pcl"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	f := format.Find("PCL")
	f.Decode, f.Detect = decode, detect
}

// detect tells if a file is a document for a printer. It is the function [format.Format.Detect].
func detect(start []byte) bool {
	for _, mark := range []string{"\x1bE\x1b", "\x1b%-12345X@PJL", ") HP-PCL XL;", "( HP-PCL XL;"} {
		if bytes.HasPrefix(start, []byte(mark)) {
			return true
		}
	}
	return false
}

// decode reads the pages of a document. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	resolution := pages.Density(o)
	document, err := pcl.Document(s.Next(s.Left()), pcl.Options{Pixel: pages.Points / max(resolution.X, resolution.Y),
		Selected: pages.Selection(o.Scenes)})
	if err != nil {
		return nil, err
	}
	return pages.Drawn(document, o)
}
