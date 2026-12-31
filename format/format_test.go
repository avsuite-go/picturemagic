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

import (
	"bytes"
	"testing"
)

// TestDetect examines the priority of the start of a file and of its name.
func TestDetect(t *testing.T) {
	old := formats
	defer func() { formats = old }()
	formats = map[string]*Format{}
	begins := func(text string) func([]byte) bool {
		return func(start []byte) bool { return bytes.HasPrefix(start, []byte(text)) }
	}
	Register(&Format{Name: "BASE", Detect: begins("base")}, &Format{Name: "VARIANT", Module: "BASE", ByName: true},
		&Format{Name: "OTHER"}, &Format{Name: "CAMERA", Explicit: true})
	for _, c := range []struct{ data, name, want string }{
		{"base", "", "BASE"}, {"base", "variant", "VARIANT"}, {"base", "other", "BASE"}, {"base", "camera", "CAMERA"},
		{"data", "other", "OTHER"}, {"data", "camera", "CAMERA"},
	} {
		if f, err := Detect([]byte(c.data), c.name); err != nil || f.Name != c.want {
			t.Errorf("%s as %q: %v, %v, want %s", c.data, c.name, f, err, c.want)
		}
	}
	if _, err := Detect([]byte("data"), "none"); err == nil {
		t.Error("a file without a known format gives no error")
	}
}
