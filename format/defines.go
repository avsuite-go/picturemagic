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

// Changed: ported to Go from MagickCore/option.c and MagickCore/string.c in ImageMagick 7.1.2-39.

package format

import (
	"strings"

	"github.com/avsuite-go/picturemagic/internal/glob"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Enabled tells if a special setting has a value that means yes.
//
// Parameters:
//   - defines: the settings.
//   - name: the name of the setting.
func Enabled(defines *raster.Properties, name string) bool {
	value, _ := defines.Get(name)
	switch strings.ToLower(value) {
	case "true", "on", "yes", "1":
		return true
	}
	return false
}

// Disabled tells if a special setting has a value that means no.
//
// Parameters:
//   - defines: the settings.
//   - name: the name of the setting.
func Disabled(defines *raster.Properties, name string) bool {
	value, _ := defines.Get(name)
	switch strings.ToLower(value) {
	case "false", "off", "no", "0":
		return true
	}
	return false
}

// Integer returns the integer in a special setting. The second result tells if the setting is there.
//
// Parameters:
//   - defines: the settings.
//   - name: the name of the setting.
func Integer(defines *raster.Properties, name string) (int, bool) {
	value, found := defines.Get(name)
	return number.ParseInteger(value), found
}

// IsMember tells if a name is in a list with commas or spaces. The names in the list can have the wildcards "*" and "?". The
// character "!" before a name excludes it. The function ignores the case of the letters.
//
// Parameters:
//   - name: the name.
//   - list: the list.
func IsMember(name, list string) bool {
	for _, pattern := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		if pattern[0] == '!' && strings.EqualFold(pattern[1:], name) {
			return false
		}
		if glob.Fold(name, pattern) {
			return true
		}
	}
	return false
}
