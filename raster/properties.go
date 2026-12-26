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

import "strings"

// Properties has the text information of an image, such as "comment". The names ignore the case of the letters, and the list
// keeps the order in which a reader adds them.
type Properties struct{ entries []property }

// property is one entry of [Properties].
type property struct{ name, value string }

// find returns the position of a property, or a negative number.
func (p *Properties) find(name string) int {
	for i := range p.entries {
		if strings.EqualFold(p.entries[i].name, name) {
			return i
		}
	}
	return -1
}

// Get returns a property. The second result tells if the property is there.
func (p *Properties) Get(name string) (string, bool) {
	if i := p.find(name); i >= 0 {
		return p.entries[i].value, true
	}
	return "", false
}

// Set adds or replaces a property.
//
// Parameters:
//   - name: the name of the property.
//   - value: the new text.
func (p *Properties) Set(name, value string) {
	if i := p.find(name); i >= 0 {
		p.entries[i].value = value
		return
	}
	p.entries = append(p.entries, property{name, value})
}

// All calls a function for each property, until the function returns false. Thus "for name, value := range p.All" is possible.
func (p *Properties) All(yield func(name, value string) bool) {
	for _, e := range p.entries {
		if !yield(e.name, e.value) {
			return
		}
	}
}
