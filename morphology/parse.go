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

// Changed: ported to Go from MagickCore/morphology.c and MagickCore/token.c in ImageMagick 7.1.2-39.

package morphology

import (
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
)

// spaces has the characters that divide the parts of a text.
const spaces = " \t\n\v\f\r"

// token returns the first word, number or character of a text, and the text after it.
func token(text string) (first, rest string) {
	text = strings.TrimLeft(text, spaces)
	if text == "" {
		return "", ""
	}
	end := 1
	if i := strings.IndexByte("\"'`{", text[0]); i >= 0 {
		first, rest, _ = strings.Cut(text[1:], string("\"''}"[i]))
		return first, strings.TrimLeft(rest, spaces)
	}
	if _, n := number.Parse(text); n > 0 {
		if end = n; strings.HasPrefix(text[n:], "%") {
			end++
		}
	} else if letter := text[0] | 0x20; letter >= 'a' && letter <= 'z' {
		if end = strings.IndexAny(text, spaces+"=,:;<"); end < 0 {
			end = len(text)
		}
	}
	return text[:end], strings.TrimLeft(text[end:], spaces)
}

// ParseKernels reads one or more kernels with the character ";" between them. There are two forms:
//
//   - A name with arguments, such as "Gaussian:0x2" or "Edges". An argument with the character @, > or < adds copies of the kernel
//     that turn by 45 degrees, turn by 90 degrees, or are mirrored.
//   - The size, the position of the origin and the values, such as "3x3+1+1: 0,1,0 1,-,1 0,1,0". The values "-" and "nan" are not a part
//     of the kernel. Without a size, the kernel is a square.
//
// If the text starts with the character "@", the rest of it is the name of a file with the kernels.
func ParseKernels(text string) ([]*Kernel, error) {
	if name, found := strings.CutPrefix(text, "@"); found {
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		text = string(data)
	}
	var kernels []*Kernel
	for part := range strings.SplitSeq(text, ";") {
		first, _ := token(part)
		if first == "" {
			continue
		}
		read := parseValues
		if letter := first[0] | 0x20; letter >= 'a' && letter <= 'z' {
			read = parseName
		}
		more, err := read(part)
		if err != nil {
			return nil, fmt.Errorf("'%s': %w", strings.TrimSpace(part), err)
		}
		kernels = append(kernels, more...)
	}
	if len(kernels) == 0 {
		return nil, ErrKernel
	}
	return kernels, nil
}

// expand adds the rotated copies that the characters in an argument select.
//
// Parameters:
//   - kernels: the kernels.
//   - flags: the flags of the argument.
func expand(kernels []*Kernel, flags geometry.Flags) []*Kernel {
	switch {
	case flags.Has(geometry.Area):
		return expandRotated(kernels, 45)
	case flags.Has(geometry.OnlyLarger):
		return expandRotated(kernels, 90)
	case flags.Has(geometry.OnlySmaller):
		return expandMirrored(kernels)
	}
	return kernels
}

// next returns the next value of a list. The character "," before the value is not necessary.
func next(text string) (value, rest string) {
	if value, rest = token(text); value == "," {
		value, rest = token(rest)
	}
	return value, rest
}

// parseValues reads a kernel that has its values in the text.
func parseValues(text string) ([]*Kernel, error) {
	size, list, found := strings.Cut(text, ":")
	if !found {
		size, list = "", text
	}
	list = strings.TrimLeft(list, spaces+"'")
	k, flags, err := parseSize(size, list, found)
	if err != nil {
		return nil, err
	}
	k.minimum, k.maximum = math.Inf(1), math.Inf(-1)
	for i := range k.Values {
		if list == "" {
			return nil, ErrKernel
		}
		var word string
		if word, list = next(list); word == "-" {
			k.Values[i] = math.NaN()
			continue
		}
		v, _ := number.Parse(word) // A word that is not a number has the value 0, as in the C program.
		if k.Values[i] = v; v == v {
			k.add(v)
			k.minimum, k.maximum = min(k.minimum, v), max(k.maximum, v)
		}
	}
	if last := strings.TrimLeft(list, spaces); last != "" && last[0] != '\'' || k.minimum > k.maximum {
		return nil, ErrKernel
	}
	return expand([]*Kernel{k}, flags), nil
}

// parseSize makes an empty kernel with the size in the text.
//
// Parameters:
//   - size: the text of the size, such as "3x3+1+1".
//   - list: the values. If there is no size, their number gives it.
//   - found: there is a size.
func parseSize(size, list string, found bool) (*Kernel, geometry.Flags, error) {
	if !found {
		count := 0
		for ; list != ""; count++ {
			_, list = next(list)
		}
		width := int(math.Sqrt(float64(count) + 1))
		k, err := newKernel("", width, width)
		return k, 0, err
	}
	v, flags := geometry.Parse(size)
	if !flags.Has(geometry.HasWidth) {
		v.Rho = v.Sigma
	}
	v.Rho = max(v.Rho, 1)
	if v.Sigma < 1 {
		v.Sigma = v.Rho
	}
	k, err := newKernel("", toInt(v.Rho), toInt(v.Sigma))
	if err != nil {
		return nil, 0, err
	}
	if flags.Has(geometry.HasX) {
		k.X = toInt(v.Xi)
	}
	if flags.Has(geometry.HasY) {
		k.Y = toInt(v.Psi)
	}
	if v.Xi < 0 || v.Psi < 0 || k.X >= k.Width || k.Y >= k.Height {
		return nil, 0, ErrKernel
	}
	return k, flags, nil
}

// toInt removes the fraction of a number, and limits it to a range that is sufficient for the size of a kernel.
func toInt(v float64) int {
	if v != v {
		return 0
	}
	return int(min(max(v, -2*maxCells), 2*maxCells))
}

// parseName reads a kernel with a name.
func parseName(text string) ([]*Kernel, error) {
	word, rest := token(text)
	rest = strings.TrimLeft(rest, spaces+",:")
	v, flags := geometry.Parse(rest)
	kernels, err := buildNamed(word, v, flags)
	if err != nil {
		return nil, err
	}
	if len(kernels) == 1 {
		kernels = expand(kernels, flags)
	}
	return kernels, nil
}
