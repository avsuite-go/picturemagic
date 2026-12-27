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

// Changed: ported to Go from InterpretImageProperties in MagickCore/property.c in ImageMagick 7.1.2-39.

package command

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/fx"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Seed returns the number from the option "-seed", or nil if the random numbers must be different each time.
//
// Parameters:
//   - p: the image that can have its own setting.
func (s *Session) Seed(p *Picture) *uint64 {
	text, found := s.Setting(p, "seed")
	if !found {
		return nil
	}
	text = strings.TrimPrefix(strings.TrimSpace(text), "+")
	digits := len(text) - len(strings.TrimLeft(text, "0123456789"))
	v, _ := strconv.ParseUint(text[:digits], 10, 64) // Without digits, the number is 0. A large number becomes the maximum.
	if v == math.MaxUint64 {
		return nil
	}
	return &v
}

// Named returns the constant for a setting. The value is 0 if the setting is not there or if its name is not known.
//
// Parameters:
//   - p: the image that can have its own setting.
//   - setting: the name of the setting, such as "filter:window".
//   - list: the name of the list for [MatchName].
//   - parse: the function that finds the constant for a name.
func Named[T ~uint8](s *Session, p *Picture, setting, list string, parse func(string) (T, bool)) T {
	text, _ := s.Setting(p, setting)
	name, _ := MatchName(list, text)
	if v, known := parse(name); known {
		return v
	}
	return 0
}

// Expression compiles an expression for all images of the session. Refer to the package fx.
//
// Parameters:
//   - p: the image that the expression calculates. It must be in the list of the session.
//   - text: the expression, or "@FILE" to read it from a file.
func (s *Session) Expression(p *Picture, text string) (*fx.Program, error) {
	o := fx.Options{Index: max(slices.Index(s.Images, p), 0), Seed: s.Seed(p), Log: s.Stderr, Precision: s.Precision()}
	images := s.Images
	if len(images) == 0 {
		images = []*Picture{p}
	}
	for _, q := range images {
		o.Images = append(o.Images, fx.Image{Image: q.Image, Channels: q.Selection, Bytes: q.Bytes, Name: q.File,
			Virtual:       Named(s, q, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
			Interpolation: Named(s, q, "interpolate", "interpolate", transform.ParseInterpolation)})
	}
	o.Property = func(escape string) string {
		value, err := s.Expand(p, escape)
		s.Warn(err)
		return value
	}
	o.Artifact = func(name string) (string, bool) { return s.Setting(p, name) }
	if name, found := strings.CutPrefix(text, "@"); found && name != "" {
		data, err := s.ReadList(name)
		if err != nil {
			return nil, err
		}
		text = string(data)
	}
	return fx.Compile(text, o)
}

// calculate returns the text for the escapes "%[fx:…]", "%[pixel:…]" and "%[hex:…]". The second result is false if the name has none
// of these prefixes. An expression that is not correct gives no text, and the program stops after the option.
//
// Parameters:
//   - p: the image, or nil.
//   - name: the text in the brackets.
func (s *Session) calculate(p *Picture, name string) (string, bool) {
	for _, prefix := range []string{"fx:", "pixel:", "hex:"} {
		text, found := cutPrefix(name, prefix)
		if !found {
			continue
		}
		if p == nil {
			return "", false
		}
		program, err := s.Expression(p, text)
		if err != nil {
			if err != fx.ErrEmpty {
				s.fail(err)
			}
			return "", true
		}
		var value string
		if prefix == "fx:" {
			var v float64
			v, err = program.Value(fx.All, 0, 0)
			value = number.Format(v, s.Precision())
		} else {
			value, err = s.colorOf(p, program, prefix == "hex:")
		}
		if err != nil {
			s.fail(err)
			return "", true
		}
		return value, true
	}
	return "", false
}

// colorOf returns the text of the color that an expression calculates for the first pixel.
//
// Parameters:
//   - p: the image.
//   - program: the expression.
//   - hexadecimal: the result has hexadecimal digits. If not, the result is a function such as "srgb(255,0,0)".
func (s *Session) colorOf(p *Picture, program *fx.Program, hexadecimal bool) (string, error) {
	c := colors.Spec{Space: p.Space, Depth: p.Depth, HasAlpha: p.Has(raster.Alpha)}
	c.Alpha = raster.Max
	for channel, sample := range []*float32{raster.Red: &c.Red, raster.Green: &c.Green, raster.Blue: &c.Blue, raster.Black: &c.Black,
		raster.Alpha: &c.Alpha} {
		if raster.Channel(channel) == raster.Black && p.Space != raster.CMYK {
			continue
		}
		v, err := program.Value(raster.Channel(channel), 0, 0)
		if err != nil {
			return "", err
		}
		*sample = float32(raster.Max * v)
	}
	if hexadecimal {
		return strings.TrimPrefix(c.Hex(), "#"), nil
	}
	if _, found := s.Setting(p, "pixel:compliance"); found {
		return c.Name(s.Precision()), nil
	}
	return c.Function(s.Precision()), nil
}
