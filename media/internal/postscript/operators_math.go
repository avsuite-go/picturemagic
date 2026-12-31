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

package postscript

import (
	"math"
	"math/bits"
)

// stackOperators has the operators for the operand stack.
var stackOperators = map[Name]func(*Interpreter) error{
	"pop": func(in *Interpreter) error { _, err := in.PopObject(); return err },
	"exch": func(in *Interpreter) error {
		n := len(in.stack)
		if n < 2 {
			return ErrStackUnderflow
		}
		in.stack[n-1], in.stack[n-2] = in.stack[n-2], in.stack[n-1]
		return nil
	},
	"dup": func(in *Interpreter) error {
		if len(in.stack) == 0 {
			return ErrStackUnderflow
		}
		return in.push(in.stack[len(in.stack)-1])
	},
	"copy": copyObjects,
	"index": func(in *Interpreter) error {
		n, err := in.popSize(maxStack)
		if err != nil {
			return err
		}
		if n >= len(in.stack) {
			return ErrStackUnderflow
		}
		return in.push(in.stack[len(in.stack)-1-n])
	},
	"roll": func(in *Interpreter) error {
		by, err := Pop[int](in)
		if err != nil {
			return err
		}
		n, err := in.popSize(maxStack)
		if err != nil || n == 0 {
			return err
		}
		if n > len(in.stack) {
			return ErrStackUnderflow
		}
		part := in.stack[len(in.stack)-n:]
		by = (by%n + n) % n
		rolled := append(append(make([]Object, 0, n), part[n-by:]...), part[:n-by]...)
		copy(part, rolled)
		return nil
	},
	"clear": func(in *Interpreter) error { in.stack = in.stack[:0]; return nil },
	"count": func(in *Interpreter) error { return in.Push(len(in.stack)) },
	"mark":  func(in *Interpreter) error { return in.Push(Mark{}) },
	"cleartomark": func(in *Interpreter) error {
		_, err := in.popMarked()
		return err
	},
	"counttomark": func(in *Interpreter) error {
		i, err := in.marked()
		if err != nil {
			return err
		}
		return in.Push(len(in.stack) - 1 - i)
	},
}

// marked returns the position of the last mark on the stack.
func (in *Interpreter) marked() (int, error) {
	for i := len(in.stack) - 1; i >= 0; i-- {
		if _, ok := in.stack[i].Value.(Mark); ok {
			return i, nil
		}
	}
	return 0, ErrUnmatchedMark
}

// popMarked takes the objects after the last mark from the stack, and also the mark.
func (in *Interpreter) popMarked() (Array, error) {
	i, err := in.marked()
	if err != nil {
		return nil, err
	}
	list := append(Array{}, in.stack[i+1:]...)
	in.stack = in.stack[:i]
	return list, in.Use(len(list) * objectSize)
}

// arithmetic makes an operator for two numbers. The result is an integer if both numbers are integers and it is not too large.
//
// Parameters:
//   - calculate: the calculation for real numbers.
//   - exact: the calculation for integers.
func arithmetic(calculate func(a, b float64) float64, exact func(a, b int) int) func(*Interpreter) error {
	return func(in *Interpreter) error {
		b, err := in.PopObject()
		if err != nil {
			return err
		}
		a, err := in.PopObject()
		if err != nil {
			return err
		}
		if i, ok := a.Value.(int); ok {
			if j, ok := b.Value.(int); ok {
				if v := exact(i, j); v == int(int32(v)) {
					return in.Push(v)
				}
			}
		}
		x, first := a.Number()
		y, second := b.Number()
		if !first || !second {
			return ErrTypeCheck
		}
		return in.pushReal(calculate(x, y))
	}
}

// pushReal puts a real number on the stack.
func (in *Interpreter) pushReal(v float64) error {
	o, err := real(v)
	if err != nil {
		return err
	}
	return in.push(o)
}

