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

// Changed: ported to Go from MagickCore/string.c and MagickCore/utility.c in ImageMagick 7.1.2-39.

// Package identifier makes the names of variables for the formats that are C source code.
package identifier

import (
	"path/filepath"
	"strings"
)

// FromPath returns the name of a file without its directory and extension, with "_" for each character that a C name cannot have.
//
// Parameters:
//   - path: the name of the file. It can be empty.
func FromPath(path string) string {
	name := ""
	if path != "" {
		name = filepath.Base(path)
	}
	if end := strings.LastIndexByte(name, '.'); end > 0 {
		name = name[:end]
	}
	return Clean(name)
}

// Clean returns the text with "_" for each byte that a C name cannot have. An empty text gives "_".
func Clean(text string) string {
	if text == "" {
		return "_"
	}
	name := []byte(text)
	for i, c := range name {
		isLetter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !(isDigit && i > 0) {
			name[i] = '_'
		}
	}
	return string(name)
}
