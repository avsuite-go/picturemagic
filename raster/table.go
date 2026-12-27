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

package raster

import (
	"slices"
	"strings"
)

// Table is a list of values with names. The names ignore the case of the letters. The order is the order in which a program adds
// the values. The value zero is an empty table.
type Table[V any] struct{ entries []entry[V] }

// entry is one value of a [Table].
type entry[V any] struct {
	name  string
	value V
}

// Properties has the text information of an image, such as "comment".
type Properties = Table[string]

// Profiles has the binary information of an image, such as "icc" for a color profile, "exif" or "xmp".
type Profiles = Table[[]byte]

// find returns the position of a value, or a negative number.
func (t *Table[V]) find(name string) int {
	return slices.IndexFunc(t.entries, func(e entry[V]) bool { return strings.EqualFold(e.name, name) })
}

// Len returns the number of values.
func (t *Table[V]) Len() int { return len(t.entries) }

// Get returns a value. The second result tells if the value is there.
func (t *Table[V]) Get(name string) (value V, found bool) {
	if i := t.find(name); i >= 0 {
		return t.entries[i].value, true
	}
	return value, false
}

// Set adds or replaces a value.
//
// Parameters:
//   - name: the name of the value.
//   - value: the new value.
func (t *Table[V]) Set(name string, value V) {
	if i := t.find(name); i >= 0 {
		t.entries[i].value = value
		return
	}
	t.entries = append(t.entries, entry[V]{name, value})
}

// Delete removes a value, if it is there.
func (t *Table[V]) Delete(name string) {
	if i := t.find(name); i >= 0 {
		t.entries = slices.Delete(t.entries, i, i+1)
	}
}

// Clone returns a separate table with the same values.
func (t *Table[V]) Clone() Table[V] { return Table[V]{slices.Clone(t.entries)} }

// All calls a function for each value, until the function returns false. Thus "for name, value := range t.All" is possible.
func (t *Table[V]) All(yield func(name string, value V) bool) {
	for _, e := range t.entries {
		if !yield(e.name, e.value) {
			return
		}
	}
}