// rounding makes an operator that does not change integers.
//
// Parameters:
//   - calculate: the calculation for real numbers.
func rounding(calculate func(v float64) float64) func(*Interpreter) error {
	return func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		v, ok := o.Number()
		if !ok {
			return ErrTypeCheck
		}
		if i, ok := o.Value.(int); ok && i != math.MinInt32 {
			return in.Push(int(calculate(v)))
		}
		return in.pushReal(calculate(v))
	}
}

// function makes an operator with a real number as its result.
//
// Parameters:
//   - calculate: the calculation. A result that is not a number is an error.
func function(calculate func(v float64) float64) func(*Interpreter) error {
	return func(in *Interpreter) error {
		v, err := in.PopNumber()
		if err != nil {
			return err
		}
		r := calculate(v)
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return ErrRangeCheck
		}
		return in.pushReal(r)
	}
}

// inDegrees makes a trigonometric function for degrees. The results for full quarters of the circle are exact.
//
// Parameters:
//   - calculate: the function for radians.
//   - quarters: the results for 0, 90, 180 and 270 degrees.
func inDegrees(calculate func(v float64) float64, quarters [4]float64) func(v float64) float64 {
	return func(v float64) float64 {
		v = math.Mod(v, 360)
		if q := v / 90; q == math.Trunc(q) {
			return quarters[(int(q)+4)%4]
		}
		return calculate(v * math.Pi / 180)
	}
}

// integers makes an operator for two integers.
//
// Parameters:
//   - calculate: the calculation. The second number is not 0.
func integers(calculate func(a, b int) int) func(*Interpreter) error {
	return func(in *Interpreter) error {
		b, err := Pop[int](in)
		if err != nil {
			return err
		}
		a, err := Pop[int](in)
		if err != nil {
			return err
		}
		if b == 0 {
			return ErrUndefinedResult
		}
		return in.Push(int(int32(calculate(a, b))))
	}
}

// mathOperators has the operators for calculations.
var mathOperators = map[Name]func(*Interpreter) error{
	"add":      arithmetic(func(a, b float64) float64 { return a + b }, func(a, b int) int { return a + b }),
	"sub":      arithmetic(func(a, b float64) float64 { return a - b }, func(a, b int) int { return a - b }),
	"mul":      arithmetic(func(a, b float64) float64 { return a * b }, func(a, b int) int { return a * b }),
	"min":      arithmetic(math.Min, func(a, b int) int { return min(a, b) }), // Only Ghostscript has these two.
	"max":      arithmetic(math.Max, func(a, b int) int { return max(a, b) }),
	"idiv":     integers(func(a, b int) int { return a / b }),
	"mod":      integers(func(a, b int) int { return a % b }),
	"abs":      rounding(math.Abs),
	"neg":      rounding(func(v float64) float64 { return -v }),
	"ceiling":  rounding(math.Ceil),
	"floor":    rounding(math.Floor),
	"round":    rounding(func(v float64) float64 { return math.Floor(v + 0.5) }),
	"truncate": rounding(math.Trunc),
	"sqrt":     function(math.Sqrt),
	"ln":       function(math.Log),
	"log":      function(math.Log10),
	"sin":      function(inDegrees(math.Sin, [4]float64{0, 1, 0, -1})),
	"cos":      function(inDegrees(math.Cos, [4]float64{1, 0, -1, 0})),
	"div": func(in *Interpreter) error {
		var a, b float64
		if err := in.PopNumbers(&a, &b); err != nil {
			return err
		}
		if b == 0 {
			return ErrUndefinedResult
		}
		return in.pushReal(a / b)
	},
	"exp": func(in *Interpreter) error {
		var base, exponent float64
		if err := in.PopNumbers(&base, &exponent); err != nil {
			return err
		}
		return in.pushReal(math.Pow(base, exponent))
	},
	"atan": func(in *Interpreter) error {
		var y, x float64
		if err := in.PopNumbers(&y, &x); err != nil {
			return err
		}
		if x == 0 && y == 0 {
			return ErrUndefinedResult
		}
		angle := math.Atan2(y, x) * 180 / math.Pi
		if angle < 0 {
			angle += 360
		}
		return in.pushReal(angle)
	},
	"rand": func(in *Interpreter) error {
		const largest = 1<<31 - 1
		in.random = uint32(uint64(max(in.random, 1)) * 16807 % largest)
		return in.Push(int(in.random))
	},
	"srand": func(in *Interpreter) error {
		v, err := Pop[int](in)
		in.random = uint32(v) & (1<<31 - 1)
		return err
	},
	"rrand": func(in *Interpreter) error { return in.Push(int(in.random)) },
}

