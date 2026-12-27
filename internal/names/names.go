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

// Package names finds the constants of the library by name.
package names

import "strings"

// Constant is a list of constants that starts at 0, where each constant knows its name. The name "Undefined" is for the first
// constant. If a number is not in the list, its name is the number.
type Constant interface {
	~uint8
	String() string
}

// Find returns the constant with a name. The second result tells if the name is known. The function ignores the case of the letters
// and the characters "-" and "_", as ImageMagick does.
func Find[T Constant](text string) (T, bool) {
	text = strings.NewReplacer("-", "", "_", "").Replace(text)
	for i := T(0); ; i++ {
		switch name := i.String(); {
		case name[0] <= '9': // This is the end of the list.
			return 0, false
		case strings.EqualFold(name, text):
			return i, true
		}
	}
}
