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

// Changed: ported to Go from coders/miff.c in ImageMagick 7.1.2-39.

package miff

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// writer writes one image.
type writer struct {
	*bufio.Writer
	*raster.Image
	packet
	endian      string // The order of the bytes for the header, or an empty string for the usual order.
	isCache     bool   // The file has the format MPC.
	palette     bool   // The file gets the palette of the image.
	compression raster.Compression
	quality     int
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	out := bufio.NewWriter(w)
	for i, m := range images {
		w := newWriter(out, i, m, o)
		w.header(i, len(images))
		w.writeProfiles()
		if w.palette {
			w.writePalette(w.encoding.Depth)
		}
		if err := w.pixels(); err != nil {
			return err
		}
	}
	return out.Flush()
}

// newWriter selects the encoding and the compression for an image.
//
// Parameters:
//   - out: the file.
//   - number: the number of the image in the file.
//   - m: the image.
//   - o: the options with the settings.
func newWriter(out *bufio.Writer, number int, m *raster.Image, o *format.EncodeOptions) *writer {
	w := &writer{Writer: out, Image: m, compression: o.Compression, quality: cmp.Or(o.Quality, m.Quality)}
	w.palette = m.Has(raster.Index) && len(m.Palette) > 0 && (m.Depth > 16 || len(m.Palette) <= 1<<m.Depth)
	depth := min(wholeDepth(m.Depth), 32)
	defines := o.Defines.Clone()
	defines.Delete("endian")
	if number > 0 { // As in ImageMagick, the first image always has the usual order.
		if endian, _ := o.Defines.Get("endian"); endian != "" {
			w.endian = strings.ToUpper(endian)
		} else if m.LittleEndian {
			w.endian = "LSB"
		}
	}
	kind, found := defines.Get(samples.FormatSetting)
	switch {
	case !found && !w.palette && depth >= 16 && hasFractions(m):
		defines.Set(samples.FormatSetting, "floating-point")
	case samples.IsFloat(kind) && (depth < 16 || w.palette):
		defines.Delete(samples.FormatSetting)
	}
	e := samples.NewEncoding(&defines, depth, w.endian == "LSB")
	switch w.compression {
	case raster.CompressionLZMA: // The usual ImageMagick program does not have this compression, and then it uses none.
		w.compression = raster.CompressionNone
	case raster.CompressionRLE:
		if e.Float {
			w.compression = raster.CompressionNone
		}
	}
	w.packet = newPacket(e, m, w.palette, w.compression == raster.CompressionRLE)
	return w
}

// hasFractions tells if the image has samples that are not integers from 0 to the usual maximum.
func hasFractions(m *raster.Image) bool {
	var found atomic.Bool
	index, n := m.Offset(raster.Index), len(m.Channels())
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end && !found.Load(); y++ {
			for i, v := range m.Row(y) {
				if !(v >= 0 && v <= raster.Max && v == float32(int32(v))) && i%n != index {
					found.Store(true)
					break
				}
			}
		}
	})
	return found.Load()
}

