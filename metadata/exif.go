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

// Changed: ported to Go from MagickCore/property.c and MagickCore/profile.c in ImageMagick 7.1.2-39.

package metadata

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// These are the numbers of some tags.
const (
	tagWidth       = 0x0100
	tagHeight      = 0x0101
	tagOrientation = 0x0112
	tagResolutionX = 0x011a
	tagResolutionY = 0x011b
	tagUnit        = 0x0128
	tagWhitePoint  = 0x013e
	tagPrimaries   = 0x013f
	tagExif        = 0x8769 // The position of the directory with the camera data.
	tagGPS         = 0x8825 // The position of the directory with the place on the earth.
	tagPixelWidth  = 0xa002
	tagPixelHeight = 0xa003
	tagInterop     = 0xa005
	tagGamma       = 0xa500
	gpsBase        = 0x10000
	tagLatitude    = gpsBase + 2
	tagLongitude   = gpsBase + 4
	tagTime        = gpsBase + 7
)

// These are the formats of a value.
const (
	formatByte = 1 + iota
	formatText
	formatShort
	formatLong
	formatRational
	formatSignedByte
	formatUndefined
	formatSignedShort
	formatSignedLong
	formatSignedRational
	formatFloat
	formatDouble
)

// sizes has the number of bytes of one component for each format.
var sizes = [...]int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8}

const (
	headerSize = 8
	entrySize  = 12
	maxDepth   = 14   // The maximum number of directories that wait.
	maxText    = 4095 // The longest text of a list of numbers.
)

// exifData is the part of an Exif profile after its name. It has the structure of a TIFF file.
type exifData struct {
	data  []byte
	order binary.ByteOrder
}

// findExif returns the Exif data in a profile. The second result is false if there are none.
//
// Parameters:
//   - profile: the profile. Its name at the start is optional.
func findExif(profile []byte) (exifData, bool) {
	data := profile
	if !bytes.HasPrefix(data, []byte("II")) && !bytes.HasPrefix(data, []byte("MM")) {
		_, data, _ = bytes.Cut(profile, []byte("Exif\x00\x00"))
	}
	if len(data) < 2*headerSize {
		return exifData{}, false
	}
	e := exifData{data, binary.LittleEndian}
	switch string(data[:2]) {
	case "II":
	case "MM":
		e.order = binary.BigEndian
	default:
		return exifData{}, false
	}
	return e, e.order.Uint16(data[2:]) == 42
}

// tag is one value in the Exif data. A change of the bytes changes the profile.
type tag struct {
	number    int
	format    int
	count     int    // The number of components.
	entry     []byte // The entry in the directory.
	value     []byte // It has 4 bytes or more.
	directory int    // The position of the directory.
	thumbnail bool   // The value is about the small image in the data.
}

// place is a directory that the program did not read fully.
type place struct {
	position int
	next     int // The number of the next entry.
	base     int // The number that the program adds to the numbers of the tags.
}

