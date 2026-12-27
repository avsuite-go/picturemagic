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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// header has the contents of the chunk IHDR.
type header struct {
	width, height int
	depth         int
	colorType     uint8
	interlaced    bool
	difference    bool // Red and blue are differences from green. Only an MNG file can have this.
}

// typeNames has the names of the types that the reader gives in a property.
var typeNames = map[uint8]string{
	typeGray: "Grayscale", typeRGB: "Truecolor", typePalette: "Indexed", typeGrayAlpha: "GrayAlpha", typeRGBA: "RGBA",
}

// parseHeader reads the chunk IHDR.
//
// Parameters:
//   - data: the contents of the chunk.
//   - inside: the image is in an MNG file, which permits more filters.
func parseHeader(data []byte, inside bool) (h header, err error) {
	if len(data) != 13 {
		return h, fmt.Errorf("a header with %d bytes: %w", len(data), format.ErrCorrupt)
	}
	width, height := binary.BigEndian.Uint32(data), binary.BigEndian.Uint32(data[4:])
	h = header{int(width), int(height), int(data[8]), data[9], data[12] == 1, false}
	filter := data[11]
	if inside && filter == 64 && (h.colorType == typeRGB || h.colorType == typeRGBA) {
		filter, h.difference = 0, true
	}
	possible := false
	switch h.colorType {
	case typeGray:
		possible = h.depth == 1 || h.depth == 2 || h.depth == 4 || h.depth == 8 || h.depth == 16
	case typePalette:
		possible = h.depth == 1 || h.depth == 2 || h.depth == 4 || h.depth == 8
	case typeRGB, typeGrayAlpha, typeRGBA:
		possible = h.depth == 8 || h.depth == 16
	}
	if !possible || width == 0 || height == 0 || width|height > 1<<31-1 || data[10]|filter != 0 || data[12] > 1 {
		return h, fmt.Errorf("the header has values that are not possible: %w", format.ErrCorrupt)
	}
	return h, nil
}

// samples returns the number of samples of a pixel in the file.
func (h *header) samples() int {
	switch h.colorType {
	case typeRGB:
		return 3
	case typeGrayAlpha:
		return 2
	case typeRGBA:
		return 4
	default:
		return 1
	}
}

// passes returns the passes of the file.
func (h *header) passes() []pass {
	if h.interlaced {
		return adam7
	}
	return whole
}

// rowSize returns the number of bytes of a row without the byte for the filter.
//
// Parameters:
//   - width: the number of pixels.
func (h *header) rowSize(width int) int {
	return int((int64(width)*int64(h.samples()*h.depth) + 7) / 8)
}

// step returns the number of bytes from a pixel to the next pixel. It is 1 or more.
func (h *header) step() int { return max(1, h.samples()*h.depth/8) }

// single has the value of a chunk that can be one time before the pixels and one time after them. The last value has priority.
type single[V any] struct {
	value V
	set   bool // There is a value.
	late  bool // The value is from a chunk after the pixels.
}

// add sets the value, but not if it is there from a chunk at the same position.
//
// Parameters:
//   - value: the value.
//   - late: tells that the chunk is after the pixels.
func (s *single[V]) add(value V, late bool) {
	if !s.set || late && !s.late {
		*s = single[V]{value, true, late}
	}
}

// decoder reads one file.
type decoder struct {
	o *format.DecodeOptions
	header
	ignoreChecksums bool
	skipProfiles    string // The profiles that the user does not want.

	before, after []chunk  // The chunks before and after the pixels that change the image immediately.
	pixels        [][]byte // The contents of the chunks IDAT.

	colors      colorInfo
	palette     []byte   // Red, green and blue for each color.
	paletteRead bool     // There is a chunk PLTE, which is possibly not correct.
	transparent []byte   // The contents of the chunk tRNS, or nil.
	background  []uint16 // Red, green and blue with 16 bits, or nil.
	resolution  []byte   // The contents of the chunk pHYs, or nil.
	offset      []byte   // The contents of the chunk oFFs, or nil.
	time        single[string]
	exif        single[[]byte]
	texts       []text
	textSize    int // The number of bytes of all texts.

	frames   *frames // The frames of an APNG file, or nil if the format is PNG or MNG.
	included bool    // The image from the chunks IDAT is the first frame.

	shared            *shared      // The chunks of the animation, or nil for a PNG file.
	defaultBackground raster.Color // The background of an image in an animation without a chunk for it.
}

