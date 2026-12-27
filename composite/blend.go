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
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	unit    = 1.0 / raster.Max // The factor from a sample to the range from 0 to 1.
	epsilon = 1e-12            // A number with a smaller absolute value is the same as 0.
)

// unity returns the nearest number from 0 to 1. The result for a value that is not a number is 0.
func unity(v float64) float64 {
	switch {
	case !(v > 0):
		return 0
	case v < 1:
		return v
	}
	return 1
}

// isZero tells if a number is almost 0.
func isZero(v float64) bool { return math.Abs(v) < epsilon }

// pair has a pixel of the source and the pixel of the canvas below it.
type pair struct {
	sa, da float64 // The alpha values, from 0 to 1.
	cover  float64 // The alpha value of the result, from 0 to 1. Some methods use a different value for the alpha channel.
	gain   float64 // The reciprocal of cover.

	// These are for the current channel.
	channel  raster.Channel
	sc, dc   float64 // The samples.
	sca, dca float64 // The samples multiplied by alpha, from 0 to 1.

	// These have values only for the methods that use the full color.
	source, canvas [4]float64 // Red, green, blue and black.
	si, di         float64    // The brightness.
	mixed          [3]float64 // The result of [blend.prepare]: red, green and blue.
	equal          bool       // The result of [blend.prepare] for [ChangeMask].
}

// straight returns the color of the source and of the canvas, from 0 to 1.
func (p *pair) straight() (s, d float64) {
	s, d = p.ratios()
	return unity(s), unity(d)
}

// ratios returns the same colors as straight, but it does not limit them.
func (p *pair) ratios() (s, d float64) {
	if p.sa > 0 {
		s = p.sca / p.sa
	}
	if p.da > 0 {
		d = p.dca / p.da
	}
	return s, d
}

// rest returns the parts of the two images that the other image does not cover.
func (p *pair) rest() float64 { return float64(p.sca*(1-p.da)) + float64(p.dca*(1-p.sa)) }

// formula calculates a sample or an alpha value from two pixels.
type formula func(p *pair) float64

// surround tells what occurs with the pixels of the canvas around the source.
type surround uint8

// These are the values of [surround].
const (
	surroundSource    surround = iota // The virtual pixels of the source replace them.
	surroundHidden                    // They become transparent, but keep the color.
	surroundClear                     // They become transparent black.
	surroundUnchanged                 // They stay.
)

// blend has the calculations of a method. The results of color and alpha are samples, from 0 to [raster.Max].
type blend struct {
	cover  func(sa, da float64) float64 // The value for [pair.cover]. If nil, it is 1.
	color  formula                      // The sample of a color channel.
	alpha  formula                      // The sample of the alpha channel. If nil, it is pair.cover.
	around surround

	// ImageMagick has a simple calculation of some methods for images without alpha. [Options.Separate] selects it.
	plain, plainAlpha formula

	full    bool          // The formulas use the full colors and the brightness.
	prepare func(p *pair) // The function gets a call for each pixel, before the first channel. It can be nil.
	share   float64       // The part of the alpha that surroundSource keeps.
}

// These are the usual functions for the alpha value of the result.
var (
	coverOver  = func(sa, da float64) float64 { return sa + da - float64(sa*da) }
	coverUnity = func(sa, da float64) float64 { return unity(sa + da - float64(sa*da)) }
	coverBoth  = func(sa, da float64) float64 { return sa * da }
)

// These are the usual functions for a sample.
var (
	sourceColor = func(p *pair) float64 { return p.sc }
	canvasColor = func(p *pair) float64 { return p.dc }
	sourceAlpha = func(p *pair) float64 { return raster.Max * p.sa }
	canvasAlpha = func(p *pair) float64 { return raster.Max * p.da }
	transparent = func(*pair) float64 { return 0 }
)

// scaled makes a [formula] from the premultiplied color of the result.
//
// Parameters:
//   - f: the function. Its result is a color from 0 to 1, multiplied by the alpha of the result.
func scaled(f formula) formula {
	return func(p *pair) float64 { return raster.Max * p.gain * f(p) }
}

