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

// Changed: ported to Go from coders/jpeg.c in ImageMagick 7.1.2-39.

package jpeg

import (
	"bytes"
	"slices"
	"strconv"
	"strings"

	codec "github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/raster"
)

// collector joins the parts of the metadata, because a file can divide them between several markers.
type collector struct {
	m           *raster.Image
	skipICC     bool
	skipAPP     bool
	skipIPTC    bool
	late        bool // The markers come after the start of the pixels.
	comment     []byte
	icc         []byte
	photoshop   []byte
	application [16][]byte // The other application markers.
}

// setMetadata adds the comments and the profiles of a file to the image.
//
// Parameters:
//   - markers: the markers.
func (c collector) setMetadata(markers []codec.Marker) {
	for _, marker := range markers {
		c.add(marker)
	}
	if c.comment != nil {
		text, _, _ := bytes.Cut(c.comment, []byte{0})
		c.m.Properties.Set("comment", string(text))
	}
	c.m.SetProfile("icc", c.icc)
	c.m.SetProfile("8bim", c.photoshop)
	if c.late { // As in ImageMagick, the other markers have an effect only before the pixels.
		return
	}
	for i, data := range c.application {
		if data != nil {
			c.m.SetProfile("app"+strconv.Itoa(i), data)
		}
	}
}

// add uses the contents of one marker.
func (c *collector) add(marker codec.Marker) {
	data := marker.Data
	if marker.Code == markerComment {
		c.comment = append(c.comment, data...)
		return
	}
	switch index := int(marker.Code) - markerAPP0; index {
	case 0, indexAdobe:
	case indexICC:
		c.addICC(data)
	case indexPhotoshop:
		const size = len(photoshopName)
		if !c.skipIPTC && len(data) > size+11 && hasPrefix(data, photoshopName[:10]) {
			c.photoshop = append(c.photoshop, data[size:]...)
		}
	case indexEXIF:
		if c.skipAPP {
			return
		}
		// ImageMagick ignores the last character of the name.
		if len(data) >= len(xmpName) && hasPrefix(data, xmpName[:len(xmpName)-2]) {
			if _, profile, found := bytes.Cut(data, []byte{0}); found {
				c.m.SetProfile("xmp", profile)
			}
			return
		}
		c.m.SetProfile("app1", data)
	default:
		if !c.skipAPP {
			c.application[index] = append(c.application[index], data...)
		}
	}
}

// addICC uses the contents of an APP2 marker, which has a part of a color profile or the list of the pictures in an MPO file.
func (c *collector) addICC(data []byte) {
	const numbers = 2 // The number of the part and the number of parts.
	switch {
	case c.skipICC || len(data) <= len(iccName)+numbers:
	case hasPrefix(data, iccName):
		c.icc = append(c.icc, data[len(iccName)+numbers:]...)
	case hasPrefix(data, mpfName):
		c.m.SetProfile("mpf", data[len(iccName):])
	}
}

// hasPrefix tells if data starts with a text. The function ignores the case of the letters.
func hasPrefix(data []byte, text string) bool {
	return len(data) >= len(text) && strings.EqualFold(string(data[:len(text)]), text)
}

// These are the largest contents of a marker, without and with the text at its start.
const (
	maxMarker    = 65533
	maxICC       = 65519
	maxPhotoshop = 65500
)

// writeMetadata writes the comment and the profiles of an image.
//
// Parameters:
//   - e: the encoder. No row can be in it.
//   - m: the image.
func writeMetadata(e *codec.Encoder, m *raster.Image) error {
	var err error
	write := func(index int, parts ...[]byte) {
		if err == nil {
			err = e.WriteMarker(uint8(markerAPP0+index), slices.Concat(parts...))
		}
	}
	comment, _ := m.Properties.Get("comment")
	comment, _, _ = strings.Cut(comment, "\x00")
	for part := range slices.Chunk([]byte(comment), maxMarker) {
		write(markerComment-markerAPP0, part)
	}
	// The profiles are in alphabetical order, as in ImageMagick.
	profiles := map[string][]byte{}
	var names []string
	for name, data := range m.Profiles.All {
		name = strings.ToLower(name)
		names = append(names, name)
		profiles[name] = data
	}
	slices.Sort(names)
	for _, name := range names {
		data := profiles[name]
		switch {
		case strings.HasPrefix(name, "app"):
			if index, _ := strconv.Atoi(name[3:]); index >= 0 && index < 16 {
				for part := range slices.Chunk(data, maxMarker) {
					write(index, part)
				}
			}
		case name == "exif" && len(data) <= maxMarker:
			write(indexEXIF, data)
		case name == "xmp" && len(xmpName)+len(data) <= maxMarker:
			write(indexEXIF, []byte(xmpName), data)
		case name == "icc" && len(data) <= 255*maxICC:
			count, number := byte((len(data)+maxICC-1)/maxICC), byte(0)
			for part := range slices.Chunk(data, maxICC) {
				number++
				write(indexICC, []byte(iccName), []byte{number, count}, part)
			}
		case name == "8bim", name == "iptc" && profiles["8bim"] == nil:
			writePhotoshop(data, write)
		}
	}
	return err
}

// writePhotoshop writes image resources of Photoshop, or IPTC data as such a resource.
//
// Parameters:
//   - data: the profile.
//   - write: writes a marker.
func writePhotoshop(data []byte, write func(index int, parts ...[]byte)) {
	resources := hasPrefix(data, "8BIM")
	for part := range slices.Chunk(data, maxPhotoshop) {
		header := []byte(photoshopName)
		if !resources {
			header = append(header, "8BIM\x04\x04\x00\x00\x00\x00"...)
			header = append(header, byte(len(part)>>8), byte(len(part)))
		}
		write(indexPhotoshop, header, part, make([]byte, len(part)&1)) // The size of a resource is even.
	}
}