// newDecoder returns a decoder with the settings of the user.
func newDecoder(o *format.DecodeOptions) *decoder {
	d := &decoder{o: o}
	d.skipProfiles, _ = o.Defines.Get("profile:skip")
	ignore, _ := o.Defines.Get("png:ignore-crc")
	d.ignoreChecksums, _ = strconv.ParseBool(ignore)
	return d
}

// decode reads a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Size() < smallest || string(s.Next(len(signature))) != signature {
		return nil, fmt.Errorf("there is no signature, or the file is too short: %w", format.ErrCorrupt)
	}
	m, err := newDecoder(o).decode(s)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// decode reads an image. The file must be at the chunk IHDR. After the call, it is after the chunk IEND.
func (d *decoder) decode(s *format.Source) (*raster.Image, error) {
	if err := d.chunks(s); err != nil {
		return nil, err
	}
	return d.image()
}

// chunks reads all chunks. A chunk that is necessary for the pixels must be correct. The reader ignores other chunks if they are
// not correct or not at the usual position.
func (d *decoder) chunks(s *format.Source) error {
	finished := false // There was a chunk after the pixels.
	for first := true; ; first = false {
		c, err := readChunk(s, d.ignoreChecksums)
		switch {
		case err != nil:
			return err
		case c.damaged && c.critical():
			return fmt.Errorf("the checksum of the chunk %s is wrong: %w", c.name, format.ErrCorrupt)
		case first != (c.name == "IHDR"):
			return fmt.Errorf("the chunk %s is not at a correct position: %w", c.name, format.ErrCorrupt)
		}
		finished = finished || d.pixels != nil && c.name != "IDAT"
		switch c.name {
		case "IHDR":
			d.header, err = parseHeader(c.data, d.shared != nil)
		case "PLTE":
			err = d.addPalette(c.data)
		case "IDAT":
			if d.colorType == typePalette && d.palette == nil {
				return fmt.Errorf("there is no palette: %w", format.ErrCorrupt)
			}
			if d.pixels == nil && d.frames != nil {
				d.included = len(d.frames.list) > 0
			}
			if !finished {
				d.pixels = append(d.pixels, c.data)
			}
		case "IEND":
			if d.pixels == nil {
				return fmt.Errorf("there are no pixels: %w", format.ErrCorrupt)
			}
			return nil
		default:
			if c.critical() {
				return fmt.Errorf("the chunk %s is not known: %w", c.name, format.ErrCorrupt)
			}
			err = d.ancillary(c, finished)
		}
		if err != nil {
			return err
		}
	}
}

// ancillary reads a chunk that is not necessary for the pixels.
//
// Parameters:
//   - c: the chunk.
//   - late: tells that the chunk is after the pixels.
func (d *decoder) ancillary(c chunk, late bool) error {
	if d.frames != nil && (c.name == "acTL" || c.name == "fcTL" || c.name == "fdAT") {
		if err := d.frames.add(d, c); err != nil {
			return err
		}
	}
	switch c.name {
	case "iTXt", "orNT", "vpAg", "caNv", "acTL", "exIf":
		// ImageMagick examines these chunks itself. It ignores a wrong checksum.
		if len(c.data) > largestText {
			return nil
		}
		if late {
			d.after = append(d.after, c)
		} else {
			d.before = append(d.before, c)
		}
		return d.countText(len(c.data))
	}
	if c.damaged && c.name != "iCCP" { // Also libpng uses a profile before it examines the checksum.
		return nil
	}
	switch c.name { // These chunks can be before or after the pixels.
	case "tEXt":
		return d.addText(parseText(c.data))
	case "zTXt":
		if t, ok := parseCompressedText(c.data); ok {
			return d.addText(t)
		}
	case "tIME":
		if time := formatTime(c.data); time != "" {
			d.time.add(time, late)
		}
	case "eXIf":
		if start := string(c.data[:min(2, len(c.data))]); start == "MM" || start == "II" {
			d.exif.add(c.data, late)
		}
	}
	if late {
		return nil
	}
	switch c.name {
	case "tRNS":
		d.addTransparent(c.data)
	case "bKGD":
		d.addBackground(c.data)
	case "pHYs":
		if len(c.data) == 9 && d.resolution == nil {
			d.resolution = c.data
		}
	case "oFFs":
		if len(c.data) == 9 && d.offset == nil {
			d.offset = c.data
		}
	}
	if !d.paletteRead {
		switch c.name {
		case "gAMA":
			d.colors.addGamma(c.data)
		case "cHRM":
			d.colors.addPoints(c.data)
		case "sRGB":
			d.colors.addStandard(c.data)
		case "iCCP":
			if !format.IsMember("ICC", d.skipProfiles) {
				d.colors.addProfile(c.data, d.colorType)
			}
		}
	}
	return nil
}

