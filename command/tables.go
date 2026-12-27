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

package command

import (
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The files have the options and the names of ImageMagick. The tool internal/tools/options makes them.
var (
	//go:embed options.csv
	optionTable string
	//go:embed names.csv
	nameTable string
)

// Flags tells how the program uses an option.
type Flags uint16

// These are the values of [Flags]. An option can be a setting and an operator at the same time, such as "-depth".
const (
	Setting       Flags = 1 << iota // Changes a setting for the subsequent options.
	Global                          // Operates without an image, such as "-clone".
	Each                            // Changes each image.
	List                            // Changes the list of all images.
	Special                         // Only the start of a program or a script can use the option.
	AlwaysEscapes                   // The program replaces the percent escapes in the arguments, also in a script.
	NoEscapes                       // The program does not replace the percent escapes.
	Other                           // Only other programs of ImageMagick use the option.
	Removed                         // The option is not permitted.
	Hidden                          // The lists do not show the option.
	Fire                            // A tool that collects options does all of them when it finds this option.
)

// flagNames has the flags for the names in the table.
var flagNames = map[string]Flags{"ImageInfo": Setting, "DrawInfo": Setting, "QuantizeInfo": Setting, "Global": Setting,
	"NoImageOperator": Global, "SimpleOperator": Each, "ListOperator": List, "Special": Special, "Genesis": Special,
	"AlwaysInterpretArgs": AlwaysEscapes, "NeverInterpretArgs": NoEscapes, "NonMagick": Other, "Deprecate": Removed, "hidden": Hidden,
	"Fire": Fire}

// Option describes one option, with its sign.
type Option struct {
	Name  string // The name with the sign, such as "-resize" or "+repage".
	Args  int    // The number of arguments.
	Flags Flags
}

// options has all options of ImageMagick, in the order of its table.
var options = sync.OnceValue(func() []Option {
	var list []Option
	for line := range strings.Lines(optionTable) {
		f := strings.Split(strings.TrimSpace(line), ",")
		o := Option{Name: f[0]}
		o.Args, _ = strconv.Atoi(f[1])
		for name := range strings.SplitSeq(f[2]+"|"+f[3], "|") {
			o.Flags |= flagNames[name]
		}
		list = append(list, o)
	}
	return list
})

// optionIndex has the options by their names in small letters.
var optionIndex = sync.OnceValue(func() map[string]*Option {
	index := map[string]*Option{}
	for i, o := range options() {
		index[strings.ToLower(o.Name)] = &options()[i]
	}
	return index
})

// FindOption returns the option with a name, or nil. The function ignores the case of the letters.
//
// Parameters:
//   - name: the name with the sign, such as "-resize".
func FindOption(name string) *Option { return optionIndex()[strings.ToLower(name)] }

// value is one name in a list. Names with the same constant have the same meaning.
type value struct {
	name, constant string
	hidden         bool
}

// nameLists has the lists of names, such as the gravities. The keys are in small letters.
var nameLists = sync.OnceValue(func() map[string][]value {
	lists := map[string][]value{}
	for line := range strings.Lines(nameTable) {
		f := strings.Split(strings.TrimSpace(line), ",")
		lists[f[0]] = append(lists[f[0]], value{f[1], f[2], f[3] != ""})
	}
	return lists
})

// Names returns the names of a list, such as "gravity" or "compose". The result is nil if there is no such list. It does not
// have the names that ImageMagick keeps only for old commands.
func Names(list string) []string {
	var names []string
	for _, v := range nameLists()[strings.ToLower(list)] {
		if !v.hidden {
			names = append(names, v.name)
		}
	}
	return names
}

// MatchName finds a name in a list. It ignores the case of the letters, and the characters "-" and "_". The result is the first
// name with the same meaning, thus "centre-left" is not known, but "north_west" gives "NorthWest".
//
// Parameters:
//   - list: the name of the list, such as "gravity".
//   - text: the text of the user.
func MatchName(list, text string) (string, bool) {
	values := nameLists()[strings.ToLower(list)]
	words := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(",| \t\n", r) })
	if len(words) == 0 {
		return "", false
	}
	text = words[0]
	short := text
	if len(text) > 1 {
		short = text[:1] + strings.NewReplacer("-", "", "_", "").Replace(text[1:])
	}
	for _, t := range []string{text, short} {
		i := slices.IndexFunc(values, func(v value) bool { return strings.EqualFold(v.name, t) })
		if i >= 0 {
			first := slices.IndexFunc(values, func(v value) bool { return v.constant == values[i].constant })
			return values[first].name, true
		}
	}
	return "", false
}
