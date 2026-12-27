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

package identifier

import "testing"

// TestFromPath examines the names of variables.
func TestFromPath(t *testing.T) {
	for path, want := range map[string]string{"": "_", "a.xpm": "a", "dir/a b.c.xpm": "a_b_c", "1a2": "_a2", ".xbm": "_xbm", "é": "__"} {
		if got := FromPath(path); got != want {
			t.Errorf("%q: %q, not %q", path, got, want)
		}
	}
}
