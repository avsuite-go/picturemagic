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

// Changed: ported to Go from MagickCore/composite.c in ImageMagick 7.1.2-39.

package composite

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// newBlend returns the calculations of a method.
//
// Parameters:
//   - canvas, source: the images.
//   - method: the method.
//   - o: the settings. Some methods read numbers from [Options.Args].
func newBlend(canvas, source *raster.Image, method Method, o *Options) (blend, error) {
	args, flags := geometry.Parse(o.Args)
	b, found := blends[method]
	b.share = 1
	switch method {
	case Blend, Dissolve:
		b = mixture(method, o.Args != "", args, flags)
	case Mathematics:
		if o.Args != "" && flags == 0 {
			return b, fmt.Errorf("%v: %q: %w", method, o.Args, geometry.ErrInvalid)
		}
		b = mathematics(args)
		b.share = 1
	case Threshold:
		b = threshold(o.Args != "", args, flags)
		b.share = 1
	case Colorize, Hue, Luminize, Saturate, Modulate:
		b = recolor(method, args, flags, o)
		b.share = 1
	case ChangeMask:
		b.prepare = comparison(canvas, source, o)
	case CopyAlpha:
		if !source.Has(raster.Alpha) {
			b.alpha = func(p *pair) float64 { return p.si }
		}
	default:
		if !found {
			return b, fmt.Errorf("%v: %w", method, ErrMethod)
		}
	}
	if o.Separate {
		if b.plain != nil {
			b.color = b.plain
		}
		if b.plainAlpha != nil {
			b.alpha = b.plainAlpha
		}
	}
	return b, nil
}

// mixture makes the calculations of [Blend] and [Dissolve].
//
// Parameters:
//   - given: the user gave the arguments.
//   - args, flags: the percentages of the source and of the canvas.
func mixture(method Method, given bool, args geometry.Values, flags geometry.Flags) blend {
	source, canvas := 1.0, 1.0
	if given {
		if source = args.Rho / 100; method == Blend {
			canvas = 1 - source
		} else if source > 1 { // Above 100 percent, the canvas becomes less.
			source, canvas = 1, 2-source
		}
		if flags.Has(geometry.HasHeight) {
			canvas = args.Sigma / 100
		}
	}
	if method == Blend {
		return blend{
			cover: func(sa, da float64) float64 { return unity(float64(source*sa) + float64(canvas*da)) },
			color: func(p *pair) float64 { return p.gain * (float64(source*p.sa*p.sc) + float64(canvas*p.da*p.dc)) },
			share: canvas,
		}
	}
	source, canvas = unity(source), unity(canvas)
	return blend{
		cover: func(sa, da float64) float64 {
			return float64(source*sa*(-canvas*da)) + float64(source*sa) + float64(canvas*da)
		},
		color: func(p *pair) float64 {
			return p.gain * (float64(source*p.sa*p.sc) - float64(source*p.sa*canvas*p.da*p.dc) + float64(canvas*p.da*p.dc))
		},
		share: canvas,
	}
}

// mathematics makes the calculations of [Mathematics].
//
// Parameters:
//   - v: the four factors: for the product of the two images, for the source, for the canvas, and the constant.
func mathematics(v geometry.Values) blend {
	return premultiplied(func(p *pair) float64 {
		return float64(v.Rho*p.sca*p.dca) + float64(v.Sigma*p.sca*p.da) + float64(v.Xi*p.dca*p.sa) + float64(v.Psi*p.sa*p.da) + p.rest()
	}).withPlain(func(sc, dc float64) float64 {
		s, d := unit*sc, unit*dc
		return raster.Max * (float64(v.Rho*s*d) + float64(v.Sigma*s) + float64(v.Xi*d) + v.Psi)
	})
}

// threshold makes the calculations of [Threshold].
//
// Parameters:
//   - given: the user gave the arguments.
//   - args, flags: the factor for the difference, and the smallest difference that has an effect.
func threshold(given bool, args geometry.Values, flags geometry.Flags) blend {
	amount, limit := 0.5, float64(float32(0.05))
	if given {
		amount = args.Rho
	}
	if flags.Has(geometry.HasHeight) {
		limit = args.Sigma
	}
	limit *= raster.Max
	return blend{color: func(p *pair) float64 {
		s, d := p.ratios()
		if !(math.Abs(2*(s-d)) < limit) {
			d += float64((s - d) * amount)
		}
		return raster.Max * (float64(p.sa*p.da*unity(d)) + p.rest())
	}}
}

// recolor makes the calculations of the methods that change the hue, the chroma or the luma of the canvas.
//
// Parameters:
//   - args, flags: the percentages of the luma and the chroma, for [Modulate].
//   - o: the settings.
func recolor(method Method, args geometry.Values, flags geometry.Flags, o *Options) blend {
	space := colors.NewSpace(o.Space, o.Luminance, colors.Options{Illuminant: o.Illuminant})
	encode := func(p *[4]float64) [3]float64 { return space.Encode(p[0], p[1], p[2]) }
	if method != Modulate {
		return together(func(p *pair) {
			s, d := encode(&p.source), encode(&p.canvas)
			switch method {
			case Colorize:
				d[0], d[1] = s[0], s[1]
			case Hue:
				d[0] = s[0]
			case Luminize:
				d[2] = s[2]
			case Saturate:
				d[1] = s[1]
			}
			p.mixed = space.Decode(d)
		})
	}
	const middle = (raster.Max + 1.0) / 2
	light, chroma := 100.0, 100.0
	if o.Args != "" {
		light = args.Rho
	}
	if flags.Has(geometry.HasHeight) {
		chroma = args.Sigma
	}
	b := together(func(p *pair) {
		change := math.Trunc(p.si - middle)
		if change == 0 {
			p.mixed = [3]float64(p.canvas[:3])
			return
		}
		d := encode(&p.canvas)
		d[1] *= 0.01 * chroma
		d[2] += float64(0.01*light*change) / middle
		p.mixed = space.Decode(d)
	})
	b.color = func(p *pair) float64 {
		if isZero(raster.Max*p.sa) || p.channel > raster.Blue {
			return p.dc
		}
		return p.mixed[p.channel] // This method also changes the transparent pixels of the canvas.
	}
	return b.withAlpha(canvasAlpha)
}

// comparison returns the function that tells if two pixels are almost equal, for [ChangeMask].
//
// Parameters:
//   - canvas, source: the images.
//   - o: the settings with the permitted distance.
func comparison(canvas, source *raster.Image, o *Options) func(p *pair) {
	var channels []raster.Channel
	for _, c := range canvas.Space.Channels() {
		if o.Channels.Has(c) {
			channels = append(channels, c)
		}
	}
	limit := 2 * o.Fuzz * o.Fuzz
	if limit <= 0 {
		limit = epsilon
	}
	limit *= 1 + epsilon
	alpha := source.Has(raster.Alpha) && o.Channels.Has(raster.Alpha)
	return func(p *pair) {
		p.equal = true
		for _, c := range channels {
			d := float64(p.sa*p.source[c]) - float64(p.da*p.canvas[c])
			p.equal = p.equal && d*d <= limit
		}
		if d := raster.Max * (p.sa - p.da); alpha && !(d*d <= limit) {
			p.equal = false
		}
	}
}