// addText adds a text of the file.
func (d *decoder) addText(t text) error {
	d.texts = append(d.texts, t)
	return d.countText(len(t.value))
}

// countText stops a small file that expands to very large texts.
func (d *decoder) countText(size int) error {
	if d.textSize += size; d.textSize > largestTextsTotal {
		return fmt.Errorf("texts with more than %d bytes: %w", largestTextsTotal, format.ErrLimit)
	}
	return nil
}

// addPalette reads the chunk PLTE. A file without a palette type can also have it, and the reader then only counts the colors.
func (d *decoder) addPalette(data []byte) error {
	if d.paletteRead {
		return fmt.Errorf("there are two palettes: %w", format.ErrCorrupt)
	}
	if d.pixels != nil {
		return nil
	}
	d.paletteRead = true
	if d.colorType&bitColor == 0 {
		return nil
	}
	limit := 3 * 256
	if d.shared != nil && len(data) == 0 && d.colorType == typePalette { // An empty palette selects that of the animation.
		data, d.transparent = d.shared.palette, d.shared.alphas
		if len(d.transparent) > len(data)/3 {
			d.transparent = nil
		}
	} else {
		d.transparent = nil // It must be after the palette.
	}
	if len(data) == 0 || len(data) > limit || len(data)%3 != 0 {
		if d.colorType != typePalette {
			return nil
		}
		return fmt.Errorf("a palette with %d bytes: %w", len(data), format.ErrCorrupt)
	}
	if d.colorType == typePalette {
		limit = 3 << d.depth
	}
	d.palette = data[:min(len(data), limit)]
	return nil
}

// addTransparent reads the chunk tRNS. It has the alpha values of the palette, or one transparent color.
func (d *decoder) addTransparent(data []byte) {
	correct := false
	switch d.colorType {
	case typeGray:
		correct = len(data) == 2
	case typeRGB:
		correct = len(data) == 6
	case typePalette:
		correct = len(data) > 0 && len(data) <= len(d.palette)/3
	}
	if correct && d.transparent == nil {
		d.transparent = data
	}
}

// addBackground reads the chunk bKGD. It has an index into the palette, or a color with the depth of the file.
func (d *decoder) addBackground(data []byte) {
	if d.background != nil {
		return
	}
	if d.colorType == typePalette {
		if len(data) == 1 && 3*int(data[0]) < len(d.palette) {
			c := d.palette[3*int(data[0]):]
			d.background = []uint16{257 * uint16(c[0]), 257 * uint16(c[1]), 257 * uint16(c[2])}
		}
		return
	}
	n := 1 + int(d.colorType&bitColor) // The number of colors.
	if len(data) != 2*n {
		return
	}
	color := make([]uint16, 3)
	for i := range color {
		v := binary.BigEndian.Uint16(data[2*(i%n):])
		limit := uint16(raster.DepthMax(d.depth))
		if n == 3 {
			limit = max(limit, 255)
		}
		if v > limit {
			return
		}
		if d.depth < 16 {
			v *= 65535 / uint16(raster.DepthMax(d.depth))
		}
		color[i] = v
	}
	d.background = color
}

// formatTime returns the text for the chunk tIME, or an empty text if the time is not possible.
func formatTime(data []byte) string {
	if len(data) != 7 {
		return ""
	}
	month, day, hour, minute, second := data[2], data[3], data[4], data[5], data[6]
	if month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 60 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02dZ", binary.BigEndian.Uint16(data), month, day, hour, minute, second)
}

