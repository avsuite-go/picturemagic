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

// Package compound reads and writes the compound files of Windows. Such a file has directories and streams, as a small file system. The
// format is public as [MS-CFB].
package compound

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf16"
)

// Entry is a directory or a stream.
type Entry struct {
	Name     string   // A directory can have only one entry with a name. The case of the letters is not important.
	Class    [16]byte // The class of a directory. It tells the program that made the file.
	Stream   bool
	Data     []byte   // The contents of a stream.
	Children []*Entry // The entries of a directory.
}

// ErrFormat tells that a file is damaged, or is not a compound file.
var ErrFormat = errors.New("the compound file is not correct")

// signature is the start of each file.
const signature = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"

const (
	headerSize = 512
	recordSize = 128 // The size of an entry in the directory.
	nameSize   = 64
	smallShift = 6    // A small sector has 64 bytes.
	smallLimit = 4096 // Streams with fewer bytes are in small sectors.
	firstTable = 109  // The number of sectors of the table that the header can hold.

	// These numbers are not sectors.
	last       = 0xfffffffa // The largest number of a sector.
	inTable    = 0xfffffffc // The sector has a part of the list of the table.
	tableOwn   = 0xfffffffd // The sector has a part of the table.
	endOfChain = 0xfffffffe
	free       = 0xffffffff

	kindDirectory = 1
	kindStream    = 2
	kindRoot      = 5
)

// Find returns the entry with a path, or nil.
//
// Parameters:
//   - path: the names of the directories and of the entry.
func (e *Entry) Find(path ...string) *Entry {
	for _, name := range path {
		var found *Entry
		for _, c := range e.Children {
			if compare(c.Name, name) == 0 {
				found = c
				break
			}
		}
		if found == nil {
			return nil
		}
		e = found
	}
	return e
}

// reader has the parts of a file.
type reader struct {
	data  []byte
	shift int      // The size of a sector is 1 << shift.
	next  []uint32 // The next sector for each sector.
	left  int      // The number of bytes that the streams can still have. It prevents that many streams use the same sectors.

	small     []byte // The small sectors.
	smallNext []uint32
	directory []byte
}

// Read reads a file, and returns its root directory.
//
// Parameters:
//   - data: the file.
func Read(data []byte) (*Entry, error) {
	if len(data) < headerSize || string(data[:len(signature)]) != signature {
		return nil, ErrFormat
	}
	little := binary.LittleEndian
	r := reader{data: data, shift: int(little.Uint16(data[30:])), left: 2 * len(data)}
	if r.shift != 9 && r.shift != 12 {
		return nil, fmt.Errorf("%w: the size of the sectors", ErrFormat)
	}
	field := func(offset int) uint32 { return little.Uint32(data[offset:]) }
	table := make([]uint32, firstTable)
	for i := range table {
		table[i] = field(76 + 4*i)
	}
	// Each sector of the list has the number of the next one at its end.
	for at, count := field(68), 0; at <= last && count <= len(data)>>r.shift; count++ {
		numbers := words(r.sector(at))
		if len(numbers) == 0 {
			break
		}
		table, at = append(table, numbers[:len(numbers)-1]...), numbers[len(numbers)-1]
	}
	for _, at := range table[:min(len(table), len(data)>>r.shift+firstTable)] {
		if at <= last {
			r.next = append(r.next, words(r.sector(at))...)
		}
	}
	if r.directory = r.chain(field(48), -1); len(r.directory) < recordSize {
		return nil, fmt.Errorf("%w: the directory", ErrFormat)
	}
	r.smallNext = words(r.chain(field(60), -1))
	r.small = r.chain(little.Uint32(r.directory[116:]), -1)
	visited := make([]bool, len(r.directory)/recordSize)
	visited[0] = true
	root := &Entry{Name: name(r.directory)}
	copy(root.Class[:], r.directory[80:])
	return root, r.children(root, little.Uint32(r.directory[76:]), visited, 0)
}

