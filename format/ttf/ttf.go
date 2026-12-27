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

// Changed: ported to Go from coders/ttf.c in ImageMagick 7.1.2-39.

// Package ttf makes a sample of the letters of a font file. The names are TTF, OTF, TTC, DFONT, PFA and PFB.
package ttf

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names.
func init() {
	for name, description := range map[string]string{
		"DFONT": "Multi-face font package", "PFA": "Postscript Type 1 font (ASCII)", "PFB": "Postscript Type 1 font (binary)",
		"OTF": "Open Type font", "TTC": "TrueType font collection", "TTF": "TrueType font",
	} {
		f := &format.Format{Name: name, Description: description, Single: true, Decode: decode, Locate: locate}
		if name != "TTF" {
			f.Module = "TTF"
		}
		if start := starts[name]; start != "" {
			f.Detect = func(data []byte) bool { return bytes.HasPrefix(data, []byte(start)) }
		}
		format.Register(f)
	}
}

// starts has the first bytes of the files.
var starts = map[string]string{"TTF": "\x00\x01\x00\x00\x00", "PFB": "%!PS-AdobeFont-1.0"}

// locate returns the file of the font with a name. Refer to [format.Format.Locate].
func locate(name string) string {
	if f := fonts.Default().Find(name); f != nil {
		return f.Glyphs
	}
	return ""
}

// decode makes an image with a sample of a font.
//
// Parameters:
//   - s: the font file.
//   - o: the options.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	const width, height = 800, 480
	m, err := canvas.Sized(canvas.Background(o), width, height, o)
	if err != nil {
		return nil, err
	}
	data := s.Next(s.Left())
	settings, _ := draw.ReadSettings(&o.Defines)
	settings.Affine = draw.Identity
	settings.Text.Font = "@font"
	settings.Typesetter = &fonts.Typesetter{Read: func(string) ([]byte, error) { return data, nil }}
	m, err = draw.Commands(m, sample(width, height), settings)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	return []*raster.Image{m}, nil
}

// sample returns the drawing commands for the sample.
//
// Parameters:
//   - width, height: the size of the image.
func sample(width, height int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "push graphic-context viewbox 0 0 %d %d font-size 18 text 10,20 '", width, height)
	b.WriteString("abcdefghijklmnopqrstuvwxyz\nABCDEFGHIJKLMNOPQRSTUVWXYZ\n0123456789.:,;(*!?}^)#${%^&-+@\n'\n")
	y := 120 // The three lines before have a height of 20, and the text ends with an empty line.
	for size := 12; size <= 72; size += 6 {
		y += size + 12
		fmt.Fprintf(&b, "font-size 18 text 10,%d '%d' font-size %d ", y, size, size)
		fmt.Fprintf(&b, "text 50,%d 'That which does not destroy me, only makes me stronger.'\n", y)
		if size >= 24 {
			size += 6
		}
	}
	b.WriteString("pop graphic-context")
	return b.String()
}
