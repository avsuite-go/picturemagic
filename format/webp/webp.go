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

// Changed: ported to Go from coders/webp.c in ImageMagick 7.1.2-39.

// Package webp reads and writes the format WebP, with one picture or with an animation.
//
// The file DETAILS.md gives the technical information.
package webp

import (
	"github.com/avsuite-go/picturemagic/format"
)

const (
	headerSize = 12
	maxSize    = 16383 // The largest width and height that the format permits.
)

// ticks is the number of units of time in a second.
const ticks = 1000

// blendProperty tells how to put an image of an animation on the images before it.
const blendProperty = "webp:mux-blend"

func init() {
	format.Register(&format.Format{
		Name: "WEBP", Description: "WebP Image Format", MIME: "image/webp", Detect: isWebP, Decode: decode, Encode: encode,
	})
}

// isWebP tells if a file has the signature of WebP.
func isWebP(start []byte) bool {
	return len(start) >= headerSize && string(start[:4]) == "RIFF" && string(start[8:headerSize]) == "WEBP"
}