// header writes the header.
//
// Parameters:
//   - number: the number of the image in the file.
//   - count: the number of images.
func (w *writer) header(number, count int) {
	line := func(text string, values ...any) { fmt.Fprintf(w, text+"\n", values...) }
	m := w.Image
	channels, trait := len(m.Space.Channels()), undefined
	if m.Has(raster.Alpha) {
		channels, trait = channels+1, "Blend"
	}
	if w.palette {
		channels++
	}
	if w.isCache {
		line("id=%s\nmagick-signature=%s", cacheIdentifier, cacheSignature)
		channels = len(w.channels)
	} else {
		line("id=%s version=1.0", identifier)
		channels += m.Masks()
	}
	line("class=%v colors=%d alpha-trait=%s", isPseudo(w.palette), len(m.Palette), trait)
	line("number-channels=%d number-meta-channels=0 channel-mask=0x%016x", channels, 0x7ffffff)
	if m.Has(raster.Alpha) && !w.isCache {
		line("matte=True")
	}
	line("columns=%d rows=%d depth=%d", m.Width(), m.Height(), min(wholeDepth(m.Depth), 32))
	if m.Type != raster.TypeUnknown {
		line("type=%v", m.Type)
	}
	line("colorspace=%v", m.Space)
	if w.endian != "" {
		line("endian=%s", w.endian)
	}
	if w.compression != raster.CompressionUnknown {
		line("compression=%v%s quality=%d", w.compression, gap(!w.isCache), w.quality)
	}
	if m.Resolution.Unit != raster.UnitUnknown {
		line("units=%v", m.Resolution.Unit)
	}
	if m.Resolution.X != 0 || m.Resolution.Y != 0 {
		line("resolution=%.6gx%.6g", m.Resolution.X, m.Resolution.Y)
	}
	if p := m.Page; p.Width != 0 || p.Height != 0 {
		line("page=%dx%d%+d%+d", p.Width, p.Height, p.X, p.Y)
	} else if p.X != 0 || p.Y != 0 {
		line("page=%+d%+d", p.X, p.Y)
	}
	w.animation(line, number, count)
	if m.Intent != raster.IntentUnknown {
		line("rendering-intent=%v", m.Intent)
	}
	if m.Gamma != 0 {
		line("gamma=%.6g", m.Gamma)
	}
	if c := m.Primaries(); c.White.X != 0 {
		line("red-primary=%.6g,%.6g green-primary=%.6g,%.6g blue-primary=%.6g,%.6g",
			c.Red.X, c.Red.Y, c.Green.X, c.Green.Y, c.Blue.X, c.Blue.Y)
		line("white-point=%.6g,%.6g", c.White.X, c.White.Y)
	}
	if m.Orientation != raster.OrientationUnknown {
		line("orientation=%v", m.Orientation)
	}
	for _, p := range w.profiles() {
		line("profile=%s", p.name)
	}
	if m.Montage != nil {
		line("montage=%s", m.Montage.Geometry)
	}
	w.properties(line)
	w.WriteString("\f\n:\x1a")
}

// gap returns the second space between two words. The formats have it at different words, and it has no effect for a reader.
//
// Parameters:
//   - wide: there is a second space.
func gap(wide bool) string {
	if wide {
		return " "
	}
	return ""
}

// animation writes the time information.
//
// Parameters:
//   - line: the function that writes a line.
//   - number: the number of the image in the file.
//   - count: the number of images.
func (w *writer) animation(line func(text string, values ...any), number, count int) {
	a := w.Animation
	if count > 1 {
		if number > 0 {
			fmt.Fprintf(w, "scene=%d  ", number)
		}
		line("iterations=%d delay=%d%s ticks-per-second=%d", a.Iterations, a.Delay, gap(w.isCache), a.Ticks)
	} else {
		if a.Iterations != 0 {
			line("iterations=%d", a.Iterations)
		}
		if a.Delay != 0 {
			line("delay=%d", a.Delay)
		}
		if a.Ticks != 100 { // This is the usual number.
			line("ticks-per-second=%d", a.Ticks)
		}
	}
	if a.Dispose != raster.DisposeUnknown {
		line("dispose=%v", a.Dispose)
	}
}

// profile is the name and the contents of a profile.
type profile struct {
	name string
	data []byte
}

// profiles returns the profiles in alphabetical order.
func (w *writer) profiles() []profile {
	var list []profile
	for name, data := range w.Profiles.All {
		list = append(list, profile{name, data})
	}
	slices.SortFunc(list, func(a, b profile) int { return strings.Compare(a.name, b.name) })
	return list
}

// writeProfiles writes the names of the images in a montage, and the contents of the profiles, each with its length.
func (w *writer) writeProfiles() {
	if w.Montage != nil {
		for _, name := range w.Montage.Names {
			w.WriteString(name + nameEnd)
		}
		w.WriteByte(0)
	}
	for _, p := range w.profiles() {
		w.Write(binary.BigEndian.AppendUint32(nil, uint32(len(p.data))))
		w.Write(p.data)
	}
}

