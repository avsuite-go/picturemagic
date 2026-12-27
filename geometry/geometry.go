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

// Changed: ported to Go from MagickCore/geometry.c and geometry.h in ImageMagick 7.1.2-39.

// Package geometry reads the sizes and positions that the options of the command line use, such as "50%x20+3-4!".
//
// A geometry has the parts WIDTHxHEIGHT+X+Y. All parts are optional. These characters can be at any position:
//
//	%  the size is a percentage of the image
//	!  do not keep the proportions of the image
//	<  change only images that are smaller than the size
//	>  change only images that are larger than the size
//	^  the size is the minimum, and not the maximum
//	@  the width is the number of pixels in the image
//	#  a special rule of some options
//
// The size can also be the proportions of the image, such as "3:2".
package geometry

import (
	"errors"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// ErrInvalid is the error for a text that is not a geometry.
var ErrInvalid = errors.New("the geometry is not correct")

// Flags tells which parts a geometry has.
type Flags uint32

// These are the values of [Flags].
const (
	HasX      Flags = 0x0001 // Also Xi, the third number.
	HasY      Flags = 0x0002 // Also Psi, the fourth number.
	HasWidth  Flags = 0x0004 // Also Rho, the first number.
	HasHeight Flags = 0x0008 // Also Sigma, the second number.
	HasChi    Flags = 0x0010 // The fifth number.

	NegativeX   Flags = 0x0020
	NegativeY   Flags = 0x0040
	NegativeChi Flags = 0x0080

	Percent     Flags = 0x001000 // The character %.
	Exact       Flags = 0x002000 // The character !.
	OnlySmaller Flags = 0x004000 // The character <.
	OnlyLarger  Flags = 0x008000 // The character >.
	Minimum     Flags = 0x010000 // The character ^.
	Area        Flags = 0x020000 // The character @.
	Decimal     Flags = 0x040000 // A number has a decimal point.
	Separator   Flags = 0x080000 // The character x.
	AspectRatio Flags = 0x100000 // The character :.
	Maximum     Flags = 0x400000 // The character #.
)

// Has tells if one or more of the flags are set.
func (f Flags) Has(flags Flags) bool { return f&flags != 0 }

// modifiers has the characters that can be at any position, with their flags.
var modifiers = map[byte]Flags{
	'%': Percent, '!': Exact, '<': OnlySmaller, '>': OnlyLarger, '^': Minimum, '@': Area, '#': Maximum,
}

// Values has the numbers of a geometry without a relation to an image.
type Values struct{ Rho, Sigma, Xi, Psi, Chi float64 }

// Rect is an area of an image.
type Rect struct{ Width, Height, X, Y int }

const (
	epsilon   = 1e-12
	maxLength = 4095 // The number of characters that a geometry can have.
	times     = 215  // The multiplication sign in the character set Latin 1. It separates width and height.
)

// reciprocal returns 1/x. If x is almost 0, the result is a large number.
func reciprocal(x float64) float64 {
	switch {
	case x < 0 && -x < epsilon:
		return -1 / epsilon
	case x >= 0 && x < epsilon:
		return 1 / epsilon
	}
	return 1 / x
}

// toInt removes the fraction and limits the result to the range of an integer. In the C program, the highest size is larger.
func toInt(x float64) int {
	switch {
	case x != x:
		return 0
	case x >= math.MaxInt:
		return math.MaxInt
	case x <= math.MinInt:
		return math.MinInt
	}
	return int(x)
}

// toSize removes the fraction and changes a negative number to 0.
func toSize(x float64) int { return max(toInt(x), 0) }

// clean removes spaces and special characters from a geometry.
//
// Parameters:
//   - text: the geometry.
//   - slash: the character / is permitted.
//
// The last result is false if there is a character that is not permitted. The flags then have the characters before it.
func clean(text string, slash bool) (string, Flags, bool) {
	var flags Flags
	b := make([]byte, 0, len(text))
	for i := range len(text) {
		c := text[i]
		if flag, found := modifiers[c]; found {
			flags |= flag
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\v', '\f', '\r', '(', ')':
			continue
		case 'x', 'X':
			flags |= Separator
		case '.':
			flags |= Decimal
		case ':':
			flags |= AspectRatio
		case '/':
			if !slash {
				return "", flags, false
			}
		case '-', '+', ',', 'e', 'E', times:
		default:
			if c < '0' || c > '9' {
				return "", flags, false
			}
		}
		b = append(b, c)
	}
	return string(b), flags, true
}

// scanner reads the numbers of a geometry from left to right.
type scanner struct{ rest string }

// at tells if the next character is one of a set.
func (s *scanner) at(set string) bool { return s.rest != "" && strings.IndexByte(set, s.rest[0]) >= 0 }

// first reads the first number of a geometry. The second result is false if there is no number.
func (s *scanner) first() (float64, bool) {
	// In "0x20", the character x separates the width and the height. It is not the prefix of a hexadecimal number.
	if len(s.rest) > 1 && s.rest[0] == '0' && s.rest[1]|0x20 == 'x' {
		s.rest = s.rest[1:]
		return 0, true
	}
	return s.number()
}

// number reads a number. The second result is false if there is no number.
func (s *scanner) number() (float64, bool) {
	value, n := number.Parse(s.rest)
	s.rest = s.rest[n:]
	return value, n > 0
}

// offset reads a number after one or more signs. Each minus sign inverts the flag for a negative number. The result does not have
// the sign.
//
// Parameters:
//   - flags: the flags to change.
//   - has: the flag for a number.
//   - negative: the flag for a negative number.
func (s *scanner) offset(flags *Flags, has, negative Flags) (float64, bool) {
	for s.at("+-") {
		if s.rest[0] == '-' {
			*flags ^= negative
		}
		s.rest = s.rest[1:]
	}
	value, found := s.number()
	if found {
		*flags |= has
	}
	return value, found
}

// separators are the characters between the width and the height.
const separators = "xX:\xd7"

// Parse returns the numbers of a geometry. The result has no flags if the text is not a geometry.
//
// The function also accepts four numbers with commas or spaces between them.
func Parse(text string) (Values, Flags) {
	if text == "" || len(text) >= maxLength-1 {
		return Values{}, 0
	}
	if v, ok := four(text); ok {
		return v, HasWidth | HasHeight | HasX | HasY
	}
	if i := strings.Index(text, "()"); i >= 0 { // The C program stops here, and returns the flags before the parentheses.
		_, flags, ok := clean(text[:i], true)
		if !ok {
			flags = 0
		}
		return Values{}, flags
	}
	cleaned, flags, ok := clean(text, true)
	if !ok {
		return Values{}, 0
	}
	if cleaned == "" {
		return Values{}, flags
	}
	var v Values
	s := scanner{cleaned}
	ahead := s
	if ahead.first(); ahead.rest == "" || ahead.at(separators+",/") {
		if value, found := s.first(); found {
			v.Rho, flags = value, flags|HasWidth
		}
	}
	if s.at(separators + ",/") {
		size := s.at(separators)
		s.rest = s.rest[1:]
		if !size || !s.at("+-") {
			if value, found := s.number(); found {
				v.Sigma, flags = value, flags|HasHeight
			}
		}
	}
	// The other numbers start with a sign or a separator.
	for _, part := range []struct {
		value         *float64
		has, negative Flags
	}{{&v.Xi, HasX, NegativeX}, {&v.Psi, HasY, NegativeY}, {&v.Chi, HasChi, NegativeChi}} {
		if !s.at("+-,/:") {
			break
		}
		if s.at(",/:") {
			s.rest = s.rest[1:]
		}
		if value, found := s.offset(&flags, part.has, part.negative); found {
			if flags.Has(part.negative) {
				value = -value
			}
			*part.value = value
		}
	}
	return normalize(v, flags, strings.Contains(cleaned, ":"))
}

// four reads four numbers with commas or spaces between them.
func four(text string) (Values, bool) {
	var numbers [4]float64
	for i := range numbers {
		if i > 0 {
			short := strings.TrimLeft(text, " ,")
			if short == text {
				return Values{}, false
			}
			text = short
		}
		value, n := number.Parse(text)
		if n == 0 {
			return Values{}, false
		}
		numbers[i], text = value, text[n:]
	}
	return Values{Rho: numbers[0], Sigma: numbers[1], Xi: numbers[2], Psi: numbers[3]}, true
}

// normalize applies the rules for proportions, negative heights and percentages.
//
// Parameters:
//   - v, flags: the numbers and their flags.
//   - ratio: the text has a colon.
func normalize(v Values, flags Flags, ratio bool) (Values, Flags) {
	if ratio {
		// "4:2:2" becomes 2x1.
		if flags.Has(HasHeight) {
			v.Rho *= reciprocal(v.Sigma)
		}
		v.Sigma = 1
		if flags.Has(HasX) && v.Xi == 0 {
			v.Sigma = 2
		}
	}
	if flags.Has(HasWidth) && !flags.Has(HasHeight) && flags.Has(HasX) && flags.Has(NegativeX) {
		// In "30x-20", the second number is a negative height. The numbers after it move one position.
		v.Sigma, flags = v.Xi, flags|HasHeight
		switch {
		case !flags.Has(HasY):
			v.Xi, flags = 0, flags&^HasX
		case !flags.Has(HasChi):
			v.Xi, flags = v.Psi, flags&^HasY
		default:
			v.Xi, v.Psi, flags = v.Psi, v.Chi, flags&^HasChi
		}
	}
	if flags.Has(Percent) {
		if !flags.Has(Separator | HasHeight) {
			v.Sigma = v.Rho
		}
		if flags.Has(Separator) && !flags.Has(HasWidth) {
			v.Rho = v.Sigma
		}
	}
	return v, flags
}

// IsValid tells if a text is a geometry.
func IsValid(text string) bool {
	_, flags := Parse(text)
	return flags != 0
}

// Absolute reads a size and a position, without a relation to an image. The function changes only the parts of the area that the
// text has. The result is 0 if the text is not a geometry.
//
// Parameters:
//   - text: the geometry.
//   - r: the area to change.
func Absolute(text string, r *Rect) Flags {
	if text == "" || len(text) >= maxLength-1 {
		return 0
	}
	cleaned, flags, ok := clean(text, false)
	if !ok || cleaned == "" {
		return flags
	}
	s := scanner{cleaned}
	ahead := s
	if ahead.first(); !s.at("+-") && (ahead.rest == "" || ahead.at(separators)) {
		value, found := s.first()
		if r.Width = toSize(value + 0.5); found {
			flags |= HasWidth
		}
	}
	if s.at(separators) {
		s.rest = s.rest[1:]
		if !s.at("+-") {
			value, found := s.number()
			if r.Height = toSize(value + 0.5); found {
				flags |= HasHeight
			}
		}
	}
	for _, part := range []struct {
		value         *int
		has, negative Flags
	}{{&r.X, HasX, NegativeX}, {&r.Y, HasY, NegativeY}} {
		if s.at("+-") {
			value, _ := s.offset(&flags, part.has, part.negative)
			// The rounding is before the sign, thus -2.5 becomes -2.
			if *part.value = toInt(math.Ceil(value - 0.5)); flags.Has(part.negative) {
				*part.value = -*part.value
			}
		}
	}
	if flags.Has(Percent) {
		if !flags.Has(Separator | HasHeight) {
			r.Height, flags = r.Width, flags|HasHeight
		}
		if flags.Has(Separator) && !flags.Has(HasWidth) {
			r.Width = r.Height
		}
	}
	return flags
}
