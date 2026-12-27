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
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// calculation is an operation with a geometry argument, such as "10x20%".
type calculation func(c *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error)

// first has the options that must have the first number of the geometry. The others accept, for example, "x20".
var first = []string{"brightness-contrast", "level", "linear-stretch", "posterize", "sigmoidal-contrast"}

// init registers the options that calculate with the values of the pixels.
func init() {
	for name, operation := range map[string]func(*raster.Image, raster.Selection) *raster.Image{
		"auto-gamma": colors.AutoGamma, "auto-level": colors.AutoLevel, "clamp": colors.Clamp, "equalize": colors.Equalize,
	} {
		register(name, func(_ *command.Call, p *command.Picture) (*raster.Image, error) {
			return operation(p.Image, p.Selection), nil
		})
	}
	for name, operation := range map[string]calculation{
		"black-threshold": limits(colors.BlackThreshold), "white-threshold": limits(colors.WhiteThreshold),
		"brightness-contrast": brightnessContrast, "colorize": colorize, "gamma": gamma, "level": level,
		"linear-stretch": linearStretch, "modulate": modulate, "posterize": posterize, "range-threshold": rangeThreshold,
		"sepia-tone": sepia, "sigmoidal-contrast": sigmoidalContrast, "solarize": solarize, "tint": tint,
	} {
		register(name, func(c *command.Call, p *command.Picture) (*raster.Image, error) {
			v, flags := geometry.Parse(c.Arg())
			if !geometry.IsValid(c.Arg()) || slices.Contains(first, name) && !flags.Has(geometry.HasWidth) {
				return nil, c.Invalid(c.Arg())
			}
			return operation(c, p, v, flags)
		})
	}
	register("color-matrix", colorMatrix)
	register("contrast", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		return colors.Contrast(p.Image, !c.Plus()), nil
	})
	register("evaluate", evaluate)
	register("function", function)
	register("level-colors", levelColors)
	register("negate", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		return colors.Negate(p.Image, c.Plus(), p.Selection), nil
	})
	register("alpha", alpha)
	register("perceptible", func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		limit, _ := number.Parse(c.Arg())
		return colors.Perceptible(p.Image, limit, p.Selection), nil
	})
	register("segment", segment)
	register("white-balance", whiteBalance)
	command.Register("channel", command.Handler{Image: channel})
}

// register connects an option to an operation that gives one image for each image.
func register(name string, operation func(*command.Call, *command.Picture) (*raster.Image, error)) {
	command.Register(name, command.Handler{Image: command.Single(operation)})
}

// alpha changes the alpha channel.
func alpha(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, _ := command.MatchName("alpha", c.Arg())
	change, known := composite.ParseAlphaChange(name)
	if !known {
		return nil, c.Invalid(c.Arg())
	}
	return composite.SetAlpha(p.Image, change, p.Selection)
}

// channel selects the channels that the next operations change. The option "+channel" selects the usual ones.
func channel(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
	p = p.Clone()
	if p.Selection = 0; !c.Plus() {
		var known bool
		if p.Selection, known = raster.ParseSelection(c.Arg()); !known {
			return nil, c.Invalid(c.Arg())
		}
	}
	return []*command.Picture{p}, nil
}

// evaluate does a calculation with each sample.
func evaluate(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, _ := command.MatchName("evaluate", c.Arg())
	operator, known := colors.ParseOperator(name)
	if !known || !geometry.IsValid(c.Args[1]) {
		return nil, c.Invalid(strings.Join(c.Args, " "))
	}
	limit, _ := c.Setting(p, "evaluate:clamp")
	o := colors.EvaluateOptions{Channels: p.Selection, Clamp: isTrue(limit), Seed: c.Seed(p)}
	return colors.Evaluate(p.Image, operator, command.ParseInterval(c.Args[1], raster.Max+1), o)
}

// isTrue tells if a text is one of the words for true.
func isTrue(text string) bool {
	switch strings.ToLower(text) {
	case "true", "on", "yes", "1":
		return true
	}
	return false
}

// isFalse tells if a text is one of the words for false.
func isFalse(text string) bool {
	switch strings.ToLower(text) {
	case "false", "off", "no", "0":
		return true
	}
	return false
}

// function calculates each sample with a function.
func function(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, _ := command.MatchName("function", c.Arg())
	f, known := colors.ParseFunction(name)
	parameters, correct := numbers(c.Args[1])
	if !known || !correct || len(parameters) == 0 {
		return nil, c.Invalid(strings.Join(c.Args, " "))
	}
	return colors.Apply(p.Image, f, parameters, p.Selection)
}

