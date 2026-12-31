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
	"slices"
	"time"
)

// memoryOperators has the operators for save points, resources and the settings of the interpreter.
var memoryOperators = map[Name]func(*Interpreter) error{
	"save":    save,
	"restore": restore,
	"vmstatus": func(in *Interpreter) error {
		return in.push(Literal(len(in.saves)), Literal(0), Literal(int(min(max(in.limits.Memory, 0), 1<<30))))
	},
	"vmreclaim":       func(in *Interpreter) error { return in.ignore(1) },
	"setvmthreshold":  func(in *Interpreter) error { return in.ignore(1) },
	"setglobal":       func(in *Interpreter) (err error) { in.global, err = Pop[bool](in); return err },
	"currentglobal":   func(in *Interpreter) error { return in.Push(in.global) },
	"gcheck":          replace(func(Object) (Object, error) { return Literal(false), nil }),
	"realtime":        func(in *Interpreter) error { return in.Push(in.milliseconds()) },
	"usertime":        func(in *Interpreter) error { return in.Push(in.milliseconds()) },
	"bind":            bind,
	"internaldict":    func(in *Interpreter) error { return in.internal() },
	"startjob":        func(in *Interpreter) error { return in.push(Literal(false)) },
	"setuserparams":   func(in *Interpreter) error { return in.ignore(1) },
	"setsystemparams": func(in *Interpreter) error { return in.ignore(2) },
	"currentuserparams": func(in *Interpreter) error {
		return in.Push(NewDict(0))
	},
	"currentsystemparams": func(in *Interpreter) error {
		return in.Push(NewDict(0))
	},
	"defineresource": func(in *Interpreter) error {
		if len(in.stack) == 0 {
			return ErrStackUnderflow
		}
		kind := in.stack[len(in.stack)-1]
		category, err := in.category()
		if err != nil {
			return err
		}
		value, err := in.PopObject()
		if err != nil {
			return err
		}
		key, err := in.PopObject()
		if err != nil {
			return err
		}
		if in.Defined != nil {
			if err := in.Defined(kind.Value.(Name), value); err != nil {
				return err
			}
		}
		if err := in.set(category, key, value); err != nil {
			return err
		}
		return in.push(value)
	},
	"undefineresource": func(in *Interpreter) error {
		category, err := in.category()
		if err != nil {
			return err
		}
		if err := in.push(Literal(category), Object{}); err != nil {
			return err
		}
		n := len(in.stack)
		in.stack[n-1] = in.stack[n-3]
		if err := undefine(in); err != nil {
			return err
		}
		_, err = in.PopObject()
		return err
	},
	"findresource": func(in *Interpreter) error {
		if len(in.stack) == 0 {
			return ErrStackUnderflow
		}
		kind := in.stack[len(in.stack)-1]
		category, err := in.category()
		if err != nil {
			return err
		}
		name, err := in.PopObject()
		if err != nil {
			return err
		}
		key, err := keyOf(name)
		if err != nil {
			return err
		}
		o, found := category.get(key)
		if n, ok := key.(Name); ok && !found && in.Missing != nil {
			if o, err = in.Missing(kind.Value.(Name), n); err != nil {
				return err
			}
		} else if !found {
			return ErrUndefinedResource
		}
		return in.push(o)
	},
	"resourcestatus": func(in *Interpreter) error {
		category, err := in.category()
		if err != nil {
			return err
		}
		name, err := in.PopObject()
		if err != nil {
			return err
		}
		key, err := keyOf(name)
		if err != nil {
			return err
		}
		if _, found := category.get(key); !found {
			return in.Push(false)
		}
		return in.push(Literal(0), Literal(0), Literal(true))
	},
	"resourceforall": func(in *Interpreter) error {
		category, err := in.category()
		if err != nil {
			return err
		}
		text, err := Pop[String](in)
		if err != nil {
			return err
		}
		procedure, err := in.PopProcedure()
		if err != nil {
			return err
		}
		if _, err := in.PopObject(); err != nil { // The pattern for the names. All names agree with it.
			return err
		}
		for key := range category.All() {
			if err := in.pushText(text, key.text()); err != nil {
				return err
			}
			if err := in.Call(procedure); err != nil {
				return LoopEnd(err)
			}
		}
		return nil
	},
}

