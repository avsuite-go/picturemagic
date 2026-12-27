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

// Changed: ported to Go from MSLStartElement and SetMSLAttributes in coders/msl.c in ImageMagick 7.1.2-39.

package msl

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/command/operators"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// usualResolution is the resolution of an image without this information.
const usualResolution = 72

// settingLists has the settings that a script can change with an attribute of the elements image, read, set and write. The value is the
// name of the list with the permitted words. An empty name permits all texts.
var settingLists = map[string]string{"adjoin": "boolean", "antialias": "boolean", "attenuate": "", "authenticate": "",
	"background": "color", "blue-primary": "", "bordercolor": "color", "density": "", "fill": "color", "gravity": "gravity", "mattecolor": "color", "pointsize": "",
	"quality": "", "size": "", "stroke": "color"}

// setting changes one setting for the subsequent elements.
//
// Parameters:
//   - name, text: the attribute.
func (c *call) setting(name, text string) error {
	switch name {
	case "alpha":
		if len(c.images) == 0 {
			return nil
		}
		return c.first("-alpha", text)
	case "area-limit":
		return c.Do("-limit", "area", text)
	case "id":
		c.values.Properties.Set("id", text)
		return nil
	case "filename", "magick":
		return nil // These two have an effect only in the elements <read> and <write>.
	}
	list, known := settingLists[name]
	if !known {
		return fmt.Errorf("%w '%s'", errAttribute, name)
	}
	switch list {
	case "":
	case "color":
		if _, err := colors.Parse(text); err != nil {
			return err
		}
	default:
		value, known := command.MatchName(list, text)
		if !known {
			return fmt.Errorf("unrecognized value '%s' of the attribute '%s'", text, name)
		}
		text = value
		if list == "boolean" {
			text = strings.ToLower(value)
		}
	}
	c.level.settings.Set(name, text)
	c.Settings = c.level.settings
	return nil
}

