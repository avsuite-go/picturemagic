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

// Changed: ported to Go from MagickWand/operation.c and SetImageProperty in MagickCore/property.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options that change the information of the images.
func init() {
	Register("set", Handler{Run: set})
	Register("repage", Handler{Image: each(repage)})
	// The program shows no progress, because each operation is short.
	Register("monitor", Handler{Image: each(func(*Call, *Picture) error { return nil })})
	Register("unique", Handler{Image: each(unique)})
	Register("strip", Handler{Image: each(strip)})
	Register("identify", Handler{Image: each(func(c *Call, p *Picture) error {
		return c.identify(c.Stdout, p, slices.Index(c.Images, p), len(c.Images))
	})})
	Register("print", Handler{Run: func(c *Call) error {
		_, err := fmt.Fprint(c.Stdout, c.Arg())
		return err
	}})
}

// unique selects the information about the colors for the option "-identify" and for the format INFO.
func unique(c *Call, p *Picture) error {
	if c.Plus() {
		p.Artifacts.Delete("identify:unique-colors")
		return nil
	}
	p.Artifacts.Set("identify:unique-colors", "true")
	p.Artifacts.Set("verbose", "true")
	return nil
}

// each makes the function [Handler.Image] for an operation that changes only the information of an image.
func each(operation func(c *Call, p *Picture) error) func(*Call, *Picture) ([]*Picture, error) {
	return func(c *Call, p *Picture) ([]*Picture, error) { return []*Picture{p}, operation(c, p) }
}

// readOnly has the names that the option -set cannot change.
var readOnly = []string{"channels", "delay_units", "height", "kurtosis", "magick", "max", "mean", "min", "opaque", "size",
	"skewness", "scenes", "standard-deviation", "version", "width"}

