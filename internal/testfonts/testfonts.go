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

// Package testfonts has small fonts for the tests.
package testfonts

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// These are the names of the fonts in [Files].
const (
	TrueType = "truetype.ttf"
	OpenType = "opentype.otf"
	Type1    = "type1.pfb"
)

// files has the fonts, and the file type.xml with their names.
//
//go:embed files
var files embed.FS

// Files has the fonts and the file type.xml.
var Files, _ = fs.Sub(files, "files")

// Directory writes the files to a new temporary directory, and returns its name.
func Directory(t testing.TB) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.CopyFS(directory, Files); err != nil {
		t.Fatal(err)
	}
	return directory
}

// Path writes the files to a new temporary directory, and returns the name of one of them.
//
// Parameters:
//   - name: the name of the file, such as [TrueType].
func Path(t testing.TB, name string) string {
	t.Helper()
	return filepath.Join(Directory(t), name)
}
