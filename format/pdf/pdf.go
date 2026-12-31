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

// Changed: ported to Go from coders/pdf.c in ImageMagick 7.1.2-39.

// Package pdf writes PDF documents. Each image is a page of the document.
package pdf

import (
	"github.com/avsuite-go/picturemagic/format"
)

const mime = "application/pdf"

// init registers the formats.
func init() {
	for _, f := range []*format.Format{
		{Name: "PDF", Description: "Portable Document Format"},
		{Name: archive, Description: "Portable Document Archive Format"},
		{Name: "AI", Description: "Adobe Illustrator CS2", Single: true},
		{Name: "EPDF", Description: "Encapsulated Portable Document Format", Single: true},
	} {
		f.Module, f.MIME, f.Encode = "PDF", mime, encode
		format.Register(f)
	}
}