// words returns the numbers with 32 bits in some bytes.
func words(data []byte) []uint32 {
	result := make([]uint32, len(data)/4)
	for i := range result {
		result[i] = binary.LittleEndian.Uint32(data[4*i:])
	}
	return result
}

// name returns the name in a record of the directory.
func name(record []byte) string {
	size := min(int(binary.LittleEndian.Uint16(record[nameSize:])), nameSize)
	var letters []uint16
	for i := 0; i+2 < size; i += 2 { // The last letter is 0.
		letters = append(letters, binary.LittleEndian.Uint16(record[i:]))
	}
	return string(utf16.Decode(letters))
}

// sector returns the bytes of a sector. The last sector of a file can be short.
func (r *reader) sector(number uint32) []byte {
	from := (uint64(number) + 1) << r.shift // The header uses the first sector.
	if from >= uint64(len(r.data)) {
		return nil
	}
	return r.data[from:min(from+1<<r.shift, uint64(len(r.data)))]
}

// chain returns the contents of the sectors in a chain. If the chain is damaged, the result is short.
//
// Parameters:
//   - at: the first sector.
//   - size: the number of bytes, or -1 for all sectors.
func (r *reader) chain(at uint32, size int) []byte {
	var result []byte
	for count := 0; at <= last && count < len(r.next) && (size < 0 || len(result) < size); count++ {
		result = append(result, r.sector(at)...)
		if int64(at) >= int64(len(r.next)) {
			break
		}
		at = r.next[at]
	}
	return cut(result, size)
}

// cut returns the first bytes of a chain, or all bytes if the size is negative.
func cut(data []byte, size int) []byte {
	if size < 0 {
		return data
	}
	return data[:min(size, len(data))]
}

// smallChain is the same as [reader.chain] for small sectors.
func (r *reader) smallChain(at uint32, size int) []byte {
	var result []byte
	for int64(at) < int64(len(r.smallNext)) && len(result) < size {
		from := int(at) << smallShift
		if from >= len(r.small) {
			break
		}
		result = append(result, r.small[from:min(from+1<<smallShift, len(r.small))]...)
		at = r.smallNext[at]
	}
	return cut(result, size)
}

// children reads the entries of a directory. They are a binary tree in the file.
//
// Parameters:
//   - parent: receives the entries.
//   - at: the number of an entry in the tree. The function also reads all entries below it.
//   - visited: tells which entries the function already read.
//   - depth: the number of calls of this function in each other.
func (r *reader) children(parent *Entry, at uint32, visited []bool, depth int) error {
	const maxDepth = 1000
	if at > last {
		return nil
	}
	if int64(at) >= int64(len(visited)) || visited[at] || depth > maxDepth {
		return fmt.Errorf("%w: the directory", ErrFormat)
	}
	visited[at] = true
	record := r.directory[int(at)*recordSize:][:recordSize]
	field := func(offset int) uint32 { return binary.LittleEndian.Uint32(record[offset:]) }
	if err := r.children(parent, field(68), visited, depth+1); err != nil {
		return err
	}
	e := &Entry{Name: name(record), Stream: record[66] == kindStream}
	copy(e.Class[:], record[80:])
	parent.Children = append(parent.Children, e)
	if !e.Stream {
		if err := r.children(e, field(76), visited, depth+1); err != nil {
			return err
		}
	} else if size := field(120); size > 0 {
		if int64(size) > int64(r.left) {
			return fmt.Errorf("%w: the stream %q is too long", ErrFormat, e.Name)
		}
		r.left -= int(size)
		if size < smallLimit {
			e.Data = r.smallChain(field(116), int(size))
		} else {
			e.Data = r.chain(field(116), int(size))
		}
		if len(e.Data) < int(size) {
			return fmt.Errorf("%w: the stream %q has no end", ErrFormat, e.Name)
		}
	}
	return r.children(parent, field(72), visited, depth+1)
}
