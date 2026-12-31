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

// Package postscript is an interpreter for the language PostScript. It has no graphics. A caller adds the operators for them with
// [Interpreter.Define].
package postscript

import (
	"math"
	"strconv"
	"strings"
)

// Object is a value of the language. The dynamic type of Value is one of these: int, float32, bool, [Name], [String], [Array], *[Dict],
// *[File], [Mark], [Operator], *savePoint, or nil for the object null.
type Object struct {
	Value      any
	Executable bool // The interpreter executes the object, and does not only put it on the stack.
}

// Name is a name, without the character "/".
type Name string

// String is a text. The parts of a string share its memory.
type String []byte

// Array is a list of objects. The parts of an array share its memory. An array that is executable is a procedure.
type Array []Object

// Mark is the object that the operators "mark", "[" and "<<" put on the stack.
type Mark struct{}

// Operator is a command that is part of the interpreter.
type Operator struct {
	Name Name
	run  func(in *Interpreter) error
}

// Literal makes an object that is not executable.
//
// Parameters:
//   - value: the value. Refer to [Object] for the permitted types.
func Literal(value any) Object { return Object{Value: value} }

// Number returns the value of a number.
func (o Object) Number() (v float64, ok bool) {
	switch v := o.Value.(type) {
	case int:
		return float64(v), true
	case float32:
		return float64(v), true
	}
	return 0, false
}

// kind returns the name of the type, as the operator "type" gives it.
func (o Object) kind() Name {
	switch o.Value.(type) {
	case nil:
		return "nulltype"
	case int:
		return "integertype"
	case float32:
		return "realtype"
	case bool:
		return "booleantype"
	case Name:
		return "nametype"
	case String:
		return "stringtype"
	case Array:
		return "arraytype"
	case *Dict:
		return "dicttype"
	case *File:
		return "filetype"
	case Mark:
		return "marktype"
	case *savePoint:
		return "savetype"
	}
	return "operatortype"
}

// text returns the object as the operator "cvs" writes it.
func (o Object) text() string {
	switch v := o.Value.(type) {
	case int:
		return strconv.Itoa(v)
	case float32:
		return realText(v)
	case bool:
		return strconv.FormatBool(v)
	case Name:
		return string(v)
	case String:
		return string(v)
	case Operator:
		return string(v.Name)
	}
	return "--nostringval--"
}

// realText writes a real number with six digits. The result always shows that the number is not an integer.
func realText(v float32) string {
	s := strconv.FormatFloat(float64(v), 'g', 6, 64)
	if !strings.ContainsAny(s, ".eIN") {
		s += ".0"
	}
	return s
}

// real makes a number from a calculation. A result that is too large is an error.
func real(v float64) (Object, error) {
	if r := float32(v); !math.IsInf(float64(r), 0) && r == r {
		return Literal(r), nil
	}
	return Object{}, ErrUndefinedResult
}

// equal tells if two objects are equal for the operator "eq". Strings are equal if they have the same characters. Arrays are equal only
// if they use the same memory.
func equal(a, b Object) bool {
	if x, ok := a.Number(); ok {
		y, ok := b.Number()
		return ok && x == y
	}
	x, first := characters(a)
	y, second := characters(b)
	if first || second {
		return first && second && x == y
	}
	if x, ok := a.Value.(Array); ok {
		y, ok := b.Value.(Array)
		return ok && len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
	}
	if x, ok := a.Value.(Operator); ok {
		y, ok := b.Value.(Operator)
		return ok && x.Name == y.Name
	}
	if a.kind() != b.kind() {
		return false
	}
	return a.Value == b.Value
}

// characters returns the characters of a string or a name.
func characters(o Object) (text string, ok bool) {
	switch v := o.Value.(type) {
	case String:
		return string(v), true
	case Name:
		return string(v), true
	}
	return "", false
}
