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

// Changed: ported to Go from coders/hdr.c in ImageMagick 7.1.2-39.

// Package hdr reads and writes the files of the program Radiance. Each pixel has three bytes for the colors and one byte for the
// exponent of all three, thus the light can be much more intense than white.
package hdr

import (
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "HDR", Description: "Radiance RGBE image format", Detect: isHDR, Decode: decode, Encode: encode})
}

// pixelSize is the number of bytes of a pixel: red, green, blue and the exponent.
const pixelSize = 4

// exponentZero is the exponent in a file for the integers from 0 to 255 without a factor.
const exponentZero = 128 + 8

// isHDR tells if a file has this format.
func isHDR(start []byte) bool {
	for _, mark := range []string{"#?RADIANCE", "#?RGBE"} {
		if len(start) >= len(mark) && strings.EqualFold(string(start[:len(mark)]), mark) {
			return true
		}
	}
	return false
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// header has the information before the pixels.
type header struct {
	width, height int
	format        string // The type of the colors.
	primaries     *raster.Primaries
	properties    [][2]string // The names and the values for the image.
}

// spaces has the color space for each value of [header.format].
var spaces = map[string]raster.Colorspace{"32-bit_rle_rgbe": raster.RGB, "32-bit_rle_xyze": raster.XYZ}

// sizeText is the text after "Y" in a header.
var sizeText = regexp.MustCompile(`^\s*([+-]?\d+)\s*\+X\s*([+-]?\d+)`)

// readHeader reads the lines before the pixels. The size is always in the last line.
func readHeader(s *format.Source) (*header, error) {
	h, text := &header{}, ctext.NewHeader(s)
	inLine := func(c byte) bool { return c != '\n' }
	for text.IsVisible() && h.width == 0 {
		switch {
		case text.C == '#':
			text.Next()
			h.properties = append(h.properties, [2]string{"comment", text.Text(math.MaxInt, inLine)})
			text.Next()
		case !text.IsLetter():
			text.Next()
		default:
			name, assigned := text.Name()
			if !assigned && !strings.EqualFold(name, "Y") {
				continue
			}
			if err := h.set(name, text.Text(ctext.MaxText, func(c byte) bool { return c != '\n' && c != 0 })); err != nil {
				return nil, err
			}
		}
		if h.width == 0 {
			for text.IsSpace() {
				text.Next()
			}
		}
	}
	if h.width == 0 {
		return nil, invalid("size")
	}
	return h, nil
}

// set uses a value of the header.
//
// Parameters:
//   - name: the name of the value. ImageMagick reads the value of "gamma" but does not use it.
//   - value: the text of the value.
func (h *header) set(name, value string) error {
	switch strings.ToLower(name) {
	case "format":
		h.format = strings.ToLower(value)
		return nil
	case "gamma":
		return nil
	case "primaries":
		h.primaries = readPrimaries(value)
		return nil
	}
	if name != "Y" {
		h.properties = append(h.properties, [2]string{"hdr:" + name, value})
		return nil
	}
	size := sizeText.FindStringSubmatch(value)
	if size == nil {
		return nil // This is not the line with the size.
	}
	height, errHeight := strconv.ParseInt(size[1], 10, 32)
	width, errWidth := strconv.ParseInt(size[2], 10, 32)
	if errHeight != nil || errWidth != nil || height <= 0 || width <= 0 {
		return invalid("size")
	}
	h.width, h.height = int(width), int(height)
	return nil
}

// readPrimaries reads eight numbers: x and y for red, green, blue and white. The result is nil if there are fewer numbers.
func readPrimaries(text string) *raster.Primaries {
	var v [8]float64
	for i := range v {
		value, size := number.Parse(text)
		if size == 0 {
			return nil
		}
		v[i], text = float64(float32(value)), text[size:]
	}
	return &raster.Primaries{
		Red: raster.Point{X: v[0], Y: v[1]}, Green: raster.Point{X: v[2], Y: v[3]},
		Blue: raster.Point{X: v[4], Y: v[5]}, White: raster.Point{X: v[6], Y: v[7]},
	}
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	h, err := readHeader(s)
	if err != nil {
		return nil, err
	}
	space, found := spaces[h.format]
	if !found {
		return nil, invalid("format")
	}
	// A run has not more than 127 equal bytes, thus a pixel needs not less than 4·2/127 bytes.
	if int64(h.width)*int64(h.height) > int64(s.Left())*16 {
		return nil, invalid("pixels")
	}
	m, err := o.NewImage(h.width, h.height, space)
	if err != nil {
		return nil, err
	}
	m.Gamma, m.Intent, m.Chromaticities = 1, raster.IntentUnknown, h.primaries
	for _, p := range h.properties {
		m.SetProperty(p[0], p[1])
	}
	if m.Compression = raster.CompressionNone; hasRuns(h.width) {
		m.Compression = raster.CompressionRLE
	}
	return []*raster.Image{m}, readPixels(m, s)
}

// scales has the factor for each exponent.
var scales = func() (table [256]float64) {
	for e := 1; e < len(table); e++ {
		table[e] = raster.Max * math.Ldexp(1, e-exponentZero)
	}
	return table
}()

// readPixels reads all rows. The first row without runs tells that the subsequent rows also have none.
//
// Parameters:
//   - m: the image that receives the samples.
//   - s: the file, at the first row.
func readPixels(m *raster.Image, s *format.Source) error {
	width := m.Width()
	planes := make([]byte, pixelSize*width)
	for y := range m.Height() {
		// These are the distances between two components, and between two pixels.
		data, part, step := planes, width, 1
		start := s.Next(pixelSize)
		if start == nil {
			return invalid("pixels")
		}
		if m.Compression == raster.CompressionRLE && start[0] == 2 && start[1] == 2 && int(start[2])<<8|int(start[3]) == width {
			for i := range pixelSize {
				if err := readRuns(planes[i*width:(i+1)*width], s); err != nil {
					return err
				}
			}
		} else {
			m.Compression = raster.CompressionNone
			s.Seek(s.Position() - pixelSize)
			if data, part, step = s.Next(len(planes)), 1, pixelSize; data == nil {
				return invalid("pixels")
			}
		}
		row := m.Row(y)
		for x := range width {
			p, i := row[3*x:3*x+3], x*step
			scale := scales[data[i+3*part]]
			for c := range p {
				p[c] = float32(scale * float64(data[i+c*part]))
			}
		}
	}
	return nil
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m := images[0]
	if m.Space != raster.RGB && m.Space != raster.SCRGB && m.Space != raster.LinearGRAY {
		var err error
		if m, err = colors.Convert(m, raster.RGB, colors.Options{}); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, writeHeader(m)); err != nil {
		return err
	}
	// Each block of rows makes its own bytes, thus several goroutines can operate at the same time.
	const block = 16
	parts := make([][]byte, (m.Height()+block-1)/block)
	parallel.Tasks(len(parts), func(i int) {
		data := make([]byte, pixelSize*m.Width())
		for y := i * block; y < min((i+1)*block, m.Height()); y++ {
			parts[i] = appendRow(parts[i], data, m, y)
		}
	})
	for _, part := range parts {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// writeHeader returns the lines before the pixels.
func writeHeader(m *raster.Image) string {
	var b strings.Builder
	b.WriteString("#?RADIANCE\n")
	if comment, found := m.Properties.Get("comment"); found && !strings.Contains(comment, "\n") {
		const longest = 4093
		fmt.Fprintf(&b, "#%s\n", comment[:min(len(comment), longest)])
	}
	short := func(v float64) string { return number.Format(v, 6) }
	if exposure, found := m.Properties.Get("hdr:exposure"); found {
		v, _ := number.Parse(exposure)
		fmt.Fprintf(&b, "EXPOSURE=%s\n", short(v))
	}
	if m.Gamma != 0 {
		fmt.Fprintf(&b, "GAMMA=%s\n", short(m.Gamma))
	}
	b.WriteString("PRIMARIES=")
	p := m.Primaries()
	for i, v := range []float64{p.Red.X, p.Red.Y, p.Green.X, p.Green.Y, p.Blue.X, p.Blue.Y, p.White.X, p.White.Y} {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(short(v))
	}
	fmt.Fprintf(&b, "\nFORMAT=32-bit_rle_rgbe\n\n-Y %d +X %d\n", m.Height(), m.Width())
	return b.String()
}

// appendRow adds the bytes of a row to a file.
//
// Parameters:
//   - file: the file.
//   - data: space for four bytes of each pixel of the row.
//   - m: the image.
//   - y: the number of the row.
func appendRow(file, data []byte, m *raster.Image, y int) []byte {
	width, runs := m.Width(), hasRuns(m.Width())
	part, step := 1, pixelSize
	if runs {
		part, step = width, 1
	}
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	for x := range width {
		p := row[x*n:]
		pixel := toBytes(p[r], p[g], p[b])
		for i, v := range pixel {
			data[x*step+i*part] = v
		}
	}
	if !runs {
		return append(file, data...)
	}
	file = append(file, 2, 2, byte(width>>8), byte(width))
	for i := range pixelSize {
		file = appendRuns(file, data[i*width:(i+1)*width])
	}
	return file
}

// toBytes returns the bytes of a pixel. A color that is almost black has only the byte 0. Negative components become 0.
func toBytes(red, green, blue float32) (pixel [pixelSize]byte) {
	const (
		unit    = 1.0 / raster.Max
		epsilon = 1.0e-12
	)
	highest := unit * float64(red)
	for _, v := range [...]float32{green, blue} {
		if v := unit * float64(v); v > highest {
			highest = v
		}
	}
	if !(highest > epsilon) {
		return pixel
	}
	fraction, exponent := math.Frexp(highest)
	scale := fraction * 256 / highest
	for i, v := range [...]float32{red, green, blue} {
		if v > 0 {
			pixel[i] = byte(int32(scale * unit * float64(v)))
		}
	}
	pixel[3] = byte(exponent + 128)
	return pixel
}