// set changes a value of each image, or a setting. The prefixes "option:" and "registry:" select the settings of the program, and
// "artifact:" and "property:" select a table of the image.
func set(c *Call) error {
	name, err := c.Expand(c.first(), c.Args[0])
	if err != nil {
		return err
	}
	value := func(p *Picture) (string, error) {
		if c.Plus() {
			return "", nil
		}
		return c.Expand(p, c.Args[1])
	}
	if key, found := cutPrefix(name, "registry:"); found {
		return c.setTable(&c.registry, key, c.first(), value)
	}
	if key, found := cutPrefix(name, "option:"); found {
		for _, p := range c.Images {
			p.Artifacts.Delete(key)
		}
		return c.setTable(&c.Settings.Properties, key, c.first(), value)
	}
	if len(c.Images) == 0 {
		c.Warn(fmt.Errorf("no image for property '%s' '%s'", c.Option.Name, name))
		return nil
	}
	for _, p := range c.Images {
		if key, found := cutPrefix(name, "artifact:"); found {
			err = c.setTable(&p.Artifacts, key, p, value)
		} else if text, failed := value(p); failed != nil {
			err = failed
		} else if err = c.setProperty(p, strings.TrimPrefix(name, "property:"), text); strings.EqualFold(name, "profile") && !c.Plus() {
			err = c.addProfile(p, text)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// setTable changes or removes one value of a table.
//
// Parameters:
//   - table: the table.
//   - key: the name of the value.
//   - p: the image for the escapes, or nil.
//   - value: returns the value.
func (c *Call) setTable(table *raster.Properties, key string, p *Picture, value func(*Picture) (string, error)) error {
	if c.Plus() {
		table.Delete(key)
		return nil
	}
	text, err := value(p)
	if err == nil {
		table.Set(key, text)
	}
	return err
}

// setProperty changes a property of an image. Some names are not properties, but parts of [raster.Metadata].
//
// Parameters:
//   - p: the image.
//   - name: the name.
//   - value: the value. It has no effect for the sign "+", which removes the property.
func (c *Call) setProperty(p *Picture, name, value string) error {
	if c.Plus() {
		p.Properties.Delete(name)
		return nil
	}
	name = strings.TrimSpace(name)
	key := strings.ToLower(name)
	if len(name) <= 1 || strings.HasSuffix(name, ":*") || slices.Contains(readOnly, key) {
		c.Warn(fmt.Errorf("attempt to set read-only property '%s'", name))
		return nil
	}
	switch key {
	case "background":
		p.Properties.Set(name, value)
		setters[key](p, value)
	case "colorspace":
		space, known := raster.ParseColorspace(value)
		if !known {
			return nil
		}
		m, err := p.relabel(space)
		if err != nil {
			return err
		}
		p.Image = m
	case "intensity": // The C program looks for the name in a list without entries. Thus only the option -intensity has an effect.
	case "compress", "density", "intent", "loop", "page":
		setters[key](p, value)
	case "rendering-intent":
		setters["intent"](p, value)
	case "units":
		setName(&p.Resolution.Unit, "units", value) // This does not change the resolution.
	case "compose", "gravity", "interpolate", "tile-offset":
		p.Attributes.Set(key, value)
	case "delay":
		setDelay(p, value)
	case "depth":
		p.Depth = min(max(ParseInteger(value), 1), 64)
	case "dispose":
		setName(&p.Animation.Dispose, "dispose", value)
	case "gamma":
		p.Gamma, _ = number.Parse(value)
	case "type":
		if t, known := raster.ParseType(value); known {
			p.Type = t
		}
	default:
		p.Properties.Set(name, value)
	}
	return nil
}

// relabel returns an image with the same samples in a different color space. The samples do not get the new colors.
//
// Parameters:
//   - space: the color space of the result.
func (p *Picture) relabel(space raster.Colorspace) (*raster.Image, error) {
	if space == p.Space {
		return p.Image, nil
	}
	var more []raster.Channel
	if p.Has(raster.Alpha) {
		more = []raster.Channel{raster.Alpha}
	}
	m, err := p.Arrange(space, more...)
	if err != nil {
		return nil, err
	}
	m.Metadata, m.Type = p.Metadata.Clone(), raster.TypeUnknown
	if space.IsGray() {
		m.Type = raster.Grayscale
	}
	return m, nil
}

// addProfile adds a profile from a file. The extension or the format of the file name is the name of the profile.
//
// Parameters:
//   - p: the image.
//   - text: the name of the file, such as "icc:srgb.bin" or "srgb.icc".
func (c *Call) addProfile(p *Picture, text string) error {
	n := splitName(text)
	name := n.prefix
	if name == "" {
		name = extension(n.path)
	}
	data, err := c.ReadData(n.path)
	if err != nil {
		return fmt.Errorf("unable to open file '%s': %w", n.path, reason(err))
	}
	p.SetProfile(name, data)
	return nil
}

// repage changes the page of an image and its position on the page.
func repage(c *Call, p *Picture) error {
	if c.Plus() {
		p.Page = raster.Page{}
		return nil
	}
	text := c.Arg()
	if !geometry.IsValid(text) {
		return c.Invalid(text)
	}
	r := geometry.Rect{}
	flags := geometry.Absolute(text, &r)
	page := &p.Page
	if flags.Has(geometry.HasWidth) {
		if !flags.Has(geometry.HasHeight) {
			r.Height = r.Width
		}
		page.Width, page.Height = r.Width, r.Height
	}
	if flags.Has(geometry.Exact) { // The position is relative to the old position.
		page.X, page.Y = page.X+r.X, page.Y+r.Y
		return nil
	}
	if flags.Has(geometry.HasX) {
		if page.X = r.X; page.Width == 0 && r.X > 0 {
			page.Width = p.Width() + r.X
		}
	}
	if flags.Has(geometry.HasY) {
		if page.Y = r.Y; page.Height == 0 && r.Y > 0 {
			page.Height = p.Height() + r.Y
		}
	}
	return nil
}

// strip removes the profiles, the comment and the dates.
func strip(_ *Call, p *Picture) error {
	p.Profiles = raster.Profiles{}
	for _, name := range []string{"comment", "date:create", "date:modify", "date:timestamp"} {
		p.Properties.Delete(name)
	}
	p.Artifacts.Set("png:exclude-chunk", "bKGD,caNv,cHRM,eXIf,gAMA,iCCP,iTXt,pHYs,sRGB,tEXt,zCCP,zTXt,date")
	return nil
}

// identify writes the text of the option -format, or the information of an image. The option -verbose gives all information.
//
// Parameters:
//   - w: the destination.
//   - p: the image.
//   - index, length: the position in the list, and the length of the list.
func (s *Session) identify(w io.Writer, p *Picture, index, length int) error {
	if pattern, found := s.Settings.Get("format"); found {
		text, err := s.Expand(p, pattern)
		if err == nil {
			_, err = io.WriteString(w, text)
		}
		return err
	}
	r := &report{facts: facts{s, p, length}}
	if l, found := r.locate(r.identifyOption); found {
		r.locations(l)
		_, err := io.WriteString(w, r.String())
		return err
	}
	if s.Verbose() {
		return s.inform(w, p, length)
	}
	_, err := fmt.Fprintln(w, s.describe(p, index, length))
	return err
}
