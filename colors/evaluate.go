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

// Changed: ported to Go from MagickCore/statistic.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Operator is a calculation with a sample and a number.
type Operator uint8

// These are the values of [Operator].
const (
	OperatorUnknown Operator = iota
	OpAbs                    // The absolute value of the sum.
	OpAdd
	OpAddModulus // The sum, but always in the range.
	OpAnd
	OpCosine
	OpDivide
	OpExponential
	OpInverseLog
	OpLeftShift
	OpLog
	OpMax
	OpMean
	OpMedian // The same as OpAdd for one image.
	OpMin
	OpMultiply
	OpOr
	OpPow
	OpRightShift
	OpRootMeanSquare
	OpSet
	OpSine
	OpSubtract
	OpSum
	OpThreshold
	OpThresholdBlack
	OpThresholdWhite
	OpXor
	OpGaussianNoise // This and the next operators add noise. The number is the strength.
	OpImpulseNoise
	OpLaplacianNoise
	OpMultiplicativeNoise
	OpPoissonNoise
	OpUniformNoise
)

// radians is the angle of a full radians.
var radians = 2 * math.Pi

// operators has the name and the calculation of each operator. In the calculation, p is the sample and v is the number. An
// operator without a calculation is in the table noises.
var operators = [...]struct {
	names     string
	calculate func(p, v float64) float64
}{
	OperatorUnknown: {"Undefined", func(p, v float64) float64 { return 0 }},
	OpAbs:           {"Abs", func(p, v float64) float64 { return math.Abs(p + v) }},
	OpAdd:           {"Add", add},
	OpAddModulus: {"AddModulus", func(p, v float64) float64 {
		const all = raster.Max + 1
		return p + v - float64(all*math.Floor((p+v)/all))
	}},
	OpAnd:    {"And", integers(func(p, v int64) int64 { return p & v })},
	OpCosine: {"Cosine Cos", wave(math.Cos)},
	OpDivide: {"Divide", func(p, v float64) float64 {
		if v == 0 {
			return p
		}
		return p / v
	}},
	OpExponential: {"Exponential Exp", func(p, v float64) float64 { return raster.Max * number.QuickExp(v*scale*p) }},
	OpInverseLog: {"InverseLog", func(p, v float64) float64 {
		return raster.Max * number.Pow(v+1, float64(scale*p)-1) * number.Reciprocal(v)
	}},
	OpLeftShift: {"LeftShift", func(p, v float64) float64 { return math.Ldexp(p, shift(v)) }},
	OpLog: {"Log", func(p, v float64) float64 {
		if scale*p < epsilon {
			return 0
		}
		return raster.Max * math.Log(float64(scale*v*p)+1) / math.Log(v+1)
	}},
	OpMax: {"Max", func(p, v float64) float64 {
		if p > v {
			return p
		}
		return v
	}},
	OpMean:   {"Mean", func(p, v float64) float64 { return (p + v) / 2 }},
	OpMedian: {"Median", add},
	OpMin: {"Min", func(p, v float64) float64 {
		if p < v {
			return p
		}
		return v
	}},
	OpMultiply: {"Multiply", func(p, v float64) float64 { return p * v }},
	OpOr:       {"Or", integers(func(p, v int64) int64 { return p | v })},
	OpPow: {"Pow", func(p, v float64) float64 {
		switch {
		case math.Abs(v) <= epsilon:
			return 0
		case p < 0 && v-math.Floor(v) > epsilon:
			return -(raster.Max * number.Pow(-(scale*p), v))
		default:
			return raster.Max * number.Pow(scale*p, v)
		}
	}},
	OpRightShift:     {"RightShift", func(p, v float64) float64 { return math.Ldexp(p, -shift(v)) }},
	OpRootMeanSquare: {"RootMeanSquare RMS", func(p, v float64) float64 { return float64(p*p) + v }},
	OpSet:            {"Set", func(p, v float64) float64 { return v }},
	OpSine:           {"Sine Sin", wave(math.Sin)},
	OpSubtract:       {"Subtract", func(p, v float64) float64 { return p - v }},
	OpSum:            {"Sum", add},
	OpThreshold: {"Threshold", func(p, v float64) float64 {
		if p <= v {
			return 0
		}
		return raster.Max
	}},
	OpThresholdBlack: {"ThresholdBlack", func(p, v float64) float64 {
		if p <= v {
			return 0
		}
		return p
	}},
	OpThresholdWhite: {"ThresholdWhite", func(p, v float64) float64 {
		if p > v {
			return raster.Max
		}
		return p
	}},
	OpXor: {"Xor", integers(func(p, v int64) int64 { return p ^ v })},

	OpGaussianNoise: {"GaussianNoise", nil}, OpImpulseNoise: {"ImpulseNoise", nil}, OpLaplacianNoise: {"LaplacianNoise", nil},
	OpMultiplicativeNoise: {"MultiplicativeNoise", nil}, OpPoissonNoise: {"PoissonNoise", nil}, OpUniformNoise: {"UniformNoise", nil},
}

