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

// Changed: ported to Go from MagickWand/montage.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/montage"
	"github.com/avsuite-go/picturemagic/raster"
)

// montageOptions has the names of the options that the tool permits.
const montageOptions = ` adaptive-sharpen adjoin affine alpha annotate authenticate auto-orient background blue-primary blur border bordercolor
 borderwidth cache caption channel clone coalesce colors colorspace comment compose composite compress concurrent crop debug
 define delay delete density depth display dispose distort dither draw duplicate duration encoding endian extent extract family
 fill filter flatten flip flop font format frame gamma geometry gravity green-primary help identify insert interlace interpolate
 kerning label layers limit list log matte mattecolor mode monitor monochrome noop page pointsize polaroid precision profile
 quality quantize quiet red-primary regard-warnings render repage resize respect-parentheses reverse rotate sampling-factor scale
 scenes seed set shadow sharpen shuffle size strip stroke strokewidth support swap synchronize taint texture thumbnail tile
 tile-offset tint title transform transparent transparent-color transpose treedepth trim type units unsharp verbose version
 virtual-pixel white-point `

// init registers the tool.
func init() {
	command.RegisterTool("montage", &command.Tool{
		Usage: "Usage: picmagic montage [ {option} | {image} ... ] {output_image}\n\nThe program puts small versions of the images on one page. " +
			"The option -tile selects the number of\ncolumns and rows, and -geometry selects the size of the small images and the distance " +
			"between them.\nUse -label for a text below each image, and -title for a text above all images.\n",
		Run: func(s *command.Session, args []string) error { return newMontageTool(s).run(args) },
	})
}

// montageTool is the tool "montage".
type montageTool struct {
	*command.Call
	montage.Options
	texture      string // The file with the texture.
	font         string
	size         float64 // The size of the letters, or 0 for the usual size.
	fill, stroke raster.Color
	first, last  int // The scenes from the option -scenes.
}

// newMontageTool returns the tool with its usual settings.
func newMontageTool(s *command.Session) *montageTool {
	c := &command.Call{Session: s}
	return &montageTool{Call: c, fill: raster.Color{Alpha: raster.Max}, Options: overviewOptions(c)}
}

// run does the command line.
//
// Parameters:
//   - args: the arguments after the name of the tool.
func (t *montageTool) run(args []string) error {
	last := len(args) - 1
	if last < 1 {
		return fmt.Errorf("missing an image filename")
	}
	plus := map[string]int{"+border": 0, "+borderwidth": 0, "+frame": 0, "+geometry": 0, "+mode": 0, "+scenes": 0, "+shadow": 0,
		"+texture": 0, "+tile": 0, "+title": 0}
	done, err := t.Collect(args[:last], command.Collection{Permitted: optionNames(montageOptions), Own: t.option, Read: t.read,
		Arguments: plus, Switches: map[string]bool{"-shadow": true}})
	if done || err != nil {
		return err
	}
	if len(t.Images) == 0 {
		return fmt.Errorf("missing an image filename '%s'", args[last])
	}
	texture, missing := t.readTexture() // Without its texture, the page is complete, but the program returns the error.
	pages, err := t.make(t.Images, texture)
	if err != nil {
		return err
	}
	return errors.Join(missing, t.Write(pages, args[last]))
}

// read reads a file for each number of the option -scenes.
//
// Parameters:
//   - name: the file argument. The part "%d" is the place for the number. Without this part, the number is after the name.
func (t *montageTool) read(name string) error {
	if t.first >= t.last {
		return t.Do("-read", name)
	}
	for i := t.first; i <= t.last; i++ {
		file := t.FillScene(name, i)
		if file == name {
			file = fmt.Sprintf("%s.%d", name, i)
		}
		if err := t.Do("-read", file); err != nil {
			return err
		}
	}
	return nil
}

