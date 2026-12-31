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
	"bytes"
	"errors"
	"io"
)

// File is a file or the result of a filter. A program can read it only from its start to its end.
type File struct {
	source io.Reader
	buffer []byte // The bytes that the program did not read yet.
	space  []byte
	closed bool
	err    error // The reason why the source has no more bytes.
	from   *File // The file that a filter reads, or nil.
	exact  bool  // The file reads its source only byte by byte, because a different file continues to use the source.
}

// NewFile makes a file.
//
// Parameters:
//   - source: gives the bytes.
func NewFile(source io.Reader) *File { return &File{source: source} }

// newStringFile makes a file with the bytes of a string.
func newStringFile(s String) *File { return NewFile(bytes.NewReader(s)) }

// fill reads bytes if the buffer is empty.
func (f *File) fill() error {
	if f.closed {
		return io.EOF
	}
	for empty := 0; len(f.buffer) == 0; empty++ {
		if f.err != nil {
			return f.err
		}
		if empty > 100 {
			f.err = io.ErrNoProgress
			return f.err
		}
		if f.space == nil {
			f.space = make([]byte, 4096)
		}
		size := len(f.space)
		if f.exact {
			size = 1
		}
		n, err := f.source.Read(f.space[:size])
		f.buffer = f.space[:n]
		if err != nil && err != io.EOF {
			err = ErrIO
		}
		f.err = err
	}
	return nil
}

// Peek returns the next byte and does not remove it.
func (f *File) Peek() (byte, error) {
	if err := f.fill(); err != nil {
		return 0, err
	}
	return f.buffer[0], nil
}

// ReadByte returns the next byte.
func (f *File) ReadByte() (byte, error) {
	c, err := f.Peek()
	if err == nil {
		f.buffer = f.buffer[1:]
	}
	return c, err
}

// Read reads some bytes.
func (f *File) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := f.fill(); err != nil {
		return 0, err
	}
	n := copy(p, f.buffer)
	f.buffer = f.buffer[n:]
	return n, nil
}

// Close closes the file. All later operations find its end.
func (f *File) Close() { f.closed, f.buffer = true, nil }

// Finish removes the mark for the end of the data from the files that a filter reads, if the program used all the data. An operator that
// knows the quantity of its data calls this method, because it does not read to the end.
func (f *File) Finish() {
	for ; f != nil && f.from != nil; f = f.from {
		if _, err := f.Peek(); err != io.EOF {
			return
		}
	}
}

// readLine reads until the end of a line.
//
// Parameters:
//   - line: receives the characters. If it is too small, the error is [ErrRangeCheck].
func (f *File) readLine(line String) (n int, found bool, err error) {
	for {
		c, err := f.ReadByte()
		if err == io.EOF {
			return n, false, nil
		}
		if err != nil {
			return n, false, err
		}
		switch {
		case c == '\n':
			return n, true, nil
		case c == '\r':
			if next, err := f.Peek(); err == nil && next == '\n' {
				f.ReadByte()
			}
			return n, true, nil
		case n == len(line):
			return n, false, ErrRangeCheck
		}
		line[n] = c
		n++
	}
}

// readFull fills a string.
//
// Parameters:
//   - r: the source.
//   - s: the string.
func readFull(r io.Reader, s String) (n int, full bool, err error) {
	n, err = io.ReadFull(r, s)
	if err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return n, n == len(s), err
}

// Digits is a source of bytes that reads pairs of hexadecimal digits and ignores all other characters. It ends only at the end of the
// file, as the operator "readhexstring" needs.
type Digits struct{ File *File }

// Read implements [io.Reader].
func (d Digits) Read(p []byte) (n int, err error) {
	for n < len(p) {
		v := 0
		for range 2 {
			for {
				c, err := d.File.ReadByte()
				if err != nil {
					return n, err
				}
				if digit := digitOf(c); digit >= 0 {
					v = v<<4 | digit
					break
				}
			}
		}
		p[n] = byte(v)
		n++
	}
	return n, nil
}