// noises has the type of noise for the operators without a calculation.
var noises = map[Operator]Noise{
	OpGaussianNoise: GaussianNoise, OpImpulseNoise: ImpulseNoise, OpLaplacianNoise: LaplacianNoise,
	OpMultiplicativeNoise: MultiplicativeNoise, OpPoissonNoise: PoissonNoise, OpUniformNoise: UniformNoise,
}

// add returns the sum of a sample and a number.
func add(p, v float64) float64 { return p + v }

// integers returns a calculation with the integer parts of a sample and a number.
func integers(f func(p, v int64) int64) func(p, v float64) float64 {
	return func(p, v float64) float64 { return float64(f(int64(p), int64(v+0.5))) }
}

// wave returns a calculation with a periodic function. The number is the frequency.
func wave(f func(float64) float64) func(p, v float64) float64 {
	return func(p, v float64) float64 { return raster.Max * (float64(0.5*f(radians*scale*p*v)) + 0.5) }
}

// shift returns the number of positions that a shift operator moves the bits.
func shift(v float64) int {
	if !(v > 0) {
		return 0
	}
	return int(min(v, 2200))
}

// String returns the name that ImageMagick uses.
func (o Operator) String() string {
	name, _, _ := strings.Cut(operators[min(int(o), len(operators)-1)].names, " ")
	return name
}

// ParseOperator returns the operator with a name. The second result tells if the name is known. The function ignores the case of the
// letters.
func ParseOperator(text string) (Operator, bool) {
	for i := range operators {
		same := func(name string) bool { return strings.EqualFold(name, text) }
		if slices.ContainsFunc(strings.Fields(operators[i].names), same) {
			return Operator(i), true
		}
	}
	return OperatorUnknown, false
}

// EvaluateOptions has the settings of [Evaluate].
type EvaluateOptions struct {
	Channels raster.Selection
	Clamp    bool    // Limit the results to the range from 0 to [raster.Max].
	Seed     *uint64 // Refer to [NoiseOptions].
}

// Evaluate does a calculation with each sample.
//
// Parameters:
//   - m: the image. It does not change.
//   - operator: the calculation.
//   - value: the number for the calculation. Most operators use the range of the samples.
//   - o: the settings.
func Evaluate(m *raster.Image, operator Operator, value float64, o EvaluateOptions) (*raster.Image, error) {
	if noise, known := noises[operator]; known {
		result, err := AddNoise(m, noise, value, NoiseOptions{Channels: o.Channels, Seed: o.Seed})
		if err == nil && o.Clamp {
			change(result, o.Channels, clamp)
		}
		return result, err
	}
	calculate := operators[operator].calculate
	return direct(m, o.Channels, func(p float64) float64 {
		if p = calculate(p, value); o.Clamp {
			p = clamp(p)
		}
		return p
	})
}

// IsNoise tells if the operator adds noise.
func (o Operator) IsNoise() bool { return o >= OpGaussianNoise && o <= OpUniformNoise }

// Calculation returns the function of an operator for one sample and one number. The function does not limit the result. Several
// goroutines must not use the same function.
//
// Parameters:
//   - operator: the calculation.
//   - seed: the number for the noise operators. Refer to [NoiseOptions].
func Calculation(operator Operator, seed *uint64) func(p, v float64) float64 {
	if noise, known := noises[operator]; known {
		numbers := newGenerator(seed)
		return func(p, v float64) float64 { return numbers.noise(p, noise, v) }
	}
	return operators[operator].calculate
}