// comparison makes an operator that compares two numbers or two strings.
//
// Parameters:
//   - result: tells the result for a sign: -1 if the first object is smaller, 0 if they are equal, and 1.
func comparison(result func(sign int) bool) func(*Interpreter) error {
	sign := func(less, equal bool) int {
		switch {
		case less:
			return -1
		case equal:
			return 0
		}
		return 1
	}
	return func(in *Interpreter) error {
		b, err := in.PopObject()
		if err != nil {
			return err
		}
		a, err := in.PopObject()
		if err != nil {
			return err
		}
		if x, ok := a.Value.(String); ok {
			y, ok := b.Value.(String)
			if !ok {
				return ErrTypeCheck
			}
			return in.Push(result(sign(string(x) < string(y), string(x) == string(y))))
		}
		x, first := a.Number()
		y, second := b.Number()
		if !first || !second {
			return ErrTypeCheck
		}
		return in.Push(result(sign(x < y, x == y)))
	}
}

// logical makes an operator for two boolean values or the bits of two integers.
//
// Parameters:
//   - calculate: the calculation for integers. A boolean value is 0 or 1.
func logical(calculate func(a, b int) int) func(*Interpreter) error {
	return func(in *Interpreter) error {
		b, err := in.PopObject()
		if err != nil {
			return err
		}
		a, err := in.PopObject()
		if err != nil {
			return err
		}
		number := func(v bool) int {
			if v {
				return 1
			}
			return 0
		}
		switch x := a.Value.(type) {
		case bool:
			if y, ok := b.Value.(bool); ok {
				return in.Push(calculate(number(x), number(y)) != 0)
			}
		case int:
			if y, ok := b.Value.(int); ok {
				return in.Push(calculate(x, y))
			}
		}
		return ErrTypeCheck
	}
}

// equality makes the operators "eq" and "ne".
//
// Parameters:
//   - want: the result for equal objects.
func equality(want bool) func(*Interpreter) error {
	return func(in *Interpreter) error {
		b, err := in.PopObject()
		if err != nil {
			return err
		}
		a, err := in.PopObject()
		if err != nil {
			return err
		}
		return in.Push(equal(a, b) == want)
	}
}

// compareOperators has the operators for comparisons and for bits.
var compareOperators = map[Name]func(*Interpreter) error{
	"eq":  equality(true),
	"ne":  equality(false),
	"gt":  comparison(func(sign int) bool { return sign > 0 }),
	"ge":  comparison(func(sign int) bool { return sign >= 0 }),
	"lt":  comparison(func(sign int) bool { return sign < 0 }),
	"le":  comparison(func(sign int) bool { return sign <= 0 }),
	"and": logical(func(a, b int) int { return a & b }),
	"or":  logical(func(a, b int) int { return a | b }),
	"xor": logical(func(a, b int) int { return a ^ b }),
	"not": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		switch v := o.Value.(type) {
		case bool:
			return in.Push(!v)
		case int:
			return in.Push(^v)
		}
		return ErrTypeCheck
	},
	"bitshift": func(in *Interpreter) error {
		by, err := Pop[int](in)
		if err != nil {
			return err
		}
		v, err := Pop[int](in)
		if err != nil {
			return err
		}
		if by <= -bits.UintSize || by >= bits.UintSize {
			return in.Push(0)
		}
		if by < 0 {
			return in.Push(int(int32(uint32(v) >> -by)))
		}
		return in.Push(int(int32(uint32(v) << by)))
	},
}
