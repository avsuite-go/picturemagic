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

package fpx

import (
	"encoding/binary"
	"strings"

	"github.com/avsuite-go/picturemagic/format/internal/compound"
)

// class returns the number for the class of a directory or for the kind of a stream. The numbers of FlashPix differ only in the first four
// bytes.
func class(number uint32) [16]byte {
	result := [16]byte{4: 0x54, 0xc1, 0xce, 0x11, 0x85, 0x53, 0x00, 0xaa, 0x00, 0xa1, 0xf9, 0x5b}
	binary.LittleEndian.PutUint32(result[:], number)
	return result
}

// These are the numbers for [class].
const (
	classFile        = 0x56616700
	classStore       = 0x56616000
	classResolution  = 0x56616100
	classContents    = 0x56616400
	classProfile     = 0x56616600
	classGlobal      = 0x56616f00
	classDataObject  = 0x56616080
	classTiles       = 0x00010000
	classTileData    = 0x00010100
	streamHeaderSize = 28 // The size of the header before the contents of a stream.
)

// These are the names of the entries.
const (
	summaryName  = "\x05SummaryInformation"
	contentsName = "\x05Image Contents"
	tilesName    = "Subimage 0000 Header"
	dataName     = "Subimage 0000 Data"
)

// These are the numbers of properties. Those for a resolution also have the number of the resolution in the third byte, and those for tables
// have the number of the table there.
const (
	propertyTitle    = 2
	propertyComments = 6

	propertyResolutions = 0x01000000
	propertyWidth       = 0x01000002
	propertyHeight      = 0x01000003
	propertyLevelWidth  = 0x02000000
	propertyLevelHeight = 0x02000001
	propertyColors      = 0x02000002
	propertyNumeric     = 0x02000003
	propertyDecimation  = 0x02000004
	propertyTable       = 0x03000001
	propertyLastTable   = 0x03000002
)

// These are the types of properties.
const (
	typeInteger  = 3
	typeUnsigned = 0x13
	typeText     = 0x1e
	typeBytes    = 0x41
	typeClass    = 0x48
	typeVector   = 0x1000 // A list of values with another type.
)

// property is one value in a stream with properties.
type property struct {
	id, kind uint32
	data     []byte
}

// integer returns a property with a number.
func integer(id, kind, value uint32) property {
	return property{id, kind, binary.LittleEndian.AppendUint32(nil, value)}
}

// sized returns a property with its size before the contents.
func sized(id, kind uint32, data []byte) property {
	return property{id, kind, append(binary.LittleEndian.AppendUint32(nil, uint32(len(data))), data...)}
}

// text returns a property with a text.
func text(id uint32, value string) property { return sized(id, typeText, []byte(value+"\x00")) }

// properties has the values of a stream by their numbers.
type properties map[uint32]property

// parseProperties reads the first list of properties in a stream. It ignores damaged properties.
//
// Parameters:
//   - e: the stream, or nil.
func parseProperties(e *compound.Entry) properties {
	const start = 44 // The position of the list is here.
	result := properties{}
	if e == nil || len(e.Data) < start+4 {
		return result
	}
	word := binary.LittleEndian.Uint32
	at := int64(word(e.Data[start:]))
	if at+8 > int64(len(e.Data)) {
		return result
	}
	list := e.Data[at:]
	count := min(int(word(list[4:])), len(list)/8-1)
	for i := range count {
		id, from := word(list[8+8*i:]), int64(word(list[12+8*i:]))
		if from+8 > int64(len(list)) {
			continue
		}
		p := property{id: id, kind: word(list[from:]), data: list[from+4:]}
		if p.kind == typeText || p.kind == typeBytes {
			size := int64(word(p.data))
			if size > int64(len(p.data)-4) {
				continue
			}
			p.data = p.data[4 : 4+size]
		}
		result[id] = p
	}
	return result
}

// number returns the value of a property, or 0.
func (p properties) number(id uint32) uint32 {
	if v := p[id]; v.kind == typeUnsigned || v.kind == typeInteger {
		return binary.LittleEndian.Uint32(v.data)
	}
	return 0
}

// text returns the value of a property, or an empty text.
func (p properties) text(id uint32) string {
	if v := p[id]; v.kind == typeText {
		text, _, _ := strings.Cut(string(v.data), "\x00")
		return text
	}
	return ""
}

// streamHeader returns the start of a stream.
//
// Parameters:
//   - kind: the kind of the stream.
func streamHeader(kind [16]byte) []byte {
	header := []byte{0xfe, 0xff, 0, 0, 3, 0, 0, 0}
	header = append(header, kind[:]...)
	return binary.LittleEndian.AppendUint32(header, 1)
}

// stream returns a stream with properties.
//
// Parameters:
//   - name: the name of the stream.
//   - kind: the kind of the stream.
//   - page: the code page of the texts.
//   - list: the properties.
func stream(name string, kind [16]byte, page uint16, list ...property) *compound.Entry {
	const pageType = 2
	list = append([]property{{1, pageType, binary.LittleEndian.AppendUint32(nil, uint32(page))}}, list...)
	index := binary.LittleEndian.AppendUint32(make([]byte, 4), uint32(len(list)))
	var values []byte
	for _, p := range list {
		index = binary.LittleEndian.AppendUint32(index, p.id)
		index = binary.LittleEndian.AppendUint32(index, uint32(8+8*len(list)+len(values)))
		values = append(binary.LittleEndian.AppendUint32(values, p.kind), p.data...)
		for len(values)%4 != 0 {
			values = append(values, 0)
		}
	}
	binary.LittleEndian.PutUint32(index, uint32(len(index)+len(values)))
	data := append(streamHeader(kind), kind[:]...)
	data = binary.LittleEndian.AppendUint32(data, uint32(len(data)+4))
	return &compound.Entry{Name: name, Stream: true, Data: append(append(data, index...), values...)}
}
