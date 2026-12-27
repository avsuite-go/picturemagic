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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c in ImageMagick 7.1.2-39.

// Package operators connects the operations of the library to the options of the command line. Each file has a group of options, and
// registers them in its init function.
package operators

import (
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options that change the colors.
func init() {
	for name, operation := range map[string]func(*command.Call, *command.Picture) (*raster.Image, error){
		"colorspace":       colorspace,
		"colors":           reduce,
		"contrast-stretch": stretch,
		"monochrome":       monochrome,
		"normalize": func(_ *command.Call, p *command.Picture) (*raster.Image, error) {
			return colors.Normalize(p.Image, p.Selection)
		},
		"threshold": threshold,
		"type":      setType,
	} {
		command.Register(name, command.Handler{Image: command.Single(operation)})
	}
	command.Register("depth", command.Handler{Image: func(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
		list, err := command.Single(depth)(c, p)
		if len(list) > 0 && list[0].Depth >= 16 {
			list[0].Tainted = p.Tainted // The samples did not change.
		}
		return list, err
	}})
	command.Register("remap", command.Handler{Image: command.Single(remap), List: remapAll})
}

// colorspace converts an image to a color space. The option "+colorspace" converts it to SRGB.
func colorspace(c *command.Call, p *command.Picture) (*raster.Image, error) {
	space := raster.SRGB
	if !c.Plus() {
		name, _ := command.MatchName("colorspace", c.Arg())
		var known bool
		if space, known = raster.ParseColorspace(name); !known {
			return p.Image, nil // The space "Undefined" has no effect.
		}
	}
	return colors.Convert(p.Image, space, conversion(c))
}

// conversion returns the settings for changes of the color space.
func conversion(c *command.Call) colors.Options {
	return colors.Options{Illuminant: illuminant(c.Settings.Text("color:illuminant"))}
}

// illuminant returns the color of white with a name. The usual one is D65.
func illuminant(text string) colors.Illuminant {
	names := []string{"D65", "A", "B", "C", "D50", "D55", "D75", "E", "F2", "F7", "F11"}
	i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, text) })
	return colors.Illuminant(max(i, 0))
}

// dither returns the method of the option -dither.
func dither(c *command.Call) colors.Dither {
	text, found := c.Settings.Get("dither")
	if !found {
		return colors.Riemersma
	}
	switch name, _ := command.MatchName("dither", text); name {
	case "Riemersma":
		return colors.Riemersma
	case "FloydSteinberg":
		return colors.FloydSteinberg
	}
	return colors.NoDither
}

// lastColors is the name of the setting with the argument of the last option -colors. As in ImageMagick, other options also use it.
const lastColors = "picturemagic:colors"

// reduction returns the settings for operations that decrease the number of colors.
//
// Parameters:
//   - p: the image that can have its own settings.
func reduction(c *command.Call, p *command.Picture) colors.ReduceOptions {
	o := colors.ReduceOptions{Colors: int(c.Settings.Number(lastColors, 256)), Dither: dither(c), TreeDepth: int(c.Settings.Number("treedepth", 0)), Convert: conversion(c)}
	if text, found := c.Setting(p, "dither:diffusion-amount"); found {
		o.Diffusion = command.ParseInterval(text, 1)
	}
	if name, known := command.MatchName("colorspace", c.Settings.Text("quantize")); known {
		if space, known := raster.ParseColorspace(name); known {
			o.Space = &space
		}
	}
	return o
}

// reduce makes an image with a palette of a maximum size.
func reduce(c *command.Call, p *command.Picture) (*raster.Image, error) {
	o := reduction(c, p)
	if o.Colors = command.ParseInteger(c.Arg()); o.Colors <= 0 {
		return nil, c.Invalid(c.Arg())
	}
	c.Settings.Set(lastColors, strconv.Itoa(o.Colors))
	return colors.Reduce(p.Image, o)
}

// remap gives an image the colors of a different image.
func remap(c *command.Call, p *command.Picture) (*raster.Image, error) {
	palette, err := c.Read(c.Arg())
	if err != nil || len(palette) == 0 {
		return nil, err
	}
	images, err := colors.Remap([]*raster.Image{p.Image}, palette[0].Image, reduction(c, p))
	if err != nil {
		return nil, err
	}
	images[0].Type = raster.TypeUnknown // The colors are not from the file.
	return images[0], nil
}

// remapAll gives all images the same palette.
func remapAll(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	list := make([]*raster.Image, len(images))
	for i, p := range images {
		list[i] = p.Image
	}
	list, err := colors.ReduceAll(list, reduction(c, images[0]))
	if err != nil {
		return nil, err
	}
	result := make([]*command.Picture, len(images))
	for i, p := range images {
		result[i] = p.With(list[i])
	}
	return result, nil
}

// depth rounds the samples to a number of bits.
func depth(c *command.Call, p *command.Picture) (*raster.Image, error) {
	bits := 16
	if !c.Plus() {
		bits = max(command.ParseInteger(c.Arg()), 1)
	}
	method := colors.NoDither
	if _, found := c.Settings.Get("dither"); found {
		method = dither(c)
	}
	return colors.SetDepth(p.Image, bits, method)
}

// setType changes the colors to those of a type.
func setType(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, _ := command.MatchName("type", c.Arg())
	to, _ := raster.ParseType(name)
	if to == raster.TypeUnknown {
		return p.Image, nil
	}
	return colors.SetType(p.Image, to, dither(c))
}

// monochrome makes an image black and white.
func monochrome(c *command.Call, p *command.Picture) (*raster.Image, error) {
	return colors.SetType(p.Image, raster.Bilevel, dither(c))
}

// stretch increases the contrast until a number of pixels are black and a number are white.
func stretch(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) {
		return nil, c.Invalid(c.Arg())
	}
	pixels := float64(p.Width()) * float64(p.Height())
	black, white := v.Rho, v.Rho
	if flags.Has(geometry.HasHeight) {
		white = v.Sigma
	}
	if flags.Has(geometry.Percent) {
		black, white = black*(pixels/100), white*(pixels/100)
	}
	return colors.Stretch(p.Image, black, pixels-white, p.Selection)
}

// threshold makes each pixel black or white. The usual limit is half of the full intensity.
func threshold(c *command.Call, p *command.Picture) (*raster.Image, error) {
	limit := raster.Max / 2.0
	if !c.Plus() {
		if !geometry.IsValid(c.Arg()) {
			return nil, c.Invalid(c.Arg())
		}
		limit = command.ParseFuzz(c.Arg())
	}
	return colors.Threshold(p.Image, limit, p.Selection)
}
