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

package compound

import (
	"cmp"
	"encoding/binary"
	"errors"
	"io"
	"math/bits"
	"slices"
	"strings"
	"unicode/utf16"
)

const (
	sectorSize = 512
	perSector  = sectorSize / 4 // The number of sector numbers in a sector.
)

// errSize tells that a file is too large for the format.
var errSize = errors.New("the compound file is too large")

// compare compares two names in the sequence of the directory. Short names come first.
func compare(a, b string) int {
	first, second := utf16.Encode([]rune(strings.ToUpper(a))), utf16.Encode([]rune(strings.ToUpper(b)))
	return cmp.Or(cmp.Compare(len(first), len(second)), slices.Compare(first, second))
}

// writer collects the sectors of a file.
type writer struct {
	sectors   []byte
	next      []uint32
	small     []byte
	smallNext []uint32
	directory []byte
}

// link adds sectors to a table. It returns the number of the first one.
//
// Parameters:
//   - table: the table.
//   - count: the number of sectors.
func link(table *[]uint32, count int) uint32 {
	if count == 0 {
		return endOfChain
	}
	first := uint32(len(*table))
	for i := range uint32(count - 1) {
		*table = append(*table, first+i+1)
	}
	*table = append(*table, endOfChain)
	return first
}

// pad adds bytes to data until its size is a multiple of a number.
//
// Parameters:
//   - data: the data.
//   - unit: the number.
//   - value: the value of the bytes.
func pad(data []byte, unit int, value byte) []byte {
	for len(data)%unit != 0 {
		data = append(data, value)
	}
	return data
}

// add writes a stream to usual sectors, and returns the first sector.
func (w *writer) add(data []byte) uint32 {
	first := link(&w.next, (len(data)+sectorSize-1)/sectorSize)
	w.sectors = pad(append(w.sectors, data...), sectorSize, 0)
	return first
}

// addSmall writes a stream to small sectors, and returns the first sector.
func (w *writer) addSmall(data []byte) uint32 {
	const size = 1 << smallShift
	first := link(&w.smallNext, (len(data)+size-1)/size)
	w.small = pad(append(w.small, data...), size, 0)
	return first
}

// record adds an entry to the directory, and returns its number.
//
// Parameters:
//   - e: the entry.
//   - kind: the kind of the entry.
func (w *writer) record(e *Entry, kind byte) uint32 {
	number := len(w.directory) / recordSize
	r := make([]byte, recordSize)
	letters := utf16.Encode([]rune(e.Name))
	letters = letters[:min(len(letters), nameSize/2-1)]
	for i, v := range letters {
		binary.LittleEndian.PutUint16(r[2*i:], v)
	}
	binary.LittleEndian.PutUint16(r[nameSize:], uint16(2*len(letters)+2))
	r[66], r[67] = kind, 1 // The color of the entry in the tree is black.
	for _, offset := range []int{68, 72, 76} {
		binary.LittleEndian.PutUint32(r[offset:], free)
	}
	copy(r[80:], e.Class[:])
	if kind == kindStream {
		first := uint32(0)
		if len(e.Data) < smallLimit {
			first = w.addSmall(e.Data)
		} else {
			first = w.add(e.Data)
		}
		binary.LittleEndian.PutUint32(r[116:], first)
		binary.LittleEndian.PutUint32(r[120:], uint32(len(e.Data)))
	}
	w.directory = append(w.directory, r...)
	return uint32(number)
}

// set changes a number in the record of an entry.
//
// Parameters:
//   - entry: the number of the entry.
//   - offset: the position in the record.
//   - value: the new value.
func (w *writer) set(entry uint32, offset int, value uint32) {
	binary.LittleEndian.PutUint32(w.directory[int(entry)*recordSize+offset:], value)
}

