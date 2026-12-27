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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c, and from MorphologyImage in MagickCore/morphology.c in
// ImageMagick 7.1.2-39.

package operators

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options that calculate a pixel from the pixels around it.
func init() {
	for name, effect := range map[string]func(*raster.Image, geometry.Values, morphology.Options) (*raster.Image, error){
		"blur": func(m *raster.Image, v geometry.Values, o morphology.Options) (*raster.Image, error) {
			return morphology.Blur(m, v.Rho, v.Sigma, o)
		},
		"edge": func(m *raster.Image, v geometry.Values, o morphology.Options) (*raster.Image, error) {
			return morphology.Edge(m, v.Rho, o)
		},
		"emboss": func(m *raster.Image, v geometry.Values, o morphology.Options) (*raster.Image, error) {
			return morphology.Emboss(m, v.Rho, v.Sigma, o)
		},
		"gaussian-blur": func(m *raster.Image, v geometry.Values, o morphology.Options) (*raster.Image, error) {
			return morphology.GaussianBlur(m, v.Rho, v.Sigma, o)
		},
		"sharpen": func(m *raster.Image, v geometry.Values, o morphology.Options) (*raster.Image, error) {
			return morphology.Sharpen(m, v.Rho, v.Sigma, o)
		},
		"unsharp": func(m *raster.Image, v geometry.Values, o morphology.Options) (*raster.Image, error) {
			return morphology.Unsharp(m, v.Rho, v.Sigma, v.Xi, v.Psi, o)
		},
	} {
		register(name, func(c *command.Call, p *command.Picture) (*raster.Image, error) {
			v, flags := geometry.Parse(c.Arg())
			if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) {
				return nil, c.Invalid(c.Arg())
			}
			for _, usual := range []struct {
				flag  geometry.Flags
				field *float64
				value float64
			}{{geometry.HasHeight, &v.Sigma, 1}, {geometry.HasX, &v.Xi, 1}, {geometry.HasY, &v.Psi, 0.05}} {
				if !flags.Has(usual.flag) {
					*usual.field = usual.value
				}
			}
			return effect(p.Image, v, morphologyOptions(c, p))
		})
	}
	register("convolve", convolve)
	register("morphology", applyMorphology)
}

// convolve calculates the sum of the pixels around each pixel, with a weight for each of them. The sum of the weights becomes 1.
func convolve(c *command.Call, p *command.Picture) (*raster.Image, error) {
	kernels, err := parseKernels(c, c.Arg())
	if err != nil {
		return nil, c.Invalid(c.Arg())
	}
	kernels[0].Normalize()
	return morphology.Apply(p.Image, morphology.Correlate, 1, kernels, morphologyOptions(c, p))
}

// applyMorphology does a method, such as "Dilate" or "Open:3", with one or more kernels.
func applyMorphology(c *command.Call, p *command.Picture) (*raster.Image, error) {
	text := strings.TrimLeft(c.Arg(), " \t")
	end := strings.IndexAny(text, ":, \t")
	if end < 0 {
		end = len(text)
	}
	name, _ := command.MatchName("morphology", text[:end])
	method, known := morphology.ParseMethod(name)
	if name == "Undefined" { // The name is correct, but there is no calculation.
		c.Warn(fmt.Errorf("invalid option '%s'", c.Arg()))
		return p.Image, nil
	}
	if !known {
		return nil, fmt.Errorf("unrecognized function '%s' '%s'", c.Option.Name, c.Arg())
	}
	iterations := 1
	separator := strings.TrimLeft(text[end:], " \t")
	if count := strings.TrimLeft(separator, ":, \t"); count != "" && separator != count {
		iterations = command.ParseInteger(count)
	}
	kernels, err := parseKernels(c, c.Args[1])
	if err != nil {
		return nil, fmt.Errorf("unable to parse kernel '%s' '%s': %w", c.Option.Name, c.Args[1], err)
	}
	return morphology.Apply(p.Image, method, iterations, kernels, morphologyOptions(c, p))
}

// parseKernels reads the argument for the kernels. If it starts with the character "@", the rest of it is the name of a file.
func parseKernels(c *command.Call, text string) ([]*morphology.Kernel, error) {
	if name, found := strings.CutPrefix(text, "@"); found {
		data, err := c.ReadList(name)
		if err != nil {
			return nil, err
		}
		text = string(data)
	}
	return morphology.ParseKernels(text)
}

// morphologyOptions returns the settings for an image. A value that is not correct causes a warning and has no effect.
func morphologyOptions(c *command.Call, p *command.Picture) morphology.Options {
	o := morphology.Options{
		Channels: p.Selection,
		Virtual:  named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
	}
	if text, found := numericSetting(c, p, "convolve:bias"); found {
		o.Bias = command.ParseInterval(text, raster.Max+1)
	}
	if text, found := numericSetting(c, p, "convolve:scale"); found {
		o.Scale = kernelScale(text)
	}
	if text, found := c.Setting(p, "morphology:compose"); found {
		name, _ := command.MatchName("compose", text)
		var known bool
		if o.Compose, known = composite.ParseMethod(name); !known {
			c.Warn(fmt.Errorf("unrecognized compose operator 'morphology:compose' '%s'", text))
		}
	}
	if show, _ := c.Setting(p, "morphology:showKernel"); isTrue(show) {
		o.Inspect = func(kernels []*morphology.Kernel) {
			fmt.Fprint(c.Stderr, morphology.Describe(kernels, c.Precision()))
		}
	}
	return o
}

// numericSetting returns a setting that must have the form of a geometry. The second result tells if there is a correct value.
//
// Parameters:
//   - p: the image that can have its own setting.
//   - name: the name of the setting.
func numericSetting(c *command.Call, p *command.Picture, name string) (string, bool) {
	text, found := c.Setting(p, name)
	if found && !geometry.IsValid(text) {
		c.Warn(fmt.Errorf("invalid setting '%s' '%s'", name, text))
		return "", false
	}
	return text, found
}

// kernelScale reads the setting "convolve:scale", such as "50%!" or "1,2^".
func kernelScale(text string) *morphology.Scale {
	v, flags := geometry.Parse(text)
	s := &morphology.Scale{Factor: 1}
	factor := percent(flags, 1)
	if flags.Has(geometry.HasWidth) {
		s.Factor = v.Rho * factor
	}
	if flags.Has(geometry.HasHeight) {
		s.Original = v.Sigma * factor
	}
	switch {
	case flags.Has(geometry.Minimum):
		s.Normalize = morphology.NormalizeEach
	case flags.Has(geometry.Exact):
		s.Normalize = morphology.NormalizeSum
	}
	return s
}
