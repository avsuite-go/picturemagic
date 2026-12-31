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
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	_ "github.com/avsuite-go/picturemagic/command/msl"
	_ "github.com/avsuite-go/picturemagic/command/operators" // The formats whose work the command line does, such as INFO.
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
		if (e.State == ledger.Partial || e.State == ledger.Excluded) && e.Note == "" {
			t.Errorf("%s %s: the state %q needs a note", e.Kind, e.Name, e.State)
		}
	}
	file, err := os.ReadFile("parts.csv")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file, ledger.Write(entries)) {
		t.Error("the order of the lines in parts.csv is not correct")
	}
}

// TestStates reads files with the same part in two files, and files with errors.
func TestStates(t *testing.T) {
	const columns = "kind,name,state,tolerance,note\n"
	files := func(states ...string) fstest.MapFS {
		result := fstest.MapFS{"parts.csv": {Data: []byte("kind,name,modes\nformat,A,rw\nformat,B,r\n")}}
		for i, text := range states {
			result[fmt.Sprintf("states/%d.csv", i)] = &fstest.MapFile{Data: []byte(columns + text)}
		}
		return result
	}
	entries, err := ledger.ReadFrom(files("format,A,done,,x\n", "format,A,partial,,y\n"))
	want := []ledger.Entry{{Kind: "format", Name: "A", Modes: "rw", State: ledger.Done, Note: "x"}, {Kind: "format", Name: "B", Modes: "r", State: ledger.Todo}}
	if err != nil || !slices.Equal(entries, want) {
		t.Errorf("%v, %v", entries, err)
	}
	for _, text := range []string{"format,C,done,,\n", "format,A,zz,,\n", "format,A\n"} {
		if _, err := ledger.ReadFrom(files(text)); err == nil {
			t.Errorf("%q gives no error", text)
		}
	}
	if _, err := ledger.ReadFrom(fstest.MapFS{"parts.csv": {Data: []byte("kind\n")}}); err == nil {
		t.Error("an incorrect first line gives no error")
	}
	if got := ledger.Merge(want, nil); len(got) != 1 || got[0].Name != "A" {
		t.Errorf("Merge gives %v", got)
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
		f, ported := formats[e.Name], !e.InMedia() && (e.State == ledger.Done || e.State == ledger.Partial)
		delete(formats, e.Name)
		if e.InMedia() && f != nil && f.CanWrite() && !f.CanRead() {
			continue // The module media adds only the reader. Its own test examines this.
		}
		if ported != (f != nil) {
			t.Errorf("%s: the state is %q, but the port has the format: %v", e.Name, e.State, f != nil)
			continue
		}
		if ported && e.State == ledger.Done &&
			(strings.Contains(e.Modes, "r") && !f.CanRead() || strings.Contains(e.Modes, "w") && !f.CanWrite()) {
			t.Errorf("%s: the state is %q, but the port has not all of %q", e.Name, e.State, e.Modes)
		}
	}
	for name := range formats {
		t.Errorf("%s is not in the file", name)
	}
}
