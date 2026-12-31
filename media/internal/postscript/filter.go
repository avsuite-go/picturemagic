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
	"compress/zlib"
	"io"
)

// byteReader is a source for the decoders. They read not more bytes than necessary, because the program continues after the data.
type byteReader interface {
	io.Reader
	io.ByteReader
}

// makeFilter is the operator "filter".
func makeFilter(in *Interpreter) error {
	name, err := Pop[Name](in)
	if err != nil {
		return err
	}
	o, err := in.PopObject()
	if err != nil {
		return err
	}
	var end String
	count := 0
	if name == "SubFileDecode" {
		if s, ok := o.Value.(String); ok {
			end = s
			if count, err = Pop[int](in); err != nil {
				return err
			}
			if o, err = in.PopObject(); err != nil {
				return err
			}
		}
	}
	parameters, _ := o.Value.(*Dict)
	if parameters != nil {
		if o, err = in.PopObject(); err != nil {
			return err
		}
	}
	if parameters != nil && name == "SubFileDecode" {
		if v, found := parameters.Get("EODString"); found {
			end, _ = v.Value.(String)
		}
		count = parameters.Integer("EODCount", 0)
	}
	var source *File
	switch v := o.Value.(type) {
	case *File:
		source = v
	case String:
		source = newStringFile(v)
	case Array:
		if !o.Executable {
			return ErrTypeCheck
		}
		source = NewFile(&procedureSource{in: in, procedure: o})
	default:
		return ErrTypeCheck
	}
	var r io.Reader
	switch name {
	case "ASCIIHexDecode":
		r = newHexadecimal(source)
	case "ASCII85Decode":
		r = newASCII85(source)
	case "RunLengthDecode":
		r = &runs{source: source}
	case "SubFileDecode":
		r = &part{source: source, end: end, count: count}
	case "LZWDecode":
		r, err = predicted(newLZW(source, parameters.Integer("EarlyChange", 1)), parameters)
	case "FlateDecode":
		r, err = predicted(&inflater{source: source}, parameters)
	default:
		make, found := in.Filters[name]
		if !found {
			return ErrUndefined
		}
		r, err = make(source, parameters)
	}
	if err != nil {
		return err
	}
	f := NewFile(r)
	f.from = source
	return in.Push(f)
}

// Integer returns the value of an integer in a dictionary.
//
// Parameters:
//   - name: the key.
//   - usual: the result if there is no such integer. The dictionary can be nil.
func (d *Dict) Integer(name Name, usual int) int {
	if d != nil {
		if o, found := d.Get(name); found {
			if v, ok := o.Value.(int); ok {
				return v
			}
		}
	}
	return usual
}

// procedureSource gets its bytes from a procedure, which puts a string on the stack each time.
type procedureSource struct {
	in        *Interpreter
	procedure Object
	text      String
}

// Read implements [io.Reader].
func (p *procedureSource) Read(b []byte) (int, error) {
	if len(p.text) == 0 {
		if err := p.in.Call(p.procedure); err != nil {
			return 0, err
		}
		s, err := Pop[String](p.in)
		if err != nil {
			return 0, err
		}
		if len(s) == 0 {
			return 0, io.EOF
		}
		p.text = s
	}
	n := copy(b, p.text)
	p.text = p.text[n:]
	return n, nil
}

// groups is a decoder that makes some bytes from a group of characters.
type groups struct {
	next  func() ([]byte, error) // Reads a group. It can return bytes together with an error.
	ready []byte
	err   error
}

// Read implements [io.Reader].
func (g *groups) Read(p []byte) (n int, err error) {
	for n < len(p) {
		if len(g.ready) == 0 {
			if g.err != nil {
				break
			}
			g.ready, g.err = g.next()
		}
		count := copy(p[n:], g.ready)
		g.ready = g.ready[count:]
		n += count
	}
	if n == 0 && len(p) > 0 {
		return 0, g.err
	}
	return n, nil
}

// newHexadecimal reads hexadecimal digits until the character ">".
//
// Parameters:
//   - source: the characters.
func newHexadecimal(source byteReader) io.Reader {
	return &groups{next: func() ([]byte, error) {
		v, count := 0, 0
		for {
			c, err := source.ReadByte()
			if err != nil || c == '>' {
				if count == 1 { // The second digit is missing. It is 0.
					return []byte{byte(v << 4)}, io.EOF
				}
				return nil, io.EOF
			}
			digit := digitOf(c)
			if digit < 0 {
				if isSpace(c) {
					continue
				}
				return nil, ErrIO
			}
			v = v<<4 | digit
			if count++; count == 2 {
				return []byte{byte(v)}, nil
			}
		}
	}}
}

// newASCII85 reads the method ASCII 85 until the characters "~>".
//
// Parameters:
//   - source: the characters.
func newASCII85(source byteReader) io.Reader {
	return &groups{next: func() ([]byte, error) {
		var v uint64
		count := 0
		for {
			c, err := source.ReadByte()
			switch {
			case err != nil || c == '~':
				if err == nil {
					source.ReadByte() // This is the character ">".
				}
				if count < 2 {
					return nil, io.EOF
				}
				for i := count; i < 5; i++ {
					v = v*85 + 84
				}
				return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8)}[:count-1], io.EOF
			case isSpace(c):
				continue
			case c == 'z' && count == 0:
				return make([]byte, 4), nil
			case c < '!' || c > 'u':
				return nil, ErrIO
			}
			v = v*85 + uint64(c-'!')
			if count++; count == 5 {
				if v >= 1<<32 {
					return nil, ErrIO
				}
				return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}, nil
			}
		}
	}}
}

