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

package pixeltext

import "testing"

// TestSymbols examines the characters of some colors.
func TestSymbols(t *testing.T) {
	if s := New(92); s.Size != 1 || string(s.Append(nil, []byte{0, 2, 91})) != " X|" {
		t.Errorf("one character: %d, %q", s.Size, s.text)
	}
	if s := New(93); s.Size != 2 || string(s.Append([]byte("a"), []byte{1, 92, 0})) != "a.  .  " {
		t.Errorf("two characters: %d, %q", s.Size, s.Append(nil, []byte{1, 92, 0}))
	}
}
