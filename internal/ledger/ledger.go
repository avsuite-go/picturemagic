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

// Package ledger has the list of the parts of ImageMagick, and tells which parts the port has.
//
// The file ledger.csv has one line for each format, command-line option, operation and method. Change the state of a line in the
// same pull request as the code. The tests compare the formats in the file with the code.
package ledger

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/csv"
	"fmt"
	"slices"
	"strings"
)

//go:embed ledger.csv
var file []byte

// State tells how much of a part the port has.
type State string

// These are the states.
const (
	Todo     State = "todo"
	Partial  State = "partial"  // The note tells what is missing.
	Done     State = "done"     // The tests compare the part with the C program.
	Excluded State = "excluded" // The port will not have this part. The note gives the reason.
)

// FormatKind is the kind of a file format. The other kinds have the names of the lists of ImageMagick, such as "compose".
const FormatKind = "format"

// Entry is one line of the file.
type Entry struct {
	Kind      string
	Name      string
	State     State
	Modes     string // For a format: "r" if ImageMagick can read it, "w" if it can write it, or "rw".
	Tolerance string // The permitted difference of a sample from the C program. An empty text permits no difference.
	Note      string
}

// columns has the names in the first line of the file.
var columns = []string{"kind", "name", "state", "modes", "tolerance", "note"}

// Read returns the entries of the file.
func Read() ([]Entry, error) {
	records, err := csv.NewReader(bytes.NewReader(file)).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 || !slices.Equal(records[0], columns) {
		return nil, fmt.Errorf("the first line must be %q", strings.Join(columns, ","))
	}
	entries := make([]Entry, 0, len(records)-1)
	for _, r := range records[1:] {
		entries = append(entries, Entry{r[0], r[1], State(r[2]), r[3], r[4], r[5]})
	}
	return entries, nil
}

// Write returns the contents of the file for a list of entries. The function sorts the list.
func Write(entries []Entry) []byte {
	slices.SortFunc(entries, func(a, b Entry) int {
		// The formats come first.
		return cmp.Or(-cmp.Compare(btoi(a.Kind == FormatKind), btoi(b.Kind == FormatKind)),
			strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name))
	})
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write(columns)
	for _, e := range entries {
		w.Write([]string{e.Kind, e.Name, string(e.State), e.Modes, e.Tolerance, e.Note})
	}
	w.Flush()
	return b.Bytes()
}

// btoi returns 1 for true and 0 for false.
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Merge returns the current list of parts with the states and notes of an older list.
//
// Parameters:
//   - old: the entries with the states. An entry that is not in current is not in the result, unless the port has it.
//   - current: the entries of the C program. Their states have no effect.
func Merge(old, current []Entry) []Entry {
	type key struct{ kind, name string }
	states := map[key]Entry{}
	for _, e := range old {
		states[key{e.Kind, e.Name}] = e
	}
	var result []Entry
	for _, e := range current {
		k := key{e.Kind, e.Name}
		e.State = Todo
		if o, found := states[k]; found {
			e.State, e.Tolerance, e.Note = o.State, o.Tolerance, o.Note
			delete(states, k)
		}
		result = append(result, e)
	}
	for _, e := range states {
		if e.State == Partial || e.State == Done {
			result = append(result, e)
		}
	}
	return result
}