// separable makes the calculations for a method with a function of two colors. The result of the function is for the area with both
// images. The other areas show the unchanged images.
//
// Parameters:
//   - f: the function of the source and the canvas. The numbers are from 0 to 1.
func separable(f func(s, d float64) float64) blend {
	return blend{cover: coverUnity, color: scaled(func(p *pair) float64 {
		s, d := p.straight()
		return unity(float64(p.sa*p.da*f(s, d)) + p.rest())
	})}
}

// premultiplied makes the calculations for a method with a function of two premultiplied colors.
//
// Parameters:
//   - f: refer to [scaled].
func premultiplied(f formula) blend { return blend{cover: coverUnity, color: scaled(f)} }

// layer makes the calculations for the methods that have an own rule for alpha, such as [In].
//
// Parameters:
//   - cover: the alpha value of the result.
//   - f: refer to [scaled].
//   - around: refer to [blend].
func layer(cover func(sa, da float64) float64, f formula, around surround) blend {
	return blend{cover: cover, color: scaled(f), around: around}
}

// withPlain adds the calculation for [Options.Separate].
//
// Parameters:
//   - f: the function of the two samples.
func (b blend) withPlain(f func(sc, dc float64) float64) blend {
	b.plain = func(p *pair) float64 { return f(p.sc, p.dc) }
	return b
}

// withAlpha sets the calculation of the alpha channel.
func (b blend) withAlpha(f formula) blend {
	b.alpha = f
	return b
}

// multiply returns the formula for [Multiply]. [Overlay] also uses it.
func multiply(p *pair) float64 { return float64(p.sca*p.dca) + p.rest() }

// lighter returns the formula of [Darken] and [Lighten].
//
// Parameters:
//   - first: tells if the source is on the canvas. The arguments are the two colors, multiplied by both alpha values.
func lighter(first func(s, d float64) bool) formula {
	return func(p *pair) float64 {
		if first(p.sca*p.da, p.dca*p.sa) {
			return p.sca + float64(p.dca*(1-p.sa))
		}
		return p.dca + float64(p.sca*(1-p.da))
	}
}

// brighter makes the calculations of [DarkenIntensity] and [LightenIntensity], which copy a full pixel.
//
// Parameters:
//   - first: tells if the source is the result. The arguments are the brightness of the source and of the canvas.
func brighter(first func(s, d float64) bool) blend {
	pick := func(weighted bool, source, canvas formula) formula {
		return func(p *pair) float64 {
			s, d := p.si, p.di
			if weighted {
				s, d = p.sa*s, p.da*d
			}
			if first(s, d) {
				return source(p)
			}
			return canvas(p)
		}
	}
	return blend{
		full:  true,
		color: pick(true, sourceColor, canvasColor), alpha: pick(true, sourceAlpha, canvasAlpha),
		plain: pick(false, sourceColor, canvasColor), plainAlpha: pick(false, sourceAlpha, canvasAlpha),
	}
}

// quotient returns a·max/b, or the maximum if b is almost 0.
func quotient(a, b float64) float64 {
	if isZero(b) {
		return raster.Max
	}
	return raster.Max * (a / b)
}

// softLight returns the function of [SoftLight] and [PegtopLight].
func softLight(s, d float64) float64 {
	if s <= 0.5 {
		return d - float64((1-float64(2*s))*d*(1-d))
	}
	curve := math.Sqrt(d)
	if d <= 0.25 {
		curve = (float64((float64(16*d)-12)*d) + 4) * d
	}
	return d + float64((float64(2*s)-1)*(curve-d))
}

// vivid returns the function of [VividLight] and [HardMix].
func vivid(s, d float64) float64 {
	switch {
	case s <= epsilon:
		return 0
	case s <= 0.5:
		return 1 - (1-d)/(2*s)
	case 1-(2*s-1) <= epsilon:
		return 1
	}
	return d / (1 - (2*s - 1))
}

// under returns true if a is less than b.
func under(a, b float64) bool { return a < b }

// above returns true if a is more than b.
func above(a, b float64) bool { return a > b }

