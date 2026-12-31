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

import "bytes"

// containerOperators has the operators for arrays, strings and dictionaries.
var containerOperators = map[Name]func(*Interpreter) error{
	"array": func(in *Interpreter) error {
		n, err := in.popSize(maxArray)
		if err != nil {
			return err
		}
		if err := in.Use(n * objectSize); err != nil {
			return err
		}
		return in.Push(make(Array, n))
	},
	"string": func(in *Interpreter) error {
		n, err := in.popSize(maxString)
		if err != nil {
			return err
		}
		if err := in.Use(n); err != nil {
			return err
		}
		return in.Push(make(String, n))
	},
	"dict": func(in *Interpreter) error {
		n, err := in.popSize(maxArray)
		if err != nil {
			return err
		}
		return in.Push(NewDict(n))
	},
	"[": func(in *Interpreter) error { return in.Push(Mark{}) },
	"]": func(in *Interpreter) error {
		list, err := in.popMarked()
		if err != nil {
			return err
		}
		return in.Push(list)
	},
	"<<": func(in *Interpreter) error { return in.Push(Mark{}) },
	">>": func(in *Interpreter) error {
		i, err := in.marked()
		if err != nil {
			return err
		}
		list := in.stack[i+1:]
		if len(list)%2 != 0 {
			return ErrRangeCheck
		}
		d := NewDict(len(list) / 2)
		for ; len(list) > 0; list = list[2:] {
			key, err := keyOf(list[0])
			if err != nil {
				return err
			}
			d.put(key, list[0], list[1])
		}
		in.stack = in.stack[:i]
		if err := in.Use(4 * objectSize * d.Len()); err != nil {
			return err
		}
		return in.Push(d)
	},
	"packedarray": func(in *Interpreter) error {
		n, err := in.popSize(maxArray)
		if err != nil {
			return err
		}
		if n > len(in.stack) {
			return ErrStackUnderflow
		}
		first := len(in.stack) - n
		list := append(Array{}, in.stack[first:]...)
		in.stack = in.stack[:first]
		return in.Push(list)
	},
	"setpacking":     func(in *Interpreter) (err error) { in.packing, err = Pop[bool](in); return err },
	"currentpacking": func(in *Interpreter) error { return in.Push(in.packing) },
	"length": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		switch v := o.Value.(type) {
		case Array:
			return in.Push(len(v))
		case String:
			return in.Push(len(v))
		case Name:
			return in.Push(len(v))
		case *Dict:
			return in.Push(v.Len())
		}
		return ErrTypeCheck
	},
	"maxlength": func(in *Interpreter) error {
		d, err := Pop[*Dict](in)
		if err != nil {
			return err
		}
		return in.Push(max(d.capacity, d.Len()))
	},
	"get":            get,
	"put":            put,
	"getinterval":    getInterval,
	"putinterval":    putInterval,
	"forall":         forAll,
	"search":         search(true),
	"anchorsearch":   search(false),
	"begin":          begin,
	"end":            end,
	"def":            func(in *Interpreter) error { return in.define(in.dicts[len(in.dicts)-1]) },
	"store":          store,
	"load":           load,
	"known":          known,
	"where":          where,
	"undef":          undefine,
	"currentdict":    func(in *Interpreter) error { return in.Push(in.dicts[len(in.dicts)-1]) },
	"countdictstack": func(in *Interpreter) error { return in.Push(len(in.dicts)) },
	"cleardictstack": func(in *Interpreter) error { in.dicts = in.dicts[:permanentDicts]; return nil },
	"dictstack": func(in *Interpreter) error {
		list, err := Pop[Array](in)
		if err != nil {
			return err
		}
		if len(list) < len(in.dicts) {
			return ErrRangeCheck
		}
		for i, d := range in.dicts {
			list[i] = Literal(d)
		}
		return in.Push(list[:len(in.dicts)])
	},
	"aload": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		list, ok := o.Value.(Array)
		if !ok {
			return ErrTypeCheck
		}
		return in.push(append(append([]Object{}, list...), o)...)
	},
	"astore": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		list, ok := o.Value.(Array)
		if !ok {
			return ErrTypeCheck
		}
		if len(list) > len(in.stack) {
			return ErrStackUnderflow
		}
		first := len(in.stack) - len(list)
		in.write(list, in.stack[first:])
		in.stack = in.stack[:first]
		return in.push(o)
	},
}

// permanentDicts is the number of dictionaries that stay on the stack of dictionaries.
const permanentDicts = 3

// write copies objects to an array.
//
// Parameters:
//   - to: the array.
//   - from: the objects.
func (in *Interpreter) write(to Array, from []Object) {
	old := append(Array(nil), to[:len(from)]...)
	in.change(func() { copy(to, old) })
	copy(to, from)
}

