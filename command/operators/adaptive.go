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

	"github.com/avsuite-go/picturemagic/adaptive"
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options that examine the image before they change the colors.
func init() {
	register("clahe", localContrast)
	register("kmeans", cluster)
	register("lat", localThreshold)
}

// localContrast increases the contrast in each part of an image. The argument is "WIDTHxHEIGHT+GROUPS+LIMIT".
func localContrast(c *command.Call, p *command.Picture) (*raster.Image, error) {
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	size, _, err := geometry.Region(c.Arg(), p.Width(), p.Height())
	if err != nil {
		return nil, c.Invalid(c.Arg())
	}
	v, _ := geometry.Parse(c.Arg())
	return adaptive.Contrast(p.Image, adaptive.ContrastOptions{
		Width: size.Width, Height: size.Height, Bins: size.X, Limit: v.Psi,
		Virtual: named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
	})
}

// cluster decreases the number of colors. The argument is "COLORSxITERATIONS+TOLERANCE".
func cluster(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) || !isSize(v.Rho) || !isSize(v.Sigma) {
		return nil, c.Invalid(c.Arg())
	}
	o := colors.ClusterOptions{Colors: int(v.Rho), Iterations: 300, Tolerance: 0.0001}
	if flags.Has(geometry.HasHeight) {
		o.Iterations = int(v.Sigma)
	}
	if flags.Has(geometry.HasX) {
		o.Tolerance = v.Xi
	}
	if text, found := c.Setting(p, "kmeans:seed-colors"); found {
		o.Seeds = []colors.Spec{}
		for name := range strings.SplitSeq(text, ";") {
			color, err := colors.Parse(name)
			if err != nil {
				c.Warn(err)
				color = colors.Spec{Color: raster.Color{Alpha: raster.Max}, Depth: 8}
			}
			o.Seeds = append(o.Seeds, color)
		}
	}
	return colors.Cluster(p.Image, o)
}

// localThreshold makes the image black and white. The argument is "WIDTHxHEIGHT+OFFSET", and "%" is only for the offset.
func localThreshold(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) || !isSize(v.Rho) || !isSize(v.Sigma) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	return adaptive.Threshold(p.Image, adaptive.ThresholdOptions{
		Width: int(v.Rho), Height: int(v.Sigma), Offset: v.Xi * percent(flags, raster.Max), Channels: p.Selection,
		Virtual: named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
	})
}
