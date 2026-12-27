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
package number

import (
	"math"
	"testing"
)

// TestParse examines numbers and the text after them.
func TestParse(t *testing.T) {
	for _, test := range []struct {
		text  string
		value float64
		n     int
	}{
		{"12", 12, 2}, {" -1.5x", -1.5, 5}, {".5", 0.5, 2}, {"5.", 5, 2}, {"1e2%", 100, 3}, {"1e+", 1, 1}, {"1e", 1, 1},
		{"0x1F ", 31, 4}, {"-0x10", -16, 5}, {"0x", 0, 1}, {"inf", math.Inf(1), 3}, {"-Infinity", math.Inf(-1), 9},
		{"", 0, 0}, {"abc", 0, 0}, {"+", 0, 0}, {".", 0, 0}, {"-.e5", 0, 0}, {"1e999", math.Inf(1), 5}, {"+7", 7, 2},
	} {
		if value, n := Parse(test.text); value != test.value || n != test.n {
			t.Errorf("Parse(%q) = %v, %d and not %v, %d", test.text, value, n, test.value, test.n)
		}
	}
	if value, n := Parse("nano"); !math.IsNaN(value) || n != 3 {
		t.Errorf("Parse(nano) = %v, %d", value, n)
	}
}
