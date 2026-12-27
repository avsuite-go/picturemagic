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

// Changed: ported to Go from coders/xcf.c in ImageMagick 7.1.2-39.
// Changed: ported to Go from coders/dcm.c in ImageMagick 7.1.2-39.

package dcm

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// parameters describes the pixels. At the end of a sequence, the reader uses the parameters from before the sequence.
type parameters struct {
	width, height int
	samples       int // The number of samples of a pixel, from 1 to 4.
	allocated     int // The number of bits that a sample has in the file.
	stored        int // The number of bits of a sample that have data, or 0 if it is not known.
	depth         int // The number of bits of a sample in the result.
	bytes         int // The number of bytes of a sample, 1 or 2.
	mask, highest uint32
	sign          uint32  // The value 0 is for samples without a sign, and the value 1 for samples that get a different zero point.
	inverse       bool    // The highest value is black.
	rescale       bool    // Use the numbers that follow.
	slope         float64 // The factor for a sample.
	intercept     float64 // The value to add after the factor.
	center, span  float64
	scale         []float32 // Changes a component to a sample of the image, or nil.
}

// newParameters returns the values for a file that does not give them.
func newParameters() parameters {
	return parameters{allocated: 8, bytes: 1, depth: 8, mask: 0xffff, highest: 0xff, samples: 1, sign: math.MaxUint32, slope: 1}
}

// value is the value of an element.
type value struct {
	kind   string // The two letters of the type.
	size   int    // The number of bytes of one item.
	count  int    // The number of items.
	number uint32 // The value, if there is only one item. If not, it is the number of bytes, as in ImageMagick.
	data   []byte // The items, if there is more than one item.
}

// text returns the value as a text.
func (v *value) text() string {
	text, _, _ := strings.Cut(string(v.data), "\x00")
	return text
}

// float returns the number in a text.
func (v *value) float() float64 {
	f, _ := number.Parse(v.text())
	return f
}

// unsigned16 reads a number with 16 bits.
//
// Parameters:
//   - big: the first byte has the high bits.
func (r *reader) unsigned16(big bool) uint16 {
	if big {
		return r.Big16()
	}
	return r.Little16()
}

// unsigned32 reads a number with 32 bits.
//
// Parameters:
//   - big: the first byte has the high bits.
func (r *reader) unsigned32(big bool) uint32 {
	if big {
		return r.Big32()
	}
	return r.Little32()
}

// header reads the elements until the pixels. The result is false if there are no more images.
func (r *reader) header() (bool, error) {
	for {
		t := r.tag()
		if t == tagPadding || t == tagNone {
			return false, nil
		}
		meta := t.group() == groupMeta
		if !meta && r.big { // The function tag always reads the low bits first.
			t = t&0x00ff00ff<<8 | t>>8&0x00ff00ff
		}
		v, err := r.length(t)
		if err != nil {
			return false, err
		}
		if t == tagPixels {
			return true, nil
		}
		if err := r.value(&v, r.big && !meta); err != nil {
			return false, err
		}
		if t != tagSequenceEnd {
			if err := r.use(t, &v); err != nil {
				return false, err
			}
			r.property(t, &v)
		}
		if r.Short() {
			return false, corrupt("the end of the file is missing")
		}
	}
}

// length reads the type and the length of an element. It also starts and ends the sequences.
//
// Parameters:
//   - t: the element.
func (r *reader) length(t tag) (value, error) {
	var v value
	letters := r.Next(2)
	if letters == nil {
		return v, corrupt("the end of the file is missing")
	}
	given, meta := string(letters), t.group() == groupMeta
	if !r.explicit && !meta {
		r.explicit = isUpper(given[0]) && isUpper(given[1])
	}
	explicit := meta && !r.retry || r.explicit
	v.kind = kindSame
	if e, found := elements()[t]; found {
		v.kind = e.kind
	}
	if explicit && v.kind == kindSame {
		v.kind = given
	}
	long := true
	if explicit && v.kind != kindStructure {
		if long = hasKind(longKinds, given); long {
			r.Next(2)
		}
	} else {
		r.seek(r.tell() - len(letters)) // The bytes are a part of the length.
	}
	if n := len(r.outer); t == tagSequenceEnd && n > 0 {
		r.parameters, r.outer = r.outer[n-1], r.outer[:n-1]
	}
	if r.parameters.scale != nil && explicit && v.kind != kindStructure && given == kindSequence {
		r.outer = append(r.outer, r.parameters)
	}
	var bytes uint32
	if long {
		bytes = r.unsigned32(r.big && !meta)
	} else {
		bytes = uint32(r.unsigned16(r.big && !meta))
	}
	v.number = bytes
	switch {
	case bytes == 0 || bytes == math.MaxUint32: // There is no value, or the length of the sequence is not known.
		return v, nil
	case hasKind(kindsWithTwoBytes, v.kind):
		v.size = 2
	case hasKind(kindsWithFourBytes, v.kind):
		v.size = 4
	case hasKind(kindsWithEightBytes, v.kind):
		v.size = 8
	default:
		v.size = 1
	}
	v.count = int(bytes) / v.size
	return v, nil
}

// isUpper tells if a byte is a capital letter.
func isUpper(b byte) bool { return b >= 'A' && b <= 'Z' }

// value reads the value of an element.
//
// Parameters:
//   - v: has the type and the length, and receives the value.
//   - big: the first byte of a number has the high bits.
func (r *reader) value(v *value, big bool) error {
	switch {
	case v.size == 0 || v.count == 0:
	case v.count > 1 || v.size == 8:
		if v.data = r.Next(v.size * v.count); v.data == nil {
			return corrupt("the value of an element")
		}
	case v.size == 1:
		b, _ := r.Byte()
		v.number = uint32(b)
	case v.size == 2:
		v.number = uint32(r.unsigned16(big))
		if v.kind == kindSigned {
			v.number = uint32(int16(v.number))
		}
	default:
		v.number = r.unsigned32(big)
	}
	return nil
}

