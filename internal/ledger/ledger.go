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
// The file parts.csv has one line for each format, command-line option, operation and method of the C program. The files in the
// directory states have the states of the parts that are not [Todo]. Each area of the port has its own file, thus pull requests for
// different areas do not change the same file. The tests compare the states with the code.
package ledger

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/csv"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

//go:embed parts.csv states/*.csv
var files embed.FS

// State tells how much of a part the port has.
type State string

// These are the states.
const (
	Todo     State = "todo"     // The usual state of a part that is not in a file of the directory states.
	Partial  State = "partial"  // The note tells what is missing.
	Done     State = "done"     // The tests compare the part with the C program.
	Excluded State = "excluded" // The port will not have this part. The note gives the reason.
)

// ranks has the states in the order of their priority, if two files have the same part.
var ranks = []State{Todo, Excluded, Partial, Done}

// FormatKind is the kind of a file format. The other kinds have the names of the lists of ImageMagick, such as "compose".
const FormatKind = "format"

// Entry is one part of ImageMagick with its state.
type Entry struct {
	Kind      string
	Name      string
	Modes     string // For a format: "r" if ImageMagick can read it, "w" if it can write it, or "rw".
	State     State
	Tolerance string // The permitted difference of a sample from the C program. An empty text permits no difference.
	Note      string
}

// These are the first lines of the files.
var (
	partColumns  = []string{"kind", "name", "modes"}
	stateColumns = []string{"kind", "name", "state", "tolerance", "note"}
)

// key identifies a part.
type key struct{ kind, name string }

// InMedia tells if the optional module "media" has the part. The main module does not have it, or it has only the writer.
func (e Entry) InMedia() bool { return strings.Contains(e.Note, "module media") }

// Read returns all parts with their states.
func Read() ([]Entry, error) { return ReadFrom(files) }

// ReadFrom does the same as [Read] for the files in a directory.
//
// Parameters:
//   - directory: the directory with the file parts.csv and the directory states.
func ReadFrom(directory fs.FS) ([]Entry, error) {
	records, err := table(directory, "parts.csv", partColumns)
	if err != nil {
		return nil, err
	}
	entries, positions := make([]Entry, len(records)), map[key]int{}
	for i, r := range records {
		entries[i] = Entry{Kind: r[0], Name: r[1], Modes: r[2], State: Todo}
		positions[key{r[0], r[1]}] = i
	}
	names, err := fs.Glob(directory, "states/*.csv")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		records, err := table(directory, name, stateColumns)
		if err != nil {
			return nil, err
		}
		for _, r := range records {
			i, found := positions[key{r[0], r[1]}]
			if !found {
				return nil, fmt.Errorf("%s: parts.csv does not have %s %s", name, r[0], r[1])
			}
			state := State(r[2])
			if !slices.Contains(ranks, state) {
				return nil, fmt.Errorf("%s: %s %s: the state %q is not known", name, r[0], r[1], state)
			}
			if e := &entries[i]; slices.Index(ranks, state) >= slices.Index(ranks, e.State) {
				e.State, e.Tolerance, e.Note = state, r[3], r[4]
			}
		}
	}
	return entries, nil
}

// table returns the lines of a CSV file without the first line.
//
// Parameters:
//   - directory, name: the file.
//   - columns: the correct first line.
func table(directory fs.FS, name string, columns []string) ([][]string, error) {
	data, err := fs.ReadFile(directory, name)
	if err != nil {
		return nil, err
	}
	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(records) == 0 || !slices.Equal(records[0], columns) {
		return nil, fmt.Errorf("%s: the first line must be %s", name, strings.Join(columns, ","))
	}
	return records[1:], nil
}

// Write returns the contents of the file parts.csv for a list of entries. The function sorts the list.
func Write(entries []Entry) []byte {
	slices.SortFunc(entries, func(a, b Entry) int {
		// The formats come first.
		return cmp.Or(-cmp.Compare(btoi(a.Kind == FormatKind), btoi(b.Kind == FormatKind)),
			strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name))
	})
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write(partColumns)
	for _, e := range entries {
		w.Write([]string{e.Kind, e.Name, e.Modes})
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

// Merge adds the parts to a new list that have a state, but that a new version of ImageMagick does not have. Without them, [Read] gives
// an error.
//
// Parameters:
//   - old: the entries with the states.
//   - current: the entries of the C program.
func Merge(old, current []Entry) []Entry {
	there := map[key]bool{}
	for _, e := range current {
		there[key{e.Kind, e.Name}] = true
	}
	result := slices.Clone(current)
	for _, e := range old {
		if e.State != Todo && !there[key{e.Kind, e.Name}] {
			result = append(result, e)
		}
	}
	return result
}