// blends has the calculations of the methods without settings. [newBlend] has the other methods.
var blends = map[Method]blend{
	Undefined: {color: sourceColor},
	Blur:      {color: sourceColor, alpha: sourceAlpha}, // Refer to [warp] for the source of these three methods.
	Displace:  {color: sourceColor, alpha: sourceAlpha},
	Distort:   {color: sourceColor, alpha: sourceAlpha},
	Intensity: {color: sourceColor},
	Src:       {color: sourceColor, alpha: sourceAlpha},
	Dst:       {color: canvasColor, alpha: canvasAlpha},
	None:      {color: func(p *pair) float64 { return raster.Max * p.dca }, alpha: canvasAlpha},
	Clear:     {color: transparent, alpha: transparent, around: surroundClear},
	Copy:      {color: func(p *pair) float64 { return raster.Max * p.sca }, alpha: sourceAlpha, around: surroundClear},

	// These are the methods of Porter and Duff.
	Over:    layer(coverOver, func(p *pair) float64 { return p.sca + float64(p.dca*(1-p.sa)) }, surroundUnchanged),
	DstOver: layer(coverOver, func(p *pair) float64 { return p.dca + float64(p.sca*(1-p.da)) }, surroundSource),
	In:      layer(coverBoth, func(p *pair) float64 { return p.sca * p.da }, surroundHidden),
	DstIn:   layer(coverBoth, func(p *pair) float64 { return p.dca * p.sa }, surroundHidden),
	Out: layer(func(sa, da float64) float64 { return sa * (1 - da) },
		func(p *pair) float64 { return p.sca * (1 - p.da) }, surroundHidden),
	DstOut: layer(func(sa, da float64) float64 { return da * (1 - sa) },
		func(p *pair) float64 { return p.dca * (1 - p.sa) }, surroundSource),
	Atop: {alpha: canvasAlpha, color: func(p *pair) float64 {
		return raster.Max * number.Reciprocal(p.da) * (float64(p.sca*p.da) + float64(p.dca*(1-p.sa)))
	}},
	DstAtop: {alpha: sourceAlpha, around: surroundHidden, color: func(p *pair) float64 {
		return raster.Max * number.Reciprocal(p.sa) * (float64(p.dca*p.sa) + float64(p.sca*(1-p.da)))
	}},
	Xor: layer(func(sa, da float64) float64 { return sa + da - float64(2*sa*da) }, (*pair).rest, surroundSource),
	Plus: {
		cover: func(sa, da float64) float64 { return unity(sa + da) },
		color: func(p *pair) float64 { return raster.Max * (p.sca + p.dca) },
		plain: func(p *pair) float64 { return p.sc + p.dc },
	},

	// These methods select a pixel or a channel.
	CopyAlpha: {full: true, color: canvasColor, alpha: sourceAlpha, around: surroundHidden},
	ChangeMask: {full: true, color: canvasColor, around: surroundHidden, alpha: func(p *pair) float64 {
		if p.equal {
			return 0
		}
		return raster.Max * p.da
	}},
	Bumpmap: {
		cover: coverUnity, full: true,
		alpha: func(p *pair) float64 { return p.si * p.da },
		color: func(p *pair) float64 {
			if isZero(raster.Max * p.sa) {
				return p.dc
			}
			return unit * p.si * p.dc
		},
	},
	Darken:           premultiplied(lighter(under)).withPlain(func(s, d float64) float64 { return min(s, d) }),
	Lighten:          premultiplied(lighter(above)).withPlain(func(s, d float64) float64 { return max(s, d) }),
	DarkenIntensity:  brighter(under),
	LightenIntensity: brighter(above),

	// These methods have a formula for each channel.
	Difference: separable(func(s, d float64) float64 { return math.Abs(s - d) }).
		withPlain(func(s, d float64) float64 { return math.Abs(s - d) }).
		withAlpha(func(p *pair) float64 { return raster.Max * math.Abs(p.sa-p.da) }),
	Exclusion:   separable(func(s, d float64) float64 { return unity(s + d - float64(2*s*d)) }),
	LinearBurn:  separable(func(s, d float64) float64 { return unity(s + d - 1) }),
	LinearDodge: separable(func(s, d float64) float64 { return unity(s + d) }),
	LinearLight: separable(func(s, d float64) float64 { return unity(d + float64(2*s) - 1) }),
	Screen: separable(func(s, d float64) float64 { return unity(s + d - float64(s*d)) }).withPlain(func(sc, dc float64) float64 {
		s, d := unit*sc, unit*dc
		return raster.Max * unity(s+d-float64(s*d))
	}),
	HardLight: separable(func(s, d float64) float64 {
		if s <= 0.5 {
			return 2 * s * d
		}
		return 1 - float64(2*(1-s)*(1-d))
	}),
	HardMix: separable(func(s, d float64) float64 {
		if vivid(s, d) < 0.5 {
			return 0
		}
		return 1
	}),
	PinLight: separable(func(s, d float64) float64 {
		if s <= 0.5 {
			return min(d, 2*s)
		}
		return max(d, float64(2*s)-1)
	}),
	SoftLight: separable(softLight),
	ColorBurn: premultiplied(func(p *pair) float64 {
		s, d := p.straight()
		burn := 0.0
		if !isZero(s) {
			burn = min(1, max(0, 1-(1-d)/s))
		}
		return unity(float64(p.sa*p.da*burn) + float64(p.sa*(1-p.da)*s) + float64(p.da*(1-p.sa)*d))
	}),
	ColorDodge: premultiplied(func(p *pair) float64 {
		s, d := p.straight()
		dodge := 0.0
		if s >= 1 {
			dodge = 1
		} else if d > 0 {
			dodge = min(1, d/(1-s))
		}
		return float64(p.sa*p.da*dodge) + p.rest()
	}),
	VividLight: premultiplied(func(p *pair) float64 {
		if isZero(p.sa) || isZero(p.da) {
			return float64(p.sa*p.da) + p.rest()
		}
		s, d := p.straight()
		return float64(p.sa*p.da*unity(vivid(s, d))) + p.rest()
	}),
	Divide: premultiplied(func(p *pair) float64 {
		s, d := p.ratios()
		ratio := 1.0
		if !isZero(s) {
			ratio = unity(d / s)
		}
		return unity(p.rest() + float64(p.sa*p.da*ratio))
	}),
	DivideDst: premultiplied(func(p *pair) float64 {
		if isZero(p.dca) {
			return p.sca + (1 - p.sa)
		}
		return p.sca/p.dca + p.rest()
	}).withPlain(quotient),
	DivideSrc: premultiplied(func(p *pair) float64 {
		if isZero(p.sca) {
			return p.dca + (1 - p.da)
		}
		return p.dca/p.sca + p.rest()
	}).withPlain(func(s, d float64) float64 { return quotient(d, s) }),
	MinusDst: blend{cover: coverUnity, color: func(p *pair) float64 {
		return p.gain * (float64(p.sa*p.sc) + float64(p.da*p.dc) - float64(2*p.da*p.dc*p.sa))
	}}.
		withPlain(func(s, d float64) float64 { return d - s }),
	MinusSrc: blend{cover: coverUnity, color: func(p *pair) float64 {
		return p.gain * (float64(p.da*p.dc) + float64(p.sa*p.sc) - float64(2*p.sa*p.sc*p.da))
	}}.
		withPlain(func(s, d float64) float64 { return s - d }),
	Multiply: {
		cover: coverUnity, color: scaled(multiply),
		plain:      func(p *pair) float64 { return unit * p.sc * p.dc },
		plainAlpha: func(p *pair) float64 { return raster.Max * p.sa * p.da },
	},
	Overlay: premultiplied(func(p *pair) float64 {
		if 2*p.dca < p.da {
			return multiply(p) + float64(p.dca*p.sca)
		}
		return float64(p.da*p.sa) - float64(2*(p.sa-p.sca)*(p.da-p.dca)) + p.rest()
	}),
	ModulusAdd: {
		cover: func(sa, da float64) float64 {
			if sa+da <= 1 {
				return sa + da
			}
			return sa + da - 1
		},
		color: func(p *pair) float64 { return raster.Max * (p.sca + p.dca - math.Floor(p.sca+p.dca)) },
		plain: func(p *pair) float64 {
			if v := p.sc + p.dc; v <= raster.Max {
				return v
			}
			return p.sc + p.dc - raster.Max
		},
	},
	ModulusSubtract: {
		cover: func(sa, da float64) float64 {
			if sa-da >= 0 {
				return sa - da
			}
			return sa - da + 1
		},
		color: func(p *pair) float64 { return raster.Max * (p.sca - p.dca - math.Floor(p.sca-p.dca)) },
		plain: func(p *pair) float64 {
			if v := p.sc - p.dc; v >= 0 {
				return v
			}
			return p.sc - p.dc + raster.Max
		},
	},
	Negate: {
		color: func(p *pair) float64 {
			s, d := p.ratios()
			return raster.Max * ((1 - math.Abs(1-s-d)) * p.da)
		},
		alpha: func(p *pair) float64 { return raster.Max * (1 - p.sa - p.da) },
	},
	Interpolate: {
		color: func(p *pair) float64 { return cosines(p.sca, p.dca) },
		alpha: func(p *pair) float64 { return cosines(p.sa, p.da) },
	},
	Freeze: premultiplied(func(p *pair) float64 {
		if p.dca == 0 {
			return 0
		}
		return unity(1 - float64((1-p.sca)*(1-p.sca))/p.dca)
	}).withAlpha(func(p *pair) float64 {
		return max(0, raster.Max*(1-float64((1-p.sa)*(1-p.sa)*number.Reciprocal(p.da))))
	}),
	Reflect: {
		color: func(p *pair) float64 {
			s, d := p.ratios()
			return raster.Max * unity(coverOver(p.sa, p.da)*reflect(s, d))
		},
		plain: func(p *pair) float64 { return raster.Max * unity(reflect(unit*p.sc, unit*p.dc)) },
		alpha: func(p *pair) float64 { return min(raster.Max, raster.Max*(p.sa*p.sa*number.Reciprocal(1-p.da))) },
	},
	PegtopLight: premultiplied(func(p *pair) float64 {
		if isZero(p.da) {
			return p.sca
		}
		s, d := unity(p.sca), unity(p.dca/p.da)
		return float64(unity(softLight(s, d))*p.da*p.sa) + float64(p.dca*(1-p.sa))
	}),
	SoftBurn: premultiplied(func(p *pair) float64 {
		s, d := unity(p.sca), unity(p.dca)
		switch {
		case d <= 0:
			return 0
		case s >= 1:
			return 1
		}
		return unity(1 - min(1, (1-d)/s))
	}),
	SoftDodge: premultiplied(func(p *pair) float64 {
		s, d := unity(p.sca), unity(p.dca)
		switch {
		case s <= 0:
			return d
		case d >= 1:
			return 1
		}
		return unity(min(1, d/(1-s)))
	}),
	Stamp: {
		color: func(p *pair) float64 { return raster.Max * unity(p.sca+p.dca-1) },
		alpha: func(p *pair) float64 { return raster.Max * (p.sa + float64(p.da*p.da) - 1) },
	},
	RMSE: together(func(p *pair) {
		var sum float64
		for i, v := range p.canvas[:3] {
			d := v - p.source[i]
			sum += float64(d * d)
		}
		gray := math.Sqrt(sum / 3)
		p.mixed = [3]float64{gray, gray, gray}
	}),
}