// use changes the parameters for an element.
//
// Parameters:
//   - t: the element.
//   - v: its value.
func (r *reader) use(t tag, v *value) error {
	p := &r.parameters
	switch t {
	case tagTransferSyntax:
		return r.syntax(v)
	case tagSamples:
		if v.number == 0 || v.number > 4 {
			return corrupt("the number of samples")
		}
		p.samples = int(v.number)
	case tagRows:
		p.height = int(v.number)
	case tagColumns:
		p.width = int(v.number)
	case tagBitsAllocated:
		if v.number == 0 || v.number > 32 {
			return corrupt("the number of bits")
		}
		p.allocated, p.depth, p.bytes = int(v.number), int(v.number), 1
		if v.number > 8 {
			p.bytes = 2
		}
		p.highest = uint32(uint64(1)<<v.number - 1)
	case tagBitsStored:
		if v.number == 0 || v.number > 16 {
			return corrupt("the number of bits")
		}
		p.stored, p.depth, p.bytes = int(v.number), int(v.number), 1
		if v.number > 8 || p.allocated > 8 {
			p.bytes = 2
		}
		p.highest = 1<<v.number - 1
		p.mask = p.highest
	case tagPlanar:
		r.planar = r.planar || v.number == 1
	case tagRepresentation:
		p.sign = v.number
	}
	if v.data == nil {
		return nil
	}
	switch t {
	case tagPhotometric:
		p.inverse = hasPrefixFold(v.text(), "MONOCHROME1")
	case tagPresentation:
		p.inverse = p.inverse || strings.HasPrefix(v.text(), "INVERSE")
	case tagFrames:
		if r.frames = number.ParseInteger(v.text()); r.frames < 0 {
			r.frames = math.MaxInt32 // ImageMagick then has a very large number.
		}
		r.frames = max(r.frames, 1)
	case tagWindowCenter:
		p.center = v.float()
	case tagWindowWidth:
		p.span = v.float()
	case tagIntercept:
		p.intercept = v.float()
	case tagSlope:
		p.slope = v.float()
	case tagGrayMap, tagLookup:
		r.gray = r.components(v, p.bytes, false)
	case tagRedMap:
		r.red = r.components(v, 2, r.big)
	case tagGreenMap:
		r.green = r.components(v, 2, r.big)
	case tagBlueMap:
		r.blue = r.components(v, 2, r.big)
	}
	return nil
}

// hasPrefixFold tells if a text starts with a different text. The function ignores the case of the letters.
func hasPrefixFold(text, prefix string) bool {
	return len(text) >= len(prefix) && strings.EqualFold(text[:len(prefix)], prefix)
}

// components reads one component of the colors in a palette, and sets the number of colors.
//
// Parameters:
//   - v: the value of the element.
//   - size: the number of bytes of a component.
//   - big: the first byte has the high bits.
func (r *reader) components(v *value, size int, big bool) []uint16 {
	r.colors = v.count / r.parameters.bytes
	result := make([]uint16, min(r.colors, len(v.data)/size))
	for i := range result {
		switch b := v.data[i*size:]; {
		case size == 1:
			result[i] = uint16(b[0])
		case big:
			result[i] = uint16(b[0])<<8 | uint16(b[1])
		default:
			result[i] = uint16(b[1])<<8 | uint16(b[0])
		}
	}
	return result
}

// syntax reads the order of the bytes and the compression of the pixels.
//
// Parameters:
//   - v: the value of the element.
func (r *reader) syntax(v *value) error {
	const root = "1.2.840.10008.1.2"
	if v.number == 0 && !r.retry {
		// The types of the first elements are missing. Start again without them.
		r.retry = true
		r.seek(r.start)
		return nil
	}
	rest, found := strings.CutPrefix(v.text(), root)
	if !found {
		return nil
	}
	numbers := [2]int{1, 0} // The type and the subtype.
	for i := range numbers {
		if rest == "" && i == 0 {
			break
		}
		digits, dot := strings.CutPrefix(rest, ".")
		n := number.Spaces(digits)
		end := n
		if end < len(digits) && (digits[end] == '-' || digits[end] == '+') {
			end++
		}
		first := end
		for end < len(digits) && digits[end] >= '0' && digits[end] <= '9' {
			end++
		}
		if !dot || end == first {
			if i == 0 {
				return corrupt("the syntax of the pixels")
			}
			break
		}
		numbers[i], rest = number.ParseInteger(digits[n:end]), digits[end:]
	}
	switch numbers[0] {
	case 1:
		r.big = false
	case 2:
		r.big = true
	case 4:
		r.compression = raster.CompressionJPEG
		if numbers[1] >= 90 && numbers[1] <= 93 {
			r.compression = raster.CompressionJPEG2000
		}
	case 5:
		r.compression = raster.CompressionRLE
	}
	return nil
}

// property keeps an element as a property of the image, if its value is a text or has more than four items.
//
// Parameters:
//   - t: the element.
//   - v: its value.
func (r *reader) property(t tag, v *value) {
	e, found := elements()[t]
	if v.data == nil || !found {
		return
	}
	printable := 0
	for printable < min(len(v.data), max(v.count, 4)) && v.data[printable] >= ' ' && v.data[printable] <= '~' {
		printable++
	}
	if printable == v.count || v.count > 4 {
		r.properties.Set("dcm:"+e.name, v.text())
	}
}
