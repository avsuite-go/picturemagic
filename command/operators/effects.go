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
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/effects"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// effect is an option with a geometry argument for the package effects.
type effect struct {
	needs geometry.Flags // The argument must have one or more of these numbers.
	sigma float64        // The usual value of the second number.
	run   func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error)
}

// init registers the effects.
func init() {
	const either = geometry.HasWidth | geometry.HasHeight
	for name, e := range map[string]effect{
		"adaptive-blur": {either, 1, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.AdaptiveBlur(m, v.Rho, v.Sigma, o)
		}},
		"adaptive-sharpen": {either, 1, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.AdaptiveSharpen(m, v.Rho, v.Sigma, o)
		}},
		"charcoal": {either, 1, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Charcoal(m, v.Rho, v.Sigma, o)
		}},
		"implode": {geometry.HasWidth, 0, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Implode(m, v.Rho, o)
		}},
		"kuwahara": {either, math.NaN(), func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			if math.IsNaN(v.Sigma) {
				v.Sigma = v.Rho - 0.5
			}
			return effects.Kuwahara(m, v.Rho, v.Sigma, o)
		}},
		"motion-blur": {either, 1, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.MotionBlur(m, v.Rho, v.Sigma, v.Xi, o)
		}},
		"paint": {either, 0, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Paint(m, v.Rho, v.Sigma, o)
		}},
		"rotational-blur": {geometry.HasWidth, 0, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.RotationalBlur(m, v.Rho, o)
		}},
		"sketch": {either, 1, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Sketch(m, v.Rho, v.Sigma, v.Xi, o)
		}},
		"spread": {geometry.HasWidth, 0, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Spread(m, v.Rho, o)
		}},
		"swirl": {geometry.HasWidth, 0, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Swirl(m, v.Rho, o)
		}},
		"wave": {either, 1, func(m *raster.Image, v geometry.Values, o effects.Options) (*raster.Image, error) {
			return effects.Wave(m, v.Rho, v.Sigma, o)
		}},
	} {
		register(name, func(c *command.Call, p *command.Picture) (*raster.Image, error) {
			v, flags := geometry.Parse(c.Arg())
			if !flags.Has(e.needs) {
				return nil, c.Invalid(c.Arg())
			}
			if !flags.Has(geometry.HasHeight) {
				v.Sigma = e.sigma
			}
			return e.run(p.Image, v, effectOptions(c, p))
		})
	}
	register("bilateral-blur", bilateralBlur)
	register("blue-shift", blueShift)
	register("despeckle", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		return effects.Despeckle(p.Image, effectOptions(c, p))
	})
	register("enhance", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		return effects.Enhance(p.Image, effectOptions(c, p))
	})
	register("guided-filter", guidedFilter)
	register("local-contrast", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		v, flags := geometry.Parse(c.Arg())
		if !flags.Has(geometry.HasWidth) {
			v.Rho = 10
		}
		if !flags.Has(geometry.HasHeight) {
			v.Sigma = 12.5
		}
		return effects.LocalContrast(p.Image, v.Rho, v.Sigma, effectOptions(c, p))
	})
	register("raise", raise)
	register("selective-blur", selectiveBlur)
	register("shade", shade)
	register("shadow", shadow)
	command.Register("vignette", command.Handler{Image: command.Fresh(vignette)})
	register("wavelet-denoise", waveletDenoise)
}

// effectOptions returns the settings for an image.
func effectOptions(c *command.Call, p *command.Picture) effects.Options {
	return effects.Options{
		Channels:      p.Selection,
		Virtual:       named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
		Interpolation: interpolation(c, p), Filter: filter(c, p), Seed: c.Seed(p),
	}
}

// blueShift makes a scene at night. The option "+blue-shift" uses the usual brightness.
func blueShift(c *command.Call, p *command.Picture) (*raster.Image, error) {
	factor := 1.5
	if !c.Plus() {
		v, flags := geometry.Parse(c.Arg())
		if !flags.Has(geometry.HasWidth) {
			return nil, c.Invalid(c.Arg())
		}
		factor = v.Rho
	}
	return effects.BlueShift(p.Image, factor)
}

