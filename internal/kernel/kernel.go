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

// Level tells how a version uses the processor. A higher level is faster.
type Level uint8

// These are the levels.
const (
	Plain    Level = iota // Go code.
	Vector                // Go code with the vector package.
	Assembly              // Assembly.
	levels
)

// String returns the name of the level for tests and benchmarks.
func (l Level) String() string { return [levels]string{"plain", "vector", "assembly"}[l] }

// Table has the versions of one function. F is the type of the function. Add versions only in init functions.
type Table[F any] struct {
	Best F // The version to use.

	best     Level
	versions [levels]*F // A level without a version is nil.
}

// New makes a table.
//
// Parameters:
//   - plain: the version in plain Go code.
func New[F any](plain F) *Table[F] {
	return &Table[F]{Best: plain, versions: [levels]*F{Plain: &plain}}
}

// Add adds a version. The version with the highest level is the best one. The sequence of the calls has no effect, because Go calls
// the init functions in the sequence of the file names.
//
// Parameters:
//   - level: the level of the version.
//   - f: the function.
//   - supported: tells if the processor can use the function. If not, Add does nothing.
func (t *Table[F]) Add(level Level, f F, supported bool) {
	if !supported {
		return
	}
	t.versions[level] = &f
	if level >= t.best {
		t.Best, t.best = f, level
	}
}

// All returns all versions that the processor can use. The plain version is the first one.
func (t *Table[F]) All() iter.Seq2[Level, F] {
	return func(yield func(Level, F) bool) {
		for level, f := range t.versions {
			if f != nil && !yield(Level(level), *f) {
				return
			}
		}
	}
}