// tree writes the entries of a directory as a balanced binary tree. It returns the number of the root.
//
// Parameters:
//   - list: the entries in the correct sequence.
//   - black: the number of levels that are black. The entries below them are red. Then each path has the same number of black entries,
//     which is a rule of the format.
func (w *writer) tree(list []*Entry, black int) uint32 {
	if len(list) == 0 {
		return free
	}
	middle := len(list) / 2
	e := list[middle]
	kind := byte(kindStream)
	if !e.Stream {
		kind = kindDirectory
	}
	number := w.record(e, kind)
	if black <= 0 {
		w.directory[int(number)*recordSize+67] = 0
	}
	w.set(number, 68, w.tree(list[:middle], black-1))
	w.set(number, 72, w.tree(list[middle+1:], black-1))
	if !e.Stream {
		w.set(number, 76, w.children(e))
	}
	return number
}

// children writes the entries of a directory, and returns the number of the root of the tree.
func (w *writer) children(e *Entry) uint32 {
	list := slices.SortedFunc(slices.Values(e.Children), func(a, b *Entry) int { return compare(a.Name, b.Name) })
	return w.tree(list, bits.Len(uint(len(list)+1))-1)
}

// Write writes a file.
//
// Parameters:
//   - out: receives the file.
//   - root: the root directory. Its name is always "Root Entry".
func Write(out io.Writer, root *Entry) error {
	const maxSectors = 1 << 22 // Then the size is less than 2 GiB, which is the limit for this size of the sectors.
	var w writer
	first := *root
	first.Name = "Root Entry"
	w.record(&first, kindRoot)
	w.set(0, 76, w.children(root))
	w.set(0, 116, w.add(w.small))
	w.set(0, 120, uint32(len(w.small)))
	directory := w.add(pad(w.directory, sectorSize, 0))
	smallTable, smallSectors := w.add(pad(bytesOf(w.smallNext), sectorSize, 0xff)), (len(w.smallNext)+perSector-1)/perSector

	// The table also contains its own sectors and those of the list of the table.
	const perList = perSector - 1
	tables, lists := 0, 0
	for {
		needed := (len(w.next) + tables + lists + perSector - 1) / perSector
		neededLists := (max(needed-firstTable, 0) + perList - 1) / perList
		if needed == tables && neededLists == lists {
			break
		}
		tables, lists = needed, neededLists
	}
	at, listAt := uint32(len(w.next)), uint32(len(w.next)+tables)
	if len(w.next)+tables+lists > maxSectors {
		return errSize
	}
	w.next = append(append(w.next, slices.Repeat([]uint32{tableOwn}, tables)...), slices.Repeat([]uint32{inTable}, lists)...)
	w.sectors = append(w.sectors, pad(bytesOf(w.next), sectorSize, 0xff)...)

	numbers := make([]uint32, 0, firstTable+lists*perSector)
	for i := range max(firstTable, tables) {
		if len(numbers) > firstTable && (len(numbers)-firstTable)%perSector == perList {
			numbers = append(numbers, listAt+uint32((len(numbers)-firstTable)/perSector)+1)
		}
		if i < tables {
			numbers = append(numbers, at+uint32(i))
		} else {
			numbers = append(numbers, free)
		}
	}
	for len(numbers) < firstTable+lists*perSector-1 {
		numbers = append(numbers, free)
	}
	if lists > 0 {
		numbers = append(numbers, endOfChain)
	} else {
		listAt = endOfChain
	}
	w.sectors = append(w.sectors, bytesOf(numbers[firstTable:])...)

	header := make([]byte, headerSize)
	copy(header, signature)
	for offset, v := range map[int]uint16{24: 0x3e, 26: 3, 28: 0xfffe, 30: 9, 32: smallShift} {
		binary.LittleEndian.PutUint16(header[offset:], v)
	}
	if smallSectors == 0 {
		smallTable = endOfChain
	}
	for i, v := range []uint32{uint32(tables), directory, 0, smallLimit, smallTable, uint32(smallSectors), listAt, uint32(lists)} {
		binary.LittleEndian.PutUint32(header[44+4*i:], v)
	}
	copy(header[76:], bytesOf(numbers[:firstTable]))
	if _, err := out.Write(header); err != nil {
		return err
	}
	_, err := out.Write(w.sectors)
	return err
}

// bytesOf returns the bytes of some numbers.
func bytesOf(numbers []uint32) []byte {
	result := make([]byte, 0, 4*len(numbers))
	for _, v := range numbers {
		result = binary.LittleEndian.AppendUint32(result, v)
	}
	return result
}
