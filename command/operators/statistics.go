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

// Changed: ported to Go from CLISimpleOperatorImage and CLIListOperatorImages in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options that calculate a pixel from several pixels.
func init() {
	register("statistic", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		kind, err := choice(c, "statistic", statistics.ParseKind)
		if err != nil {
			return nil, err
		}
		return statistic(c, p, kind, c.Args[1])
	})
	register("mode", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		c.Warn(errors.New("option has been replaced '-mode', use \"-statistic Mode\""))
		return statistic(c, p, statistics.Mode, c.Arg())
	})
	command.Register("evaluate-sequence", command.Handler{List: evaluateSequence})
}

// statistic calculates each sample from the samples near it.
//
// Parameters:
//   - kind: the value to calculate.
//   - size: the size of the area, such as "5x3".
func statistic(c *command.Call, p *command.Picture, kind statistics.Kind, size string) (*raster.Image, error) {
	v, flags := geometry.Parse(size)
	const largest = 1 << 62
	if !flags.Has(geometry.HasWidth) || !(v.Rho >= 0 && v.Rho < largest && v.Sigma >= 0 && v.Sigma < largest) {
		return nil, fmt.Errorf("invalid argument for option '-statistic' '%s'", size) // The option -noise gives the same message.
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	return statistics.Filter(p.Image, kind, int(v.Rho), int(v.Sigma), filterOptions(c, p))
}

// filterOptions returns the settings of an image for the package statistics.
func filterOptions(c *command.Call, p *command.Picture) statistics.FilterOptions {
	return statistics.FilterOptions{Channels: p.Selection,
		Virtual: named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel)}
}

// evaluateSequence calculates one image from all images.
func evaluateSequence(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	operator, err := choice(c, "evaluate", colors.ParseOperator)
	if err != nil {
		return nil, err
	}
	m, base, err := statistics.Combine(filterLayers(c, images), operator, c.Seed(images[0]))
	if err != nil {
		return nil, err
	}
	return []*command.Picture{images[base].With(m)}, nil
}

// filterLayers returns the images and their settings for the package statistics.
func filterLayers(c *command.Call, images []*command.Picture) []statistics.Layer {
	layers := make([]statistics.Layer, len(images))
	for i, p := range images {
		layers[i] = statistics.Layer{Image: p.Image, FilterOptions: filterOptions(c, p)}
	}
	return layers
}
