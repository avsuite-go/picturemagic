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

// Changed: ported to Go from coders/txt.c in ImageMagick 7.1.2-39.

package txt

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/token"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

const (
	maxLine     = 4095 // The number of bytes in a line. The reader divides a longer line.
	maxChannels = 64
	pixelsOnce  = 8 // A file has a minimum of one byte for this number of pixels.
)

// sizes has the fields after the signature: the width, the height, the number of meta channels, the highest sample and the color
// space. Old files do not have the third field.
var sizes = regexp.MustCompile(`^\s*\+?(\d+),\s*\+?(\d+),(?:\s*\+?(\d+),)?\s*([-+.\w]+),\s*(\S{1,32})`)

// reader reads the lines of a file.
type reader struct {
	data []byte
}

// line returns the next line without its end. The second result is false at the end of the file.
func (r *reader) line() (string, bool) {
	if len(r.data) == 0 {
		return "", false
	}
	end := bytes.IndexByte(r.data[:min(len(r.data), maxLine)], '\n') + 1
	if end == 0 {
		end = min(len(r.data), maxLine)
	}
	text := r.data[:end]
	r.data = r.data[end:]
	if zero := bytes.IndexByte(text, 0); zero >= 0 {
		text = text[:zero]
	}
	return string(bytes.TrimRight(text, "\r\n")), true
}

// hasSignature tells if a line starts an image.
func hasSignature(line string) bool {
	return len(line) >= len(signature) && strings.EqualFold(line[:len(signature)], signature)
}

// header has the fields of the first line of an image.
type header struct {
	width, height int
	space         raster.Colorspace
	alpha         bool
	depth         int
}

// parseHeader reads the first line of an image.
//
// Parameters:
//   - line: the line.
//   - size: the number of bytes in the file.
func parseHeader(line string, size int) (header, error) {
	h := header{}
	wrong := fmt.Errorf("the line %.80q: %w", line, format.ErrCorrupt)
	if !hasSignature(line) {
		return h, wrong
	}
	fields := sizes.FindStringSubmatch(line[len(signature):])
	if fields == nil {
		return h, wrong
	}
	width, _ := strconv.ParseUint(fields[1], 10, 64)
	height, _ := strconv.ParseUint(fields[2], 10, 64)
	limit, n := number.Parse(fields[4])
	if n != len(fields[4]) || !(limit > 0) || limit >= math.MaxUint64 || width == 0 || height == 0 {
		return h, wrong
	}
	if height > math.MaxInt64/width || width*height/pixelsOnce > uint64(size) {
		return h, fmt.Errorf("%d×%d pixels in %d bytes: %w", width, height, size, format.ErrCorrupt)
	}
	if meta, _ := strconv.Atoi(fields[3]); meta != 0 {
		return h, fmt.Errorf("%s meta channels: %w", fields[3], format.ErrUnsupported)
	}
	h.width, h.height = int(width), int(height)
	for h.depth = 1; float64(raster.DepthMax(h.depth))+1 < limit; h.depth++ {
	}
	var known bool
	if h.space, known = raster.ParseColorspace(fields[5]); !known {
		name := strings.TrimRight(fields[5], "aA")
		if len(name) != len(fields[5])-1 {
			return h, wrong
		}
		if h.space, h.alpha = raster.ParseColorspace(name); !h.alpha {
			return h, wrong
		}
	}
	return h, nil
}

// newImage makes the image for a header. All pixels have the background color, because a file can have a pixel more than one time.
//
// Parameters:
//   - h: the header.
//   - o: the options with the setting "background".
func newImage(h header, o *format.DecodeOptions) (*raster.Image, error) {
	background := raster.White
	if text, _ := o.Defines.Get("background"); text != "" {
		c, err := colors.Parse(text)
		if err != nil {
			return nil, err
		}
		background = c.Color
	}
	if err := o.Reserve(1, h.width, h.height, len(h.space.Channels())+1); err != nil {
		return nil, err
	}
	var more []raster.Channel
	if h.alpha {
		more = []raster.Channel{raster.Alpha}
	}
	// This image gives only its color space and its metadata.
	like, err := raster.New(1, 1, h.space, more...)
	if err != nil {
		return nil, err
	}
	like.Depth = h.depth
	return transform.NewFilled(like, h.width, h.height, background)
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	size := s.Size()
	r := &reader{s.Next(size)}
	line, _ := r.line()
	var images []*raster.Image
	for {
		h, err := parseHeader(line, size)
		if err != nil {
			return nil, err
		}
		m, err := newImage(h, o)
		if err != nil {
			return nil, err
		}
		if err := r.pixels(m); err != nil {
			return nil, err
		}
		images = append(images, m)
		if line, _ = r.line(); !hasSignature(line) {
			return images, nil
		}
	}
}

// pixels reads a line for each pixel of an image. The reader ignores a position that is not in the image.
func (r *reader) pixels(m *raster.Image) error {
	limit := raster.DepthMax(m.Depth)
	n := len(m.Channels())
	var values [maxChannels + 2]float64
	for y := range m.Height() {
		for x := range m.Width() {
			line, found := r.line()
			if !found {
				return fmt.Errorf("the pixel %d,%d is missing: %w", x, y, format.ErrCorrupt)
			}
			clear(values[:])
			values[0], values[1] = float64(x), float64(y)
			parsePixel(line, float64(limit), &values)
			if values[0] >= float64(m.Width()) || values[1] >= float64(m.Height()) {
				continue
			}
			p := m.Row(int(values[1]))[int(values[0])*n:]
			for i := range n {
				p[i] = raster.FromRange(integer(values[i+2]), limit)
			}
		}
	}
	return nil
}

// integer returns a number without its fraction. A number that is too large becomes the highest integer.
func integer(v float64) uint64 {
	if v >= math.MaxUint64 {
		return math.MaxUint64
	}
	return uint64(v)
}

// parsePixel reads the numbers of a line up to the first closing parenthesis.
//
// Parameters:
//   - line: the line, such as "0,1: (255,0,0)  #FF0000  red".
//   - limit: the number for 100%.
//   - values: the position and the samples. A value does not change if its number is missing.
func parsePixel(line string, limit float64, values *[maxChannels + 2]float64) {
	for n := 0; line != "" && line[0] != ')' && n < maxChannels; {
		if len(line) >= 5 && strings.EqualFold(line[:5], "sRGB(") {
			line, n = line[5:], 2
		}
		reader := token.Reader{Rest: line}
		part := reader.Next()
		line = reader.Rest
		if part == "" || part[0] < '0' || part[0] > '9' {
			continue
		}
		v, length := number.Parse(part)
		if strings.HasPrefix(part[length:], "%") {
			v *= 0.01 * limit
		}
		values[n] = v
		n++
		if reader.Next() == ")" {
			return
		}
		line = reader.Rest
	}
}
