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

package pcl

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
)

// value is an attribute of an operator of PCL XL: some numbers, or bytes.
type value struct {
	numbers []float64
	bytes   []byte  // The numbers as bytes, for an array of bytes.
	most    float64 // The largest number of the type, or 1 for numbers with fractions.
}

// attributes has the attributes of an operator for their numbers.
type attributes map[int]value

// These are the numbers of the attributes.
const (
	attrPaletteDepth      = 2
	attrColorSpace        = 3
	attrOldColorSpace     = 17
	attrNullBrush         = 4
	attrNullPen           = 5
	attrPaletteData       = 6
	attrPatternSelect     = 8
	attrGrayLevel         = 9
	attrRGBColor          = 11
	attrPatternOrigin     = 12
	attrNewDestination    = 13
	attrPrimaryArray      = 14
	attrMediaSize         = 37
	attrOrientation       = 40
	attrPageAngle         = 41
	attrPageOrigin        = 42
	attrPageScale         = 43
	attrROP3              = 44
	attrTxMode            = 45
	attrCustomMedia       = 47
	attrCustomMediaUnits  = 48
	attrArcDirection      = 65
	attrBoundingBox       = 66
	attrDashOffset        = 67
	attrEllipse           = 68
	attrEndPoint          = 69
	attrFillMode          = 70
	attrLineCap           = 71
	attrLineJoin          = 72
	attrMiterLength       = 73
	attrLineDash          = 74
	attrPenWidth          = 75
	attrPoint             = 76
	attrNumberOfPoints    = 77
	attrSolidLine         = 78
	attrStartPoint        = 79
	attrPointType         = 80
	attrControlPoint1     = 81
	attrControlPoint2     = 82
	attrClipRegion        = 83
	attrClipMode          = 84
	attrColorDepth        = 98
	attrBlockHeight       = 99
	attrColorMapping      = 100
	attrCompressMode      = 101
	attrDestinationSize   = 103
	attrPatternDefine     = 105
	attrSourceHeight      = 107
	attrSourceWidth       = 108
	attrStartLine         = 109
	attrPadBytes          = 110
	attrMeasure           = 134
	attrUnitsPerMeasure   = 137
	attrStreamName        = 139
	attrCharAngle         = 161
	attrCharCode          = 162
	attrCharScale         = 164
	attrCharShear         = 165
	attrCharSize          = 166
	attrFontName          = 168
	attrSymbolSet         = 170
	attrTextData          = 171
	attrXSpacing          = 175
	attrYSpacing          = 176
	attrCharBold          = 177
	largestElementCount   = 1 << 26
	largestStreamsInOther = 8
)

// number returns the first number of an attribute, or a different value if the operator does not have the attribute.
//
// Parameters:
//   - name: the number of the attribute.
//   - usual: the other value.
func (a attributes) number(name int, usual float64) float64 {
	if v := a[name]; len(v.numbers) > 0 {
		return v.numbers[0]
	}
	return usual
}

// integer is the same as [attributes.number] for numbers without a sign.
func (a attributes) integer(name, usual int) int {
	return int(min(max(a.number(name, float64(usual)), 0), math.MaxInt32))
}

// has returns true if the operator has an attribute with a number of values.
func (a attributes) has(name, count int) bool { return len(a[name].numbers) >= count }

// errStream is the error for a stream that is not correct.
var errStream = errors.New("PCL XL: the stream is not correct")

// decoder reads the numbers of a stream.
type decoder struct {
	data  []byte
	order binary.ByteOrder
}

// openStream reads the first line of a stream.
//
// Parameters:
//   - data: the stream.
//   - order: the usual order of bytes, for a stream without a first line.
func openStream(data []byte, order binary.ByteOrder) *decoder {
	if len(data) > 1 && bytes.HasPrefix(data[1:], []byte(binaryMark)) {
		order = binary.LittleEndian
		if data[0] == '(' {
			order = binary.BigEndian
		}
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}
	return &decoder{data, order}
}

// take removes bytes from the stream.
func (d *decoder) take(count int) ([]byte, error) {
	if count < 0 || count > len(d.data) {
		return nil, errStream
	}
	part := d.data[:count]
	d.data = d.data[count:]
	return part, nil
}

