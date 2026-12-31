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
	"strconv"
	"strings"
)

// LoopEnd changes the result of a procedure in a loop. The operator "exit" is not an error for the loop.
func LoopEnd(err error) error {
	if err == errExit {
		return nil
	}
	return err
}

// repeat runs a procedure in a loop until it uses the operator "exit".
//
// Parameters:
//   - procedure: the procedure.
//   - next: runs before each step. It tells if there is one more step, and it can put objects on the stack.
func (in *Interpreter) repeat(procedure Object, next func() (bool, error)) error {
	for {
		if more, err := next(); !more || err != nil {
			return err
		}
		if in.limits.Steps--; in.limits.Steps < 0 { // An empty procedure has no steps of its own.
			return ErrWork
		}
		if err := in.Call(procedure); err != nil {
			return LoopEnd(err)
		}
	}
}

// controlOperators has the operators for conditions and loops.
var controlOperators = map[Name]func(*Interpreter) error{
	"exec": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		return in.continueWith(o)
	},
	"if": func(in *Interpreter) error {
		procedure, err := in.PopProcedure()
		if err != nil {
			return err
		}
		if yes, err := Pop[bool](in); err != nil || !yes {
			return err
		}
		return in.continueWith(procedure)
	},
	"ifelse": func(in *Interpreter) error {
		second, err := in.PopProcedure()
		if err != nil {
			return err
		}
		first, err := in.PopProcedure()
		if err != nil {
			return err
		}
		yes, err := Pop[bool](in)
		if err != nil {
			return err
		}
		if yes {
			return in.continueWith(first)
		}
		return in.continueWith(second)
	},
	"for": forLoop,
	"repeat": func(in *Interpreter) error {
		procedure, err := in.PopProcedure()
		if err != nil {
			return err
		}
		n, err := in.popSize(math.MaxInt32)
		if err != nil {
			return err
		}
		return in.repeat(procedure, func() (bool, error) { n--; return n >= 0, nil })
	},
	"loop": func(in *Interpreter) error {
		procedure, err := in.PopProcedure()
		if err != nil {
			return err
		}
		return in.repeat(procedure, func() (bool, error) { return true, nil })
	},
	"exit": func(*Interpreter) error { return errExit },
	"stop": func(*Interpreter) error { return errStop },
	"quit": func(*Interpreter) error { return errQuit },
	"stopped": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		switch err := in.Call(o); err {
		case nil:
			return in.Push(false)
		case errStop:
			return in.Push(true)
		default:
			return err
		}
	},
	"countexecstack": func(in *Interpreter) error { return in.Push(in.calls) },
	"execstack":      func(in *Interpreter) error { return nil },
	"start":          func(*Interpreter) error { return nil },
	"\x04":           func(*Interpreter) error { return nil }, // Some printers need this character at the end of a program.
	"handleerror":    func(in *Interpreter) error { in.failure.Put("newerror", Literal(false)); return nil },
}

// forLoop is the operator "for".
func forLoop(in *Interpreter) error {
	procedure, err := in.PopProcedure()
	if err != nil {
		return err
	}
	var values [3]Object // The start, the step and the end.
	whole := true
	for i := 2; i >= 0; i-- {
		if values[i], err = in.PopObject(); err != nil {
			return err
		}
		if _, ok := values[i].Number(); !ok {
			return ErrTypeCheck
		}
		_, integer := values[i].Value.(int)
		whole = whole && (integer || i == 2)
	}
	start, _ := values[0].Number()
	step, _ := values[1].Number()
	end, _ := values[2].Number()
	inside := func(v float64) bool { return step >= 0 && v <= end || step < 0 && v >= end }
	if whole {
		v := int(start)
		return in.repeat(procedure, func() (bool, error) {
			now := v
			v += int(step)
			if !inside(float64(now)) {
				return false, nil
			}
			return true, in.Push(now)
		})
	}
	v := float32(start) // As in other interpreters, the errors of the small numbers add up.
	return in.repeat(procedure, func() (bool, error) {
		now := v
		v += float32(step)
		if !inside(float64(now)) {
			return false, nil
		}
		return true, in.Push(now)
	})
}

// change makes an operator that replaces the top object of the stack.
//
// Parameters:
//   - f: returns the new object.
func replace(f func(o Object) (Object, error)) func(*Interpreter) error {
	return func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		if o, err = f(o); err != nil {
			return err
		}
		return in.push(o)
	}
}

// access is an operator for the rights of an object. The interpreter permits everything, thus the operator only examines the operand.
func access(in *Interpreter) error {
	if len(in.stack) == 0 {
		return ErrStackUnderflow
	}
	return nil
}

// permitted is an operator that tells if a program can use an object. The result is always true.
func permitted(in *Interpreter) error {
	if _, err := in.PopObject(); err != nil {
		return err
	}
	return in.Push(true)
}

// typeOperators has the operators for the types of objects.
var typeOperators = map[Name]func(*Interpreter) error{
	"type":        replace(func(o Object) (Object, error) { return Object{o.kind(), true}, nil }),
	"cvlit":       replace(func(o Object) (Object, error) { return Object{o.Value, false}, nil }),
	"cvx":         replace(func(o Object) (Object, error) { return Object{o.Value, true}, nil }),
	"xcheck":      replace(func(o Object) (Object, error) { return Literal(o.Executable), nil }),
	"executeonly": access,
	"noaccess":    access,
	"readonly":    access,
	"rcheck":      permitted,
	"wcheck":      permitted,
	"cvn": replace(func(o Object) (Object, error) {
		s, ok := o.Value.(String)
		if !ok {
			return o, ErrTypeCheck
		}
		return Object{Name(s), o.Executable}, nil
	}),
	"cvi": replace(func(o Object) (Object, error) {
		v, err := toNumber(o)
		if err != nil {
			return o, err
		}
		if v = math.Trunc(v); v != float64(int32(v)) {
			return o, ErrRangeCheck
		}
		return Literal(int(v)), nil
	}),
	"cvr": replace(func(o Object) (Object, error) {
		v, err := toNumber(o)
		if err != nil {
			return o, err
		}
		return real(v)
	}),
	"cvs": func(in *Interpreter) error {
		to, err := Pop[String](in)
		if err != nil {
			return err
		}
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		return in.pushText(to, o.text())
	},
	"cvrs": func(in *Interpreter) error {
		to, err := Pop[String](in)
		if err != nil {
			return err
		}
		base, err := Pop[int](in)
		if err != nil {
			return err
		}
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		v, ok := o.Number()
		switch {
		case !ok:
			return ErrTypeCheck
		case base < 2 || base > 36:
			return ErrRangeCheck
		case base == 10:
			return in.pushText(to, o.text())
		case v < math.MinInt32 || v > math.MaxUint32:
			return ErrRangeCheck
		}
		return in.pushText(to, strings.ToUpper(strconv.FormatUint(uint64(uint32(int64(v))), base)))
	},
}

// toNumber returns the value of a number, or of a string with a number.
func toNumber(o Object) (float64, error) {
	if s, ok := o.Value.(String); ok {
		if o, ok = parseNumber(strings.TrimSpace(string(s))); !ok {
			return 0, ErrSyntax
		}
	}
	v, ok := o.Number()
	if !ok {
		return 0, ErrTypeCheck
	}
	return v, nil
}

// pushText writes a text in a string of the program, and puts the used part of the string on the stack.
//
// Parameters:
//   - to: the string.
//   - text: the text.
func (in *Interpreter) pushText(to String, text string) error {
	if len(text) > len(to) {
		return ErrRangeCheck
	}
	return in.Push(to[:copy(to, text)])
}
