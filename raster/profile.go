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

// Changed: ported to Go from MagickCore/profile.c in ImageMagick 7.1.2-39.

package raster

import (
	"bytes"
	"encoding/binary"
	"iter"
	"slices"
	"strings"
)

// exifPrefix is at the start of each Exif profile. The profiles of some files do not have it.
const exifPrefix = "Exif\x00\x00"

// xmpEnd is the end of an XMP profile. Some programs write other data after it.
const xmpEnd = `<?xpacket end="w"?>`

// SetProfile adds or replaces a profile, and corrects the usual errors of a profile. A reader must use this function. A profile
// with the name "8bim" (from Photoshop) can contain other profiles and the resolution, and the function also adds them.
//
// Parameters:
//   - name: the name of the profile, such as "icc", "exif" or "xmp".
//   - data: the profile. The function does nothing if it is empty.
func (m *Metadata) SetProfile(name string, data []byte) {
	if len(data) == 0 {
		return
	}
	name = m.storeProfile(name, data)
	if name == "8bim" {
		m.resources(data)
		return
	}
	stored, _ := m.Profiles.Get(name)
	m.updateResource(name, stored)
}

// RemoveProfile removes a profile, if it is there. It also removes the copy in a profile of Photoshop.
//
// Parameters:
//   - name: the name of the profile.
func (m *Metadata) RemoveProfile(name string) {
	m.Profiles.Delete(name)
	m.updateResource(strings.ToLower(name), nil)
}

// storeProfile corrects the usual errors of a profile, and adds or replaces it. It returns the name in the table, because some files
// use a different name for an Exif profile.
//
// Parameters:
//   - name, data: refer to [Metadata.SetProfile].
func (m *Metadata) storeProfile(name string, data []byte) string {
	name = strings.ToLower(name)
	switch name {
	case "xmp":
		if before, _, found := bytes.Cut(data, []byte(xmpEnd)); found {
			data = data[:len(before)+len(xmpEnd)]
		}
	case "exif", "app1":
		if start := strings.ToUpper(string(data[:min(2, len(data))])); len(data) > 2 && (start == "MM" || start == "II") {
			data = append([]byte(exifPrefix), data...)
		}
		if len(data) > 4 && strings.EqualFold(string(data[:4]), "exif") {
			name = "exif"
		}
	}
	m.Profiles.Set(name, slices.Clone(data))
	return name
}

// These are the numbers of some parts of a profile of Photoshop.
const (
	ResolutionResource = 0x03ed
	ExifResource       = 0x0422
)

// resourceProfiles has the names of the profiles in a profile of Photoshop.
var resourceProfiles = map[uint16]string{0x0404: "iptc", 0x040f: "icc", ExifResource: "exif", 0x0424: "xmp"}

// resourceNumbers has the numbers of the profiles that agree with their copy in a profile of Photoshop.
var resourceNumbers = map[string]uint16{"iptc": 0x0404, "icc": 0x040f, "xmp": 0x0424}

// updateResource changes or removes the copy of a profile in a profile of Photoshop. It does nothing if there is no copy.
//
// Parameters:
//   - name: the name of the profile, in small letters.
//   - data: the new profile. The value nil removes the copy.
func (m *Metadata) updateResource(name string, data []byte) {
	number, known := resourceNumbers[name]
	if !known {
		return
	}
	block, _ := m.Profiles.Get("8bim")
	block = slices.Clip(block)
	start := 0 // The position of the current part.
	for id, contents := range Resources(block) {
		first := len(block) - cap(contents) // The capacity of the contents continues to the end of the block.
		end := first + len(contents) + len(contents)&1
		if id != number {
			start = end
			continue
		}
		if end > len(block) {
			return
		}
		var part []byte
		if data != nil {
			part = binary.BigEndian.AppendUint32(slices.Clone(block[start:first-4]), uint32(len(data)))
			part = append(append(part, data...), make([]byte, len(data)&1)...)
		}
		m.Profiles.Set("8bim", slices.Concat(block[:start], part, block[end:]))
		return
	}
}

// Resources returns the numbers and the contents of the parts of a profile of Photoshop. It stops at the first part that is damaged.
// A change of the contents changes the profile.
//
// Each part has the text "8BIM", a number, a name, the size of the contents, and the contents. The name and the contents use an
// even number of bytes.
func Resources(data []byte) iter.Seq2[uint16, []byte] {
	return func(yield func(uint16, []byte) bool) {
		for len(data) >= 12 && strings.EqualFold(string(data[:4]), "8BIM") {
			id, name := binary.BigEndian.Uint16(data[4:]), int(data[6])
			data = data[7:]
			if name >= len(data) {
				return
			}
			data = data[name|1:]
			if len(data) < 4 {
				return
			}
			size := int(binary.BigEndian.Uint32(data))
			if data = data[4:]; size > len(data) {
				return
			}
			contents := data[:size]
			data = data[min(size+size&1, len(data)):]
			if !yield(id, contents) {
				return
			}
		}
	}
}

// resources uses the parts of a profile of Photoshop.
func (m *Metadata) resources(data []byte) {
	for id, contents := range Resources(data) {
		if key := resourceProfiles[id]; key != "" && len(contents) > 0 {
			m.storeProfile(key, contents)
		} else if id == ResolutionResource && len(contents) >= 16 {
			m.Resolution = resourceResolution(contents)
		}
	}
}

// resourceResolution returns the resolution in a profile of Photoshop. The profile always has the number of pixels per inch, but
// it also tells which unit the user selected.
func resourceResolution(data []byte) Resolution {
	r := Resolution{
		X:    float64(binary.BigEndian.Uint32(data)) / 65536,
		Y:    float64(binary.BigEndian.Uint32(data[8:])) / 65536,
		Unit: PixelsPerInch,
	}
	if Unit(binary.BigEndian.Uint16(data[4:])) == PixelsPerCentimeter {
		r = Resolution{r.X / 2.54, r.Y / 2.54, PixelsPerCentimeter}
	}
	return r
}
