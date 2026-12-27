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
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sync"
	"testing"
)

// RecordVariable is the name of the environment variable with the path to a C program that has all libraries. If it is set, the
// tests that use [Recorded] run this program and add its results to their files. To remove old results, delete the files first.
const RecordVariable = "MAGICK_RECORD"

// failed is the end of the name of a result that is an error.
const failed = ".error"

// errRecorded is the error for a recorded run in which the C program failed.
var errRecorded = errors.New("the C program failed")

// records has the results of earlier runs of the C program.
type records struct {
	sync.Mutex
	outputs map[string][]byte // The output for each run. The names come from the function nameOfRun.
	isNew   bool              // The program operates, and its results go to the file.
}

// nameOfRun returns the name of the result for the input and the arguments.
func nameOfRun(input []byte, args []string) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%q %d ", args, len(input))
	hash.Write(input)
	return hex.EncodeToString(hash.Sum(nil)[:12])
}

// Recorded returns a program for a format that the usual C program does not have, because it needs one more library. The results come
// from a file, thus the tests do not need the C program.
//
// Parameters:
//   - path: the ZIP file with the results.
func Recorded(t testing.TB, path string) Program {
	t.Helper()
	r := &records{outputs: map[string][]byte{}}
	if data, err := os.ReadFile(path); err == nil {
		if err := r.load(data); err != nil {
			t.Fatal(err)
		}
	}
	p := Program{path: os.Getenv(RecordVariable)}
	if p.path != "" {
		p.requireVersion(t)
		r.isNew = true
		t.Cleanup(func() {
			if err := r.save(path); err != nil {
				t.Error(err)
			}
		})
	}
	p.records = r
	return p
}

// load reads the results from the bytes of a ZIP file.
func (r *records) load(data []byte) error {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			return err
		}
		output, err := io.ReadAll(file)
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
		r.outputs[entry.Name] = output
	}
	return nil
}

// save writes all results to a ZIP file.
//
// Parameters:
//   - path: the name of the file.
func (r *records) save(path string) error {
	r.Lock()
	defer r.Unlock()
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(r.outputs)) {
		w, err := archive.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write(r.outputs[name]); err != nil {
			return err
		}
	}
	return errors.Join(archive.Close(), os.WriteFile(path, b.Bytes(), 0o644))
}

// try returns the recorded result, or runs the program and records its result.
//
// Parameters:
//   - input: the standard input.
//   - args: the arguments.
//   - run: runs the program.
func (r *records) try(input []byte, args []string, run func() ([]byte, error)) ([]byte, error) {
	name := nameOfRun(input, args)
	if r.isNew {
		output, err := run()
		if err != nil {
			name, output = name+failed, nil
		}
		r.Lock()
		defer r.Unlock()
		r.outputs[name] = output
		return output, err
	}
	if output, found := r.outputs[name]; found {
		return output, nil
	}
	if _, found := r.outputs[name+failed]; found {
		return nil, errRecorded
	}
	return nil, fmt.Errorf("there is no recorded result. Set %s and run the tests again", RecordVariable)
}