// init adds the methods with two names, and those that copy one channel.
func init() {
	for same, method := range map[Method]Method{SrcOver: Over, SrcIn: In, SrcOut: Out, SrcAtop: Atop, Replace: Copy} {
		blends[same] = blends[method]
	}
	for method, channel := range copied {
		blends[method] = blend{alpha: canvasAlpha, color: func(p *pair) float64 {
			if p.channel == channel {
				return p.sc
			}
			return p.dc
		}}
	}
	stereo := blends[Stereo]
	blends[Stereo] = stereo.withAlpha(func(p *pair) float64 { return raster.Max * (p.sa + p.da) / 2 })
}

// cosines returns the sample for [Interpolate].
func cosines(s, d float64) float64 {
	return raster.Max * (0.5 - float64(0.25*math.Cos(math.Pi*s)) - float64(0.25*math.Cos(math.Pi*d)))
}

// reflect returns the function of [Reflect].
func reflect(s, d float64) float64 {
	if d < 1 {
		return s * s / (1 - d)
	}
	return 1
}

// together makes the calculations for a method that uses the full color of a pixel. If one of the images is transparent, the result
// is the color of the other one.
//
// Parameters:
//   - colors: the function that calculates [pair.mixed].
func together(colors func(p *pair)) blend {
	return blend{
		full:    true,
		prepare: colors,
		color: func(p *pair) float64 {
			switch {
			case isZero(raster.Max * p.sa):
				return p.dc
			case isZero(raster.Max * p.da):
				return p.sc
			case p.channel <= raster.Blue:
				return p.mixed[p.channel]
			}
			return p.dc
		},
		alpha: func(p *pair) float64 { return raster.Max * max(p.sa, p.da) },
	}
}
