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

// Changed: ported to Go from coders/xpm.c in ImageMagick 7.1.2-39.

// Package pixeltext makes the characters for the colors in the formats that write each pixel as text, such as XPM.
package pixeltext

// letters has the characters for the pixels.
const letters = " .XoO+@#$%&*=-;:>,<1234567890qwertyuipasdfghjk" + "lzxcvbnmMNBVCZASDFGHJKLPIUYTREWQ!~^/()_`'][{}|"

// Symbols has the characters of each color.
type Symbols struct {
	Size int // The number of characters of a color.
	text []byte
}

// New makes the characters for the colors of a picture.
//
// Parameters:
//   - count: the number of colors.
func New(count int) *Symbols {
	s := &Symbols{Size: 1}
	for limit := len(letters); count > limit; limit *= len(letters) {
		s.Size++
	}
	s.text = make([]byte, 0, s.Size*count)
	for i := range count { // The first character changes first.
		for range s.Size {
			s.text, i = append(s.text, letters[i%len(letters)]), i/len(letters)
		}
	}
	return s
}

// Of returns the characters of a color.
//
// Parameters:
//   - number: the number of the color.
func (s *Symbols) Of(number int) []byte { return s.text[number*s.Size:][:s.Size] }

// Append adds the characters of a row.
//
// Parameters:
//   - out: the text before the row.
//   - numbers: the number of the color for each pixel.
func (s *Symbols) Append(out, numbers []byte) []byte {
	for _, number := range numbers {
		out = append(out, s.Of(int(number))...)
	}
	return out
}
