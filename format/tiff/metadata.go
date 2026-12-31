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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
	"github.com/avsuite-go/picturemagic/raster"
)

// textTags has the tags with a text, and the names of their properties. The reader sets the properties in this order.
var textTags = []struct {
	id   uint16
	name string
}{
	{tagArtist, "tiff:artist"},
	{tagCopyright, "tiff:copyright"},
	{tagDateTime, "tiff:timestamp"},
	{tagDocumentName, "tiff:document"},
	{tagHostComputer, "tiff:hostcomputer"},
	{tagDescription, "comment"},
	{tagMake, "tiff:make"},
	{tagModel, "tiff:model"},
	{tagImageID, "tiff:image-id"},
	{tagPageName, "label"},
	{tagSoftware, "tiff:software"},
	{tagKodak33423, "tiff:kodak-33423"},
	{tagKodak36867, "tiff:kodak-36867"},
}

// profileTags has the tags with a profile, and the names of the profiles.
var profileTags = []struct {
	id   uint16
	name string
}{
	{tagICC, "icc"}, {tagPhotoshop, "8bim"}, {tagIPTC, "iptc"}, {tagXMP, "xmp"},
	{tagMicroscope, "tiff:34118"}, {tagPhotoshopLayers, layersProfile},
}

// photometricNames has the values of the property "tiff:photometric".
var photometricNames = map[int]string{
	whiteIsZero: "min-is-white", blackIsZero: "min-is-black", photoRGB: "RGB", photoIndex: "palette", photoMask: "MASK",
	photoInks: "separated", photoYCbCr: "YCBCR", photoLab: "CIELAB", photoLogL: "CIE Log2(L)", photoLogLuv: "LOGLUV",
}

// subfileNames has the values of the property "tiff:subfiletype".
var subfileNames = map[uint64]string{subfileReduced: "REDUCEDIMAGE", subfilePage: "PAGE", subfileMask: "MASK"}

// compressions has the names of ImageMagick for the methods. The reader uses [raster.CompressionRLE] for all other methods.
var compressions = map[codec.Method]raster.Compression{
	codec.None:       raster.CompressionNone,
	codec.Fax3:       raster.CompressionFax,
	codec.Fax4:       raster.CompressionGroup4,
	codec.LZW:        raster.CompressionLZW,
	codec.Deflate:    raster.CompressionZip,
	codec.OldDeflate: raster.CompressionZip,
	codec.JPEG:       raster.CompressionJPEG,
	codec.WebP:       raster.CompressionWebP,
	codec.LERC:       raster.CompressionLERC,
	codec.LZMA:       raster.CompressionLZMA,
	codec.Zstd:       raster.CompressionZstd,
}

// readMetadata sets the information of an image that is not in its samples.
//
// Parameters:
//   - m: the image.
//   - p: the information from the directory.
//   - defines: the settings of the caller.
func readMetadata(m *raster.Image, p *page, defines *raster.Properties) {
	m.Interlace = raster.InterlaceNone
	if m.Space == raster.GRAY {
		m.Intent = raster.IntentUnknown
	} else if m.Space != raster.SRGB {
		usual := raster.SRGBPrimaries
		m.Chromaticities = &usual
	}
	properties := &m.Properties
	if p.format == formatFloat {
		properties.Set("quantum:format", "floating-point")
	}
	name := photometricNames[p.photometric]
	if name == "" {
		name = "unknown"
	}
	properties.Set("tiff:photometric", name)
	m.LittleEndian = !p.file.BigEndian()
	if m.LittleEndian {
		properties.Set("tiff:endian", "lsb")
	} else {
		properties.Set("tiff:endian", "msb")
	}
	readProfiles(m, p.dir)
	readTexts(properties, p.dir)
	if text, _ := defines.Get("tiff:exif-properties"); !format.IsFalse(text) {
		readPhotoTags(properties, p, tagExif, exifPrefix, exifTags)
	}
	if text, _ := defines.Get("tiff:gps-properties"); !format.IsFalse(text) {
		readPhotoTags(properties, p, tagGPS, gpsPrefix, gpsTags)
	}
	readGeometry(m, p.dir)
	var ok bool
	if m.Compression, ok = compressions[p.method]; !ok {
		m.Compression = raster.CompressionRLE
	}
	if sampling := p.dir.Find(tagYCbCrSubsampling); sampling != nil && p.method == codec.JPEG {
		x, _ := sampling.Integer(0)
		y, _ := sampling.Integer(1)
		properties.Set("jpeg:sampling-factor", fmt.Sprintf("%dx%d", x, y))
	}
	if p.rowsPerStrip > 0 {
		properties.Set("tiff:rows-per-strip", strconv.Itoa(p.rowsPerStrip))
	}
}

