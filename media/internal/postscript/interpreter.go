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
	"io"
	"time"
)

// These are the limits of the interpreter.
const (
	maxStack   = 1 << 19 // The largest number of objects on the operand stack.
	maxDicts   = 1 << 10
	maxCalls   = 1 << 10 // The largest number of procedures in procedures during the execution.
	maxString  = 1 << 26
	maxArray   = 1 << 24
	objectSize = 24 // The number of bytes that an object uses.
)

// Limits stops programs that need too much time or memory.
type Limits struct {
	Steps  int64 // The largest number of objects that the interpreter executes.
	Memory int64 // The largest number of bytes that the program requests in total, also if it does not use them later.
}

// DefaultLimits is the usual value of [Limits].
var DefaultLimits = Limits{Steps: 1 << 31, Memory: 1 << 31}

// Interpreter has the state of a program.
type Interpreter struct {
	// Output receives the text of operators such as "print". The value nil ignores it.
	Output io.Writer
	// Saved and Restored are functions for the state of the caller, or nil. The operator "save" calls the first one, and "restore" gives
	// its result to the second one.
	Saved    func() any
	Restored func(state any)
	// Filters has more methods for the operator "filter". The dictionary with the parameters can be nil.
	Filters map[Name]func(source *File, parameters *Dict) (io.Reader, error)
	// Missing gives a resource that the program did not define, or is nil. The operator "resourcestatus" does not use it.
	Missing func(category, name Name) (Object, error)
	// Defined can examine and change a new resource, or is nil.
	Defined func(category Name, value Object) error

	stack   []Object
	dicts   []*Dict
	system  *Dict
	user    *Dict
	errors  *Dict // The procedures for the errors ("errordict").
	failure *Dict // The description of the last error ("$error").
	files   []*File
	limits  Limits
	calls   int
	tail    *Object // The last operator asks the interpreter to execute this object. Then an endless recursion needs no memory.

	saves     []*savePoint
	changes   []func() // The functions that undo the changes after the first operator "save".
	global    bool
	packing   bool
	random    uint32
	start     time.Time
	resources map[Name]*Dict
}

// savePoint is the result of the operator "save".
type savePoint struct {
	changes int  // The number of changes before the operator.
	valid   bool // The operator "restore" did not use it.
	state   any
}

// New makes an interpreter with the operators that are not for graphics.
//
// Parameters:
//   - limits: the limits for the program.
func New(limits Limits) *Interpreter {
	in := &Interpreter{limits: limits, system: NewDict(1000), user: NewDict(200), errors: NewDict(40), failure: NewDict(10),
		resources: map[Name]*Dict{}, start: time.Now()}
	in.system.Put("systemdict", Literal(in.system))
	in.system.Put("userdict", Literal(in.user))
	globals := NewDict(200)
	in.system.Put("globaldict", Literal(globals))
	in.system.Put("errordict", Literal(in.errors))
	status := NewDict(10)
	in.system.Put("statusdict", Literal(status))
	status.Put("jobname", Literal(String{}))
	in.system.Put("$error", Literal(in.failure))
	in.failure.Put("newerror", Literal(false))
	in.dicts = []*Dict{in.system, globals, in.user}
	for _, table := range []map[Name]func(*Interpreter) error{stackOperators, mathOperators, compareOperators, containerOperators,
		controlOperators, typeOperators, fileOperators, memoryOperators} {
		for name, run := range table {
			in.Define(name, run)
		}
	}
	for name, value := range map[Name]Object{"true": Literal(true), "false": Literal(false), "null": Literal(nil),
		"languagelevel": Literal(3), "version": Literal(String("3010")), "product": Literal(String("PictureMagic")),
		"revision": Literal(1), "serialnumber": Literal(0)} {
		in.system.Put(name, value)
	}
	handler, _ := in.system.Get("handleerror")
	in.errors.Put("handleerror", handler)
	for _, e := range []Error{ErrDictStackUnderflow, ErrInvalidAccess, ErrInvalidExit, ErrInvalidRestore, ErrInvalidFont, ErrIO,
		ErrLimitCheck, ErrNoCurrentPoint, ErrRangeCheck, ErrStackOverflow, ErrStackUnderflow, ErrSyntax, ErrTypeCheck, ErrUndefined,
		ErrUndefinedFile, ErrUndefinedResource, ErrUndefinedResult, ErrUnmatchedMark, ErrMemory} {
		in.errors.Put(Name(e), Object{Operator{Name(e), func(in *Interpreter) error { return in.report(e) }}, true})
	}
	return in
}

