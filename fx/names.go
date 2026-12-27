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

// Changed: ported to Go from MagickCore/fx.c in ImageMagick 7.1.2-39.

package fx

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

// kind selects the operation of an [instruction].
type kind uint8

const (
	keep     kind = iota // The result is the first argument.
	constant             // The result is the number of the instruction.
	color                // The result is the component of a color for the current channel.
	unary                // A function with one argument.
	binary               // A function with two arguments.
	divide               // The same as binary, but an error if the second argument is 0.
	shift                // The same as binary, but an error if the second argument is not a number of bits.
	perform              // A function that needs the machine.
	load                 // The result is a variable.
	store                // The argument becomes the value of a variable.
	update               // A variable gets the result of a function. The arguments are its value and the argument.
	reduce               // The same as update, but an error if the argument is 0.
	increase             // A variable gets a larger value. The result is the old value.
	jump                 // Continue with a different instruction.
	jumpZero             // The same as jump, but only if the argument is 0.
	empty                // Remove all values from the stack.

	// These functions are only for the compiler. They become jumps.
	loopDo
	loopFor
	loopWhile
	choose
	epoch
)

// instruction is one step of a [Program].
type instruction struct {
	kind      kind
	arguments int  // The number of values that the instruction takes from the stack.
	silent    bool // The result does not go to the stack.
	target    int  // The next instruction for a jump, or the number of a variable.

	value  float64
	color  [raster.Alpha + 1]float64
	unary  func(a float64) float64
	binary func(a, b float64) float64
	call   func(m *machine, i *instruction) (float64, error)

	source
}

// source tells which value of an image an instruction uses.
type source struct {
	channel   channel
	attribute *attribute // If it is nil, the value is a sample.
	absolute  bool       // The position starts at the first pixel of the image, not at the current pixel.
	text      string     // For debug(), the expression.
}

// channel is a [raster.Channel], or one of the next values.
type channel uint8

const (
	noChannel channel = 0x80 + iota // The expression does not select a channel.
	thisChannel
	hueChannel
	saturationChannel
	lightnessChannel
	intensityChannel
)

// virtual tells if the program calculates the channel from several samples.
func (c channel) virtual() bool { return c >= hueChannel }

// channels has the names of the channels after a dot, such as in "u.r".
var channels = map[string]channel{
	"r": channel(raster.Red), "g": channel(raster.Green), "b": channel(raster.Blue), "c": channel(raster.Red), "m": channel(raster.Green),
	"y": channel(raster.Blue), "k": channel(raster.Black), "a": channel(raster.Alpha), "o": channel(raster.Alpha), "hue": hueChannel,
	"saturation": saturationChannel, "lightness": lightnessChannel, "intensity": intensityChannel, "all": channel(All), "this": thisChannel,
}

// constants has the numbers with a name.
var constants = map[string]float64{
	"epsilon": epsilon, "e": math.E, "opaque": 1, "phi": math.Phi, "pi": math.Pi, "quantumrange": raster.Max, "quantumscale": unit,
	"transparent": 0, "maxrgb": raster.Max,
}

const (
	epsilon = 1e-12
	unit    = 1.0 / raster.Max // The factor from a sample to the range from 0 to 1.
)

// operator is a symbol such as "+". The value is a position in [operators].
type operator uint8

const (
	addTo operator = iota
	subtractFrom
	multiplyBy
	divideBy
	increment
	decrement
	add
	subtract
	multiply
	divideOperator
	modulus
	shiftLeft
	shiftRight
	equal
	notEqual
	atMost
	atLeast
	less
	more
	logicalAnd
	logicalOr
	logicalNot
	bitAnd
	bitOr
	bitNot
	power
	query
	colon
	openParenthesis
	closeParenthesis
	openBracket
	closeBracket
	openBrace
	closeBrace
	assign
	plus // The two operators without a second operand have no text, because the operators add and subtract come first.
	minus
)

// changes tells if the operator changes a variable that has a value.
func (o operator) changes() bool { return o <= decrement }

// prefix tells if the operator is before its operand.
func (o operator) prefix() bool { return o == plus || o == minus || o == logicalNot || o == bitNot }

