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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c, and GetDrawInfo in MagickCore/draw.c in
// ImageMagick 7.1.2-39.

package operators

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	drawing "github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options that draw something.
func init() {
	register("draw", drawCommands)
	register("floodfill", floodfill)
}

// drawCommands does commands in the language MVG.
func drawCommands(c *command.Call, p *command.Picture) (*raster.Image, error) {
	text := c.Arg()
	if name, found := strings.CutPrefix(text, "@"); found && name != "" {
		data, err := c.ReadList(name)
		if err != nil {
			return nil, err
		}
		text = string(data)
	}
	m, err := drawing.Commands(p.Image, text, drawSettings(c, p))
	if err != nil {
		return nil, fmt.Errorf("non-conforming drawing primitive definition: %w", err)
	}
	return m, nil
}

// drawSettings returns the settings for a drawing.
func drawSettings(c *command.Call, p *command.Picture) drawing.Settings {
	s, err := drawing.ReadSettings(&c.Settings.Properties)
	c.Warn(err)
	s.FillPattern, s.StrokePattern = c.Settings.Fill, c.Settings.Stroke
	s.Fuzz = fuzz(c, p)
	s.Read = func(name string) (*raster.Image, error) {
		images, err := c.Read(name)
		if len(images) == 0 {
			return nil, err
		}
		return images[0].Image, nil
	}
	return s
}

// floodfill gives a new color to an area. The first argument is the start position, and the second one is the color of the area. For the
// sign "+", it is the color of the border.
func floodfill(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := onPage(c, p)
	if err != nil {
		return nil, err
	}
	target, err := colors.Parse(c.Args[1])
	if err != nil {
		return p.Image, err
	}
	fill := c.Settings.Color("fill", "#000F")
	return drawing.Floodfill(p.Image, r.X, r.Y, target.Color, drawing.FloodOptions{
		Color: fill.Color, Pattern: c.Settings.Fill, Opaque: !fill.HasAlpha, Border: c.Plus(), Fuzz: fuzz(c, p), Channels: p.Selection,
	})
}
