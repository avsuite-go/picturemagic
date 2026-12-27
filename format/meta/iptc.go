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

// Changed: ported to Go from GetIPTCStream, formatString, formatIPTC and tags in coders/meta.c in ImageMagick 7.1.2-39.

package meta

import (
	"encoding/binary"
	"fmt"
	"strconv"

	"github.com/avsuite-go/picturemagic/raster"
)

// iptcMark is the first byte of each record of an IPTC profile. After it come the dataset, the number and the length.
const iptcMark = 0x1c

// recordNames has the names of the records in the text formats.
var recordNames = map[byte]string{
	5: "Image Name", 7: "Edit Status", 10: "Priority", 15: "Category", 20: "Supplemental Category", 22: "Fixture Identifier",
	25: "Keyword", 30: "Release Date", 35: "Release Time", 40: "Special Instructions", 45: "Reference Service", 47: "Reference Date",
	50: "Reference Number", 55: "Created Date", 60: "Created Time", 65: "Originating Program", 70: "Program Version",
	75: "Object Cycle", 80: "Byline", 85: "Byline Title", 90: "City", 92: "Sub-Location", 95: "Province State", 100: "Country Code",
	101: "Country", 103: "Original Transmission Reference", 105: "Headline", 110: "Credit", 115: "Source", 116: "Copyright String",
	120: "Caption", 121: "Image Orientation", 122: "Caption Writer", 131: "Local Caption",
}

// init adds the names of the 20 fields for the user.
func init() {
	for i := range 20 {
		recordNames[byte(200+i)] = "Custom Field " + strconv.Itoa(i+1)
	}
}

// writeIPTC returns the IPTC records of the profile "iptc", or of the profile of Photoshop.
func writeIPTC(m *raster.Image) ([]byte, error) {
	data, found := m.Profiles.Get("iptc")
	if !found {
		var err error
		if data, err = stored("8bim")(m); err != nil {
			return nil, err
		}
	}
	if data = findIPTC(data); len(data) == 0 {
		return nil, fmt.Errorf("%w: iptc", ErrMissing)
	}
	return data, nil
}

// writeIPTCText returns the IPTC records of the profile of Photoshop as text.
func writeIPTCText(m *raster.Image) ([]byte, error) {
	data, err := stored("8bim")(m)
	if err != nil {
		return nil, err
	}
	if data = findIPTC(data); len(data) == 0 {
		return nil, fmt.Errorf("%w: iptc", ErrMissing)
	}
	return appendRecords(nil, data), nil
}

// findIPTC returns the IPTC records in a profile. The result is empty if there are none.
//
// Parameters:
//   - data: an IPTC profile, a profile of Photoshop, or other data that contains the records.
func findIPTC(data []byte) []byte {
	if len(data) < 2 {
		return nil
	}
	if data[0] == iptcMark && data[1] == 2 {
		return data
	}
	for id, contents := range raster.Resources(data) {
		if id == iptcResource {
			return contents
		}
	}
	return scanIPTC(data)
}

// scanIPTC returns the first group of IPTC records in data without a known structure. The first record must have the dataset 2 and the
// number 0. As in ImageMagick, the end of the data can be missing in the last record, and the last byte of the data does not count.
//
// Parameters:
//   - data: the data.
func scanIPTC(data []byte) []byte {
	last := len(data) - 1
	for start := 0; ; {
		for start < last && data[start] != iptcMark {
			start++
		}
		if start >= last {
			return nil
		}
		// A different record at the start is not the start of the group.
		if start+1 < last && data[start+1] != 2 {
			start += 2
			continue
		}
		if start+2 < last && data[start+2] != 0 {
			start += 3
			continue
		}
		end := start
		for end < last && data[end] == iptcMark {
			next, complete := skipRecord(data, end)
			if end = next; !complete {
				break
			}
		}
		return data[start:end]
	}
}

// skipRecord returns the position after an IPTC record. The second result tells if the record is complete.
//
// Parameters:
//   - data: the records.
//   - at: the position of the record.
func skipRecord(data []byte, at int) (int, bool) {
	last := len(data) - 1
	head := 5
	if at+3 < last && data[at+3] >= 0x80 { // The length has 32 bits after this byte.
		head = 8
	}
	if at+head > last {
		return last, false
	}
	size := 0
	for _, c := range data[at+head-min(head-3, 4) : at+head] {
		size = size<<8 | int(c)
	}
	if at += head; size > len(data)-at {
		return at, false
	}
	return at + size, at+size < len(data)
}

// appendRecords adds a line of text for each IPTC record. It stops at the first error.
//
// Parameters:
//   - text: the text before the lines.
//   - data: the records. There can be other data before the first one.
func appendRecords(text, data []byte) []byte {
	for len(data) > 0 && data[0] != iptcMark {
		data = data[1:]
	}
	for len(data) >= 5 && data[0] == iptcMark && data[3] < 0x80 {
		size := int(binary.BigEndian.Uint16(data[3:]))
		if size > len(data)-5 {
			break
		}
		text = fmt.Appendf(text, "%d#%d", data[1], data[2])
		if name := recordNames[data[2]]; name != "" {
			text = append(append(text, '#'), name...)
		}
		text = appendQuoted(append(text, '='), data[5:5+size])
		data = data[5+size:]
	}
	return text
}

// appendQuoted adds a value between quotation marks and the end of the line. Special characters become codes, such as "&#10;".
//
// Parameters:
//   - text: the text before the value.
//   - value: the bytes.
func appendQuoted(text, value []byte) []byte {
	text = append(text, '"')
	for _, c := range value {
		switch {
		case c == '&':
			text = append(text, "&amp;"...)
		case c == '"':
			text = append(text, "&quot;"...)
		case c >= ' ' && c < 0x7f:
			text = append(text, c)
		default:
			text = fmt.Appendf(text, "&#%d;", c)
		}
	}
	return append(text, "\"\n"...)
}