// colorMatrix calculates each channel from all channels. The argument is a list of numbers, or "3x3:" and a list.
func colorMatrix(c *command.Call, p *command.Picture) (*raster.Image, error) {
	size, list, found := strings.Cut(c.Arg(), ":")
	if !found {
		size, list = "", c.Arg()
	}
	values, correct := numbers(strings.Trim(list, "' "))
	width := int(math.Sqrt(float64(len(values)) + 1))
	height := width
	if found {
		v, _ := geometry.Parse(size)
		width = int(max(v.Rho, 1))
		if height = int(v.Sigma); height < 1 {
			height = width
		}
	}
	if !correct || len(values) != width*height {
		return nil, c.Invalid(c.Arg())
	}
	matrix := make([][]float64, height)
	for y := range matrix {
		matrix[y] = values[y*width : (y+1)*width]
	}
	return colors.ColorMatrix(p.Image, matrix)
}

// components returns a value for each channel from a geometry. The first number is for all colors, and the next numbers replace it for
// green, blue and black. The last number is for alpha.
//
// Parameters:
//   - p: the image. Only a CMYK image has a value for black.
//   - v, flags: the numbers of the geometry.
//   - alpha: the usual value for alpha.
//   - factor: the function multiplies all values with this number.
func components(p *command.Picture, v geometry.Values, flags geometry.Flags, alpha, factor float64) raster.Color {
	red, green, blue, black := v.Rho, v.Rho, v.Rho, v.Rho
	if flags.Has(geometry.HasHeight) {
		green = v.Sigma
	}
	if flags.Has(geometry.HasX) {
		blue = v.Xi
	}
	if flags.Has(geometry.HasY) {
		alpha = v.Psi
	}
	if p.Space == raster.CMYK {
		if flags.Has(geometry.HasY) {
			black = v.Psi
		}
		if flags.Has(geometry.HasChi) {
			alpha = v.Chi
		}
	}
	return raster.Color{Red: float32(red * factor), Green: float32(green * factor), Blue: float32(blue * factor),
		Black: float32(black * factor), Alpha: float32(alpha * factor)}
}

// limits returns an option for a function that compares each channel with a limit.
func limits(work func(*raster.Image, raster.Color, raster.Selection) (*raster.Image, error)) calculation {
	return func(_ *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
		return work(p.Image, components(p, v, flags, 100, percent(flags, raster.Max)), p.Selection)
	}
}

// percent returns the factor for the numbers of a geometry. It is 1 if the numbers are not percentages.
//
// Parameters:
//   - flags: the parts of the geometry.
//   - full: the value of 100 percent.
func percent(flags geometry.Flags, full float64) float64 {
	if flags.Has(geometry.Percent) {
		return full / 100
	}
	return 1
}

// brightnessContrast changes the brightness and the contrast.
func brightnessContrast(_ *command.Call, p *command.Picture, v geometry.Values, _ geometry.Flags) (*raster.Image, error) {
	return colors.BrightnessContrast(p.Image, v.Rho, v.Sigma, p.Selection)
}

// colorize mixes the pixels with the color of the option -fill.
func colorize(c *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	return colors.Colorize(p.Image, c.Settings.Color("fill", "black").Color, components(p, v, flags, 0, 1), p.Selection)
}

// tint adds the color of the option -fill to the pixels with a middle brightness.
func tint(c *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	return colors.Tint(p.Image, c.Settings.Color("fill", "black").Color, components(p, v, flags, 100, 1))
}

// gamma changes the brightness between black and white. The option "+gamma" uses the number as the exponent.
func gamma(c *command.Call, p *command.Picture, _ geometry.Values, _ geometry.Flags) (*raster.Image, error) {
	value, _ := number.Parse(c.Arg())
	if !c.Plus() {
		return colors.Gamma(p.Image, value, p.Selection)
	}
	m, err := colors.Evaluate(p.Image, colors.OpPow, value, colors.EvaluateOptions{Channels: p.Selection})
	if err == nil {
		m.Gamma *= value
	}
	return m, err
}

// level increases the contrast. The option "+level" and the character "!" select the opposite operation.
func level(c *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	factor := percent(flags, raster.Max)
	r := colors.Range{Black: v.Rho * factor, White: v.Sigma * factor, Gamma: 1}
	if !flags.Has(geometry.HasHeight) {
		r.White = raster.Max - r.Black
	}
	if flags.Has(geometry.HasX) {
		r.Gamma = v.Xi
	}
	if c.Plus() || flags.Has(geometry.Exact) {
		return colors.Compress(p.Image, r, p.Selection), nil
	}
	return colors.Level(p.Image, r, p.Selection), nil
}