// interval returns the limits of a part.
//
// Parameters:
//   - length: the length of the string or array.
//   - first, count: the position and the length of the part.
func interval(length, first, count int) (int, int, error) {
	if first < 0 || count < 0 || first > length || count > length-first {
		return 0, 0, ErrRangeCheck
	}
	return first, first + count, nil
}

// copyObjects is the operator "copy". It copies a number of objects on the stack, or the contents of an object.
func copyObjects(in *Interpreter) error {
	to, err := in.PopObject()
	if err != nil {
		return err
	}
	if n, ok := to.Value.(int); ok {
		switch {
		case n < 0:
			return ErrRangeCheck
		case n > len(in.stack):
			return ErrStackUnderflow
		}
		return in.push(in.stack[len(in.stack)-n:]...)
	}
	from, err := in.PopObject()
	if err != nil {
		return err
	}
	switch target := to.Value.(type) {
	case Array:
		source, ok := from.Value.(Array)
		if !ok {
			return ErrTypeCheck
		}
		if len(source) > len(target) {
			return ErrRangeCheck
		}
		in.write(target, source)
		to.Value = target[:len(source)]
	case String:
		source, ok := from.Value.(String)
		if !ok {
			return ErrTypeCheck
		}
		if len(source) > len(target) {
			return ErrRangeCheck
		}
		to.Value = target[:copy(target, source)]
	case *Dict:
		source, ok := from.Value.(*Dict)
		if !ok {
			return ErrTypeCheck
		}
		for key, value := range source.All() {
			if err := in.set(target, key, value); err != nil {
				return err
			}
		}
	default:
		return ErrTypeCheck
	}
	return in.push(to)
}

// get is the operator "get".
func get(in *Interpreter) error {
	key, err := in.PopObject()
	if err != nil {
		return err
	}
	from, err := in.PopObject()
	if err != nil {
		return err
	}
	if d, ok := from.Value.(*Dict); ok {
		k, err := keyOf(key)
		if err != nil {
			return err
		}
		o, found := d.get(k)
		if !found {
			return ErrUndefined
		}
		return in.push(o)
	}
	i, ok := key.Value.(int)
	if !ok {
		return ErrTypeCheck
	}
	switch v := from.Value.(type) {
	case Array:
		if i < 0 || i >= len(v) {
			return ErrRangeCheck
		}
		return in.push(v[i])
	case String:
		if i < 0 || i >= len(v) {
			return ErrRangeCheck
		}
		return in.Push(int(v[i]))
	}
	return ErrTypeCheck
}

// put is the operator "put".
func put(in *Interpreter) error {
	value, err := in.PopObject()
	if err != nil {
		return err
	}
	key, err := in.PopObject()
	if err != nil {
		return err
	}
	to, err := in.PopObject()
	if err != nil {
		return err
	}
	if d, ok := to.Value.(*Dict); ok {
		return in.set(d, key, value)
	}
	i, ok := key.Value.(int)
	if !ok {
		return ErrTypeCheck
	}
	switch v := to.Value.(type) {
	case Array:
		if i < 0 || i >= len(v) {
			return ErrRangeCheck
		}
		in.write(v[i:i+1], []Object{value})
		return nil
	case String:
		c, ok := value.Value.(int)
		if !ok {
			return ErrTypeCheck
		}
		if i < 0 || i >= len(v) || c < 0 || c > 255 {
			return ErrRangeCheck
		}
		v[i] = byte(c)
		return nil
	}
	return ErrTypeCheck
}

// getInterval is the operator "getinterval".
func getInterval(in *Interpreter) error {
	count, err := Pop[int](in)
	if err != nil {
		return err
	}
	first, err := Pop[int](in)
	if err != nil {
		return err
	}
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	switch v := o.Value.(type) {
	case Array:
		i, j, err := interval(len(v), first, count)
		if err != nil {
			return err
		}
		o.Value = v[i:j:j]
	case String:
		i, j, err := interval(len(v), first, count)
		if err != nil {
			return err
		}
		o.Value = v[i:j:j]
	default:
		return ErrTypeCheck
	}
	return in.push(o)
}

// putInterval is the operator "putinterval".
func putInterval(in *Interpreter) error {
	from, err := in.PopObject()
	if err != nil {
		return err
	}
	first, err := Pop[int](in)
	if err != nil {
		return err
	}
	to, err := in.PopObject()
	if err != nil {
		return err
	}
	switch target := to.Value.(type) {
	case Array:
		if source, ok := from.Value.(Array); ok {
			i, j, err := interval(len(target), first, len(source))
			if err == nil {
				in.write(target[i:j], source)
			}
			return err
		}
	case String:
		if source, ok := from.Value.(String); ok {
			i, j, err := interval(len(target), first, len(source))
			if err == nil {
				copy(target[i:j], source)
			}
			return err
		}
	}
	return ErrTypeCheck
}

