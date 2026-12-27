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
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// isTrue tells if a text has the meaning "yes".
func isTrue(text string) bool {
	return slices.ContainsFunc([]string{"true", "on", "yes", "1"}, func(v string) bool { return strings.EqualFold(v, text) })
}

// cutPrefix removes a prefix. It ignores the case of the letters. The second result tells if the prefix was there.
//
// Parameters:
//   - text: the text.
//   - prefix: the prefix.
func cutPrefix(text, prefix string) (string, bool) {
	if len(text) >= len(prefix) && strings.EqualFold(text[:len(prefix)], prefix) {
		return text[len(prefix):], true
	}
	return text, false
}

// ParseInterval reads a number. A percentage is relative to a range.
//
// Parameters:
//   - text: the text.
//   - full: the value of 100 percent.
func ParseInterval(text string, full float64) float64 {
	v, n := number.Parse(text)
	if n > 0 && strings.HasPrefix(text[n:], "%") {
		v *= full / 100
	}
	return v
}

// ParseInteger reads an integer at the start of a text. The result is 0 if there is no number.
func ParseInteger(text string) int {
	v, _ := number.Parse(text)
	switch {
	case !(v > math.MinInt32):
		return 0
	case v > math.MaxInt32:
		return math.MaxInt32
	}
	return int(v)
}

// units has the prefixes for sizes.
var units = []string{"", "K", "M", "G", "T", "P", "E", "Z", "Y", "R", "Q"}

// formatSize returns a size with a prefix for large numbers, such as "1.5MB".
//
// Parameters:
//   - size: the number.
//   - binary: the prefixes are powers of 1024, such as "Ki", and not of 1000.
//   - unit: the text after the number, such as "B".
//   - precision: the number of digits. Smaller numbers have no prefix.
func formatSize(size int64, binary bool, unit string, precision int) string {
	v, step, letter := float64(size), 1000.0, ""
	if binary {
		step, letter = 1024, "i"
	}
	if text := number.Format(v, precision); !strings.Contains(text, "e+") {
		return number.Format(v, 17) + unit
	}
	i := 0
	for ; v >= step && i < len(units)-1; i++ {
		v /= step
	}
	if i > 0 {
		unit = units[i] + letter + unit
	}
	return number.Format(v, precision) + unit
}

// isGlob tells if a name has one of the special characters of a pattern.
func isGlob(text string) bool { return strings.ContainsAny(text, "*?{}[]") }

// match tells if a name agrees with a pattern. The pattern has the characters "*" for any text, "?" for one character, "[a-z]"
// for one character of a set, and "{a,b}" for one of some texts. The character "\" removes the special meaning of the next one.
//
// Parameters:
//   - name: the name.
//   - pattern: the pattern.
//   - fold: ignore the case of the letters.
func match(name, pattern string, fold bool) bool {
	if fold {
		name, pattern = strings.ToLower(name), strings.ToLower(pattern)
	}
	for pattern != "" {
		switch pattern[0] {
		case '*':
			pattern = strings.TrimLeft(pattern, "*")
			for i := 0; i <= len(name); i++ {
				if match(name[i:], pattern, false) {
					return true
				}
			}
			return false
		case '{':
			group, rest, closed := strings.Cut(pattern[1:], "}")
			if !closed {
				return false
			}
			return slices.ContainsFunc(strings.Split(group, ","), func(part string) bool { return match(name, part+rest, false) })
		case '[':
			set, rest, closed := strings.Cut(pattern[1:], "]")
			if !closed || name == "" || !inSet(name[0], set) {
				return false
			}
			name, pattern = name[1:], rest
			continue
		case '\\':
			if len(pattern) > 1 {
				pattern = pattern[1:]
			}
			if name == "" || name[0] != pattern[0] {
				return false
			}
			name, pattern = name[1:], pattern[1:]
			continue
		}
		if name == "" || pattern[0] != '?' && name[0] != pattern[0] {
			return false
		}
		name, pattern = name[1:], pattern[1:]
	}
	return name == ""
}

// inSet tells if a character is in a set such as "a-z0". The character "^" at the start selects all other characters.
func inSet(c byte, set string) bool {
	set, negative := strings.CutPrefix(set, "^")
	found := false
	for i := 0; i < len(set); i++ {
		if i+2 < len(set) && set[i+1] == '-' {
			found = found || set[i] <= c && c <= set[i+2]
			i += 2
		} else {
			found = found || set[i] == c
		}
	}
	return found != negative
}
