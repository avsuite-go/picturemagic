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

// Changed: ported to Go from CLISettingOptionInfo in MagickWand/operation.c in ImageMagick 7.1.2-39.

package command

import (
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the settings that can be a color or an image.
func init() {
	fill := func(s *Settings) **raster.Image { return &s.Fill }
	Register("fill", Handler{Set: setInk(fill)})
	Register("stroke", Handler{Set: setInk(func(s *Settings) **raster.Image { return &s.Stroke })})
	Register("tile", Handler{Set: func(c *Call) (err error) {
		if c.Settings.Fill = nil; !c.Plus() {
			c.Settings.Fill, err = c.pattern(c.Arg())
		}
		return err
	}})
}

// setInk returns the function for an option that sets a color or a pattern. A pattern does not change the color.
//
// Parameters:
//   - tile: returns the place for the pattern in the settings.
func setInk(tile func(*Settings) **raster.Image) func(*Call) error {
	return func(c *Call) (err error) {
		name, text := c.Option.Name[1:], c.Arg()
		if c.Plus() {
			text = "none"
		}
		place := tile(&c.Settings)
		if *place = nil; text == "" {
			c.Settings.Set(name, text)
			return nil
		}
		if _, unknown := colors.Parse(text); unknown == nil {
			c.Settings.Set(name, text)
			return nil
		}
		*place, err = c.pattern(text)
		return err
	}
}

// pattern reads the first image of a file.
//
// Parameters:
//   - name: the name of the file.
func (s *Session) pattern(name string) (*raster.Image, error) {
	images, err := s.Read(name)
	if len(images) == 0 {
		return nil, err
	}
	s.Warn(err)
	return images[0].Image, nil
}
