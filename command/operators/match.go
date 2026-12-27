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

package operators

import (
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// init registers the options that search for colors, that change the palette, and that use patterns. If a
// color is not known, the C program shows a message and continues with the same image.
func init() {
	register("color-threshold", colorThreshold)
	register("cycle", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		if !geometry.IsValid(c.Arg()) {
			return nil, c.Invalid(c.Arg())
		}
		return colors.Cycle(p.Image, command.ParseInteger(c.Arg()), dither(c))
	})
	register("opaque", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		target, err := colors.Parse(c.Arg())
		if err != nil {
			return p.Image, err
		}
		return colors.Replace(p.Image, target, c.Settings.Color("fill", "black"), match(c, p))
	})
	register("ordered-dither", orderedDither)
	register("random-threshold", randomThreshold)
	register("sort-pixels", func(_ *command.Call, p *command.Picture) (*raster.Image, error) {
		return colors.SortRows(p.Image), nil
	})
	register("transparent", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		target, err := colors.Parse(c.Arg())
		if err != nil {
			return p.Image, err
		}
		return colors.Hide(p.Image, target.Color, match(c, p))
	})
	register("unique-colors", func(_ *command.Call, p *command.Picture) (*raster.Image, error) {
		return statistics.Unique(p.Image)
	})
}

// match returns the settings for operations that search for a color. The sign "+" selects all other pixels.
func match(c *command.Call, p *command.Picture) colors.MatchOptions {
	return colors.MatchOptions{Fuzz: fuzz(c, p), Opposite: c.Plus(), Channels: p.Selection, Convert: conversion(c)}
}

// colorThreshold makes the pixels white that have a color between two colors. The argument is the two colors, with "-" between them.
func colorThreshold(c *command.Call, p *command.Picture) (*raster.Image, error) {
	start, stop := "white", "black"
	if c.Arg() != "" {
		first, last, found := cutColor(c.Arg(), '-')
		if start = first; found {
			stop = last
		}
	}
	first, err := colors.Parse(start)
	if err != nil {
		return p.Image, err
	}
	last, err := colors.Parse(stop)
	if err != nil {
		return p.Image, err
	}
	return colors.ColorThreshold(p.Image, first.Color, last.Color, p.Selection, conversion(c))
}

// orderedDither uses a pattern to decrease the number of values. The argument is the name of the pattern and the number of values, such
// as "o8x8,6" or "o8x8,8,8,4".
func orderedDither(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, list, _ := strings.Cut(strings.TrimLeft(c.Arg(), " \t\n,"), ",")
	pattern, known := colors.FindPattern(strings.TrimSpace(name))
	if !known {
		return nil, c.Invalid(c.Arg())
	}
	usual, levels := 2.0, []float64(nil)
	if list != "" && list[0] >= '0' && list[0] <= '9' {
		parts := strings.Split(list, ",")
		usual, _ = number.Parse(parts[0])
		for _, part := range parts[1:] { // The second number is for the first channel, thus the first number is only for the last ones.
			v, _ := number.Parse(part)
			levels = append(levels, v)
		}
	}
	return colors.OrderedDither(p.Image, pattern, levels, usual, p.Selection)
}

// randomThreshold makes each sample 0 or the maximum value, with a random limit.
func randomThreshold(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	f := percent(flags, raster.Max)
	return colors.RandomThreshold(p.Image, v.Rho*f, v.Sigma*f, colors.NoiseOptions{Channels: p.Selection, Seed: seed(c, p)})
}