// Category returns the dictionary with the resources of a category, such as "Font". If there is no such category, it makes a new one.
//
// Parameters:
//   - name: the name of the category.
func (in *Interpreter) Category(name Name) *Dict {
	d := in.resources[name]
	if d == nil {
		d = NewDict(10)
		in.resources[name] = d
	}
	return d
}

// category takes the name of a category from the stack, and returns its resources.
func (in *Interpreter) category() (*Dict, error) {
	name, err := Pop[Name](in)
	if err != nil {
		return nil, err
	}
	if in.resources[name] == nil {
		if err := in.Use(10 * objectSize); err != nil {
			return nil, err
		}
	}
	return in.Category(name), nil
}

// milliseconds returns the time since the start of the program.
func (in *Interpreter) milliseconds() int {
	return int(time.Since(in.start).Milliseconds()) & (1<<31 - 1)
}

// internal is the operator "internaldict". Type 1 fonts examine this dictionary.
func (in *Interpreter) internal() error {
	const password = 1183615869
	v, err := Pop[int](in)
	switch {
	case err != nil:
		return err
	case v != password:
		return ErrInvalidAccess
	}
	return in.Push(in.Category("internal dictionary"))
}

// save is the operator "save".
func save(in *Interpreter) error {
	if len(in.saves) >= maxCalls {
		return ErrLimitCheck
	}
	s := &savePoint{changes: len(in.changes), valid: true}
	if in.Saved != nil {
		s.state = in.Saved()
	}
	in.saves = append(in.saves, s)
	return in.Push(s)
}

// restore is the operator "restore". It undoes the changes of arrays and dictionaries after the save point. The contents of strings stay.
func restore(in *Interpreter) error {
	s, err := Pop[*savePoint](in)
	if err != nil {
		return err
	}
	i := slices.Index(in.saves, s)
	if !s.valid || i < 0 {
		return ErrInvalidRestore
	}
	for j := len(in.changes) - 1; j >= s.changes; j-- {
		in.changes[j]()
	}
	clear(in.changes[s.changes:])
	in.changes = in.changes[:s.changes]
	for _, later := range in.saves[i:] {
		later.valid = false
	}
	in.saves = in.saves[:i]
	if in.Restored != nil {
		in.Restored(s.state)
	}
	return nil
}

// bind is the operator "bind". It replaces the names of operators in a procedure with the operators.
func bind(in *Interpreter) error {
	if len(in.stack) == 0 {
		return ErrStackUnderflow
	}
	o := in.stack[len(in.stack)-1]
	list, ok := o.Value.(Array)
	if !ok {
		return ErrTypeCheck
	}
	return in.bind(list, map[*Object]bool{})
}

// bind replaces the names in a procedure and in the procedures in it.
//
// Parameters:
//   - list: the procedure.
//   - done: the procedures that the function knows already. A procedure can contain itself, or the same procedure many times.
func (in *Interpreter) bind(list Array, done map[*Object]bool) error {
	if len(list) == 0 || done[&list[0]] {
		return nil
	}
	done[&list[0]] = true
	if len(done) > 1<<16 {
		return nil // The names in the other procedures keep their usual meaning.
	}
	for i, o := range list {
		if !o.Executable {
			continue
		}
		if in.limits.Steps--; in.limits.Steps < 0 {
			return ErrWork
		}
		switch v := o.Value.(type) {
		case Name:
			if value, err := in.lookup(v); err == nil && value.Executable {
				if _, ok := value.Value.(Operator); ok {
					in.write(list[i:i+1], []Object{value})
				}
			}
		case Array:
			if err := in.bind(v, done); err != nil {
				return err
			}
		}
	}
	return nil
}