// properties writes the properties in alphabetical order.
//
// Parameters:
//   - line: the function that writes a line.
func (w *writer) properties(line func(text string, values ...any)) {
	properties := w.Properties.Clone()
	if w.encoding.Float {
		properties.Set(samples.FormatSetting, "floating-point")
	}
	var names []string
	for name := range properties.All {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	for _, name := range names {
		value, _ := properties.Get(name)
		line("%s=%s", name, quote(value))
	}
}

// escaper adds a backslash before the characters that have a special meaning.
var escaper = strings.NewReplacer("{", `\{`, "}", `\}`, `\`, `\\`)

// quote returns the text for a value. If necessary, there are braces around the value.
func quote(value string) string {
	if value == "" || strings.ContainsAny(value, " \t\n\v\f\r{}\\") {
		return "{" + escaper.Replace(value) + "}"
	}
	return value
}

// writePalette writes the colors of the palette.
//
// Parameters:
//   - depth: the number of bits of a sample.
func (w *writer) writePalette(depth int) {
	parts := make([]float32, 0, 3*len(w.Palette))
	for _, c := range w.Palette {
		parts = append(parts, c.Red, c.Green, c.Blue)
	}
	layout := samples.Layout{Depth: depth}
	data := make([]byte, layout.RowSize(len(parts)))
	layout.Packer()(data, parts)
	w.Write(data)
}

// pixels writes the samples with the selected compression.
func (w *writer) pixels() error {
	size := w.size() * w.Width()
	data, pack := make([]byte, size*w.Height()), w.encoding.Packer()
	parallel.Rows(w.Height(), func(y, end int) {
		run := make([]float32, len(w.channels)*w.Width())
		for ; y < end; y++ {
			w.gather(run, y)
			pack(data[y*size:(y+1)*size], run)
		}
	})
	switch w.compression {
	case raster.CompressionRLE:
		w.writeRuns(data, size)
	case raster.CompressionZip, raster.CompressionLZW:
		return w.writeStream(data, size)
	case raster.CompressionBZip:
		return fmt.Errorf("write the compression %v: %w", w.compression, format.ErrUnsupported)
	default:
		w.Write(data)
	}
	return nil
}

// gather copies the samples of a row in the order of the file.
//
// Parameters:
//   - to: the destination.
//   - y: the number of the row.
func (w *writer) gather(to []float32, y int) {
	row, n, parts := w.Row(y), len(w.Channels()), len(w.channels)
	for i, c := range w.channels {
		from := w.Offset(c)
		for x := range w.Width() {
			to[x*parts+i] = row[x*n+from]
		}
	}
	if w.palette {
		step := w.indexStep()
		for i := 0; i < len(to); i += parts {
			to[i] = float32(float64(to[i]) * step)
		}
	}
	w.invert(to)
}

// writeRuns writes each pixel one time, with the number of equal pixels after it.
//
// Parameters:
//   - data: the bytes of all rows.
//   - size: the number of bytes of a row.
func (w *writer) writeRuns(data []byte, size int) {
	pixel, n, colors, alpha := w.size(), len(w.Channels()), len(w.Space.Channels()), w.Offset(raster.Alpha)
	// equal tells if two pixels look the same. The colors of a transparent pixel have no effect.
	equal := func(a, b []float32) bool {
		if alpha >= 0 && a[alpha] != b[alpha] {
			return false
		}
		return alpha >= 0 && a[alpha] == 0 || slices.Equal(a[:colors], b[:colors])
	}
	for y := range w.Height() {
		row, bytes, count := w.Row(y), data[y*size:(y+1)*size], byte(0)
		for ; len(bytes) > 0; row, bytes = row[n:], bytes[pixel:] {
			if len(bytes) > pixel && count < 255 && equal(row[:n], row[n:2*n]) {
				count++
				continue
			}
			w.Write(bytes[:pixel])
			w.WriteByte(count)
			count = 0
		}
	}
}

// writeStream compresses the rows. Each row gets its length before it.
//
// Parameters:
//   - data: the bytes of all rows.
//   - size: the number of bytes of a row.
func (w *writer) writeStream(data []byte, size int) error {
	level := 7
	if w.quality > 0 {
		level = min(w.quality/10, 9)
	}
	var part bytes.Buffer
	z, err := zlib.NewWriterLevel(&part, level)
	if err != nil {
		return err
	}
	for row := range slices.Chunk(data, size) {
		if _, err := z.Write(row); err != nil {
			return err
		}
		if err := z.Flush(); err != nil {
			return err
		}
		w.Write(binary.BigEndian.AppendUint32(nil, uint32(part.Len())))
		w.Write(part.Bytes())
		part.Reset()
	}
	return nil // ImageMagick does not write the end of the stream, because its reader does not use it.
}
