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

package main

import (
	"slices"
	"testing"
)

// TestAffected examines the selection for each type of changed file.
func TestAffected(t *testing.T) {
	packages := []listed{
		{ImportPath: "raster", Dir: "/r/raster"},
		{ImportPath: "format", Dir: "/r/format", Imports: []string{"raster"}},
		{ImportPath: "pnm", Dir: "/r/format/pnm", Imports: []string{"format"}, XTestImports: []string{"reftest"}},
		{ImportPath: "reftest", Dir: "/r/reftest"},
		{ImportPath: "cmd", Dir: "/r/cmd", Imports: []string{"pnm"}},
		{ImportPath: "media/heic", Dir: "/r/media/heic", Imports: []string{"format"}},
		{ImportPath: "media/cmd", Dir: "/r/media/cmd", Imports: []string{"media/heic", "raster"}},
	}
	for file, want := range map[string][]string{
		"README.md":                      nil,
		"format/DETAILS.md":              nil,
		"LICENSE":                        nil,
		"go.mod":                         {"cmd", "format", "media/cmd", "media/heic", "pnm", "raster", "reftest"},
		".github/workflows/x.yml":        {"cmd", "format", "media/cmd", "media/heic", "pnm", "raster", "reftest"},
		"raster/image.go":                {"cmd", "format", "media/cmd", "media/heic", "pnm", "raster"},
		"format/pnm/testdata/a/file.ppm": {"cmd", "pnm"},
		"reftest/reftest.go":             {"pnm", "reftest"},
		"media/go.mod":                   {"media/cmd", "media/heic"},
		"media/heic/decode.go":           {"media/cmd", "media/heic"},
		"removed/file.go":                nil,
	} {
		if got := affected(packages, "/r", []string{file}); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", file, got, want)
		}
	}
}
