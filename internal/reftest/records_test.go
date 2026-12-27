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

package reftest

import (
	"errors"
	"path/filepath"
	"testing"
)

// TestRecords saves results and reads them again.
func TestRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "magick.zip")
	r := &records{outputs: map[string][]byte{}, isNew: true}
	for _, name := range []string{"good", "bad"} {
		r.try([]byte("input"), []string{name}, func() ([]byte, error) {
			if name == "bad" {
				return nil, errors.New("bad")
			}
			return []byte("output"), nil
		})
	}
	if err := r.save(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv(RecordVariable, "")
	p := Recorded(t, path)
	if output, err := p.Try([]byte("input"), "good"); err != nil || string(output) != "output" {
		t.Errorf("%q %v", output, err)
	}
	if _, err := p.Try([]byte("input"), "bad"); !errors.Is(err, errRecorded) {
		t.Errorf("the error is %v", err)
	}
	if _, err := p.Try([]byte("other"), "good"); err == nil || errors.Is(err, errRecorded) {
		t.Errorf("the error is %v", err)
	}
}
