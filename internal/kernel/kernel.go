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

// Package kernel keeps the versions of a function that uses much time, and selects the best one for the processor.
//
// The first version is plain Go code. It operates on all processors, and all other versions must give the same bits.
package kernel

import "iter"

// Table has the versions of one function. F is the type of the function. Add versions only in init functions.
type Table[F any] struct {
	Best  F // The version to use.
	names []string
	list  []F
}

// New makes a table.
//
// Parameters:
//   - plain: the version in plain Go code.
func New[F any](plain F) *Table[F] {
	return &Table[F]{Best: plain, names: []string{"plain"}, list: []F{plain}}
}

// Add adds a version, which is then the best one.
//
// Parameters:
//   - name: the name for tests and benchmarks.
//   - f: the function.
//   - supported: tells if the processor can use the function. If not, Add does nothing.
func (t *Table[F]) Add(name string, f F, supported bool) {
	if supported {
		t.Best, t.names, t.list = f, append(t.names, name), append(t.list, f)
	}
}

// All returns the names and the functions of all versions that the processor can use. The plain version is the first one.
func (t *Table[F]) All() iter.Seq2[string, F] {
	return func(yield func(string, F) bool) {
		for i, f := range t.list {
			if !yield(t.names[i], f) {
				return
			}
		}
	}
}