// operators has the texts of the operators. A larger precedence comes first in a calculation. If one text is the start of a different
// text, the longer text must be first.
var operators = [...]struct {
	text       string
	precedence int
	instruction
}{
	addTo:          {"+=", 12, instruction{kind: update, arguments: 1, binary: func(a, b float64) float64 { return a + b }}},
	subtractFrom:   {"-=", 12, instruction{kind: update, arguments: 1, binary: func(a, b float64) float64 { return a - b }}},
	multiplyBy:     {"*=", 13, instruction{kind: update, arguments: 1, binary: func(a, b float64) float64 { return a * b }}},
	divideBy:       {"/=", 13, instruction{kind: reduce, arguments: 1, binary: func(a, b float64) float64 { return a / b }}},
	increment:      {"++", 12, instruction{kind: increase, value: 1}},
	decrement:      {"--", 12, instruction{kind: increase, value: -1}},
	add:            {"+", 12, two(func(a, b float64) float64 { return a + b })},
	subtract:       {"-", 12, two(func(a, b float64) float64 { return a - b })},
	multiply:       {"*", 13, two(func(a, b float64) float64 { return a * b })},
	divideOperator: {"/", 13, instruction{kind: divide, arguments: 2, binary: func(a, b float64) float64 { return a / b }}},
	modulus: {"%", 13, instruction{kind: divide, arguments: 2, binary: func(a, b float64) float64 { return math.Mod(a, b) },
		unary: func(b float64) float64 { return math.Abs(math.Floor(b + 0.5)) }}},
	shiftLeft:        {"<<", 11, instruction{kind: shift, arguments: 2, binary: bits(func(a, b uint64) uint64 { return a << b })}},
	shiftRight:       {">>", 11, instruction{kind: shift, arguments: 2, binary: bits(func(a, b uint64) uint64 { return a >> b })}},
	equal:            {"==", 9, two(func(a, b float64) float64 { return truth(math.Abs(a-b) < epsilon) })},
	notEqual:         {"!=", 9, two(func(a, b float64) float64 { return truth(math.Abs(a-b) >= epsilon) })},
	atMost:           {"<=", 10, two(func(a, b float64) float64 { return truth(a <= b) })},
	atLeast:          {">=", 10, two(func(a, b float64) float64 { return truth(a >= b) })},
	less:             {"<", 10, two(func(a, b float64) float64 { return truth(a < b) })},
	more:             {">", 10, two(func(a, b float64) float64 { return truth(a > b) })},
	logicalAnd:       {"&&", 6, two(func(a, b float64) float64 { return truth(!(a <= 0) && b > 0) })},
	logicalOr:        {"||", 5, two(func(a, b float64) float64 { return truth(a > 0 || b > 0) })},
	logicalNot:       {"!", 16, one(func(a float64) float64 { return truth(a == 0) })},
	bitAnd:           {"&", 8, two(bits(func(a, b uint64) uint64 { return a & b }))},
	bitOr:            {"|", 7, two(bits(func(a, b uint64) uint64 { return a | b }))},
	bitNot:           {"~", 16, one(func(a float64) float64 { return float64(^toBits(a)) })},
	power:            {"^", 15, two(pow)},
	query:            {"?", 4, instruction{kind: keep, arguments: 1}},
	colon:            {":", 4, instruction{kind: keep, arguments: 1}},
	openParenthesis:  {text: "("},
	closeParenthesis: {text: ")"},
	openBracket:      {text: "["},
	closeBracket:     {text: "]"},
	openBrace:        {text: "{"},
	closeBrace:       {text: "}"},
	assign:           {"=", 3, instruction{kind: store, arguments: 1}},
	plus:             {"", 14, instruction{kind: keep, arguments: 1}},
	minus:            {"", 14, one(func(a float64) float64 { return -a })},
}

// one makes an instruction for a function with one argument.
func one(f func(a float64) float64) instruction {
	return instruction{kind: unary, arguments: 1, unary: f}
}

// two makes an instruction for a function with two arguments.
func two(f func(a, b float64) float64) instruction {
	return instruction{kind: binary, arguments: 2, binary: f}
}

// special makes an instruction for a function that needs the machine.
//
// Parameters:
//   - arguments: the number of arguments.
//   - f: the function. It gets the machine, which has the arguments.
func special(arguments int, f func(m *machine, i *instruction) (float64, error)) instruction {
	return instruction{kind: perform, arguments: arguments, call: f}
}

