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
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// errAttribute tells that an element does not have an attribute.
var errAttribute = errors.New("unrecognized attribute")

// attribute is one attribute of an element. The percent escapes already have their values.
type attribute struct{ name, text string }

// call is one element during its operation. Not all elements use all values.
type call struct {
	*script
	*level
	name       string // The name of the element.
	attributes []attribute

	numbers  geometry.Values   // The numbers, such as the radius (Rho) and the sigma.
	area     geometry.Rect     // The size and the position.
	on       bool              // The value of an attribute with "true" or "false".
	text     string            // The value of an attribute with a free text.
	channels raster.Selection  // The channels that change.
	other    *command.Picture  // The image from the attribute "image".
	settings map[string]string // The settings for the option that does the operation.
	matrix   [6]float64        // The change of the coordinates for a drawing.
}

// missing returns the error for an operation without an image.
func (c *call) missing() error { return fmt.Errorf("no images defined '%s'", c.name) }

// do reads the attributes and does the operation.
func (c *call) do(e *element) error {
	if e.begin != nil {
		e.begin(c)
	}
	if e.attributes != nil {
		for _, a := range c.attributes {
			set := e.attributes[a.name]
			if set == nil {
				return fmt.Errorf("%w '%s'", errAttribute, a.name)
			}
			if err := set(c, a.text); err != nil {
				return fmt.Errorf("the attribute '%s' of '%s': %w", a.name, c.name, err)
			}
		}
	}
	if e.run == nil {
		return nil
	}
	return e.run(c)
}

// option does an option of the command line, and returns the new images.
//
// Parameters:
//   - images: the images for the option.
//   - name: the option, such as "-blur".
//   - args: the arguments.
func (c *call) option(images []*command.Picture, name string, args ...string) ([]*command.Picture, error) {
	c.Settings = c.level.settings.Clone()
	for name, value := range c.settings {
		c.Settings.Set(name, value)
	}
	c.Images = slices.Clone(images)
	for i, p := range c.Images {
		c.Images[i] = p.Clone()
		c.Images[i].Selection = c.channels
	}
	err := c.Do(name, args...)
	images = c.Images
	c.Images, c.Settings = nil, c.level.settings
	for _, p := range images {
		p.Selection = 0
	}
	return images, err
}

// all does an option with all images.
func (c *call) all(name string, args ...string) (err error) {
	images, err := c.option(c.images, name, args...)
	if err == nil {
		c.images = images
	}
	return err
}

// single does an option with the first image. As in ImageMagick, the result replaces all images.
func (c *call) single(name string, args ...string) error {
	images, err := c.option(c.images[:1], name, args...)
	if err == nil {
		c.images = images
	}
	return err
}

// first does an option with the first image, and keeps the other images.
func (c *call) first(name string, args ...string) error {
	images, err := c.option(c.images[:1], name, args...)
	if err == nil {
		c.images = append(images, c.images[1:]...)
	}
	return err
}

// replace puts an image in the position of the first image.
//
// Parameters:
//   - p: the image.
//   - alone: the list has no other images after the operation.
//   - err: the problem of the operation, or nil. Then the images do not change.
func (c *call) replace(p *command.Picture, alone bool, err error) error {
	if err != nil {
		return err
	}
	list := []*command.Picture{p}
	if !alone {
		list = append(list, c.images[1:]...)
	}
	c.images = list
	return nil
}

// image returns the image of the element <image> with an identifier. The element must be before the current one or around it.
func (c *call) image(id string) (*command.Picture, error) {
	for _, l := range c.levels[:len(c.levels)-1] {
		if name, found := l.values.Properties.Get("id"); found && strings.EqualFold(name, id) {
			if len(l.images) > 0 {
				return l.images[0], nil
			}
			break
		}
	}
	return nil, fmt.Errorf("there is no image '%s'", id)
}

// size returns the area as the argument of an option that sets the exact size.
func (c *call) size() string { return fmt.Sprintf("%dx%d!", c.area.Width, c.area.Height) }

// pair returns the first two numbers as the argument of an option.
func (c *call) pair() string { return fmt.Sprintf("%.17gx%.17g", c.numbers.Rho, c.numbers.Sigma) }

// setter reads the text of an attribute.
type setter func(c *call, text string) error