// image does the attributes of the element <image>. The attribute "color" makes an image.
func image(c *call) error {
	for _, a := range c.attributes {
		var err error
		if a.name == "color" {
			err = c.load("xc:" + a.text)
		} else {
			err = c.setting(a.name, a.text)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// read adds the images of a file.
func read(c *call) error {
	for _, a := range c.attributes {
		if a.name != "filename" {
			if err := c.setting(a.name, a.text); err != nil {
				return err
			}
			continue
		}
		if _, script := cutPrefix(a.text); script {
			return fmt.Errorf("a script in a script '%s': %w", a.text, format.ErrUnsupported)
		}
		if err := c.load(a.text); err != nil {
			return err
		}
	}
	return nil
}

// load adds the images of a file. As in ImageMagick, the script continues if this is not possible.
//
// Parameters:
//   - name: the file argument.
func (c *call) load(name string) error {
	if len(c.levels) == 1 {
		return fmt.Errorf("the element '%s' must be in an element 'image'", c.name)
	}
	images, err := c.Read(name)
	c.images = append(slices.Clone(c.images), images...)
	if err != nil {
		fmt.Fprintf(c.Stderr, "%s: %v\n", command.Name, err)
	}
	return nil
}

// write writes all images to a file. Without a name, the file is the one from the last <write>, or the one of the first image. As in
// ImageMagick, an element without attributes does nothing.
func write(c *call) error {
	if len(c.attributes) == 0 {
		return nil
	}
	for _, a := range c.attributes {
		if a.name == "filename" {
			c.output = a.text
		} else if err := c.setting(a.name, a.text); err != nil {
			return err
		}
	}
	if c.output == "" {
		c.output = c.images[0].Source
	}
	if _, script := cutPrefix(c.output); script {
		return fmt.Errorf("unable to write file '%s'", c.output)
	}
	_, err := c.option(c.images, "-write", c.output)
	return err
}

// get puts the size of the image in values with the names from the attributes.
func get(c *call) error {
	for _, a := range c.attributes {
		switch a.name {
		case "height":
			c.values.Properties.Set(a.text, strconv.Itoa(c.images[0].Height()))
		case "width":
			c.values.Properties.Set(a.text, strconv.Itoa(c.images[0].Width()))
		default:
			return fmt.Errorf("%w '%s'", errAttribute, a.name)
		}
	}
	return nil
}

// set changes settings, or information of the first image.
func set(c *call) error {
	for _, a := range c.attributes {
		var err error
		switch a.name {
		case "clip-mask", "clip-path":
			err = fmt.Errorf("the attribute '%s': %w", a.name, format.ErrUnsupported)
		case "colorspace":
			err = c.first("-colorspace", a.text)
		case "opacity":
			err = c.first("-alpha", "set")
			if err == nil {
				err = c.replace(withAlpha(c.images[0], alphaValue(a.text), false), false, nil)
			}
		case "page": // It is for the images that the script reads after this element.
			c.Settings = c.level.settings
			err = c.Do("-page", a.text)
			c.Settings.Delete("page")
			c.level.settings = c.Settings
		default:
			if err = c.setting(a.name, a.text); errors.Is(err, errAttribute) {
				p := c.images[0].Clone()
				p.Properties.Set(a.name, a.text)
				err = c.replace(p, false, nil)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// profile adds the profiles of files. The names of the attributes are the names of the files.
func profile(c *call) error {
	for _, a := range c.attributes {
		if err := c.first("-profile", a.name); err != nil {
			return err
		}
	}
	return nil
}

// alphaValue reads an alpha value from 0 to 65535, or a percentage.
func alphaValue(text string) float32 {
	v, _ := number.Parse(text)
	if strings.HasSuffix(text, "%") {
		return float32(raster.Max * v / 100)
	}
	return float32(v)
}

// withAlpha returns an image with a new alpha value. The image must have an alpha channel.
//
// Parameters:
//   - p: the image. It does not change.
//   - value: the value.
//   - onlyOpaque: change only the pixels that are opaque.
func withAlpha(p *command.Picture, value float32, onlyOpaque bool) *command.Picture {
	m := p.Image.Clone()
	alpha := m.Offset(raster.Alpha)
	m.EachPixel(func(pixel []float32) {
		if !onlyOpaque || pixel[alpha] == raster.Max {
			pixel[alpha] = value
		}
	})
	return p.With(m)
}

// setFactors reads the numbers for the element <modulate>. As in ImageMagick, a number that is not in the text is 0.
func setFactors(c *call, text string) error {
	c.numbers, _ = geometry.Parse(text)
	return nil
}

// setSegment reads the two limits for the element <segment>.
func setSegment(c *call, text string) error {
	v, flags := geometry.Parse(text)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1.5
	}
	c.numbers = v
	return nil
}

// setDepth reads the depth of the color tree.
func setDepth(c *call, text string) error {
	c.settings["treedepth"] = text
	return nil
}

// setResolution reads one number or two numbers for the resolution.
func setResolution(c *call, text string) error {
	v, flags := geometry.Parse(text)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	c.numbers = v
	return nil
}

// resize changes the size of the image with one of the options for this.
//
// Parameters:
//   - option: the option.
func (c *call) resize(option string) error {
	if c.area.Width <= 0 || c.area.Height <= 0 {
		return fmt.Errorf("negative or zero image size '%s'", c.name)
	}
	return c.single(option, c.size())
}

// resample changes the size of the image for a new resolution.
func resample(c *call) error {
	if len(c.attributes) == 0 {
		return nil
	}
	p := c.images[0]
	factor := 1.0
	if p.Resolution.Unit == raster.PixelsPerCentimeter {
		factor = 2.54
	}
	scale := func(size int, wanted, resolution float64) int {
		if resolution == 0 {
			resolution = usualResolution
		}
		return int(wanted*float64(size)/(factor*resolution) + 0.5)
	}
	c.area.Width = scale(p.Width(), c.numbers.Rho, p.Resolution.X)
	c.area.Height = scale(p.Height(), c.numbers.Sigma, p.Resolution.Y)
	return c.resize("-resize")
}

// cut removes a part of the image. The option of the command line can divide an image, but the element cannot.
//
// Parameters:
//   - operation: the function that makes the smaller image.
func (c *call) cut(operation func(m *raster.Image, width, height, x, y int) (*raster.Image, error)) error {
	p := c.images[0]
	m, err := operation(p.Image, c.area.Width, c.area.Height, c.area.X, c.area.Y)
	if errors.Is(err, transform.ErrOutside) { // The script continues, but the exit code shows the problem.
		c.fail(err)
		if m == nil {
			return nil
		}
	} else if err != nil {
		return err
	}
	return c.replace(p.With(m), true, nil)
}

// join makes one image from the first image and the image of the attribute "image".
//
// Parameters:
//   - operation: the function that joins the images.
func (c *call) join(operation func(m, other *raster.Image) (*raster.Image, error)) error {
	if c.other == nil {
		return fmt.Errorf("missing an image '%s'", c.name)
	}
	p := c.images[0]
	m, err := operation(p.Image, c.other.Image)
	if err != nil {
		return err
	}
	return c.replace(p.With(m), true, nil)
}

// remap gives the images the colors of a different image.
func remap(c *call) error {
	if c.other == nil {
		return fmt.Errorf("missing an image '%s'", c.name)
	}
	o := colors.ReduceOptions{Dither: colors.NoDither}
	if c.on {
		o.Dither = colors.Riemersma
	}
	list := make([]*raster.Image, len(c.images))
	for i, p := range c.images {
		list[i] = p.Image
	}
	list, err := colors.Remap(list, c.other.Image, o)
	if err != nil {
		return err
	}
	images := make([]*command.Picture, len(list))
	for i, m := range list {
		images[i] = c.images[i].With(m)
	}
	c.images = images
	return nil
}

// overlay puts a different image on the first image. As in ImageMagick, the order of the attributes is important, but the attributes
// "compose" and "image" are always first.
func overlay(c *call) error {
	c.settings["compose"] = "Over"
	first := map[string]setter{"compose": choice("compose", "compose"), "image": setImage}
	for _, a := range c.attributes {
		if set := first[a.name]; set != nil {
			if err := set(c, a.text); err != nil {
				return err
			}
		}
	}
	if c.other == nil {
		return fmt.Errorf("missing an image '%s'", c.name)
	}
	o := &overlayer{call: c, method: c.settings["compose"], source: c.other.Clone(), canvas: c.images[0].Clone()}
	fullImage(c)
	for _, a := range c.attributes {
		if first[a.name] != nil {
			continue
		}
		if err := o.attribute(a); err != nil {
			return err
		}
	}
	return c.replace(o.finish())
}

// overlayer is the element <composite> during its operation.
type overlayer struct {
	*call
	method         string
	canvas, source *command.Picture
	rotated        *command.Picture // The source after the attribute "rotate", or nil.
}

// put puts the source on the canvas.
//
// Parameters:
//   - x, y: the position.
func (o *overlayer) put(x, y int) error {
	source := o.source
	if o.rotated != nil {
		source = o.rotated
	}
	canvas, err := operators.Overlay(o.Session, o.canvas, source, o.method, x, y)
	if err == nil {
		o.canvas = canvas
	}
	return err
}

// attribute does one attribute.
func (o *overlayer) attribute(a attribute) (err error) {
	switch a.name {
	case "blend": // As in ImageMagick, the number has no effect.
	case "channel":
		return setChannels(o.call, a.text)
	case "color":
		spec, err := colors.Parse(a.text)
		if err != nil {
			return err
		}
		o.source.Background = colors.ConvertColor(spec.Color, spec.Space, raster.SRGB, colors.Options{})
	case "geometry":
		return setPage(o.call, a.text)
	case "gravity":
		name, known := command.MatchName("gravity", a.text)
		if !known {
			return fmt.Errorf("unrecognized gravity type '%s'", a.text)
		}
		o.canvas.Attributes.Set("gravity", name)
	case "mask":
		mask, err := o.image(a.text)
		if err != nil {
			return err
		}
		o.source, err = operators.Overlay(o.Session, o.source, mask, "CopyAlpha", 0, 0)
		return err
	case "opacity":
		return o.opacity(a.text)
	case "rotate":
		images, err := o.option([]*command.Picture{o.source}, "-rotate", a.text)
		if err != nil {
			return err
		}
		o.rotated = images[0]
	case "tile":
		if err := setFlag(o.call, a.text); err != nil {
			return err
		}
		for y := 0; y < o.canvas.Height(); y += o.source.Height() {
			for x := 0; x < o.canvas.Width(); x += o.source.Width() {
				if err := o.put(x, y); err != nil {
					return err
				}
			}
		}
		o.rotated = nil
	case "x":
		return integer(left)(o.call, a.text)
	case "y":
		return integer(top)(o.call, a.text)
	default:
		return fmt.Errorf("%w '%s'", errAttribute, a.name)
	}
	return nil
}

// opacity changes the alpha value of the source. For the method "dissolve", the number is the argument of the method, and only the opaque
// pixels change.
//
// Parameters:
//   - text: the number.
func (o *overlayer) opacity(text string) error {
	images, err := o.option([]*command.Picture{o.source}, "-alpha", "set")
	if err != nil {
		return err
	}
	dissolve := strings.EqualFold(o.method, "Dissolve")
	if dissolve {
		o.canvas.Artifacts.Set("compose:args", text)
	}
	o.source = withAlpha(images[0], float32(command.ParseInteger(text)), dissolve)
	return nil
}

// finish puts the source at its position. The results are for [call.replace].
func (o *overlayer) finish() (*command.Picture, bool, error) {
	r := geometry.Rect{Width: o.source.Width(), Height: o.source.Height(), X: o.area.X, Y: o.area.Y}
	gravity := command.Named(o.Session, o.canvas, "gravity", "gravity", geometry.ParseGravity)
	r = gravity.Place(o.canvas.Width(), o.canvas.Height(), r)
	if o.rotated != nil {
		r.X -= (o.rotated.Width() - o.source.Width()) / 2
		r.Y -= (o.rotated.Height() - o.source.Height()) / 2
	}
	o.canvas.Selection = o.channels
	err := o.put(r.X, r.Y)
	o.canvas.Selection = 0
	return o.canvas, false, err
}
