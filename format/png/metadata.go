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
	"cmp"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/raster"
)

// shortText is the number of bytes from which the writer compresses a text.
const shortText = 128

// encoder writes the chunks before the pixels.
type encoder struct {
	w io.Writer
	m *raster.Image
	*settings
	*plan
	err error // The first error.
}

// chunk writes a chunk, if there was no error before.
func (e *encoder) chunk(name string, parts ...[]byte) {
	if e.err == nil {
		e.err = writeChunk(e.w, name, parts...)
	}
}

// metadata writes all chunks before the pixels.
func (e *encoder) metadata() {
	m := e.m
	interlaced := byte(0)
	if e.interlaced() {
		interlaced = 1
	}
	e.chunk("IHDR", put32(uint32(e.width), uint32(e.height)), []byte{byte(e.plan.depth), e.plan.colorType, 0, 0, interlaced})
	e.colorChunks()
	if exif, _ := m.Profiles.Get("exif"); len(exif) >= 7 && !e.excluded["exif"] {
		e.chunk("eXIf", bytes.TrimPrefix(exif, []byte("Exif\x00\x00")))
	}
	if e.colors != nil {
		e.chunk("PLTE", e.palette())
	}
	if e.transparent != nil {
		e.chunk("tRNS", e.transparent)
	}
	if e.background != nil && !e.excluded["bkgd"] {
		e.chunk("bKGD", e.background)
	}
	if r := &m.Resolution; r.X != 0 && r.Y != 0 && !e.excluded["phys"] {
		e.chunk("pHYs", resolutionData(r))
	}
	if when, found := m.Properties.Get(propertyTime); found && !e.excluded["time"] {
		// ImageMagick examines the text, but it writes the current time.
		var n [6]int
		if _, err := fmt.Sscanf(when, "%d-%d-%dT%d:%d:%d", &n[0], &n[1], &n[2], &n[3], &n[4], &n[5]); err == nil {
			now := time.Now().UTC()
			e.chunk("tIME", put16(uint16(now.Year())), []byte{
				byte(now.Month()), byte(now.Day()), byte(now.Hour()), byte(now.Minute()), byte(now.Second())})
		}
	}
	e.profileTexts()
	e.propertyTexts()
	if m.Orientation != raster.OrientationUnknown {
		e.chunk("orNT", []byte{byte(m.Orientation)})
	}
	p := m.Page
	if p.Width == 0 || p.Height == 0 {
		p.Width, p.Height = e.width, e.height
	}
	if !e.excluded["canv"] &&
		p != (raster.Page{Width: e.width, Height: e.height}) {
		e.chunk("caNv", put32(uint32(p.Width), uint32(p.Height), uint32(int32(p.X)), uint32(int32(p.Y))))
	}
}

// interlaced tells if the file has the rows in several passes.
func (e *encoder) interlaced() bool { return e.plan.interlaced }

// resolutionData returns the contents of the chunk pHYs. The file has the number of pixels per meter.
func resolutionData(r *raster.Resolution) []byte {
	convert, unit := func(v float64) float64 { return v }, byte(1)
	switch r.Unit {
	case raster.PixelsPerInch:
		convert = func(v float64) float64 { return 100 * v / 2.54 }
	case raster.PixelsPerCentimeter:
		convert = func(v float64) float64 { return 100 * v }
	default:
		unit = 0
	}
	number := func(v float64) uint32 { return uint32(max(0, min(convert(v)+0.5, math.MaxInt32))) }
	return append(put32(number(r.X), number(r.Y)), unit)
}

// fixed returns a number of a chunk with color information.
func fixed(v float64) uint32 {
	return uint32(int32(max(math.MinInt32, min(math.Floor(fixedOne*v+.5), math.MaxInt32))))
}

// pointsData returns the contents of the chunk cHRM.
func pointsData(p *raster.Primaries) []byte {
	var data []byte
	for _, point := range []raster.Point{p.White, p.Red, p.Green, p.Blue} {
		data = append(data, put32(fixed(point.X), fixed(point.Y))...)
	}
	return data
}

// colorChunks writes the chunks that tell which colors the samples are. If a value is not possible, it writes none of them.
func (e *encoder) colorChunks() {
	m, c := e.m, colorInfo{}
	name, profile := "icc", []byte(nil)
	for _, name = range []string{"icc", "icm"} {
		if profile, _ = m.Profiles.Get(name); profile != nil {
			break
		}
	}
	intent, standard := m.Intent, e.isStandard(profile)
	if standard && intent == raster.IntentUnknown {
		intent, _ = knownIntent(profile)
	}
	usesProfile := profile != nil && e.writesProfiles()
	if usesProfile && !standard && !e.excluded["iccp"] {
		if c.profile = profile; !isProfile(profile, e.plan.colorType) {
			return
		}
		c.profile = profile[:binary.BigEndian.Uint32(profile)]
	}
	if standard && !usesProfile {
		c.addStandard([]byte{byte(max(0, slices.Index(intents[:], intent)))})
	}
	if !e.excluded["gama"] && !usesProfile && m.Gamma != 0 && (standard || m.Gamma < 0.45 || m.Gamma > 0.46) {
		c.addGamma(put32(fixed(m.Gamma)))
	}
	if p := chromaticities(m); p != nil && !e.excluded["chrm"] && !standard {
		c.addPoints(pointsData(p))
	}
	if c.invalid {
		return
	}
	if c.gammaRead {
		e.chunk("gAMA", put32(c.gamma))
	}
	if c.profile != nil {
		e.chunk("iCCP", []byte(name+"\x00\x00"), deflated(c.profile))
	} else if c.standard {
		e.chunk("sRGB", []byte{c.intent})
	}
	if c.pointRead {
		var data []byte
		for _, v := range c.points {
			data = append(data, put32(uint32(v))...)
		}
		e.chunk("cHRM", data)
	}
}

