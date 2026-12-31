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
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/names"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// header has the values from the header of an image.
type header struct {
	raster.Metadata
	id, wanted           string      // The text at the start, and the text that must be there.
	signature            string      // It is only in the format MPC.
	kind                 raster.Type // The reader for MIFF does not use it, because it finds the type from the channels.
	version              float64     // The value 0 is for old files, which have no lengths in the compressed data.
	width, height, depth int
	space                raster.Colorspace
	palette, alpha       bool
	colors               int // The number of colors in the palette.
	meta                 int // The number of channels that are not colors or alpha.
	endian, quantum      string
	profiles             []string // The names of the profiles after the header.
	montage              bool     // There is a list of names after the header.
	undefined, repeated  bool     // A value is not permitted, or there are two identifiers.
}

// undefined is the name of a value that is not known.
const undefined = "Undefined"

// setters has the function for each word of a header. The parameter is the text after the equal sign.
var setters = map[string]func(h *header, text string){
	"alpha-trait":      func(h *header, text string) { choose(&h.alpha, text, undefined, "Blend", "Copy", "Update") },
	"background-color": func(h *header, text string) { h.setBackground(text) },
	"blue-primary":     func(h *header, text string) { h.primaries().Blue = point(text) },
	"border-color":     ignore,
	"channel-mask":     ignore,
	"class": func(h *header, text string) {
		h.require(text)
		choose(&h.palette, text, isPseudo(false).String(), isPseudo(true).String())
	},
	"colors": func(h *header, text string) { h.colors = count(text) },
	"colorspace": func(h *header, text string) {
		h.require(text)
		if space, found := raster.ParseColorspace(text); found {
			h.space = space
		}
	},
	"columns": func(h *header, text string) { h.width = count(text) },
	"compression": func(h *header, text string) {
		h.require(text)
		set(&h.Compression, text)
	},
	"date:create":          ignore, // ImageMagick uses the times of the file.
	"date:modify":          ignore,
	"date:timestamp":       ignore,
	"delay":                func(h *header, text string) { h.Animation.Delay = count(text) },
	"depth":                func(h *header, text string) { h.depth = count(text) },
	"dispose":              func(h *header, text string) { set(&h.Animation.Dispose, text) },
	"endian":               func(h *header, text string) { h.endian = text },
	"gamma":                func(h *header, text string) { h.Gamma, _ = number.Parse(text) },
	"gravity":              ignore,
	"green-primary":        func(h *header, text string) { h.primaries().Green = point(text) },
	"id":                   func(h *header, text string) { h.id, h.repeated = text, h.id != "" },
	"iterations":           func(h *header, text string) { h.Animation.Iterations = count(text) },
	"magick-signature":     func(h *header, text string) { h.signature = text },
	"matte":                func(h *header, text string) { choose(&h.alpha, text, "False", "True", "1") },
	"mattecolor":           ignore,
	"montage":              func(h *header, _ string) { h.montage = true },
	"number-channels":      ignore,
	"number-meta-channels": func(h *header, text string) { h.meta = count(text) },
	"orientation":          func(h *header, text string) { set(&h.Orientation, text) },
	"page":                 func(h *header, text string) { h.setPage(text) },
	"pixel-intensity":      ignore,
	"profile":              func(h *header, text string) { h.profiles = append(h.profiles, text) },
	"quality":              func(h *header, text string) { h.Quality = count(text) },
	"quantum-format":       func(h *header, text string) { h.quantum = text },
	samples.FormatSetting:  func(h *header, text string) { h.quantum = text },
	"red-primary":          func(h *header, text string) { h.primaries().Red = point(text) },
	"rendering-intent":     func(h *header, text string) { set(&h.Intent, text) },
	"resolution":           func(h *header, text string) { p := point(text); h.Resolution.X, h.Resolution.Y = p.X, p.Y },
	"rows":                 func(h *header, text string) { h.height = count(text) },
	"scene":                ignore,
	"ticks-per-second":     func(h *header, text string) { h.Animation.Ticks = count(text) },
	"tile-offset":          ignore,
	"type":                 func(h *header, text string) { set(&h.kind, text) },
	"units":                func(h *header, text string) { set(&h.Resolution.Unit, text) },
	"version":              func(h *header, text string) { h.version, _ = number.Parse(text) },
	"white-point":          func(h *header, text string) { h.primaries().White = point(text) },
}

// ignore is the function for a word that has no place in [raster.Image].
func ignore(*header, string) {}

// set changes a constant, if the name is known.
//
// Parameters:
//   - to: the constant.
//   - text: the name.
func set[T names.Constant](to *T, text string) {
	if v, found := names.Find[T](text); found {
		*to = v
	}
}