// hasAlpha tells if the image has an alpha channel.
func (d *decoder) hasAlpha() bool { return d.colorType&bitAlpha != 0 || d.transparent != nil }

// checkTransparent ignores a transparent color that the pixels cannot have.
func (d *decoder) checkTransparent() {
	if d.colorType == typePalette {
		return
	}
	for t := d.transparent; len(t) >= 2; t = t[2:] {
		if uint64(binary.BigEndian.Uint16(t)) > raster.DepthMax(d.depth) {
			d.transparent = nil
			return
		}
	}
}

// image makes the image from the chunks.
func (d *decoder) image() (*raster.Image, error) {
	if d.colors.invalid { // The gamma stays, but not as the contents of a correct chunk.
		d.colors = colorInfo{invalid: true, gamma: d.colors.gamma}
	}
	if d.shared != nil {
		d.inherit(d.shared)
	}
	d.checkTransparent()
	linear := d.colors.exponent() > 0.75
	space := raster.SRGB
	switch gray := d.colorType&bitColor == 0; {
	case gray && linear:
		space = raster.LinearGRAY
	case gray:
		space = raster.GRAY
	case linear:
		space = raster.RGB
	}
	var more []raster.Channel
	if d.hasAlpha() {
		more = append(more, raster.Alpha)
	}
	if d.colorType == typePalette {
		more = append(more, raster.Index)
	}
	r, err := newRowReader(&d.header, d.pixels)
	if err != nil {
		return nil, err
	}
	m, err := d.o.NewImage(d.width, d.height, space, more...)
	if err != nil {
		return nil, err
	}
	if d.shared != nil {
		m.Page = d.shared.page
	}
	if err := d.immediate(m, d.before); err != nil {
		return nil, err
	}
	d.metadata(m, linear)
	if err := d.read(m, r); err != nil {
		return nil, err
	}
	if err := d.immediate(m, d.after); err != nil {
		return nil, err
	}
	d.setTexts(m)
	d.setProperties(m)
	return m, nil
}

// immediate applies the chunks that ImageMagick examines itself.
func (d *decoder) immediate(m *raster.Image, chunks []chunk) error {
	sizes := map[string]int{"orNT": 1, "vpAg": 9, "caNv": 16}
	for _, c := range chunks {
		if wanted := sizes[c.name]; wanted != 0 && len(c.data) != wanted {
			return fmt.Errorf("the chunk %s has %d bytes: %w", c.name, len(c.data), format.ErrCorrupt)
		}
		number := func(i int) uint32 { return binary.BigEndian.Uint32(c.data[4*i:]) }
		switch c.name {
		case "iTXt":
			if t, ok := parseInternationalText(c.data); ok {
				if err := d.countText(len(t.value)); err != nil {
					return err
				}
				setInternational(m, t)
			}
		case "acTL":
			m.Properties.Set("png:acTL", "chunk was found")
		case "exIf":
			setExif(m, c.data)
		case "orNT":
			m.Orientation = raster.OrientationUnknown
			if c.data[0] <= uint8(raster.LeftBottom) {
				m.Orientation = raster.Orientation(c.data[0])
			}
		case "vpAg":
			if c.data[8] == 0 {
				m.Page.Width, m.Page.Height = int(number(0)), int(number(1))
			}
		case "caNv":
			m.Page = raster.Page{Width: int(number(0)), Height: int(number(1)), X: int(int32(number(2))), Y: int(int32(number(3)))}
		}
	}
	return nil
}

// setExif sets the Exif profile. The profile of an image has a prefix that the chunk does not have.
func setExif(m *raster.Image, data []byte) {
	const prefix = "Exif\x00\x00"
	if len(data) < len(prefix) {
		return
	}
	if !bytes.HasPrefix(data, []byte(prefix)) {
		data = append([]byte(prefix), data...)
	}
	m.SetProfile("exif", data)
}