// forAll is the operator "forall".
func forAll(in *Interpreter) error {
	procedure, err := in.PopProcedure()
	if err != nil {
		return err
	}
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	step := func(list ...Object) error {
		if err := in.push(list...); err != nil {
			return err
		}
		return in.Call(procedure)
	}
	switch v := o.Value.(type) {
	case Array:
		for _, part := range v {
			if err := step(part); err != nil {
				return LoopEnd(err)
			}
		}
		return nil
	case String:
		for _, c := range v {
			if err := step(Literal(int(c))); err != nil {
				return LoopEnd(err)
			}
		}
		return nil
	case *Dict:
		for key, value := range v.All() {
			if err := step(key, value); err != nil {
				return LoopEnd(err)
			}
		}
		return nil
	}
	return ErrTypeCheck
}

// search makes the operators that find a string in a string.
//
// Parameters:
//   - anywhere: the string can have any position. If this is false, it must be at the start, and there is no result for the text before it.
func search(anywhere bool) func(*Interpreter) error {
	return func(in *Interpreter) error {
		part, err := Pop[String](in)
		if err != nil {
			return err
		}
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		text, ok := o.Value.(String)
		if !ok {
			return ErrTypeCheck
		}
		i := bytes.Index(text, part)
		if i < 0 || i > 0 && !anywhere {
			return in.push(o, Literal(false))
		}
		j := i + len(part)
		o.Value = text[j:]
		results := []Object{o, Literal(text[i:j:j])}
		if anywhere {
			results = append(results, Literal(text[:i:i]))
		}
		return in.push(append(results, Literal(true))...)
	}
}

// begin is the operator "begin".
func begin(in *Interpreter) error {
	d, err := Pop[*Dict](in)
	if err != nil {
		return err
	}
	if len(in.dicts) >= maxDicts {
		return ErrLimitCheck
	}
	in.dicts = append(in.dicts, d)
	return nil
}

// end is the operator "end".
func end(in *Interpreter) error {
	if len(in.dicts) <= permanentDicts {
		return ErrDictStackUnderflow
	}
	in.dicts = in.dicts[:len(in.dicts)-1]
	return nil
}

// define takes a value and its key from the stack, and puts them in a dictionary.
func (in *Interpreter) define(d *Dict) error {
	value, err := in.PopObject()
	if err != nil {
		return err
	}
	key, err := in.PopObject()
	if err != nil {
		return err
	}
	return in.set(d, key, value)
}

// owner returns the newest dictionary on the stack that has a key, or nil.
func (in *Interpreter) owner(o Object) (*Dict, error) {
	key, err := keyOf(o)
	if err != nil {
		return nil, err
	}
	for i := len(in.dicts) - 1; i >= 0; i-- {
		if _, found := in.dicts[i].get(key); found {
			return in.dicts[i], nil
		}
	}
	return nil, nil
}

// store is the operator "store".
func store(in *Interpreter) error {
	if len(in.stack) < 2 {
		return ErrStackUnderflow
	}
	d, err := in.owner(in.stack[len(in.stack)-2])
	if err != nil {
		return err
	}
	if d == nil {
		d = in.dicts[len(in.dicts)-1]
	}
	return in.define(d)
}

// load is the operator "load".
func load(in *Interpreter) error {
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	d, err := in.owner(o)
	if err != nil {
		return err
	}
	if d == nil {
		return ErrUndefined
	}
	key, _ := keyOf(o)
	value, _ := d.get(key)
	return in.push(value)
}

// known is the operator "known".
func known(in *Interpreter) error {
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	d, err := Pop[*Dict](in)
	if err != nil {
		return err
	}
	key, err := keyOf(o)
	if err != nil {
		return err
	}
	_, found := d.get(key)
	return in.Push(found)
}

// where is the operator "where".
func where(in *Interpreter) error {
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	d, err := in.owner(o)
	switch {
	case err != nil:
		return err
	case d == nil:
		return in.Push(false)
	}
	return in.push(Literal(d), Literal(true))
}

// undefine is the operator "undef".
func undefine(in *Interpreter) error {
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	d, err := Pop[*Dict](in)
	if err != nil {
		return err
	}
	key, err := keyOf(o)
	if err != nil {
		return err
	}
	if old, found := d.get(key); found {
		in.change(func() { d.put(key, o, old) })
		d.remove(key)
	}
	return nil
}
