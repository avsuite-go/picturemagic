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

// Package all registers all formats of PictureMagic. Import it for its effect:
//
//	import _ "github.com/avsuite-go/picturemagic/format/all"
package all

import (
	_ "github.com/avsuite-go/picturemagic/format/bmp"    // BMP, BMP2, BMP3, DIB, ICODIB.
	_ "github.com/avsuite-go/picturemagic/format/canvas" // XC, CANVAS, NULL.
	_ "github.com/avsuite-go/picturemagic/format/gif"    // GIF, GIF87.
	_ "github.com/avsuite-go/picturemagic/format/ico"    // CUR, ICN, ICO, ICON.
	_ "github.com/avsuite-go/picturemagic/format/jp2"    // J2C, J2K, JP2, JPC, JPM, JPT.
	_ "github.com/avsuite-go/picturemagic/format/jpeg"   // JPE, JPEG, JPG, JPS, MPO, PJPEG.
	_ "github.com/avsuite-go/picturemagic/format/miff"   // MIFF.
	_ "github.com/avsuite-go/picturemagic/format/png"    // PNG, PNG00, PNG8, PNG24, PNG32, PNG48, PNG64.
	_ "github.com/avsuite-go/picturemagic/format/pnm"    // PBM, PGM, PPM, PNM, PAM, PFM, PHM.
	_ "github.com/avsuite-go/picturemagic/format/raw"    // RGB, GRAY, CMYK, BGR, YCBCR, YUV, UYVY, BAYER, MONO, MAP and their variants.
	_ "github.com/avsuite-go/picturemagic/format/tiff"   // TIFF, TIF, TIFF64, PTIF, GROUP4.
	_ "github.com/avsuite-go/picturemagic/format/webp"   // WEBP.
)