// metadata sets the fields of the image from the chunks before the pixels.
//
// Parameters:
//   - m: the image.
//   - linear: tells that the samples are proportional to light.
func (d *decoder) metadata(m *raster.Image, linear bool) {
	m.Depth, m.Compression, m.Interlace = d.depth, raster.CompressionZip, raster.InterlaceNone
	if d.interlaced {
		m.Interlace = raster.InterlacePNG
	}
	c, gray := &d.colors, d.colorType&bitColor == 0
	if gray {
		m.Intent = raster.IntentUnknown
	}
	intent, known := knownIntent(c.profile)
	if _, preserve := d.o.Defines.Get("png:preserve-iCCP"); c.profile != nil && (!known || preserve) {
		m.SetProfile("icc", c.profile)
	} else if c.profile == nil && c.standard {
		intent, known = intents[c.intent], true
	}
	if known && m.Intent == raster.IntentUnknown {
		m.Intent = intent
	}
	if d.shared != nil && m.Intent == raster.IntentUnknown {
		m.Intent = d.shared.intent
	}
	if c.gamma != 0 {
		m.Gamma = c.exponent()
	}
	if c.points != nil {
		m.Chromaticities = c.points.primaries()
	}
	if linear {
		m.Intent, m.Chromaticities = raster.IntentUnknown, nil
	}
	if d.offset != nil {
		m.Page.X, m.Page.Y = int(int32(binary.BigEndian.Uint32(d.offset))), int(int32(binary.BigEndian.Uint32(d.offset[4:])))
	}
	if d.shared != nil { // The position in the animation has priority.
		m.Page.X, m.Page.Y = d.shared.page.X, d.shared.page.Y
		if m.Background = d.defaultBackground; d.shared.background != nil {
			m.Background = *d.shared.background
		}
	}
	if d.resolution != nil {
		x, y := binary.BigEndian.Uint32(d.resolution), binary.BigEndian.Uint32(d.resolution[4:])
		m.Resolution.X, m.Resolution.Y = float64(x), float64(y)
		if d.resolution[8] == 1 { // The file has the number of pixels per meter.
			m.Resolution = raster.Resolution{X: float64(x) / 100, Y: float64(y) / 100, Unit: raster.PixelsPerCentimeter}
		}
	}
	if b := d.background; b != nil {
		m.Background = raster.Color{Red: float32(b[0]), Green: float32(b[1]), Blue: float32(b[2]), Alpha: raster.Max}
	}
	switch {
	case d.colorType == typePalette:
		m.Depth = 8
	case d.colorType == typeGrayAlpha:
		m.Type = raster.GrayscaleAlpha
	case d.transparent != nil: // The type of the pixels is not clear.
	case gray:
		m.Type = raster.Grayscale
	default:
		m.Type = raster.TrueColor
	}
}

// setTexts adds the texts and the Exif profile to the image. A text can be a profile.
func (d *decoder) setTexts(m *raster.Image) {
	if d.exif.set {
		setExif(m, d.exif.value)
	}
	profiles := 0
	for _, t := range d.texts {
		if len(t.key) >= len(rawProfilePrefix) && t.key[:len(rawProfilePrefix)] == rawProfilePrefix {
			if name := t.key[len(rawProfilePrefix):]; !format.IsMember(name, d.skipProfiles) {
				m.SetProfile(name, parseRawProfile(t.value))
				profiles++
			}
			continue
		}
		switch strings.ToLower(t.key) {
		case "density", "units":
			if d.resolution != nil {
				continue
			}
		case "version", "width":
			t.key = propertyPrefix + t.key
		}
		setText(m, t)
	}
	if len(d.texts) > 0 {
		m.Properties.Set("png:text", fmt.Sprintf("%d tEXt/zTXt/iTXt chunks were found", len(d.texts)))
	}
	if profiles > 0 {
		m.Properties.Set("png:text-encoded profiles", fmt.Sprintf("%d were found", profiles))
	}
}