// functions has the functions of an expression.
var functions = map[string]instruction{
	"abs": one(math.Abs), "acosh": one(math.Acosh), "acos": one(math.Acos), "asinh": one(math.Asinh), "asin": one(math.Asin),
	"atanh": one(math.Atanh), "atan": one(math.Atan), "atan2": two(math.Atan2), "ceil": one(math.Ceil), "cosh": one(math.Cosh),
	"cos": one(math.Cos), "erf": one(math.Erf), "exp": one(math.Exp), "floor": one(math.Floor), "hypot": two(math.Hypot),
	"int": one(math.Floor), "j0": one(math.J0), "j1": one(math.J1), "ln": one(math.Log), "logtwo": one(math.Log2), "log": one(math.Log10),
	"pow": two(pow), "sinh": one(math.Sinh), "sin": one(math.Sin), "sqrt": one(math.Sqrt), "tanh": one(math.Tanh), "tan": one(math.Tan),
	"trunc": one(math.Trunc), "jinc": one(jinc),
	"airy": one(func(a float64) float64 { return jinc(a) * jinc(a) }),
	"alt": one(func(a float64) float64 {
		if int64(a)&1 != 0 {
			return -1
		}
		return 1
	}),
	"clamp": one(func(a float64) float64 {
		if a != a {
			return a
		}
		return min(max(a, 0), 1)
	}),
	"drc":   two(func(a, b float64) float64 { return a / (float64(b*(a-1)) + 1) }),
	"gauss": one(func(a float64) float64 { return math.Exp(-a*a/2) / math.Sqrt(2*math.Pi) }),
	"gcd": two(func(a, b float64) float64 {
		if a != a {
			return a
		}
		return divisor(math.Abs(a), math.Abs(b))
	}),
	"isnan": one(func(a float64) float64 { return truth(a != a) }),
	"max": two(func(a, b float64) float64 { // The functions max and min of Go have a different result for NaN.
		if a > b {
			return a
		}
		return b
	}),
	"min": two(func(a, b float64) float64 {
		if a < b {
			return a
		}
		return b
	}),
	"mod": two(func(a, b float64) float64 {
		if math.Abs(b) < epsilon {
			return 0
		}
		return a - float64(math.Floor(a/b)*b)
	}),
	"not":   one(func(a float64) float64 { return truth(a < epsilon) }),
	"round": one(func(a float64) float64 { return math.Floor(a + 0.5) }),
	"sign": one(func(a float64) float64 {
		if a < 0 {
			return -1
		}
		return 1
	}),
	"sinc": one(func(a float64) float64 {
		if math.Abs(a) < epsilon {
			return 1
		}
		return math.Sin(math.Pi*a) / (math.Pi * a)
	}),
	"squish":     one(func(a float64) float64 { return 1 / (1 + math.Exp(-a)) }),
	"channel":    special(5, (*machine).selectChannel),
	"debug":      special(1, (*machine).debug),
	"magicktime": special(0, (*machine).time),
	"rand":       special(0, func(m *machine, _ *instruction) (float64, error) { return m.random.Next(), nil }),
	"epoch":      {kind: epoch, arguments: 1},
	"do":         {kind: loopDo, arguments: 2}, "for": {kind: loopFor, arguments: 3}, "while": {kind: loopWhile, arguments: 2},
	"if": {kind: choose, arguments: 3},
	"u":  special(1, (*machine).image), "v": special(0, (*machine).second), "s": special(0, (*machine).current),
	"p": special(2, (*machine).point),
	// These names are for the qualifier "p", such as in "u.p{1,2}". An expression cannot have them.
	"u0": special(0, (*machine).first), "up": special(3, (*machine).imagePoint), "vp": special(2, (*machine).secondPoint),
	"sp": special(2, (*machine).point),
}

// attribute is a number that belongs to an image, not to a pixel.
type attribute struct {
	name     string
	number   func(p *Program, index int) float64 // The value, or nil if the value is one of the statistics.
	measured func(v *statistics.Values) float64  // Returns one of the statistics, with the range from 0 to 1 for samples.
	parts    map[string]*attribute               // The names after a dot. If it is not nil, the expression must have one of them.
}

// parted makes an attribute that has a part for each direction.
//
// Parameters:
//   - name: the name.
//   - more: the parts "width" and "height", or nil.
//   - x, y: the functions for the parts "x" and "y".
func parted(name string, x, y func(m *Image) float64, more map[string]func(m *Image) float64) *attribute {
	a := &attribute{name: name, parts: map[string]*attribute{"x": plain("", x), "y": plain("", y)}}
	for part, f := range more {
		a.parts[part] = plain("", f)
	}
	return a
}

// plain makes an attribute from the information about an image.
func plain(name string, f func(m *Image) float64) *attribute {
	return &attribute{name: name, number: func(p *Program, index int) float64 { return f(&p.o.Images[index]) }}
}

// measured makes an attribute from the statistics of an image.
//
// Parameters:
//   - scale: the factor for the value.
//   - f: returns the value.
func measured(name string, scale float64, f func(v *statistics.Values) float64) *attribute {
	return &attribute{name: name, measured: func(v *statistics.Values) float64 { return scale * f(v) }}
}

// missing has the statistics of a channel that an image does not have.
var missing = statistics.Values{Min: math.MaxFloat64, Max: -math.MaxFloat64}

