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

package names_test

import (
	"testing"

	"github.com/avsuite-go/picturemagic/internal/names"
	"github.com/avsuite-go/picturemagic/raster"
)

// TestFind examines names that are known, and names that are not.
func TestFind(t *testing.T) {
	for _, test := range []struct {
		text  string
		want  raster.Unit
		found bool
	}{
		{"PixelsPerInch", raster.PixelsPerInch, true}, {"pixels-per_centimeter", raster.PixelsPerCentimeter, true},
		{"undefined", raster.UnitUnknown, true}, {"zork", raster.UnitUnknown, false}, {"", raster.UnitUnknown, false}, {"3", raster.UnitUnknown, false},
	} {
		if got, found := names.Find[raster.Unit](test.text); got != test.want || found != test.found {
			t.Errorf("%q: %v %v", test.text, got, found)
		}
	}
}