// setProperties adds the properties that describe the file.
func (d *decoder) setProperties(m *raster.Image) {
	const found = "chunk was found"
	set := func(name, format string, values ...any) {
		m.Properties.Set(propertyPrefix+name, fmt.Sprintf(format, values...))
	}
	m.Properties.Set(propertyOldType, strconv.Itoa(int(d.colorType)))
	m.Properties.Set(propertyOldDepth, strconv.Itoa(d.depth))
	set("IHDR.width,height", "%d, %d", d.width, d.height)
	set("IHDR.bit_depth", "%d", d.depth)
	set("IHDR.color_type", "%d (%s)", d.colorType, typeNames[d.colorType])
	if d.interlaced {
		set("IHDR.interlace_method", "1 (Adam7 method)")
	} else {
		set("IHDR.interlace_method", "0 (Not interlaced)")
	}
	if len(d.palette) > 0 {
		set("PLTE.number_colors", "%d", len(d.palette)/3)
	}
	if d.time.set {
		m.Properties.Set(propertyTime, d.time.value)
	}
	if d.colors.points != nil {
		set("cHRM", found+" (see Chromaticity, above)")
	}
	if d.background != nil {
		set("bKGD", found+" (see Background color, above)")
	}
	if d.colors.profile != nil {
		set("iCCP", found)
	} else if d.colors.standard {
		set("sRGB", "intent=%d (%s)", d.colors.intent, intentNames[d.colors.intent])
	}
	if d.transparent != nil {
		set("tRNS", found)
	}
	if d.colors.gamma != 0 && !d.colors.invalid && !d.colors.inherited {
		set("gAMA", "gamma=%s (See Gamma, above)", significant(m.Gamma, 8))
	}
	if d.resolution != nil {
		x, y := binary.BigEndian.Uint32(d.resolution), binary.BigEndian.Uint32(d.resolution[4:])
		set("pHYs", "x_res=%d, y_res=%d, units=%d", x, y, d.resolution[8])
	}
	if d.offset != nil {
		set("oFFs", "x_off=%d, y_off=%d", m.Page.X, m.Page.Y)
	}
	p := m.Page
	if p.Width != 0 && p.Width != d.width || p.Height != 0 && p.Height != d.height || p.X != 0 || p.Y != 0 {
		set("caNv", "width=%d, height=%d, x_offset=%d, y_offset=%d", p.Width, p.Height, p.X, p.Y)
	}
}

// significant returns a number in the same way as the format "%g" of the language C.
//
// Parameters:
//   - v: the number.
//   - digits: the highest number of digits.
func significant(v float64, digits int) string { return strconv.FormatFloat(v, 'g', digits, 64) }

// rowReader gives the rows of a file one after the other. For each pass it uses the same memory.
type rowReader struct {
	*header
	source   io.Reader
	row, up  []byte // The current row and the row above it. The first byte is the filter.
	expanded []byte // A copy of the samples, if they have less than 8 bits or if they are differences.
}

// newRowReader starts to read the pixels. It returns an error if the data cannot be sufficient for the size of the image.
//
// Parameters:
//   - h: the header.
//   - parts: the contents of the chunks IDAT.
func newRowReader(h *header, parts [][]byte) (*rowReader, error) {
	size := int64(0)
	readers := make([]io.Reader, len(parts))
	for i, p := range parts {
		readers[i] = bytes.NewReader(p)
		size += int64(len(p))
	}
	// The compression makes data at most 1032 times smaller.
	bits := float64(h.width) * float64(h.height) * float64(h.samples()*h.depth)
	if bits/8 > 1032*float64(size) {
		return nil, fmt.Errorf("%d×%d pixels in %d bytes: %w", h.width, h.height, size, format.ErrCorrupt)
	}
	source, err := zlib.NewReader(io.MultiReader(readers...))
	if err != nil {
		return nil, errors.Join(err, format.ErrCorrupt)
	}
	r := &rowReader{header: h, source: source}
	r.row, r.up = make([]byte, 1+h.rowSize(h.width)), make([]byte, 1+h.rowSize(h.width))
	if h.depth < 8 {
		r.expanded = make([]byte, h.width)
	} else if h.difference {
		r.expanded = make([]byte, h.rowSize(h.width))
	}
	return r, nil
}

// start prepares the next pass. The row above the first row has only zeros.
func (r *rowReader) start() { clear(r.up) }

