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

package typeface

import (
	"github.com/go-opentype/fonts/arimo"
	"github.com/go-opentype/fonts/cousine"
	"github.com/go-opentype/fonts/dejavusans"
	"github.com/go-opentype/fonts/tinos"
)

// Family is a group of fonts in the program. They replace the fonts that a document names but does not contain.
type Family int

// These are the families. The letters of the first three have the same widths as Courier, Times and Helvetica.
const (
	Mono Family = iota
	Serif
	Sans
	Symbols
)

// These are the parts of the number of a style.
const (
	Bold = 1 << iota
	Italic
)

// Files returns the font files of a family. The index is the sum of [Bold] and [Italic].
func Files(f Family) [4][]byte {
	switch f {
	case Serif:
		return [4][]byte{tinos.TTF, tinos.Bold, tinos.Italic, tinos.BoldItalic}
	case Sans:
		return [4][]byte{arimo.TTF, arimo.Bold, arimo.Italic, arimo.BoldItalic}
	case Symbols:
		return [4][]byte{dejavusans.TTF, dejavusans.BoldTTF, dejavusans.ItalicTTF, dejavusans.BoldItalicTTF}
	default:
		return [4][]byte{cousine.TTF, cousine.Bold, cousine.Italic, cousine.BoldItalic}
	}
}
