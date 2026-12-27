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

package ledger_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	_ "github.com/avsuite-go/picturemagic/command" // The format INFO.
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/all"
	"github.com/avsuite-go/picturemagic/internal/ledger"
)

// TestFile makes sure that the file has the correct order and that each entry is complete.
func TestFile(t *testing.T) {
	entries, err := ledger.Read()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[[2]string]bool{}
	for _, e := range entries {
		if k := [2]string{e.Kind, e.Name}; seen[k] {
			t.Errorf("%s %s is there two times", e.Kind, e.Name)
		} else {
			seen[k] = true
		}
		switch e.State {
		case ledger.Todo, ledger.Done:
		case ledger.Partial, ledger.Excluded:
			if e.Note == "" {
				t.Errorf("%s %s: the state %q needs a note", e.Kind, e.Name, e.State)
			}
		default:
			t.Errorf("%s %s: the state %q is not known", e.Kind, e.Name, e.State)
		}
	}
	file, err := os.ReadFile("ledger.csv")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file, ledger.Write(entries)) {
		t.Error("the order of the lines is not correct; run: go run ./internal/tools/ledger sort")
	}
}

// TestFormats compares the states of the formats with the code.
func TestFormats(t *testing.T) {
	entries, err := ledger.Read()
	if err != nil {
		t.Fatal(err)
	}
	formats := map[string]*format.Format{}
	for _, f := range format.All() {
		formats[f.Name] = f
	}
	for _, e := range entries {
		if e.Kind != ledger.FormatKind {
			continue
		}
		f, ported := formats[e.Name], e.State == ledger.Done || e.State == ledger.Partial
		delete(formats, e.Name)
		if ported != (f != nil) {
			t.Errorf("%s: the state is %q, but the port has the format: %v", e.Name, e.State, f != nil)
			continue
		}
		if e.State == ledger.Done &&
			(strings.Contains(e.Modes, "r") && !f.CanRead() || strings.Contains(e.Modes, "w") && f.Encode == nil) {
			t.Errorf("%s: the state is %q, but the port has not all of %q", e.Name, e.State, e.Modes)
		}
	}
	for name := range formats {
		t.Errorf("%s is not in the file", name)
	}
}