// levelColors increases the contrast between two colors. The option "+level-colors" is the opposite operation.
func levelColors(c *command.Call, p *command.Picture) (*raster.Image, error) {
	first, second, found := cutColor(c.Arg(), ',')
	ends := [2]string{"#000000", "#ffffff"}
	if first != "" {
		ends[0] = first
	}
	if second != "" {
		ends[1] = second
	} else if !found {
		ends[1] = first
	}
	black, err := colors.Parse(ends[0])
	if err != nil {
		return nil, err
	}
	white, err := colors.Parse(ends[1])
	if err != nil {
		return nil, err
	}
	return colors.LevelColors(p.Image, black.Color, white.Color, c.Plus(), p.Selection)
}

// cutColor divides a text at the first separator that is not in parentheses. The last result tells if there is such a separator.
func cutColor(text string, separator rune) (before, after string, found bool) {
	depth := 0
	for i, r := range text {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == separator && depth == 0:
			return text[:i], text[i+1:], true
		}
	}
	return text, "", false
}

// linearStretch increases the contrast until a number of pixels are black and a number are white.
func linearStretch(_ *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	pixels := float64(p.Width()) * float64(p.Height())
	factor := percent(flags, pixels)
	black, white := v.Rho*factor, v.Sigma*factor
	if !flags.Has(geometry.HasHeight) {
		white = pixels - black
	}
	return colors.LinearStretch(p.Image, black, white, p.Selection), nil
}

// modulate changes the brightness, the saturation and the hue.
func modulate(c *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 100
	}
	if !flags.Has(geometry.HasX) {
		v.Xi = 100
	}
	text, _ := c.Setting(p, "modulate:colorspace")
	name, _ := command.MatchName("colorspace", text)
	space, _ := raster.ParseColorspace(name)
	return colors.Modulate(p.Image, v.Rho, v.Sigma, v.Xi, space, conversion(c))
}

// posterize decreases the number of values for each channel.
func posterize(c *command.Call, p *command.Picture, v geometry.Values, _ geometry.Flags) (*raster.Image, error) {
	if v.Rho < 0 {
		return nil, c.Invalid(c.Arg())
	}
	return colors.Posterize(p.Image, int(v.Rho), dither(c), p.Selection)
}

// rangeThreshold makes the pixels in a range of brightness white, and all others black.
func rangeThreshold(_ *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	if !flags.Has(geometry.HasX) {
		v.Xi = v.Sigma
	}
	if !flags.Has(geometry.HasY) {
		v.Psi = v.Xi
	}
	f := percent(flags, raster.Max)
	return colors.RangeThreshold(p.Image, v.Rho*f, v.Sigma*f, v.Xi*f, v.Psi*f, p.Selection)
}

// sepia gives an image the brown color of an old photo.
func sepia(c *command.Call, p *command.Picture, _ geometry.Values, _ geometry.Flags) (*raster.Image, error) {
	return colors.Sepia(p.Image, command.ParseInterval(c.Arg(), raster.Max+1), p.Selection)
}

// sigmoidalContrast changes the contrast with an S-shaped curve.
func sigmoidalContrast(c *command.Call, p *command.Picture, v geometry.Values, flags geometry.Flags) (*raster.Image, error) {
	middle := v.Sigma * percent(flags, raster.Max)
	if !flags.Has(geometry.HasHeight) {
		middle = raster.Max / 2.0
	}
	return colors.SigmoidalContrast(p.Image, v.Rho, middle, c.Plus(), p.Selection), nil
}

// solarize replaces the bright samples with their opposite.
func solarize(c *command.Call, p *command.Picture, _ geometry.Values, _ geometry.Flags) (*raster.Image, error) {
	return colors.Solarize(p.Image, command.ParseInterval(c.Arg(), raster.Max+1), p.Selection)
}

// whiteBalance removes a color from the light of a scene.
func whiteBalance(c *command.Call, p *command.Picture) (*raster.Image, error) {
	text, _ := c.Setting(p, "white-balance:vibrance")
	v, flags := geometry.Parse(text)
	return colors.WhiteBalance(p.Image, v.Rho*percent(flags, raster.Max))
}

// segment finds groups of similar colors. The argument is "SMALLESTxSMOOTH". With "-verbose", it also prints a list of the groups.
func segment(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = 1
	}
	o := colors.SegmentOptions{Smallest: v.Rho, Smooth: v.Sigma}
	if _, found := c.Setting(p, "verbose"); found {
		o.Report = c.Stdout
	}
	return colors.Segment(p.Image, o)
}