// Define adds an operator.
//
// Parameters:
//   - name: the name.
//   - run: does the work. An error with the type [Error] starts the error procedure of the program.
func (in *Interpreter) Define(name Name, run func(in *Interpreter) error) {
	in.system.Put(name, NewOperator(name, run))
}

// NewOperator makes an operator that is not in the dictionary "systemdict". An example is a procedure of a resource.
//
// Parameters: refer to [Interpreter.Define].
func NewOperator(name Name, run func(in *Interpreter) error) Object {
	return Object{Operator{name, run}, true}
}

// CurrentDict returns the dictionary to which the operator "def" adds an entry.
func (in *Interpreter) CurrentDict() *Dict { return in.dicts[len(in.dicts)-1] }

// System returns the dictionary "systemdict".
func (in *Interpreter) System() *Dict { return in.system }

// Run executes a program. The result is nil also if the program stops itself with the operator "quit".
//
// Parameters:
//   - program: the text of the program.
func (in *Interpreter) Run(program io.Reader) error {
	switch err := in.runFile(NewFile(program)); err {
	case errStop:
		name, _ := in.failure.Get("errorname")
		if n, ok := name.Value.(Name); ok {
			command, _ := in.failure.Get("command")
			return &Failure{Error(n), command.text()}
		}
		return nil
	case errQuit, errExit:
		return nil
	default:
		return err
	}
}

// Use counts the memory of a new object. The error is [ErrMemory] if the program needs more than its limit.
//
// Parameters:
//   - n: the number of bytes.
func (in *Interpreter) Use(n int) error {
	if in.limits.Memory -= int64(n); in.limits.Memory < 0 {
		return ErrMemory
	}
	return nil
}

// continueWith tells the interpreter to execute an object after the current operator.
func (in *Interpreter) continueWith(o Object) error {
	in.tail = &o
	return nil
}

// CurrentFile returns the file that the interpreter executes, or nil. A program can contain data for an operator.
func (in *Interpreter) CurrentFile() *File {
	if len(in.files) == 0 {
		return nil
	}
	return in.files[len(in.files)-1]
}

// Call executes an object. A procedure runs.
func (in *Interpreter) Call(o Object) error { return in.execute(o, false) }

// execute executes an object.
//
// Parameters:
//   - o: the object.
//   - direct: the object is a part of a procedure or a file. Then a procedure goes on the stack and does not run.
func (in *Interpreter) execute(o Object, direct bool) error {
	if in.calls++; in.calls > maxCalls {
		in.calls--
		return in.report(ErrLimitCheck) // A procedure of the program for this error cannot run.
	}
	defer func() { in.calls-- }()
	for { // The last object of a procedure needs no new call, thus an endless recursion of a program is possible.
		if in.limits.Steps--; in.limits.Steps < 0 {
			return ErrWork
		}
		if !o.Executable {
			return in.push(o)
		}
		switch v := o.Value.(type) {
		case Name:
			value, err := in.lookup(v)
			if err != nil {
				return in.fail(ErrUndefined, o)
			}
			o, direct = value, false
			continue
		case Operator:
			if err := in.operate(v); err != nil || in.tail == nil {
				return err
			}
			o, direct = *in.tail, false
			in.tail = nil
			continue
		case Array:
			if direct {
				return in.push(o)
			}
			if len(v) == 0 {
				return nil
			}
			for _, part := range v[:len(v)-1] {
				if err := in.execute(part, true); err != nil {
					return err
				}
			}
			o, direct = v[len(v)-1], true
			continue
		case String:
			return in.runFile(newStringFile(v))
		case *File:
			return in.runFile(v)
		case nil:
			return nil
		}
		return in.push(o)
	}
}

// operate executes an operator. After an error, the operands are on the stack again.
func (in *Interpreter) operate(o Operator) error {
	before := len(in.stack)
	err := o.run(in)
	if e, ok := err.(Error); ok {
		if len(in.stack) < before {
			in.stack = in.stack[:before] // The memory still has the operands, because operators make their results last.
		}
		return in.fail(e, Object{o, true})
	}
	return err
}

// fail runs the procedure of the program for an error.
//
// Parameters:
//   - e: the error.
//   - command: the object that caused it.
func (in *Interpreter) fail(e Error, command Object) error {
	handler, found := in.errors.Get(Name(e))
	if !found {
		handler, _ = in.errors.Get(Name(ErrUndefined))
	}
	command.Executable = false
	in.stack = append(in.stack, command)
	return in.Call(handler)
}

