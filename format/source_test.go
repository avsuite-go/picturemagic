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

package format

import "testing"

// TestSeek examines the positions in a file.
func TestSeek(t *testing.T) {
	s := Source{data: []byte{1, 2, 3}}
	if s.Next(1); s.Position() != 1 || !s.Seek(3) || s.Left() != 0 || s.Short() {
		t.Errorf("the position is %d", s.Position())
	}
	if !s.Seek(0) || s.Next(1)[0] != 1 {
		t.Error("the first byte is not correct")
	}
	for _, position := range []int{-1, 4} {
		if s.Seek(position) || s.Position() != 3 || !s.Short() {
			t.Errorf("%d: the position is %d", position, s.Position())
		}
	}
}
