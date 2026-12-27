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

// Changed: ported to Go from MagickWand/composite.c in ImageMagick 7.1.2-39.

package operators

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/transform"
)

// compositeOptions has the names of the options that the tool permits.
const compositeOptions = ` affine alpha authenticate background blend blue-primary blur border bordercolor cache channel colors colorspace
 comment compose compress concurrent debug decipher define density depth displace display dispose dissolve distort dither duration
 encipher encoding endian extract filter font format geometry gravity green-primary help identify interlace interpolate label limit list
 log matte monitor monochrome negate noop page pointsize process profile quality quantize quiet red-primary regard-warnings render repage
 resize respect-parentheses rotate sampling-factor scene seed sharpen shave size stegano stereo strip support swap synchronize taint
 thumbnail tile transform transparent-color treedepth type units unsharp verbose version virtual-pixel watermark white-point write `

// argumentMethods has the options that select a method and give its numbers.
var argumentMethods = map[string]composite.Method{"blend": composite.Blend, "blur": composite.Blur, "displace": composite.Displace,
	"dissolve": composite.Dissolve, "distort": composite.Distort, "unsharp": composite.Threshold, "watermark": composite.Modulate}

// init registers the tool.
func init() {
	command.RegisterTool("composite", &command.Tool{
		Usage: "Usage: picmagic composite [ {option} ... ] {image} {canvas} [ {mask} ] {output_image}\n\nThe program puts the first image " +
			"on the second image. The option -compose selects the method,\nand -geometry and -gravity select the position.\n",
		Run: func(s *command.Session, args []string) error {
			t := &compositeTool{Call: &command.Call{Session: s}, method: composite.Over}
			return t.run(args)
		},
	})
}

// compositeTool is the tool "composite".
type compositeTool struct {
	*command.Call
	method   composite.Method
	args     string         // The numbers for the method.
	geometry string         // The position of the first image.
	tile     bool           // Repeat the first image on the full canvas.
	hidden   *int           // The position for a watermark that is not visible, or nil.
	shift    *geometry.Rect // The distance between the two images for 3D glasses, or nil.
}

// run does the command line.
//
// Parameters:
//   - args: the arguments after the name of the tool.
func (t *compositeTool) run(args []string) error {
	last := len(args) - 1
	if last < 2 {
		return fmt.Errorf("missing required argument")
	}
	done, err := t.Collect(args[:last], command.Collection{Permitted: optionNames(compositeOptions), Own: t.option, ListsFirst: true,
		Arguments: map[string]int{"-distort": 1, "-tile": 0}})
	if done || err != nil {
		return err
	}
	if len(t.Images) < 2 {
		return fmt.Errorf("missing an image filename '%s'", args[last])
	}
	source, err := toGeometry(t.Call, t.Images[0])
	if err != nil {
		return err
	}
	canvas := t.Images[1].Clone()
	if methodNumbers[t.method] && t.args != "" {
		canvas.Artifacts.Set("compose:args", t.args)
	}
	if canvas, err = t.join(canvas, source); err != nil {
		return err
	}
	return t.Write([]*command.Picture{canvas}, args[last])
}

// methodNumbers has the methods that use the numbers of an option such as -blend.
var methodNumbers = map[composite.Method]bool{composite.Blend: true, composite.Blur: true, composite.Displace: true, composite.Distort: true,
	composite.Dissolve: true, composite.Modulate: true, composite.SaliencyBlend: true, composite.SeamlessBlend: true, composite.Threshold: true}

// option does the options that only this tool has.
//
// Parameters:
//   - o: the option.
//   - args: its arguments.
func (t *compositeTool) option(o *command.Option, args []string) (known bool, err error) {
	name, plus := strings.ToLower(o.Name[1:]), o.Name[0] == '+'
	method, numbers := argumentMethods[name]
	if !plus && (numbers || name == "geometry" || name == "stegano" || name == "stereo") && !geometry.IsValid(args[0]) {
		return true, fmt.Errorf("invalid argument for option '%s': %s", o.Name, args[0])
	}
	text := ""
	if !plus && len(args) > 0 {
		text = args[0]
	}
	switch {
	case numbers:
		t.args = text
		if !plus {
			t.method = method
		}
		return name != "blur" && name != "unsharp", nil // The program also blurs or sharpens the images with these two options.
	case name == "geometry":
		t.geometry = text
	case name == "compose":
		t.method = composite.Over
		if !plus {
			if _, known := command.MatchName("compose", text); !known {
				return true, fmt.Errorf("unrecognized compose operator '%s'", text)
			}
			t.method = composeMethod(text, true)
		}
	case name == "tile":
		t.tile = !plus
		return true, nil
	case name == "stegano":
		t.hidden = nil
		if !plus {
			v, _ := number.Parse(text)
			offset := int(v)
			t.hidden = &offset
		}
		return true, nil
	case name == "stereo":
		r := geometry.Rect{}
		if flags := geometry.Absolute(text, &r); !flags.Has(geometry.HasY) {
			r.Y = r.X
		}
		t.shift = &r
		return true, nil
	}
	return false, nil
}

// join puts the first image on the canvas.
//
// Parameters:
//   - canvas, source: the images.
func (t *compositeTool) join(canvas, source *command.Picture) (*command.Picture, error) {
	switch {
	case t.hidden != nil:
		m, err := composite.Hide(canvas.Image, source.Image, *t.hidden)
		if err != nil {
			return nil, err
		}
		return canvas.With(m), nil
	case t.shift != nil:
		m, err := composite.Anaglyph(canvas.Image, source.Image, t.shift.X, t.shift.Y,
			named(t.Call, canvas, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel))
		if err != nil {
			return nil, err
		}
		return canvas.With(m), nil
	case t.tile:
		var err error
		for y := 0; y < canvas.Height(); y += source.Height() {
			for x := 0; x < canvas.Width(); x += source.Width() {
				if canvas, err = draw(t.Call, canvas, source.Image, t.method, composite.SourceArea, x, y); err != nil {
					return nil, err
				}
			}
		}
		return canvas, nil
	}
	source = source.Clone()
	source.Geometry = t.geometry
	x, y := position(t.Call, canvas, source, canvas.Width(), canvas.Height(), geometry.Rect{Width: source.Width(), Height: source.Height()})
	area := areaSetting(t.Call)
	result, err := draw(t.Call, canvas, source.Image, t.method, area, x, y)
	if err != nil || len(t.Images) == 2 {
		return result, err
	}
	// The third image is a mask, which selects the pixels of the result.
	if result, err = draw(t.Call, result, t.Images[2].Image, composite.CopyAlpha, composite.SourceArea, 0, 0); err != nil {
		return nil, err
	}
	return draw(t.Call, canvas, result.Image, composite.Over, area, 0, 0)
}
