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

import (
	"slices"
	"testing"
)

// TestTable makes sure that a table selects the highest level that the processor supports, in all sequences of the calls.
func TestTable(t *testing.T) {
	add := func(table *Table[func() Level], level Level, supported bool) {
		table.Add(level, func() Level { return level }, supported)
	}
	for _, test := range []struct {
		add       []Level
		supported bool
		want      []Level
	}{
		{nil, true, []Level{Plain}},
		{[]Level{Vector, Assembly}, true, []Level{Plain, Vector, Assembly}},
		{[]Level{Assembly, Vector}, true, []Level{Plain, Vector, Assembly}},
		{[]Level{Assembly, Vector}, false, []Level{Plain}},
	} {
		table := New(func() Level { return Plain })
		for _, level := range test.add {
			add(table, level, test.supported)
		}
		var got []Level
		for level, f := range table.All() {
			if f() != level {
				t.Errorf("the version %v has the level %v", f(), level)
			}
			got = append(got, level)
		}
		if !slices.Equal(got, test.want) || table.Best() != got[len(got)-1] {
			t.Errorf("%v: got %v, the best is %v, want %v", test.add, got, table.Best(), test.want)
		}
	}
}