// types has the size and the largest value for each type of number.
var types = [6]struct {
	size int
	most float64
}{{1, math.MaxUint8}, {2, math.MaxUint16}, {4, math.MaxUint32}, {2, math.MaxInt16}, {4, math.MaxInt32}, {4, 1}}

// numbers reads numbers of one type.
//
// Parameters:
//   - kind: the number of the type: unsigned with 8, 16 or 32 bits, signed with 16 or 32 bits, or a number with a fraction.
//   - count: the number of values.
func (d *decoder) numbers(kind, count int) (v value, err error) {
	if kind >= len(types) || count > largestElementCount {
		return v, errStream
	}
	size := types[kind].size
	data, err := d.take(size * count)
	if err != nil {
		return v, err
	}
	v.most = types[kind].most
	v.numbers = make([]float64, count)
	for i := range v.numbers {
		b := data[i*size:]
		switch kind {
		case 0:
			v.numbers[i] = float64(b[0])
		case 1:
			v.numbers[i] = float64(d.order.Uint16(b))
		case 2:
			v.numbers[i] = float64(d.order.Uint32(b))
		case 3:
			v.numbers[i] = float64(int16(d.order.Uint16(b)))
		case 4:
			v.numbers[i] = float64(int32(d.order.Uint32(b)))
		case 5:
			f := float64(math.Float32frombits(d.order.Uint32(b)))
			if math.IsNaN(f) {
				f = 0
			}
			v.numbers[i] = min(max(f, -1e9), 1e9)
		}
	}
	if kind == 0 {
		v.bytes = data
	}
	return v, nil
}

// embedded reads the data after an operator. The result is empty if there is none.
func (d *decoder) embedded() ([]byte, error) {
	const long, short = 0xfa, 0xfb
	if len(d.data) < 2 {
		return nil, nil
	}
	switch d.data[0] {
	case long:
		if len(d.data) < 5 {
			return nil, errStream
		}
		size := d.order.Uint32(d.data[1:])
		d.data = d.data[5:]
		if uint64(size) > uint64(len(d.data)) {
			return nil, errStream
		}
		return d.take(int(size))
	case short:
		size := int(d.data[1])
		d.data = d.data[2:]
		return d.take(size)
	}
	return nil, nil
}

// next reads the attributes and the number of the next operator. At the end of the stream, the number is 0.
func (d *decoder) next() (operator int, a attributes, err error) {
	const (
		firstOperator, lastOperator = 0x41, 0xbf
		single, array, pair, box    = 0xc0, 0xc8, 0xd0, 0xe0
		shortName, longName         = 0xf8, 0xf9
	)
	a = attributes{}
	var last value
	for len(d.data) > 0 {
		tag := int(d.data[0])
		d.data = d.data[1:]
		switch {
		case tag == 0 || tag >= 9 && tag <= 13 || tag == ' ':
		case tag >= firstOperator && tag <= lastOperator:
			return tag, a, nil
		case tag >= array && tag < array+len(types):
			if len(d.data) < 2 {
				return 0, nil, errStream
			}
			// The type of the size is an unsigned number with 8 or 16 bits.
			size, err := value{}, error(nil)
			switch kind := d.data[0]; kind {
			case single, single + 1:
				d.data = d.data[1:]
				size, err = d.numbers(int(kind)-single, 1)
			default:
				err = errStream
			}
			if err != nil {
				return 0, nil, err
			}
			if last, err = d.numbers(tag-array, int(size.numbers[0])); err != nil {
				return 0, nil, err
			}
		case tag >= single && tag < single+len(types):
			last, err = d.numbers(tag-single, 1)
		case tag >= pair && tag < pair+len(types):
			last, err = d.numbers(tag-pair, 2)
		case tag >= box && tag < box+len(types):
			last, err = d.numbers(tag-box, 4)
		case tag == shortName || tag == longName:
			var name []byte
			if name, err = d.take(tag - shortName + 1); err == nil {
				number := int(name[0])
				if tag == longName {
					number = int(d.order.Uint16(name))
				}
				a[number] = last
			}
		case tag == 0xfa || tag == 0xfb: // Data that no operator needs.
			d.data = append([]byte{byte(tag)}, d.data...)
			_, err = d.embedded()
		default:
			return 0, nil, errStream
		}
		if err != nil {
			return 0, nil, err
		}
	}
	return 0, a, nil
}
