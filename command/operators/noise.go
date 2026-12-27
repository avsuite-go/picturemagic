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
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// init registers noise, automatic limits, gray images and color corrections.
func init() {
	register("auto-threshold", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		method, err := choice(c, "autothreshold", colors.ParseThresholdMethod)
		if err != nil {
			return nil, err
		}
		m, err := colors.AutoThreshold(p.Image, method, p.Selection)
		if show, _ := c.Setting(p, "auto-threshold:verbose"); err == nil && isTrue(show) {
			limit, _ := m.Properties.Get("auto-threshold:threshold")
			fmt.Fprintln(c.Stdout, limit)
		}
		return m, err
	})
	register("cdl", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		data, err := c.ReadData(c.Arg())
		if err != nil {
			return nil, err
		}
		correction, err := colors.ParseCorrection(data)
		if err != nil { // The C program gives a warning and continues with the same image.
			c.Warn(err)
			return p.Image, nil
		}
		return colors.Correct(p.Image, correction), nil
	})
	register("grayscale", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		method, err := choice(c, "pixelintensity", raster.ParseIntensity)
		if err != nil {
			return nil, err
		}
		return colors.Grayscale(p.Image, method)
	})
	register("noise", noise)
}

// choice returns the constant with the name in the argument.
//
// Parameters:
//   - list: the list of names for abbreviations.
//   - parse: the function that knows the full names.
func choice[T any](c *command.Call, list string, parse func(string) (T, bool)) (T, error) {
	name, _ := command.MatchName(list, c.Arg())
	v, known := parse(name)
	if !known {
		return v, c.Invalid(c.Arg())
	}
	return v, nil
}

// noise adds noise with "+noise". The option "-noise" is an old name of "-statistic NonPeak".
func noise(c *command.Call, p *command.Picture) (*raster.Image, error) {
	if !c.Plus() {
		c.Warn(errors.New("option has been replaced '-noise', use \"-statistic NonPeak\""))
		return statistic(c, p, statistics.NonPeak, c.Arg())
	}
	kind, err := choice(c, "noise", colors.ParseNoise)
	if err != nil {
		return nil, err
	}
	strength := 1.0
	if text, found := c.Setting(p, "attenuate"); found {
		strength, _ = number.Parse(text)
	}
	return colors.AddNoise(p.Image, kind, strength, colors.NoiseOptions{Channels: p.Selection, Seed: seed(c, p)})
}

// seed returns the number from the option "-seed", or nil if the random numbers must be different each time.
func seed(c *command.Call, p *command.Picture) *uint64 {
	text, found := c.Setting(p, "seed")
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