// digitOf returns the value of a hexadecimal digit, or -1.
func digitOf(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'f':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// fileOperators has the operators for files.
var fileOperators = map[Name]func(*Interpreter) error{
	"currentfile": func(in *Interpreter) error {
		if len(in.files) == 0 {
			return in.Push(newStringFile(nil))
		}
		return in.Push(in.files[len(in.files)-1])
	},
	// A program cannot open files on the computer. Only the names for its own text are permitted.
	"file": func(in *Interpreter) error {
		if _, err := Pop[String](in); err != nil {
			return err
		}
		name, err := Pop[String](in)
		if err != nil {
			return err
		}
		switch string(name) {
		case "%stdin":
			if len(in.files) > 0 {
				return in.Push(in.files[0])
			}
		case "%stdout", "%stderr":
			return in.Push(&File{closed: true})
		}
		return ErrUndefinedFile
	},
	"run":       func(in *Interpreter) error { return ErrUndefinedFile },
	"closefile": func(in *Interpreter) error { return in.withFile(func(f *File) error { f.Close(); return nil }) },
	"flushfile": func(in *Interpreter) error {
		return in.withFile(func(f *File) error { _, err := io.Copy(io.Discard, f); f.Close(); return err })
	},
	"resetfile": func(in *Interpreter) error { return in.withFile(func(*File) error { return nil }) },
	"flush":     func(*Interpreter) error { return nil },
	"status": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		switch v := o.Value.(type) {
		case *File:
			return in.Push(!v.closed)
		case String:
			return in.Push(false)
		}
		return ErrTypeCheck
	},
	"bytesavailable": func(in *Interpreter) error {
		return in.withFile(func(f *File) error {
			if f.fill() != nil {
				return in.Push(-1)
			}
			return in.Push(len(f.buffer))
		})
	},
	"read": func(in *Interpreter) error {
		return in.withFile(func(f *File) error {
			c, err := f.ReadByte()
			switch err {
			case nil:
				return in.push(Literal(int(c)), Literal(true))
			case io.EOF:
				return in.Push(false)
			}
			return err
		})
	},
	"readstring":    readString(func(f *File, s String) (int, bool, error) { return readFull(f, s) }),
	"readhexstring": readString(func(f *File, s String) (int, bool, error) { return readFull(Digits{f}, s) }),
	"readline":      readString((*File).readLine),
	"token":         readToken,
	"filter":        makeFilter,
	"write":         func(in *Interpreter) error { return in.ignore(2) },
	"writestring":   func(in *Interpreter) error { return in.ignore(2) },
	"writehexstring": func(in *Interpreter) error {
		return in.ignore(2)
	},
	"print": func(in *Interpreter) error {
		s, err := Pop[String](in)
		if err != nil {
			return err
		}
		return in.print(string(s))
	},
	"=":  printObject,
	"==": printObject,
	"stack": func(in *Interpreter) error {
		return in.printStack()
	},
	"pstack": func(in *Interpreter) error {
		return in.printStack()
	},
	"echo": func(in *Interpreter) error { return in.ignore(1) },
	"eexec": func(in *Interpreter) error {
		o, err := in.PopObject()
		if err != nil {
			return err
		}
		var source *File
		switch v := o.Value.(type) {
		case *File:
			source = v
		case String:
			source = newStringFile(v)
		default:
			return ErrTypeCheck
		}
		in.dicts = append(in.dicts, in.system)
		depth := len(in.dicts)
		err = in.runFile(&File{source: newDecryption(source), exact: true})
		if len(in.dicts) >= depth {
			in.dicts = append(in.dicts[:depth-1], in.dicts[depth:]...)
		}
		return err
	},
}

// withFile takes a file from the stack.
//
// Parameters:
//   - f: uses the file.
func (in *Interpreter) withFile(f func(*File) error) error {
	file, err := Pop[*File](in)
	if err != nil {
		return err
	}
	return f(file)
}

// ignore takes some objects from the stack.
//
// Parameters:
//   - n: the number of the objects.
func (in *Interpreter) ignore(n int) error {
	for range n {
		if _, err := in.PopObject(); err != nil {
			return err
		}
	}
	return nil
}

// readString makes an operator that fills a string from a file.
//
// Parameters:
//   - read: returns the number of bytes, and tells if the operation is complete.
func readString(read func(f *File, s String) (int, bool, error)) func(*Interpreter) error {
	return func(in *Interpreter) error {
		s, err := Pop[String](in)
		if err != nil {
			return err
		}
		return in.withFile(func(f *File) error {
			n, complete, err := read(f, s)
			if err != nil {
				return err
			}
			return in.push(Literal(s[:n:n]), Literal(complete))
		})
	}
}

// readToken is the operator "token", which reads one object from a file or a string.
func readToken(in *Interpreter) error {
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	var file *File
	text, isText := o.Value.(String)
	switch v := o.Value.(type) {
	case *File:
		file = v
	case String:
		file = &File{source: bytes.NewReader(v), exact: true}
	default:
		return ErrTypeCheck
	}
	s := scanner{in: in, file: file}
	result, err := s.next()
	switch {
	case err == io.EOF:
		return in.Push(false)
	case err == errEndOfProcedure:
		return ErrSyntax
	case err != nil:
		return err
	}
	if isText {
		left := file.source.(*bytes.Reader).Len() + len(file.buffer)
		o.Value = text[len(text)-left:]
		return in.push(o, result, Literal(true))
	}
	return in.push(result, Literal(true))
}

// print writes a text to the output.
func (in *Interpreter) print(text string) error {
	if in.Output != nil {
		if _, err := io.WriteString(in.Output, text); err != nil {
			return ErrIO
		}
	}
	return nil
}

// printObject is the operators "=" and "==".
func printObject(in *Interpreter) error {
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	return in.print(o.text() + "\n")
}

// printStack writes all objects on the stack. The first one is the one at the top.
func (in *Interpreter) printStack() error {
	for i := len(in.stack) - 1; i >= 0; i-- {
		if err := in.print(in.stack[i].text() + "\n"); err != nil {
			return err
		}
	}
	return nil
}