// readTexts sets the properties from the tags with a text.
func readTexts(properties *raster.Properties, d *ifd.Directory) {
	for _, t := range textTags {
		if v := d.Find(t.id); v != nil && v.Count > 0 && v.Type.Size() == 1 {
			text, _, _ := strings.Cut(string(v.Data), "\x00")
			properties.Set(t.name, text)
		}
	}
	kind, ok := d.Find(tagSubfileType).Integer(0)
	if !ok {
		if old, _ := d.Find(tagOldSubfileType).Integer(0); old == 2 || old == 3 {
			kind = old - 1 // The old tag has the values 2 and 3 for a small version and for a page.
		}
	}
	if name := subfileNames[kind]; name != "" {
		properties.Set("tiff:subfiletype", name)
	}
}

// readGeometry sets the resolution, the position, the orientation and the exact colors.
func readGeometry(m *raster.Image, d *ifd.Directory) {
	// The C program uses floating-point numbers with 32 bits for these tags.
	pair := func(a, b uint16) (x, y float64, ok bool) {
		x, first := d.Find(a).Real(0)
		y, second := d.Find(b).Real(0)
		return float64(float32(x)), float64(float32(y)), first && second
	}
	if x, y, ok := pair(tagXResolution, tagYResolution); ok {
		m.Resolution.X, m.Resolution.Y = x, y
	}
	switch integer(d, tagResolutionUnit, 2) {
	case 2:
		m.Resolution.Unit = raster.PixelsPerInch
	case 3:
		m.Resolution.Unit = raster.PixelsPerCentimeter
	}
	if x, y, ok := pair(tagXPosition, tagYPosition); ok {
		pixels := func(v, resolution float64) int {
			return int(max(math.MinInt32, min(math.Ceil(v*resolution-0.5), math.MaxInt32)))
		}
		m.Page.X, m.Page.Y = pixels(x, m.Resolution.X), pixels(y, m.Resolution.Y)
	}
	m.Orientation = raster.TopLeft
	if v := integer(d, tagOrientation, 1); v >= 1 && v <= 8 {
		m.Orientation = raster.Orientation(v)
	}
	readPrimaries(m, d)
}

// readPrimaries sets the exact colors of the components and of white.
func readPrimaries(m *raster.Image, d *ifd.Directory) {
	points := func(id uint16, destination ...*raster.Point) bool {
		t := d.Find(id)
		if v, _ := t.Real(0); v == 0 || t.Count < 2*len(destination) {
			return false
		}
		for i, point := range destination {
			x, _ := t.Real(2 * i)
			y, _ := t.Real(2*i + 1)
			*point = raster.Point{X: float64(float32(x)), Y: float64(float32(y))}
		}
		return true
	}
	c := raster.SRGBPrimaries
	white, colors := points(tagWhitePoint, &c.White), points(tagPrimaries, &c.Red, &c.Green, &c.Blue)
	if white || colors {
		m.Chromaticities = &c
	}
}

// readProfiles sets the profiles.
func readProfiles(m *raster.Image, d *ifd.Directory) {
	for _, p := range profileTags {
		t := d.Find(p.id)
		if t == nil || len(t.Data) < 4 {
			continue
		}
		data := slices.Clone(t.Data)
		if t.Type.Size() == 4 { // The tag of IPTC has integers with 32 bits, but the data are bytes.
			for i := range t.Count {
				v, _ := t.Integer(i)
				binary.LittleEndian.PutUint32(data[4*i:], uint32(v))
			}
		}
		m.SetProfile(p.name, data)
	}
}