// runs is the filter RunLengthDecode.
type runs struct {
	source byteReader
	left   int  // The number of bytes that the current run still has.
	repeat bool // All bytes of the run are value.
	value  byte
	end    bool
}

// Read implements [io.Reader].
func (r *runs) Read(p []byte) (n int, err error) {
	for n < len(p) && !r.end {
		if r.left == 0 {
			c, err := r.source.ReadByte()
			if err != nil || c == 128 {
				r.end = true
				break
			}
			if r.repeat = c > 128; r.repeat {
				if r.value, err = r.source.ReadByte(); err != nil {
					r.end = true
					break
				}
				r.left = 257 - int(c)
			} else {
				r.left = int(c) + 1
			}
		}
		part := p[n:min(len(p), n+r.left)]
		if r.repeat {
			for i := range part {
				part[i] = r.value
			}
		} else if count, err := io.ReadFull(r.source, part); err != nil {
			r.end, part = true, part[:count]
		}
		n += len(part)
		r.left -= len(part)
	}
	if n == 0 && len(p) > 0 {
		return 0, io.EOF
	}
	return n, nil
}

// part is the filter SubFileDecode. It ends at a text, or after a number of bytes.
type part struct {
	source byteReader
	end    String // The text. If it is empty, count is the number of bytes, and 0 is for all bytes.
	count  int    // The number of the texts that are part of the data.
	ready  []byte // The bytes that can be the start of the text.
	done   bool
	begun  bool
}

// Read implements [io.Reader].
func (f *part) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(f.end) == 0 {
		if f.count == 0 && !f.begun {
			return f.source.Read(p)
		}
		if f.begun = true; f.count == 0 {
			return 0, io.EOF
		}
		n, err := f.source.Read(p[:min(len(p), max(f.count, 0))])
		f.count -= n
		return n, err
	}
	for !f.done && len(f.ready) < len(f.end) {
		c, err := f.source.ReadByte()
		if err != nil {
			f.done = true
			break
		}
		f.ready = append(f.ready, c)
		if bytes.Equal(f.ready, f.end) {
			if f.count == 0 { // The text is not part of the data.
				f.ready, f.done = nil, true
				break
			}
			if f.count--; f.count == 0 {
				f.done = true
			}
			break
		}
		if !bytes.HasPrefix(f.end, f.ready) {
			break
		}
	}
	if len(f.ready) == 0 {
		return 0, io.EOF
	}
	n := 1 // The other bytes can still be the start of the text.
	if bytes.Equal(f.ready, f.end) || f.done {
		n = len(f.ready)
	}
	n = copy(p, f.ready[:n])
	f.ready = append(f.ready[:0], f.ready[n:]...)
	return n, nil
}

// inflater is the filter FlateDecode. It starts to read only when the program needs the data.
type inflater struct {
	source byteReader
	z      io.Reader
}

// Read implements [io.Reader].
func (f *inflater) Read(p []byte) (int, error) {
	if f.z == nil {
		z, err := zlib.NewReader(f.source)
		if err != nil {
			return 0, err
		}
		f.z = z
	}
	return f.z.Read(p)
}

// decryption is the method of the operator "eexec", which Type 1 fonts use.
type decryption struct {
	source      io.ByteReader
	key         uint16
	hexadecimal *Digits
	begun       bool
}

// newDecryption makes the reader for an encrypted part.
//
// Parameters:
//   - source: the encrypted bytes. They can also be hexadecimal digits.
func newDecryption(source *File) *decryption {
	d := &decryption{source: source, key: 55665}
	for {
		c, err := source.Peek()
		if err != nil || !isSpace(c) {
			break
		}
		source.ReadByte()
	}
	return d
}

// Read implements [io.Reader].
func (d *decryption) Read(p []byte) (n int, err error) {
	if !d.begun {
		d.begun = true
		var start [4]byte // If one of these is not a digit, the data is binary.
		binary := false
		for i := range start {
			if start[i], err = d.source.ReadByte(); err != nil {
				return 0, err
			}
			binary = binary || digitOf(start[i]) < 0
		}
		if binary {
			for _, c := range start {
				d.decode(c)
			}
		} else {
			d.hexadecimal = &Digits{d.source.(*File)}
			for i := 0; i < 4; i += 2 {
				d.decode(byte(digitOf(start[i])<<4 | digitOf(start[i+1])))
			}
			var rest [2]byte
			if _, err := io.ReadFull(d.hexadecimal, rest[:]); err != nil {
				return 0, err
			}
			d.decode(rest[0])
			d.decode(rest[1])
		}
	}
	if d.hexadecimal != nil {
		n, err = d.hexadecimal.Read(p)
	} else {
		for ; n < len(p); n++ {
			if p[n], err = d.source.ReadByte(); err != nil {
				break
			}
		}
	}
	for i := range p[:n] {
		p[i] = d.decode(p[i])
	}
	if n > 0 {
		err = nil
	}
	return n, err
}

// decode decrypts one byte.
func (d *decryption) decode(c byte) byte {
	result := c ^ byte(d.key>>8)
	d.key = (uint16(c)+d.key)*52845 + 22719
	return result
}