// all calls a function for each tag, until the function returns false. It ignores the parts that are damaged.
func (e exifData) all(yield func(t tag) bool) {
	size := len(e.data)
	long := func(position int) int { return int(int32(e.order.Uint32(e.data[position:]))) }
	inside := func(position int) bool { return position >= 0 && position < size }
	first := long(4)
	if !inside(first) {
		return
	}
	visited := map[int]bool{} // It prevents an endless loop.
	for stack := []place{{position: first}}; len(stack) > 0; {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if d.position > size-2 {
			return
		}
		count := int(e.order.Uint16(e.data[d.position:]))
		end := d.position + 2 + entrySize*count
		for ; d.next < count; d.next++ {
			position := d.position + 2 + entrySize*d.next
			if position > size-entrySize || visited[position] {
				break
			}
			visited[position] = true
			entry := e.data[position:][:entrySize]
			t := tag{number: int(e.order.Uint16(entry)) + d.base, format: int(e.order.Uint16(entry[2:])), count: long(position + 4),
				entry: entry, value: entry[8:], directory: d.position, thumbnail: len(stack) == 2}
			if t.format == 0 || t.format >= len(sizes) || t.count < 0 {
				break
			}
			if n := t.count * sizes[t.format]; n > 4 {
				from := long(position + 8)
				if !inside(from) || n > size-from {
					continue
				}
				t.value = e.data[from:][:n]
			}
			if !yield(t) {
				return
			}
			if t.number != tagExif && t.number != tagInterop && t.number != tagGPS {
				continue
			}
			// The directory in this tag comes next, and then the remaining part of this directory. The order is that of ImageMagick,
			// because the first value of a tag has priority.
			target := int(int32(e.order.Uint32(t.value)))
			if !inside(target) || len(stack) >= maxDepth {
				break
			}
			d.next++
			stack = append(stack, d)
			if isWaiting(stack, target) {
				break
			}
			base := 0
			if t.number == tagGPS {
				base = gpsBase
			}
			stack = append(stack, place{position: target, base: base})
			if end+4 <= size && len(stack) < maxDepth {
				if following := long(end); following != 0 && inside(following) {
					stack = append(stack, place{position: following, base: base})
				}
			}
			break
		}
	}
}

// isWaiting tells if a directory is in a list.
func isWaiting(list []place, position int) bool {
	for _, p := range list {
		if p.position == position {
			return true
		}
	}
	return false
}

// text returns the value of a tag as ImageMagick shows it. The second result is false if there is no value.
//
// Parameters:
//   - order: the order of the bytes.
func (t tag) text(order binary.ByteOrder) (string, bool) {
	size := t.count * sizes[t.format]
	switch t.format {
	case formatByte:
		return printable(t.value[:size]), true
	case formatText, formatUndefined:
		value, _, _ := bytes.Cut(t.value[:size], []byte{0})
		return printable(value), true
	}
	count, separator := t.count, ", "
	if t.format == formatRational && (t.number == tagLatitude || t.number == tagLongitude || t.number == tagTime) {
		// The degrees or hours, the minutes and the seconds. ImageMagick has a different separator for them.
		if count, separator = 3, ","; size < count*sizes[formatRational] {
			return "", false
		}
	}
	var b strings.Builder
	for i := range count {
		if i > 0 {
			b.WriteString(separator)
		}
		b.WriteString(t.component(order, t.value[i*sizes[t.format]:]))
		if b.Len() >= maxText {
			return b.String()[:maxText], true
		}
	}
	return b.String(), true
}

// component returns one number as a text.
//
// Parameters:
//   - order: the order of the bytes.
//   - data: the bytes of the number.
func (t tag) component(order binary.ByteOrder, data []byte) string {
	integer := func(v int64) string { return number.Format(float64(v), 17) }
	switch t.format {
	case formatSignedByte:
		return integer(int64(int8(data[0])))
	case formatShort:
		return integer(int64(order.Uint16(data)))
	case formatSignedShort:
		return integer(int64(int16(order.Uint16(data))))
	case formatLong:
		return integer(int64(order.Uint32(data)))
	case formatSignedLong:
		return integer(int64(int32(order.Uint32(data))))
	case formatRational:
		return integer(int64(order.Uint32(data))) + "/" + integer(int64(order.Uint32(data[4:])))
	case formatSignedRational:
		return integer(int64(int32(order.Uint32(data)))) + "/" + integer(int64(int32(order.Uint32(data[4:]))))
	case formatFloat:
		return number.Format(float64(math.Float32frombits(order.Uint32(data))), 9)
	default:
		return number.Format(math.Float64frombits(order.Uint64(data)), 17)
	}
}

// printable returns bytes as a text. A dot replaces each byte that is not a character of ASCII.
func printable(data []byte) string {
	text := bytes.Clone(data)
	for i, c := range text {
		if c < ' ' || c > '~' {
			text[i] = '.'
		}
	}
	return string(text)
}