// vignette makes the edges of the image weaker. The argument is the size of the blur and the width of the edges.
func vignette(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth | geometry.HasHeight) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	width, height := float64(p.Width()), float64(p.Height())
	if flags.Has(geometry.Percent) {
		v.Xi, v.Psi = v.Xi*width/100, v.Psi*height/100
	}
	if !flags.Has(geometry.HasX) {
		v.Xi = 0.1 * width
	}
	if !flags.Has(geometry.HasY) {
		v.Psi = 0.1 * height
	}
	return effects.Vignette(p.Image, v.Rho, v.Sigma, int(math.Ceil(v.Xi-0.5)), int(math.Ceil(v.Psi-0.5)), effectOptions(c, p))
}

// raise makes a button from the image. The option "+raise" makes a button that is lower than the area around it.
func raise(c *command.Call, p *command.Picture) (*raster.Image, error) {
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	size, _, err := onPage(c, p)
	if err != nil {
		return nil, err
	}
	return effects.Raise(p.Image, size.Width, size.Height, c.Plus(), effectOptions(c, p))
}

// shade shows the image as a surface in a light. The option "+shade" keeps the colors.
func shade(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) || !flags.Has(geometry.HasHeight) {
		return nil, c.Invalid(c.Arg())
	}
	return effects.Shade(p.Image, !c.Plus(), effects.Light{Azimuth: v.Rho, Elevation: v.Sigma}, effectOptions(c, p))
}

// shadow makes the shadow of an image. The argument is "OPACITYxSIGMA+X+Y".
func shadow(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	if !flags.Has(geometry.HasX) {
		v.Xi = 4
	}
	if !flags.Has(geometry.HasY) {
		v.Psi = 4
	}
	near := func(v float64) int { return int(math.Ceil(v - 0.5)) }
	return effects.Shadow(p.Image, v.Rho, v.Sigma, near(v.Xi), near(v.Psi), effectOptions(c, p))
}

// selectiveBlur blurs the areas without edges. The argument is "RADIUSxSIGMA+LIMIT", and "%" is only for the limit.
func selectiveBlur(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	return effects.SelectiveBlur(p.Image, v.Rho, v.Sigma, v.Xi*percent(flags, raster.Max), effectOptions(c, p))
}

// bilateralBlur blurs the image but keeps the edges. The argument is "WIDTHxHEIGHT+INTENSITY+DISTANCE".
func bilateralBlur(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) || !isSize(v.Rho) || !isSize(v.Sigma) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	diagonal := math.Sqrt(float64(v.Rho*v.Rho) + float64(v.Sigma*v.Sigma))
	if !flags.Has(geometry.HasX) {
		v.Xi = diagonal
	}
	if !flags.Has(geometry.HasY) {
		v.Psi = 0.25 * diagonal
	}
	b := effects.BilateralOptions{Width: int(v.Rho), Height: int(v.Sigma), Intensity: v.Xi, Distance: v.Psi}
	return effects.BilateralBlur(p.Image, b, effectOptions(c, p))
}

// isSize tells if a number can be a width or a height.
func isSize(v float64) bool { return v >= 0 && v < 1<<53 }

// waveletDenoise removes noise. The argument is "LIMITxSOFTNESS". The sign "%" is for both numbers, as in ImageMagick.
func waveletDenoise(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 0
	}
	factor := percent(flags, raster.Max)
	return effects.WaveletDenoise(p.Image, v.Rho*factor, v.Sigma*factor)
}

// guidedFilter makes the image smooth. The argument is the radius, the strength and the factor for a faster calculation, such as
// "4x0.01x2". The setting "guided-filter:guide" has the name of an image with the edges.
func guidedFilter(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 0.01
	}
	if !flags.Has(geometry.HasX) {
		v.Xi = 1
		if parts := strings.FieldsFunc(c.Arg(), func(r rune) bool { return r == 'x' || r == 'X' }); len(parts) > 2 {
			v.Xi, _ = number.Parse(parts[2])
		}
	}
	if !(v.Xi >= 1) {
		v.Xi = 1
	}
	factor := min(v.Xi, float64(max(p.Width(), p.Height())))
	o := effects.GuidedOptions{Radius: v.Rho, Epsilon: v.Sigma, Subsampling: int(factor + 0.5)}
	if name, found := c.Settings.Get("guided-filter:guide"); found {
		images, err := c.Read(name)
		if err != nil {
			return nil, err
		}
		o.Guide = images[0].Image
	}
	if text, found := c.Setting(p, "guided-filter:mode"); found {
		mode, known := effects.ParseGuideMode(text)
		if !known {
			c.Warn(fmt.Errorf("invalid argument for option 'guided-filter:mode=%s'", text))
		}
		o.Mode = mode
	}
	return effects.GuidedFilter(p.Image, p.Selection, o)
}