// next returns the samples of the next row. Samples with less than 8 bits have one byte each.
//
// Parameters:
//   - columns: the number of pixels in the row.
func (r *rowReader) next(columns int) ([]byte, error) {
	size := r.rowSize(columns)
	row := r.row[:1+size]
	if _, err := io.ReadFull(r.source, row); err != nil {
		return nil, fmt.Errorf("the pixels are not complete: %w", errors.Join(err, format.ErrCorrupt))
	}
	if !unfilter(row[0], row[1:], r.up[1:], r.step()) {
		return nil, fmt.Errorf("the filter %d of a row: %w", row[0], format.ErrCorrupt)
	}
	r.row, r.up = r.up, r.row
	if r.depth < 8 {
		expandBits(r.expanded[:columns], row[1:], r.depth)
		return r.expanded[:columns], nil
	}
	if r.difference {
		copy(r.expanded, row[1:])
		addGreen(r.expanded[:size], r.step(), r.depth)
		return r.expanded[:size], nil
	}
	return row[1:], nil
}

// read reads the pixels.
func (d *decoder) read(m *raster.Image, r *rowReader) error {
	convert := d.converter(m)
	n := len(m.Channels())
	line := make([]float32, d.width*n)
	for _, p := range d.passes() {
		columns, rows := p.size(d.width, d.height)
		if columns == 0 {
			continue
		}
		r.start()
		for y := range rows {
			src, err := r.next(columns)
			if err != nil {
				return err
			}
			dst := m.Row(p.y + y*p.stepY)
			if !d.interlaced {
				if err := convert(dst, src); err != nil {
					return err
				}
				continue
			}
			if err := convert(line[:columns*n], src); err != nil {
				return err
			}
			for x := range columns {
				copy(dst[(p.x+x*p.stepX)*n:][:n], line[x*n:])
			}
		}
	}
	return nil
}

// converter returns a function that changes the samples of a row in the file to pixels of the image.
func (d *decoder) converter(m *raster.Image) func(dst []float32, src []byte) error {
	if d.colorType == typePalette {
		return d.paletteConverter(m)
	}
	_, swap := d.o.Defines.Get("png:swap-bytes")
	unpack := raster.Layout{Depth: d.depth, LittleEndian: swap && d.depth == 16}.Unpacker()
	if d.transparent == nil {
		return func(dst []float32, src []byte) error {
			unpack(dst, src)
			return nil
		}
	}
	// One color is transparent. The image has a sample for alpha, but the file has not.
	n := d.samples()
	key, line := make([]float32, n), make([]float32, n*d.width)
	for i := range key {
		key[i] = raster.FromRange(uint64(binary.BigEndian.Uint16(d.transparent[2*i:])), raster.DepthMax(d.depth))
	}
	return func(dst []float32, src []byte) error {
		line := line[:len(dst)/(n+1)*n]
		unpack(line, src)
		for ; len(line) >= n; dst, line = dst[n+1:], line[n:] {
			same := true
			for i, v := range line[:n] {
				dst[i] = v
				same = same && v == key[i]
			}
			if dst[n] = raster.Max; same {
				dst[n] = 0
			}
		}
		return nil
	}
}

// paletteConverter makes the palette of the image, and returns a function that changes indexes to pixels.
func (d *decoder) paletteConverter(m *raster.Image) func(dst []float32, src []byte) error {
	n := len(m.Channels())
	count := len(d.palette) / 3
	table := make([]float32, 0, count*n) // The pixel for each index.
	m.Palette = make([]raster.Color, count)
	for i := range m.Palette {
		c := d.palette[3*i:]
		color := raster.Color{Red: raster.From8(c[0]), Green: raster.From8(c[1]), Blue: raster.From8(c[2]), Alpha: raster.Max}
		if i < len(d.transparent) {
			color.Alpha = raster.From8(d.transparent[i])
		}
		m.Palette[i] = color
		table = append(table, color.Red, color.Green, color.Blue)
		if d.hasAlpha() {
			table = append(table, color.Alpha)
		}
		table = append(table, float32(i))
	}
	return func(dst []float32, src []byte) error {
		for x, index := range src {
			if int(index) >= count {
				return fmt.Errorf("the color %d in a palette with %d colors: %w", index, count, format.ErrCorrupt)
			}
			copy(dst[x*n:][:n], table[int(index)*n:])
		}
		return nil
	}
}
