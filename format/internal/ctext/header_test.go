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

package ctext

import (
	"math"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
)

// TestHeader examines the names and values of a header.
func TestHeader(t *testing.T) {
	h := NewHeader(format.NewSource([]byte("A_1 = 12 size b")))
	digits := func(c byte) bool { return c >= '0' && c <= '9' }
	if name, assigned := h.Name(); name != "A_1" || !assigned {
		t.Errorf("the first name is %q, %v", name, assigned)
	}
	if value := h.Text(MaxText, digits); value != "12" || !h.IsSpace() {
		t.Errorf("the value is %q before the character %d", value, h.C)
	}
	h.Next()
	if name, assigned := h.Name(); name != "size" || assigned || h.C != 'b' {
		t.Errorf("the second name is %q, %v, before the character %d", name, assigned, h.C)
	}
	if h.Next(); h.C != End || h.IsSpace() || h.IsLetter() || h.IsVisible() {
		t.Errorf("the last character is %d", h.C)
	}
}

// TestInteger examines the texts of integers.
func TestInteger(t *testing.T) {
	for text, want := range map[string]int64{
		"": 0, " +12.5": 12, "-7 a": -7, "x": 0, "99999999999999999999": math.MaxInt64, "9223372036854775807": math.MaxInt64, "- 1": 0,
	} {
		if got := Integer(text); got != want {
			t.Errorf("%q gives %d, not %d", text, got, want)
		}
	}
}
