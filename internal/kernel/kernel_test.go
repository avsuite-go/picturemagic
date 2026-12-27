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

package kernel

import "testing"

// TestTable makes sure that a table selects the last version that the processor supports.
func TestTable(t *testing.T) {
	table := New(func() int { return 0 })
	table.Add("good", func() int { return 1 }, true)
	table.Add("missing", func() int { return 2 }, false)
	if got := table.Best(); got != 1 {
		t.Errorf("the best version is %d, want 1", got)
	}
	var names []string
	for name, f := range table.All() {
		if f() != len(names) {
			t.Errorf("%s is at the wrong position", name)
		}
		names = append(names, name)
	}
	if len(names) != 2 || names[0] != "plain" || names[1] != "good" {
		t.Errorf("the versions are %q", names)
	}
}
