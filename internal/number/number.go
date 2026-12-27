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

// Package number reads numbers from texts with the rules of the C library.
package number

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// digits returns the number of decimal digits at the start of a text.
func digits(text string) int {
	return len(text) - len(strings.TrimLeft(text, "0123456789"))
}

// hexDigits returns the number of hexadecimal digits at the start of a text.
func hexDigits(text string) int {
	return len(text) - len(strings.TrimLeft(text, "0123456789abcdefABCDEF"))
}

// Parse reads a number from the start of a text. Text after the number is not an error. The function accepts the same numbers as
// strtod in C: decimal numbers, the names "inf" and "nan", and hexadecimal integers with the prefix "0x".
//
// The second result is the number of bytes that the number uses, with the spaces before it. It is 0 if there is no number.
func Parse(text string) (float64, int) {
	start := len(text) - len(strings.TrimLeft(text, " \t\n\v\f\r"))
	end := start
	if end < len(text) && (text[end] == '+' || text[end] == '-') {
		end++
	}
	rest := text[end:]
	if len(rest) > 1 && rest[0] == '0' && rest[1]|0x20 == 'x' {
		if n := hexDigits(rest[2:]); n > 0 {
			value, _ := strconv.ParseUint(rest[2:2+n], 16, 64) // A number that is too large becomes the highest number.
			result := float64(value)
			if text[start] == '-' {
				result = -result
			}
			return result, end + 2 + n
		}
	}
	for _, name := range []string{"infinity", "inf", "nan"} {
		if len(rest) >= len(name) && strings.EqualFold(rest[:len(name)], name) {
			result := math.Inf(1)
			if name == "nan" {
				result = math.NaN()
			}
			if text[start] == '-' {
				result = -result
			}
			return result, end + len(name)
		}
	}
	integer := digits(rest)
	n, fraction := integer, 0
	if n < len(rest) && rest[n] == '.' {
		fraction = digits(rest[n+1:])
		n += 1 + fraction
	}
	if integer+fraction == 0 {
		return 0, 0
	}
	if n < len(rest) && rest[n]|0x20 == 'e' {
		exponent := n + 1
		if exponent < len(rest) && (rest[exponent] == '+' || rest[exponent] == '-') {
			exponent++
		}
		if d := digits(rest[exponent:]); d > 0 {
			n = exponent + d
		}
	}
	end += n
	value, _ := strconv.ParseFloat(text[start:end], 64) // A number that is too large becomes infinity.
	return value, end
}

// Format returns the text of a number with the rules of the conversion "%.*g" in C.
//
// Parameters:
//   - v: the number.
//   - precision: the number of digits. A negative number selects 6 digits.
func Format(v float64, precision int) string {
	switch {
	case math.IsNaN(v):
		return "nan"
	case math.IsInf(v, 1):
		return "inf"
	case math.IsInf(v, -1):
		return "-inf"
	case precision < 0:
		precision = 6
	}
	return fmt.Sprintf("%.*g", max(precision, 1), v)
}

// epsilon is the smallest divisor of [Reciprocal].
const epsilon = 1e-12

// Reciprocal returns 1/v. If v is almost 0, the result is a large number, but not infinite.
func Reciprocal(v float64) float64 {
	switch {
	case v <= -epsilon || v >= epsilon || v != v:
		return 1 / v
	case v < 0:
		return -1 / epsilon
	default:
		return 1 / epsilon
	}
}

// ParseSize reads a number with a prefix, such as "512MiB", "8KP" or "1e6". The result is 0 if there is no number. A
// percentage has no effect.
func ParseSize(text string) float64 {
	v, n := Parse(text)
	if n == 0 || n == len(text) {
		return v
	}
	i := strings.IndexByte("KMGTPEZYRQ", text[n])
	switch {
	case i >= 0 && strings.HasPrefix(text[n+1:], "i"):
		return v * math.Pow(1024, float64(i+1))
	case i >= 0:
		return v * math.Pow(1000, float64(i+1))
	case text[n] == 'k':
		return v * 1000
	case text[n] == 'h':
		return v * 100
	}
	return v
}

// ParseInteger reads an integer with 32 bits at the start of a text, and removes a fraction. The result is 0 if there is no
// number.
func ParseInteger(text string) int {
	v, _ := Parse(text)
	switch {
	case !(v > math.MinInt32):
		return 0
	case v > math.MaxInt32:
		return math.MaxInt32
	}
	return int(v)
}