// isStandard tells if a color profile is for SRGB, and if the writer can omit it.
func (e *encoder) isStandard(profile []byte) bool {
	_, known := knownIntent(profile)
	return known && !e.excluded["srgb"] && !e.preserveProfile
}

// writesProfiles tells if the user permits profiles in the file.
func (e *encoder) writesProfiles() bool {
	return !(e.excluded["text"] && e.excluded["ztxt"]) && !(e.excluded["iccp"] && e.excluded["zccp"])
}

// chromaticities returns the positions of the colors, or nil if the image has none.
func chromaticities(m *raster.Image) *raster.Primaries {
	switch {
	case m.Chromaticities != nil && m.Chromaticities.Red.X == 0:
		return nil
	case m.Chromaticities == nil && m.Space == raster.SRGB:
		return &raster.SRGBPrimaries
	}
	return m.Chromaticities
}

// deflated returns data in the format of zlib.
func deflated(data []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b) // The memory has no write errors.
	w.Write(data)
	w.Close()
	return b.Bytes()
}

// profileTexts writes the profiles as texts with hexadecimal digits. The profile "exif" has its own chunk.
func (e *encoder) profileTexts() {
	if !e.writesProfiles() {
		return
	}
	for name, data := range sorted(&e.m.Profiles) {
		isColor := strings.EqualFold(name, "icc") || strings.EqualFold(name, "icm")
		if isColor && (e.isStandard(data) || e.excluded["iccp"]) || strings.EqualFold(name, "exif") ||
			len(data) > 10 && len(name) >= 10 && strings.EqualFold(name[1:10], "ng-chunk-") {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "\n%s\n%8d", name, len(data))
		for line := range slices.Chunk(data, 36) {
			b.WriteByte('\n')
			b.WriteString(hex.EncodeToString(line))
		}
		b.WriteByte('\n')
		compress := !e.uncompressed && (e.compressed || b.Len() >= shortText)
		e.text(rawProfilePrefix+name[:min(len(name), 62-len(rawProfilePrefix)-1)], b.String(), compress, false)
	}
}

// sorted returns a function that gives the names and the values of a table in alphabetical order.
func sorted[V any](t *raster.Table[V]) func(yield func(string, V) bool) {
	type entry struct {
		name  string
		value V
	}
	var list []entry
	t.All(func(name string, value V) bool {
		list = append(list, entry{name, value})
		return true
	})
	slices.SortStableFunc(list, func(a, b entry) int { return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	return func(yield func(string, V) bool) {
		for _, v := range list {
			if !yield(v.name, v.value) {
				return
			}
		}
	}
}

// resolutionProperties has the properties that the chunk pHYs replaces.
var resolutionProperties = []string{"exif:resolutionunit", "exif:xresolution", "exif:yresolution", "tiff:resolutionunit",
	"tiff:xresolution", "tiff:yresolution", "density", "units"}

// propertyTexts writes the properties of the image as texts.
func (e *encoder) propertyTexts() {
	if e.excluded["text"] && e.excluded["ztxt"] {
		return
	}
	for name, value := range sorted(&e.m.Properties) {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, propertyPrefix) || strings.HasPrefix(lower, "jpeg:") ||
			!e.excluded["phys"] && slices.Contains(resolutionProperties, lower) ||
			e.excluded["date"] && strings.HasPrefix(lower, "date:") {
			continue
		}
		value = untilZero([]byte(value))
		compress := !e.uncompressed && (e.compressed || len(value) >= shortText)
		if e.excluded["text"] {
			compress = true
		} else if e.excluded["ztxt"] {
			compress = false
		}
		international := strings.IndexFunc(value, func(r rune) bool { return r > 127 }) >= 0
		e.text(name, value, compress && value != "", international)
	}
}

// text writes a text. It ignores a name without a permitted character.
//
// Parameters:
//   - name, value: the text.
//   - compress: compress the value.
//   - international: the value is not only ASCII.
func (e *encoder) text(name, value string, compress, international bool) {
	name = keyword(name)
	if name == "" {
		return
	}
	data, method := []byte(value), byte(0)
	if compress {
		data, method = deflated(data), 1
	}
	switch start := []byte(name + "\x00"); {
	case international: // The language and the translated name are empty.
		e.chunk("iTXt", start, []byte{method, 0, 0, 0}, data)
	case compress:
		e.chunk("zTXt", start, []byte{0}, data)
	default:
		e.chunk("tEXt", start, data)
	}
}

// keyword returns a name that a text can have. It has at most 79 characters of Latin-1, and only single spaces between them.
func keyword(name string) string {
	var result []byte
	for i := 0; i < len(name) && len(result) < 79; i++ {
		c := name[i]
		if c <= ' ' || c > '~' && c < 161 {
			if c = ' '; len(result) == 0 || result[len(result)-1] == ' ' {
				continue
			}
		}
		result = append(result, c)
	}
	return string(bytes.TrimSuffix(result, []byte{' '}))
}