// Gamma changes the brightness of the colors between black and white.
//
// Parameters:
//   - m: the image. It does not change.
//   - gamma: a value of more than 1 makes the image brighter.
//   - channels: the channels that change.
func Gamma(m *raster.Image, gamma float64, channels raster.Selection) (*raster.Image, error) {
	result, err := Evaluate(m, OpPow, number.Reciprocal(gamma), EvaluateOptions{Channels: channels})
	if err == nil {
		result.Gamma *= gamma
	}
	return result, err
}

// direct applies a function to the samples of a copy without a palette.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels that change.
//   - f: the function.
func direct(m *raster.Image, channels raster.Selection, f func(float64) float64) (*raster.Image, error) {
	result, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	change(result, channels, f)
	return result, nil
}

// copyDirect returns a copy of an image without a palette.
func copyDirect(m *raster.Image) (*raster.Image, error) {
	if m.Has(raster.Alpha) {
		return m.Arrange(m.Space, raster.Alpha)
	}
	return m.Arrange(m.Space)
}

// change applies a function to the samples and the palette of an image.
//
// Parameters:
//   - m: the image. The function changes it.
//   - channels: the channels that change.
//   - f: the function.
func change(m *raster.Image, channels raster.Selection, f func(float64) float64) {
	m.Type = raster.TypeUnknown
	m.Map(channels, func(v float32) float32 { return float32(store(f(float64(v)))) })
}

// Function is a calculation with a sample and several parameters.
type Function uint8

// These are the values of [Function].
const (
	FunctionUnknown Function = iota
	Polynomial               // The parameters are the factors, and the one for the highest power is the first.
	Sinusoid                 // The parameters are the frequency, the phase in degrees, the amplitude and the bias.
	ArcSin                   // The parameters are the width, the center, the range and the bias.
	ArcTan                   // The parameters are the slope, the center, the range and the bias.
)

// functions has the name, the usual parameters, and the calculation of each function. In the calculation, v
// is the sample.
var functions = [...]struct {
	name      string
	usual     []float64
	calculate func(v float64, p []float64) float64
}{
	FunctionUnknown: {"Undefined", nil, func(float64, []float64) float64 { return 0 }},
	Polynomial: {"Polynomial", nil, func(v float64, p []float64) float64 {
		sum := 0.0
		for _, factor := range p {
			sum = float64(sum*scale*v) + factor
		}
		return sum
	}},
	Sinusoid: {"Sinusoid", []float64{1, 0, 0.5, 0.5}, func(v float64, p []float64) float64 {
		return float64(p[2]*math.Sin(radians*(float64(p[0]*scale*v)+p[1]/360))) + p[3]
	}},
	ArcSin: {"ArcSin", []float64{1, 0.5, 1, 0.5}, func(v float64, p []float64) float64 {
		switch result := 2 * number.Reciprocal(p[0]) * (float64(scale*v) - p[1]); {
		case result <= -1:
			return p[3] - p[2]/2
		case result >= 1:
			return p[3] + p[2]/2
		default:
			return float64(p[2]/math.Pi*math.Asin(result)) + p[3]
		}
	}},
	ArcTan: {"ArcTan", []float64{1, 0.5, 1, 0.5}, func(v float64, p []float64) float64 {
		return float64(p[2]/math.Pi*math.Atan(math.Pi*p[0]*(float64(scale*v)-p[1]))) + p[3]
	}},
}

// String returns the name that ImageMagick uses.
func (f Function) String() string { return functions[min(int(f), len(functions)-1)].name }

// ParseFunction returns the function with a name. The second result tells if the name is known. The function ignores the case of the
// letters.
func ParseFunction(text string) (Function, bool) {
	for i := range functions {
		if strings.EqualFold(functions[i].name, text) {
			return Function(i), true
		}
	}
	return FunctionUnknown, false
}

// Apply calculates each sample with a function.
//
// Parameters:
//   - m: the image. It does not change.
//   - function: the function.
//   - parameters: the parameters of the function. The usual values replace those that are missing.
//   - channels: the channels that change.
func Apply(m *raster.Image, function Function, parameters []float64, channels raster.Selection) (*raster.Image, error) {
	f := functions[function]
	if usual := f.usual; len(parameters) < len(usual) {
		parameters = slices.Concat(parameters, usual[len(parameters):])
	}
	return direct(m, channels, func(v float64) float64 { return raster.Max * f.calculate(v, parameters) })
}