// report is the usual procedure for an error. It writes the dictionary "$error" and stops.
func (in *Interpreter) report(e Error) error {
	command, _ := in.PopObject()
	in.failure.Put("newerror", Literal(true))
	in.failure.Put("errorname", Literal(Name(e)))
	in.failure.Put("command", command)
	in.failure.Put("ostack", Literal(append(Array{}, in.stack...)))
	in.failure.Put("estack", Literal(Array{}))
	in.failure.Put("dstack", Literal(Array{}))
	return errStop
}

// runFile executes the objects of a file.
func (in *Interpreter) runFile(f *File) error {
	if len(in.files) >= maxCalls {
		return in.fail(ErrLimitCheck, Literal(f))
	}
	in.files = append(in.files, f)
	defer func() { in.files = in.files[:len(in.files)-1] }()
	s := scanner{in: in, file: f}
	for {
		s.depth = 0
		o, err := s.next()
		if err == io.EOF {
			f.Close()
			return nil
		}
		if e, ok := err.(Error); ok {
			if e == errEndOfProcedure {
				e = ErrSyntax
			}
			err = in.fail(e, Literal(f))
		} else if err == nil {
			err = in.execute(o, true)
		}
		if err != nil {
			return err
		}
	}
}

// lookup finds the value of a name on the stack of dictionaries.
func (in *Interpreter) lookup(name Name) (Object, error) {
	for i := len(in.dicts) - 1; i >= 0; i-- {
		if o, found := in.dicts[i].get(name); found {
			return o, nil
		}
	}
	return Object{}, ErrUndefined
}

// set changes a value of a dictionary. The operator "restore" undoes the change.
//
// Parameters:
//   - d: the dictionary.
//   - object: the key.
//   - value: the value.
func (in *Interpreter) set(d *Dict, object, value Object) error {
	key, err := keyOf(object)
	if err != nil {
		return err
	}
	old, found := d.get(key)
	if !found {
		if err := in.Use(4 * objectSize); err != nil {
			return err
		}
	}
	in.change(func() {
		if found {
			d.put(key, object, old)
		} else {
			d.remove(key)
		}
	})
	d.put(key, object, value)
	return nil
}

// change records how to undo a change, if there is a save point.
func (in *Interpreter) change(undo func()) {
	if len(in.saves) > 0 && !in.global {
		in.changes = append(in.changes, undo)
	}
}

// Push puts a value on the stack. Refer to [Object] for the permitted types.
func (in *Interpreter) Push(value any) error { return in.push(Literal(value)) }

// PushObject puts an object on the stack. It can be executable.
func (in *Interpreter) PushObject(o Object) error { return in.push(o) }

// push puts some objects on the stack.
func (in *Interpreter) push(list ...Object) error {
	if len(in.stack)+len(list) > maxStack {
		return ErrStackOverflow
	}
	in.stack = append(in.stack, list...)
	return nil
}

// PopObject takes an object from the stack.
func (in *Interpreter) PopObject() (Object, error) {
	n := len(in.stack) - 1
	if n < 0 {
		return Object{}, ErrStackUnderflow
	}
	o := in.stack[n]
	in.stack = in.stack[:n]
	return o, nil
}

// Pop takes an object with a type from the stack. The error is [ErrTypeCheck] if the object has a different type.
func Pop[T any](in *Interpreter) (T, error) {
	o, err := in.PopObject()
	v, ok := o.Value.(T)
	if err == nil && !ok {
		err = ErrTypeCheck
	}
	return v, err
}

// PopNumber takes a number from the stack.
func (in *Interpreter) PopNumber() (float64, error) {
	o, err := in.PopObject()
	if err != nil {
		return 0, err
	}
	v, ok := o.Number()
	if !ok {
		return 0, ErrTypeCheck
	}
	return v, nil
}

// PopNumbers takes some numbers from the stack. The last number is the one at the top.
//
// Parameters:
//   - list: receives the numbers.
func (in *Interpreter) PopNumbers(list ...*float64) error {
	for i := len(list) - 1; i >= 0; i-- {
		v, err := in.PopNumber()
		if err != nil {
			return err
		}
		*list[i] = v
	}
	return nil
}

// popSize takes an integer from the stack that is not negative.
//
// Parameters:
//   - largest: the largest value.
func (in *Interpreter) popSize(largest int) (int, error) {
	n, err := Pop[int](in)
	switch {
	case err != nil:
		return 0, err
	case n < 0:
		return 0, ErrRangeCheck
	case n > largest:
		return 0, ErrLimitCheck
	}
	return n, nil
}

// PopProcedure takes a procedure from the stack.
func (in *Interpreter) PopProcedure() (Object, error) {
	o, err := in.PopObject()
	if _, ok := o.Value.(Array); err == nil && (!ok || !o.Executable) {
		err = ErrTypeCheck
	}
	return o, err
}
