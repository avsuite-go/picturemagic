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

// Changed: ported to Go from coders/ftxt.c in ImageMagick 7.1.2-39.

package txt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// errEnd tells that the text ends before an item.
var errEnd = errors.New("the text ends before the end of the pattern")

// scanner reads the text of the pixels.
type scanner struct {
	*pattern
	data     []byte
	m        *raster.Image
	x, y     int
	isPlaced bool      // The pattern has positions.
	values   []float32 // The samples of a pixel.
}

// decodePattern reads an image from a text that agrees with a pattern. It is the function [format.Format.Decode]. The setting "size"
// gives the size, and the setting "colorspace" gives the color space of the numbers.
func decodePattern(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	p, err := newPattern(o.Defines)
	if err != nil {
		return nil, err
	}
	var size geometry.Rect
	text, _ := o.Defines.Get("size")
	geometry.Absolute(text, &size)
	if size.Width <= 0 || size.Height <= 0 {
		return nil, errors.New(`the setting "size" is necessary for a text without a header`)
	}
	space := raster.SRGB
	if text, found := o.Defines.Get("colorspace"); found {
		if named, known := raster.ParseColorspace(text); known {
			space = named
		}
	}
	var more []raster.Channel
	if text, _ := o.Defines.Get("ftxt:hasalpha"); format.IsTrue(text) {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(size.Width, size.Height, space, more...)
	if err != nil {
		return nil, err
	}
	scan := &scanner{pattern: p, data: s.Next(s.Left()), m: m, values: make([]float32, 0, len(m.Channels()))}
	for _, i := range p.items {
		scan.isPlaced = scan.isPlaced || i.kind == column || i.kind == row
	}
	if len(scan.data) == 0 {
		return nil, fmt.Errorf("empty text: %w", format.ErrCorrupt)
	}
	for number := 1; len(scan.data) > 0; number++ {
		if err := scan.pixel(); err != nil {
			return nil, fmt.Errorf("pixel %d: %w: %w", number, err, format.ErrCorrupt)
		}
	}
	return []*raster.Image{m}, nil
}

// pixel reads the text of one pixel.
func (s *scanner) pixel() error {
	size := len(s.data)
	for i, it := range s.items {
		if len(s.data) == 0 && s.isOptional(i) {
			break
		}
		if err := s.item(it, i); err != nil {
			return err
		}
	}
	if len(s.data) == size {
		return errors.New("the pattern uses no text")
	}
	if !s.isPlaced {
		if s.x++; s.x == s.m.Width() {
			s.x, s.y = 0, s.y+1
		}
	}
	return nil
}

// isOptional tells if the last pixel can be without the items from a number. These are the ends of the lines.
func (s *scanner) isOptional(from int) bool {
	for _, i := range s.items[from:] {
		if i.kind != skipped && i != (item{character: '\n'}) {
			return false
		}
	}
	return true
}

// item reads the text of one item.
//
// Parameters:
//   - it: the item.
//   - i: its number.
func (s *scanner) item(it item, i int) (err error) {
	switch it.kind {
	case literal, escape:
		want := it.start()
		if want == '\n' {
			s.data = bytes.TrimPrefix(s.data, []byte("\r"))
		}
		if len(s.data) == 0 {
			return errEnd
		}
		if s.data[0] != want {
			return fmt.Errorf("the character %q is not %q", s.data[0], want)
		}
		s.data = s.data[1:]
	case column:
		s.x, err = s.position()
	case row:
		s.y, err = s.position()
	case skipped:
		if _, err := s.until(i + 1); err != nil {
			return err
		}
	case samples, quantities, percentages, proportions, integers, floats:
		text, err := s.until(i + 1)
		if err != nil {
			return err
		}
		if err := s.samples(string(text), it.kind); err != nil {
			return err
		}
		s.put(s.values)
	case colorText, hexColorText:
		text, err := s.until(i + 1)
		if err != nil {
			return err
		}
		return s.color(string(text))
	}
	return err
}

// position reads an integer for a position.
func (s *scanner) position() (int, error) {
	n := 0
	for n < len(s.data) && s.data[n] >= '0' && s.data[n] <= '9' {
		n++
	}
	v, err := strconv.ParseInt(string(s.data[:n]), 10, 32)
	s.data = s.data[n:]
	return int(v), err
}

// until returns the text before the next item. The end of the file is also the end of this text.
//
// Parameters:
//   - next: the number of the next item.
func (s *scanner) until(next int) ([]byte, error) {
	if len(s.data) == 0 {
		return nil, errEnd
	}
	end, stop := -1, byte(0)
	if next < len(s.items) {
		stop = s.items[next].start()
		end = bytes.IndexByte(s.data, stop)
	}
	if end < 0 {
		end = len(s.data)
	}
	text := s.data[:end]
	s.data = s.data[end:]
	if stop == '\n' {
		text = bytes.TrimSuffix(text, []byte("\r"))
	}
	return text, nil
}

// samples reads the numbers of a pixel into the field values.
//
// Parameters:
//   - text: the numbers.
//   - kind: their form.
func (s *scanner) samples(text string, kind byte) error {
	s.values = s.values[:0]
	for {
		v, n, form := parseSample(text)
		isCorrect := kind == samples || kind == form || form == quantities && kind != percentages // Decimal numbers can replace most forms.
		if n == 0 || !isCorrect {
			return fmt.Errorf("the sample %.40q has an incorrect form", text)
		}
		if kind == proportions {
			v *= raster.Max
		}
		if len(s.values) == cap(s.values) {
			return errors.New("there are too many samples")
		}
		s.values = append(s.values, float32(v))
		if text = text[n:]; s.separator == '\n' && strings.HasPrefix(text, "\r\n") {
			text = text[1:]
		}
		if text == "" || text[0] != s.separator {
			break
		}
		text = text[1:]
	}
	if number.Spaces(text) != len(text) {
		return fmt.Errorf("the text %.40q is after the samples", text)
	}
	if len(s.values) != cap(s.values) {
		return fmt.Errorf("there are %d samples, and %d are necessary", len(s.values), cap(s.values))
	}
	return nil
}

// parseSample reads a number at the start of a text. It returns the value, the length of the number, and its form. The length is 0 if
// there is no number.
func parseSample(text string) (v float64, n int, form byte) {
	switch {
	case strings.HasPrefix(text, "#"):
		for n = 1; n < len(text); n++ {
			digit, err := strconv.ParseUint(text[n:n+1], 16, 8)
			if err != nil {
				break
			}
			v = 16*v + float64(digit)
		}
		if n == 1 {
			n = 0
		}
		return v, n, integers
	case strings.HasPrefix(text, "0x"):
		v, n = parseHexFloat(text)
		return v, n, floats
	}
	v, n = number.Parse(text)
	if n > 0 && n < len(text) && text[n] == '%' {
		return v * (raster.Max / 100.0), n + 1, percentages
	}
	return v, n, quantities
}

// parseHexFloat reads a number such as "0x1.8p+3" at the start of a text. It returns the value and the length. The exponent is not
// necessary.
func parseHexFloat(text string) (float64, int) {
	skip := func(n int, characters string) int { return len(text) - len(strings.TrimLeft(text[n:], characters)) }
	const digits = "0123456789"
	n := skip(2, digits+"abcdefABCDEF")
	if n < len(text) && text[n] == '.' {
		n = skip(n+1, digits+"abcdefABCDEF")
	}
	mantissa, exponent := text[:n], "p0"
	if n < len(text) && text[n]|0x20 == 'p' {
		start := n + 1
		if start < len(text) && (text[start] == '+' || text[start] == '-') {
			start++
		}
		if end := skip(start, digits); end > start {
			exponent, n = text[n:end], end
		}
	}
	v, err := strconv.ParseFloat(mantissa+exponent, 64)
	if err != nil {
		return 0, 0
	}
	return v, n
}

// put writes the samples of a pixel into the image. A position that is not in the image has no effect.
func (s *scanner) put(values []float32) {
	if s.x < s.m.Width() && s.y < s.m.Height() {
		copy(s.m.Row(s.y)[s.x*len(s.m.Channels()):], values)
	}
}

// color reads a color and changes it to the color space of the image.
func (s *scanner) color(text string) error {
	spec, err := colors.Parse(text)
	if err != nil {
		return err
	}
	text = strings.ToLower(strings.TrimSpace(text))
	// The writer gives hexadecimal colors without a change to the color space, and "rgb" can be the name for linear RGB.
	isRaw := strings.HasPrefix(text, "#") ||
		s.m.Space == raster.RGB && (strings.HasPrefix(text, "rgb(") || strings.HasPrefix(text, "rgba("))
	if c := &spec.Color; !isRaw && spec.Space != s.m.Space {
		*c = colors.ConvertColor(*c, spec.Space, s.m.Space, colors.Options{})
	}
	s.values = s.values[:0]
	for _, channel := range s.m.Channels() {
		s.values = append(s.values, spec.Channel(channel))
	}
	s.put(s.values)
	return nil
}

// patternWriter writes pixels as a text that agrees with a pattern.
type patternWriter struct {
	*writer
	*pattern
	offsets []int // The positions of the selected samples in a pixel.
}

// encodePattern writes the images. It is the function [format.Format.Encode].
func encodePattern(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	p, err := newPattern(o.Defines)
	if err != nil {
		return err
	}
	for _, m := range images {
		e := patternWriter{writer: newWriter(m), pattern: p}
		e.precision, e.depth = precisionOf(o), min(m.Depth, 32)
		for i, c := range m.Channels() {
			if o.Selection.Has(c) {
				e.offsets = append(e.offsets, i)
			}
		}
		if err := e.rows(w, e.row); err != nil {
			return err
		}
	}
	return nil
}

// row adds the text of a row to a buffer.
func (e *patternWriter) row(b []byte, y int) []byte {
	pixels, n := e.m.Row(y), len(e.m.Channels())
	for x := range e.m.Width() {
		for _, i := range e.items {
			switch i.kind {
			case literal, escape:
				b = append(b, i.start())
			case column:
				b = strconv.AppendInt(b, int64(x), 10)
			case row:
				b = strconv.AppendInt(b, int64(y), 10)
			case samples, quantities, percentages, proportions, integers, floats:
				b = e.samples(b, pixels[x*n:(x+1)*n], i.kind)
			case colorText:
				b = append(b, e.color(x, y).Function(e.precision)...)
			case hexColorText:
				b = append(b, e.color(x, y).Hex()...)
			}
		}
	}
	return b
}

// samples adds the selected samples of a pixel to a buffer.
//
// Parameters:
//   - b: the buffer.
//   - pixel: all samples of the pixel.
//   - kind: the form of the numbers.
func (e *patternWriter) samples(b []byte, pixel []float32, kind byte) []byte {
	for i, offset := range e.offsets {
		if i > 0 {
			b = append(b, e.separator)
		}
		switch v := float64(pixel[offset]); kind {
		case integers:
			b = strconv.AppendUint(append(b, '#'), uint64(max(v+0.5, 0)), 16)
		case floats:
			b = appendHexFloat(b, v)
		case percentages:
			b = append(append(b, number.Format(v*(100*(1.0/raster.Max)), e.precision)...), '%')
		case proportions:
			b = append(b, number.Format(v*(1.0/raster.Max), e.precision)...)
		default:
			b = append(b, number.Format(v, e.precision)...)
		}
	}
	return b
}

// appendHexFloat adds a number such as "0x1.8p+3" to a buffer, with the rules of the conversion "%a" in C.
func appendHexFloat(b []byte, v float64) []byte {
	b = strconv.AppendFloat(b, v, 'x', -1, 64)
	if n := len(b); n > 2 && b[n-2] == '0' { // C has no zero at the start of the exponent.
		b = append(b[:n-2], b[n-1])
	}
	return b
}