// real returns the setter for a number.
//
// Parameters:
//   - part: selects the number.
func real(part func(c *call) *float64) setter {
	return func(c *call, text string) error {
		*part(c), _ = number.Parse(text)
		return nil
	}
}

// whole returns the setter for a number that loses its decimal places. ImageMagick reads some numbers in this way, such as the sigma.
//
// Parameters:
//   - part: selects the number.
func whole(part func(c *call) *float64) setter {
	return func(c *call, text string) error {
		v, _ := number.Parse(text)
		*part(c) = math.Trunc(v)
		return nil
	}
}

// integer returns the setter for a size or a position in pixels.
//
// Parameters:
//   - part: selects the size or the position.
func integer(part func(c *call) *int) setter {
	return func(c *call, text string) error {
		*part(c) = command.ParseInteger(text)
		return nil
	}
}

// choice returns the setter for a name from a list, which is a setting for the option.
//
// Parameters:
//   - setting: the name of the setting.
//   - list: the name of the list for [command.MatchName].
func choice(setting, list string) setter {
	return func(c *call, text string) error {
		name, known := command.MatchName(list, text)
		if !known {
			return fmt.Errorf("unrecognized value '%s'", text)
		}
		c.settings[setting] = name
		return nil
	}
}

// color returns the setter for a color, which is a setting for the option.
//
// Parameters:
//   - setting: the name of the setting.
func color(setting string) setter {
	return func(c *call, text string) error {
		_, err := colors.Parse(text)
		c.settings[setting] = text
		return err
	}
}

// setText keeps the text of an attribute.
func setText(c *call, text string) error {
	c.text = text
	return nil
}

// setFuzz reads the permitted distance between colors.
func setFuzz(c *call, text string) error {
	c.settings["fuzz"] = text
	return nil
}

// setFlag reads "true" or "false".
func setFlag(c *call, text string) error {
	name, known := command.MatchName("boolean", text)
	if !known {
		return fmt.Errorf("unrecognized value '%s'", text)
	}
	c.on = strings.EqualFold(name, "true")
	return nil
}

// setChannels reads the channels that change.
func setChannels(c *call, text string) (err error) {
	known := false
	if c.channels, known = raster.ParseSelection(text); !known {
		err = fmt.Errorf("unrecognized channel type '%s'", text)
	}
	return err
}

// setImage finds a different image.
func setImage(c *call, text string) (err error) {
	c.other, err = c.image(text)
	return err
}

// setNumbers reads a geometry with numbers, such as "0x1.5". The usual second number is 1.
func setNumbers(c *call, text string) error {
	v, flags := geometry.Parse(text)
	if !geometry.IsValid(text) {
		return geometry.ErrInvalid
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	c.numbers = v
	return nil
}

// setPage reads a size and a position on the page of the image.
func setPage(c *call, text string) (err error) {
	c.area, _, err = geometry.Page(text, c.images[0].Image)
	return err
}

// setSize reads the new size of the image.
func setSize(c *call, text string) (err error) {
	c.area, _, err = geometry.Region(text, c.images[0].Width(), c.images[0].Height())
	return err
}

// setAligned reads an area of the image. Its position starts at the side of the setting "gravity".
func setAligned(c *call, text string) (err error) {
	c.area, _, err = geometry.Aligned(text, c.images[0].Image, c.gravity())
	return err
}

// gravity returns the side where a position starts.
func (c *call) gravity() geometry.Gravity {
	return command.Named(c.Session, c.images[0], "gravity", "gravity", geometry.ParseGravity)
}

// These functions select one value of a call.
func rho(c *call) *float64   { return &c.numbers.Rho }
func sigma(c *call) *float64 { return &c.numbers.Sigma }
func xi(c *call) *float64    { return &c.numbers.Xi }
func psi(c *call) *float64   { return &c.numbers.Psi }
func width(c *call) *int     { return &c.area.Width }
func height(c *call) *int    { return &c.area.Height }
func left(c *call) *int      { return &c.area.X }
func top(c *call) *int       { return &c.area.Y }

// fullImage sets the usual size to the size of the image.
func fullImage(c *call) {
	c.area = geometry.Rect{Width: c.images[0].Width(), Height: c.images[0].Height()}
}