// attributes has the attributes by their names.
var attributes = func() map[string]*attribute {
	depth := func(name string) *attribute {
		return plain(name, func(m *Image) float64 { return float64(statistics.Depth(m.Image, m.Channels)) })
	}
	all := map[string]*attribute{}
	deep := depth("depth")
	deep.measured = func(*statistics.Values) float64 { return 0 } // It can have a channel, but the channel has no effect.
	for _, a := range []*attribute{
		deep, depth("z"),
		plain("extent", func(m *Image) float64 { return float64(m.Bytes) }),
		measured("kurtosis", 1, func(v *statistics.Values) float64 { return v.Kurtosis }),
		measured("maxima", unit, func(v *statistics.Values) float64 { return v.Max }),
		measured("mean", unit, func(v *statistics.Values) float64 { return v.Mean }),
		measured("median", unit, func(v *statistics.Values) float64 { return v.Median }),
		measured("minima", unit, func(v *statistics.Values) float64 { return v.Min }),
		measured("skewness", 1, func(v *statistics.Values) float64 { return v.Skewness }),
		measured("standard_deviation", unit, func(v *statistics.Values) float64 { return v.Deviation }),
		parted("page", func(m *Image) float64 { return float64(m.Page.X) }, func(m *Image) float64 { return float64(m.Page.Y) },
			map[string]func(m *Image) float64{"width": func(m *Image) float64 { return float64(m.Page.Width) },
				"height": func(m *Image) float64 { return float64(m.Page.Height) }}),
		parted("printsize", func(m *Image) float64 { return number.Reciprocal(m.Resolution.X) * float64(m.Width()) },
			func(m *Image) float64 { return number.Reciprocal(m.Resolution.Y) * float64(m.Height()) }, nil),
		parted("resolution", func(m *Image) float64 { return m.Resolution.X }, func(m *Image) float64 { return m.Resolution.Y }, nil),
		plain("quality", func(m *Image) float64 { return float64(m.Quality) }),
		plain("h", func(m *Image) float64 { return float64(m.Height()) }),
		plain("w", func(m *Image) float64 { return float64(m.Width()) }),
		{name: "n", number: func(p *Program, _ int) float64 { return float64(len(p.o.Images)) }},
		{name: "t", number: func(_ *Program, index int) float64 { return float64(index) }},
	} {
		all[a.name] = a
	}
	return all
}()

// symbols has the values of the current pixel that have a name.
var symbols = map[string]instruction{
	"hue": sampleOf(hueChannel), "saturation": sampleOf(saturationChannel), "lightness": sampleOf(lightnessChannel),
	"intensity": sampleOf(intensityChannel), "luma": special(0, (*machine).luma), "luminance": special(0, (*machine).luma),
	"i": special(0, func(m *machine, _ *instruction) (float64, error) { return float64(m.x), nil }),
	"j": special(0, func(m *machine, _ *instruction) (float64, error) { return float64(m.y), nil }),
	"r": sampleOf(channel(raster.Red)), "g": sampleOf(channel(raster.Green)), "b": sampleOf(channel(raster.Blue)),
	"c": sampleOf(channel(raster.Red)), "m": sampleOf(channel(raster.Green)), "y": sampleOf(channel(raster.Blue)),
	"k": sampleOf(channel(raster.Black)), "a": sampleOf(channel(raster.Alpha)), "o": sampleOf(channel(raster.Alpha)),
}

// sampleOf makes an instruction for one channel of the current pixel.
func sampleOf(c channel) instruction {
	i := special(0, (*machine).symbol)
	i.channel = c
	return i
}

// The next functions are the calculations that Go does not have in this form.

// truth returns 1 for true and 0 for false.
func truth(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

// toBits rounds a number to an integer without a sign, with the rules of the C program.
func toBits(v float64) uint64 {
	switch v += 0.5; {
	case v != v || v < 0:
		return 0
	case math.Floor(v) >= math.MaxUint64:
		return math.MaxUint64
	}
	return uint64(v)
}

// bits makes a function from an operation with integers.
func bits(f func(a, b uint64) uint64) func(a, b float64) float64 {
	return func(a, b float64) float64 { return float64(f(toBits(a), toBits(b))) }
}

// pow is the function pow of C.
func pow(a, b float64) float64 { return math.Pow(a, b) }

// jinc is the function 2·J1(πx)/(πx).
func jinc(a float64) float64 {
	if a == 0 {
		return 1
	}
	return 2 * math.J1(math.Pi*a) / (math.Pi * a)
}

// divisor returns the largest number that divides two numbers. The numbers can have a fraction.
func divisor(a, b float64) float64 {
	for range 200 {
		if a < b {
			a, b = b, a
		} else if math.Abs(b) < 0.001 {
			return a
		} else {
			a, b = b, a-float64(b*math.Floor(a/b))
		}
	}
	return a
}

// isReserved tells if a name of a function is only for the compiler.
func isReserved(name string) bool { return strings.Contains(" u0 up vp sp ", " "+name+" ") }