// choose changes a value, if the name is known.
//
// Parameters:
//   - to: the value.
//   - text: the name.
//   - no: the name for false.
//   - yes: the names for true.
func choose(to *bool, text, no string, yes ...string) {
	for _, name := range yes {
		if strings.EqualFold(text, name) {
			*to = true
		}
	}
	if strings.EqualFold(text, no) || no == "False" && text == "0" {
		*to = false
	}
}

// count reads a number that is not negative.
func count(text string) int {
	v, _ := number.Parse(text)
	return int(min(max(v, 0), math.MaxInt32+1))
}

// point reads two numbers. If there is only one number, the two numbers are the same.
func point(text string) raster.Point {
	v, flags := geometry.Parse(text)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	return raster.Point{X: v.Rho, Y: v.Sigma}
}

// require notes that a value which must be known has the name "Undefined".
func (h *header) require(text string) {
	h.undefined = h.undefined || strings.EqualFold(text, undefined)
}

// primaries returns the chromaticities. The values that the header does not give are those of SRGB.
func (h *header) primaries() *raster.Primaries {
	if h.Chromaticities == nil {
		p := raster.SRGBPrimaries
		h.Chromaticities = &p
	}
	return h.Chromaticities
}

// setBackground changes the background, if the color is known.
func (h *header) setBackground(text string) {
	if c, err := colors.Parse(text); err == nil {
		h.Background = c.Color
	}
}

// setPage changes the size and the position of the page.
func (h *header) setPage(text string) {
	r := geometry.Rect{Width: h.Page.Width, Height: h.Page.Height, X: h.Page.X, Y: h.Page.Y}
	geometry.Absolute(geometry.Paper(text), &r)
	h.Page = raster.Page{Width: r.Width, Height: r.Height, X: r.X, Y: r.Y}
}

// scanner reads the characters of a header.
type scanner struct {
	*format.Source
	c   byte // The current character.
	end bool // There are no more characters.
}

// next goes to the next character.
func (s *scanner) next() {
	c, found := s.Byte()
	s.c, s.end = c, !found
}

// isSpace tells if a character is white space.
func isSpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// isGraph tells if a character is visible.
func isGraph(c byte) bool { return c > ' ' && c < 0x7f }

// isWord tells if a character can start a word.
func isWord(c byte) bool { return c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z' }

// until reads text to a character that ends it. A backslash removes the special meaning of the next character.
//
// Parameters:
//   - isEnd: tells if a character ends the text. It does not get the first character, if that is not a brace.
func (s *scanner) until(isEnd func(c byte) bool) string {
	var text []byte
	for !s.end && (len(text) == 0 && s.c != '{' && s.c != '}' || !isEnd(s.c)) {
		if s.c == '\\' {
			if s.next(); s.end {
				break
			}
		}
		text = append(text, s.c)
		s.next()
	}
	return string(text)
}

// readHeader reads the header of an image.
//
// Parameters:
//   - s: the file. The position is after the first character of the header.
//   - first: the first character of the header.
//   - h: the usual values. The function changes the values that the header gives.
func readHeader(s *format.Source, first byte, h *header) error {
	in := scanner{Source: s, c: first}
	for !in.end && isGraph(in.c) && in.c != ':' {
		switch {
		case in.c == '{':
			in.next()
			h.Properties.Set("comment", in.until(func(c byte) bool { return c == '}' }))
			in.next()
		case isWord(in.c):
			in.word(h)
		default:
			in.next()
		}
		for !in.end && isSpace(in.c) {
			in.next()
		}
	}
	if in.end || s.Left() == 0 {
		return fmt.Errorf("the header has no end: %w", format.ErrCorrupt)
	}
	in.next()
	return h.check()
}

// word reads one word and its value, and changes the header.
func (s *scanner) word(h *header) {
	var name []byte
	for ; !s.end && s.c != '='; s.next() {
		name = append(name, s.c)
	}
	s.next()
	braces := s.c == '{'
	if braces {
		s.next()
	}
	value := s.until(func(c byte) bool { return c == '{' || c == '}' || !braces && isSpace(c) })
	key := strings.ToLower(string(name))
	if setter := setters[key]; setter != nil {
		setter(h, value)
	} else if !strings.HasPrefix(key, "n") { // ImageMagick ignores the other words that start with this letter.
		h.Properties.Set(string(name), value)
	}
}

// check returns an error if the values of a header are not possible.
func (h *header) check() error {
	switch {
	case !strings.EqualFold(h.id, h.wanted), h.repeated, h.undefined, h.width == 0, h.height == 0, h.depth < 1, h.depth > 64,
		h.meta > raster.Max:
		return fmt.Errorf("the header has values that are not possible: %w", format.ErrCorrupt)
	case h.meta > 0:
		return fmt.Errorf("%d more channels: %w", h.meta, format.ErrUnsupported)
	case h.palette && h.space == raster.CMYK:
		return fmt.Errorf("a palette with the color space CMYK: %w", format.ErrUnsupported)
	}
	return nil
}
