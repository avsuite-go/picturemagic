// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// Changed: ported to Go from MagickCore/token.c in ImageMagick 7.1.2-39.

// Package glob compares names with patterns.
package glob

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// result tells how a comparison ended.
type result uint8

const (
	failed  result = iota // The text does not agree. A longer text for the last "*" can still agree.
	matched               // The text agrees.
	aborted               // The text does not agree, and no "*" can change this. It prevents a very long search.
)

// maxDepth is the maximum number of the characters "*" and "{" that the function does one in the other.
const maxDepth = 1000

// Match tells if a name agrees with a pattern. The pattern has the characters "*" for any text, "?" for one character, "[a-z]" for
// one character of a set, and "{a,b}" for one of some texts. The character "\" removes the special meaning of the next one.
//
// Parameters:
//   - name: the name.
//   - pattern: the pattern.
func Match(name, pattern string) bool { return compare(name, pattern, 0) == matched }

// Fold is the same as [Match], but it ignores the case of the letters.
func Fold(name, pattern string) bool { return Match(strings.ToLower(name), strings.ToLower(pattern)) }

// compare compares a name with a pattern.
//
// Parameters:
//   - name, pattern: the texts.
//   - depth: the number of calls that are open.
func compare(name, pattern string, depth int) result {
	if depth > maxDepth {
		return aborted
	}
	for pattern != "" {
		switch pattern[0] {
		case '*':
			return star(name, strings.TrimLeft(pattern, "*"), depth)
		case '{':
			return choice(name, pattern[1:], depth)
		case '[':
			end := closing(pattern, ']')
			if end < 0 || name == "" {
				return failed
			}
			c, size := utf8.DecodeRuneInString(name)
			if !inSet(c, pattern[1:end]) {
				return failed
			}
			name, pattern = name[size:], pattern[end+1:]
			continue
		}
		if name == "" {
			return failed
		}
		c, size := utf8.DecodeRuneInString(name)
		p, next := first(pattern)
		if pattern[0] != '?' && p != c {
			return failed
		}
		name, pattern = name[size:], pattern[next:]
	}
	if name == "" {
		return matched
	}
	return failed
}

// star compares a name with the pattern after a "*".
//
// Parameters:
//   - name, pattern: the texts.
//   - depth: the number of calls that are open.
func star(name, pattern string, depth int) result {
	if pattern == "" {
		return matched
	}
	literal, _ := first(pattern)
	special := strings.IndexByte("?[{", pattern[0]) >= 0
	for i, c := range name {
		if !special && c != literal {
			continue
		}
		if r := compare(name[i:], pattern, depth+1); r != failed {
			return r
		}
	}
	if compare("", pattern, depth+1) == matched {
		return matched
	}
	return aborted
}

// choice compares a name with the pattern after a "{".
//
// Parameters:
//   - name, pattern: the texts.
//   - depth: the number of calls that are open.
func choice(name, pattern string, depth int) result {
	end := closing(pattern, '}')
	if end < 0 {
		return failed
	}
	parts, rest := pattern[:end], pattern[end+1:]
	for {
		length := closing(parts, ',')
		if length < 0 {
			length = len(parts)
		}
		if compare(name, parts[:length]+rest, depth+1) == matched {
			return matched
		}
		if length == len(parts) {
			return failed
		}
		parts = parts[length+1:]
	}
}

// closing returns the position of a character that has no "\" before it, or a negative number.
func closing(text string, c byte) int {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case c:
			return i
		}
	}
	return -1
}

// first returns the first character of a pattern without its "\", and the number of bytes.
func first(pattern string) (rune, int) {
	escape := 0
	if len(pattern) > 1 && pattern[0] == '\\' {
		escape = 1
	}
	c, size := utf8.DecodeRuneInString(pattern[escape:])
	return c, size + escape
}

// inSet tells if a character is in a set such as "a-z0".
func inSet(c rune, set string) bool {
	var ranges [][2]rune
	for set != "" {
		low, size := first(set)
		set = set[size:]
		high := low
		if len(set) > 1 && set[0] == '-' {
			high, size = first(set[1:])
			set = set[1+size:]
		}
		ranges = append(ranges, [2]rune{low, high})
	}
	return slices.ContainsFunc(ranges, func(r [2]rune) bool { return r[0] <= c && c <= r[1] })
}
