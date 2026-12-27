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

// Changed: ported to Go from coders/fax.c and MagickCore/compress.c in ImageMagick 7.1.2-39.

// Package fax reads and writes the data of facsimile machines. The names FAX and G3 are for the method CCITT Group 3, and G4 is for Group 4.
// The files have no header, and thus they do not contain the size of the image.
package fax

import (
	"bytes"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/tiff" // GROUP4.
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the formats.
func init() {
	for _, f := range []*format.Format{
		{Name: "FAX", Description: "Group 3 FAX", Decode: decode},
		{Name: "G3", Description: "Group 3 FAX", Decode: decode, Single: true},
		{Name: "G4", Description: "Group 4 FAX", Decode: decodeGroup4, Single: true},
	} {
		f.Module, f.Encode = "FAX", encode
		f.Detect = func(start []byte) bool {
			// Real files do not start with these letters. ImageMagick has the same test.
			return f.Name == "FAX" && len(start) >= 4 && bytes.EqualFold(start[:4], []byte("DFAX"))
		}
		format.Register(f)
	}
}

// decodeGroup4 reads a file of the method Group 4. It is the function [format.Format.Decode] of G4.
func decodeGroup4(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	return format.Find("GROUP4").Decode(s, o)
}

// encode writes all images with the method Group 3. ImageMagick also uses this method for the name G4. It is the function
// [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		m, err := colors.SetType(m, raster.Bilevel, colors.Riemersma)
		if err != nil {
			return err
		}
		if _, err := w.Write(encodePage(m)); err != nil {
			return err
		}
	}
	return nil
}
