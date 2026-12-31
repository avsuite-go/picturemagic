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

package postscript

import "iter"

// Dict is a dictionary. It keeps the sequence in which the program added the keys.
type Dict struct {
	index    map[any]int
	entries  []entry
	capacity int // The operator "maxlength" gives this number.
}

// entry is a key with its value.
type entry struct {
	key, value Object
	removed    bool
}

// NewDict makes an empty dictionary.
//
// Parameters:
//   - capacity: the number of keys that the program announced. The dictionary can become larger.
func NewDict(capacity int) *Dict { return &Dict{index: map[any]int{}, capacity: capacity} }

// keyOf changes an object to a key for a map. A string and a name with the same characters are the same key, and also an integer and a
// real number with the same value.
func keyOf(o Object) (key any, err error) {
	switch v := o.Value.(type) {
	case nil:
		return nil, ErrTypeCheck
	case String:
		return Name(v), nil
	case float32:
		if i := int(v); float32(i) == v {
			return i, nil
		}
	case Array:
		if len(v) == 0 {
			return nil, ErrTypeCheck
		}
		return &v[0], nil
	case Operator:
		return "operator " + string(v.Name), nil // The type string is only for operators.
	}
	return o.Value, nil
}

// Len returns the number of keys.
func (d *Dict) Len() int { return len(d.index) }

// Get returns the value of a name.
func (d *Dict) Get(name Name) (value Object, found bool) { return d.get(name) }

// get returns the value of a key from [keyOf].
func (d *Dict) get(key any) (value Object, found bool) {
	i, found := d.index[key]
	if !found {
		return Object{}, false
	}
	return d.entries[i].value, true
}

// Put sets the value of a name. The operator "restore" does not know this change.
func (d *Dict) Put(name Name, value Object) { d.put(name, Literal(name), value) }

// put sets the value of a key.
//
// Parameters:
//   - key: the key from [keyOf].
//   - object: the object for the key.
//   - value: the value.
func (d *Dict) put(key any, object, value Object) {
	if i, found := d.index[key]; found {
		d.entries[i].value = value
		return
	}
	if s, ok := object.Value.(String); ok {
		object = Literal(Name(s))
	}
	d.index[key] = len(d.entries)
	d.entries = append(d.entries, entry{key: object, value: value})
}

// remove removes a key from [keyOf].
func (d *Dict) remove(key any) {
	i, found := d.index[key]
	if !found {
		return
	}
	delete(d.index, key)
	d.entries[i] = entry{removed: true}
	if len(d.entries) > 2*len(d.index)+16 { // Too much of the list is empty.
		kept := make([]entry, 0, len(d.index))
		for _, e := range d.entries {
			if !e.removed {
				k, _ := keyOf(e.key) // The key was correct before.
				d.index[k] = len(kept)
				kept = append(kept, e)
			}
		}
		d.entries = kept
	}
}

// All returns the keys and the values. The caller can change the dictionary during the loop, and then the loop has the old entries.
func (d *Dict) All() iter.Seq2[Object, Object] {
	entries := append([]entry(nil), d.entries...)
	return func(yield func(Object, Object) bool) {
		for _, e := range entries {
			if !e.removed && !yield(e.key, e.value) {
				return
			}
		}
	}
}

// IntegerAt returns the integer for a key that is also an integer.
//
// Parameters:
//   - key: the key.
//   - usual: the result if there is no such integer.
func (d *Dict) IntegerAt(key, usual int) int {
	if o, found := d.get(key); found {
		if v, ok := o.Value.(int); ok {
			return v
		}
	}
	return usual
}
