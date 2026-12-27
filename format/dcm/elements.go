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
	_ "embed" // For the table.
	"strconv"
	"strings"
	"sync"
)

// tag is the identification of an element. The high 16 bits are the group.
type tag uint32

// These elements control the reader.
const (
	tagTransferSyntax   tag = 0x00020010
	tagSamples          tag = 0x00280002
	tagPhotometric      tag = 0x00280004
	tagPlanar           tag = 0x00280006
	tagFrames           tag = 0x00280008
	tagRows             tag = 0x00280010
	tagColumns          tag = 0x00280011
	tagBitsAllocated    tag = 0x00280100
	tagBitsStored       tag = 0x00280101
	tagRepresentation   tag = 0x00280103
	tagWindowCenter     tag = 0x00281050
	tagWindowWidth      tag = 0x00281051
	tagIntercept        tag = 0x00281052
	tagSlope            tag = 0x00281053
	tagGrayMap          tag = 0x00281200
	tagRedMap           tag = 0x00281201
	tagGreenMap         tag = 0x00281202
	tagBlueMap          tag = 0x00281203
	tagLookup           tag = 0x00283006
	tagPresentation     tag = 0x20500020
	tagPixels           tag = 0x7fe00010
	tagItem             tag = 0xfffee000
	tagSequenceEnd      tag = 0xfffee0dd
	tagPadding          tag = 0xfffcfffc
	tagNone             tag = 0
	groupMeta               = 0x0002 // The group of the elements that describe the file.
	kindSame                = "xs"   // The file or other elements give the type of the value.
	kindStructure           = "!!"   // The element has no type.
	kindSequence            = "SQ"
	kindSigned              = "SS"
	longKinds               = "OB OD OF OL OV OW SQ SV UC UN UR UT UV" // The types with a length of 32 bits.
	kindsWithTwoBytes       = "OW SS US"
	kindsWithFourBytes      = "FL OF SL UL"
	kindsWithEightBytes     = "FD"
)

// group returns the group of an element.
func (t tag) group() uint16 { return uint16(t >> 16) }

// element describes an element.
type element struct {
	kind string // The two letters for the type of the value.
	name string // The name of the property, without spaces.
}

// elementTable has one line for each element: the group and the number, the type, and the description.
//
//go:embed elements.txt
var elementTable string

// elements returns the description of each element that ImageMagick knows.
var elements = sync.OnceValue(func() map[tag]element {
	list := make(map[tag]element, strings.Count(elementTable, "\n"))
	for line := range strings.Lines(elementTable) {
		number, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		kind, description, _ := strings.Cut(rest, " ")
		if t, err := strconv.ParseUint(number, 16, 32); err == nil {
			list[tag(t)] = element{kind, strings.ReplaceAll(description, " ", "")}
		}
	}
	return list
})

// hasKind tells if a list has the type of a value.
//
// Parameters:
//   - list: the types, with a space between them.
//   - kind: the two letters of the type.
func hasKind(list, kind string) bool {
	return kind[0] > ' ' && kind[1] > ' ' && strings.Contains(list, kind)
}