// montageModes has the effects of the names for the option -mode.
var montageModes = map[string]func(o *montage.Options){
	"frame":   func(o *montage.Options) { o.Frame, o.Shadow = "15x15+3+3", true },
	"unframe": func(o *montage.Options) { o.Frame, o.Shadow, o.Border = "", false, 0 },
	"concatenate": func(o *montage.Options) {
		o.Frame, o.Shadow, o.Border = "", false, 0
		o.Gravity, o.Geometry = geometry.NorthWest, "+0+0"
	},
}

// montageGeometries has the options whose argument must be a geometry.
var montageGeometries = map[string]bool{"border": true, "borderwidth": true, "frame": true, "geometry": true, "pointsize": true, "tile": true}

// option does the options that only this tool has. The options for borders, frames, shadows and tiles have their usual function between
// parentheses.
//
// Parameters:
//   - o: the option.
//   - args: its arguments.
func (t *montageTool) option(o *command.Option, args []string) (known bool, err error) {
	name, plus, text := strings.ToLower(o.Name[1:]), o.Name[0] == '+', ""
	if !plus && len(args) > 0 {
		text = args[0]
	}
	if !plus && montageGeometries[name] && !geometry.IsValid(text) {
		return true, fmt.Errorf("invalid argument for option '%s': %s", o.Name, text)
	}
	switch name {
	case "border", "frame", "shadow", "tile":
		if t.Nested() {
			return false, nil
		}
		switch name {
		case "border":
			t.Border = command.ParseInteger(text)
		case "frame":
			t.Frame = text
		case "shadow":
			t.Shadow = !plus
		default:
			t.Tile = text
		}
		return true, nil
	case "borderwidth":
		t.Border = command.ParseInteger(text)
		return true, nil
	case "mode":
		if !plus {
			change := montageModes[strings.ToLower(text)]
			if change == nil {
				return true, fmt.Errorf("unrecognized image mode '%s'", text)
			}
			change(&t.Options)
		}
		return true, nil
	case "scenes":
		t.first = command.ParseInteger(text)
		t.last = t.first
		if _, end, found := strings.Cut(text, "-"); found {
			t.last = command.ParseInteger(end)
		}
		return true, nil
	case "texture":
		t.texture = text
		return true, nil
	case "title":
		t.Title = text
		return true, nil
	case "geometry":
		t.Geometry = text
	case "gravity":
		t.Gravity, _ = geometry.ParseGravity(text)
	case "pointsize":
		t.size, _ = number.Parse(text)
	case "font":
		if !plus {
			t.font = text
		}
	case "background":
		setColor(&t.Background, text)
	case "fill":
		t.fill = raster.Color{}
		setColor(&t.fill, text)
	case "stroke":
		t.stroke = raster.Color{}
		setColor(&t.stroke, text)
	}
	return false, nil
}

// setColor changes a color. An empty or incorrect text has no effect.
//
// Parameters:
//   - color: the color to change.
//   - text: the name of the new color.
func setColor(color *raster.Color, text string) {
	if spec, err := colors.Parse(text); text != "" && err == nil {
		*color = colors.ConvertColor(spec.Color, spec.Space, raster.SRGB, colors.Options{})
	}
}

// readTexture returns the image of the option -texture, or nil.
func (t *montageTool) readTexture() (*raster.Image, error) {
	if t.texture == "" {
		return nil, nil
	}
	images, err := t.Read(t.texture)
	if len(images) == 0 {
		return nil, err
	}
	return images[0].Image, err
}

// make makes the pages.
//
// Parameters:
//   - pictures: the images.
//   - texture: the image that covers the pages, or nil.
func (t *montageTool) make(pictures []*command.Picture, texture *raster.Image) ([]*command.Picture, error) {
	o := t.Options
	o.Texture = texture
	o.Text = t.DrawSettings(nil) // The settings can be different now.
	o.Text.Fill, o.Text.Stroke = t.fill, t.stroke
	if t.font != "" {
		o.Text.Text.Font = t.font
	}
	if t.size != 0 {
		o.Text.Text.Size = t.size
	}
	var err error
	if o.Title, err = t.Expand(pictures[0], o.Title); err != nil {
		return nil, err
	}
	return overview(t.Call, pictures, o)
}