// setMetadata adds the tags with the information of an image that is not in its samples.
//
// Parameters:
//   - d: the directory.
//   - index, count: the position of the image in the list, and the length of the list.
func (e *encoder) setMetadata(d *ifd.Directory, index, count int) {
	m, w := e.image, e.file
	if m.Resolution.X > 0 && m.Resolution.Y > 0 {
		unit := map[raster.Unit]uint64{raster.UnitUnknown: 1, raster.PixelsPerInch: 2, raster.PixelsPerCentimeter: 3}[m.Resolution.Unit]
		w.SetIntegers(d, tagResolutionUnit, ifd.Short, unit)
		w.SetRationals(d, tagXResolution, m.Resolution.X)
		w.SetRationals(d, tagYResolution, m.Resolution.Y)
		// The file cannot have negative positions.
		w.SetRationals(d, tagXPosition, float64(max(m.Page.X, 0))/m.Resolution.X)
		w.SetRationals(d, tagYPosition, float64(max(m.Page.Y, 0))/m.Resolution.Y)
	}
	c := m.Chromaticities
	if c == nil && !m.Space.IsGray() {
		c = &raster.SRGBPrimaries
	}
	if c != nil && c.White.X != 0 {
		w.SetRationals(d, tagPrimaries, c.Red.X, c.Red.Y, c.Green.X, c.Green.Y, c.Blue.X, c.Blue.Y)
		w.SetRationals(d, tagWhitePoint, c.White.X, c.White.Y)
	}
	w.SetIntegers(d, tagOrientation, ifd.Short, uint64(max(m.Orientation, raster.TopLeft)))
	e.setProfiles(d)
	e.setTexts(d)

	kind := uint64(0)
	name, found := m.Properties.Get("tiff:subfiletype")
	if found {
		for value, text := range subfileNames {
			if strings.EqualFold(name, text) {
				kind = value
			}
		}
	} else if count > 1 {
		kind = subfilePage
	}
	if e.Name == "PTIF" && index > 0 && kind == 0 {
		kind = subfileReduced
	}
	if kind != 0 {
		w.SetIntegers(d, tagSubfileType, ifd.Long, kind)
	}
	if e.Name != "PTIF" && (count > 1 || !found) {
		w.SetIntegers(d, tagPageNumber, ifd.Short, uint64(index&0xffff), uint64(count&0xffff))
	}
}

// setProfiles adds the profiles.
//
// Parameters:
//   - d: the directory.
func (e *encoder) setProfiles(d *ifd.Directory) {
	for _, p := range profileTags {
		data, _ := e.image.Profiles.Get(p.name)
		if len(data) == 0 || p.id == tagPhotoshopLayers {
			continue // The layers of the file that the caller read can be different from those of the image.
		}
		switch p.id {
		case tagIPTC:
			// ImageMagick always adds from 1 to 4 bytes.
			data = append(slices.Clone(data), make([]byte, 4-len(data)%4)...)
			d.Set(p.id, ifd.Undefined, len(data), data)
		case tagXMP:
			d.Set(p.id, ifd.Byte, len(data), data)
		default:
			d.Set(p.id, ifd.Undefined, len(data), data)
		}
	}
	if e.layers != nil {
		d.Set(tagPhotoshopLayers, ifd.Undefined, len(e.layers), e.layers)
	}
}

// setTexts adds the tags with a text. Most of them come from the settings of the caller, and not from the file that the caller
// read.
//
// Parameters:
//   - d: the directory.
func (e *encoder) setTexts(d *ifd.Directory) {
	for _, t := range textTags {
		var text string
		var found bool
		switch t.id {
		case tagDescription, tagPageName:
			text, found = e.image.Properties.Get(t.name)
		case tagKodak33423, tagKodak36867:
			text, found = e.Defines.Get(strings.TrimPrefix(t.name, "tiff:"))
		case tagImageID:
		default:
			text, found = e.Defines.Get(t.name)
		}
		if found {
			d.SetText(t.id, text)
		}
	}
}
