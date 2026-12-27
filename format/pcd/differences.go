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

// Changed: ported to Go from coders/pcd.c in ImageMagick 7.1.2-39.

package pcd

import "github.com/avsuite-go/picturemagic/format"

const (
	longestCode = 16
	tableWidth  = 1536 // Images with more columns have a table for each component.
)

// code is an entry of a Huffman table.
type code struct {
	length byte // The number of bits.
	change byte // The difference between two samples.
}

// table has the code for each possible group of 16 bits.
type table [1 << longestCode]code

// bitReader reads groups of bits. It always knows the next 32 bits.
type bitReader struct {
	*format.Source
	part  []byte // The rest of the current sector.
	next  uint32 // The next bits. The high bits are first.
	count int    // The number of bits in next that are correct.
	ended bool   // There are no more full sectors.
}

// skip goes to a later position. It returns false at the end of the file.
//
// Parameters:
//   - n: the number of bits, from 1 to 16.
func (r *bitReader) skip(n int) bool {
	r.next <<= n
	for r.count -= n; r.count <= 24; r.count += 8 {
		if len(r.part) == 0 {
			if r.part = r.Next(sector); r.part == nil {
				r.ended = true
				return false
			}
		}
		r.next |= uint32(r.part[0]) << (24 - r.count)
		r.part = r.part[1:]
	}
	return true
}

// last goes to a later position and returns the last bits that it read.
//
// Parameters:
//   - n: the number of bits: 8 or 16.
func (r *bitReader) last(n int) uint32 {
	r.skip(n)
	return r.next & (1<<n - 1)
}

// isMark tells if the next bits are the start of a row.
func (r *bitReader) isMark() bool { return r.next&0xffffff00 == 0xfffffe00 }

// findMark goes to the start of a row.
func (r *bitReader) findMark() {
	for r.next&0xfff000 != 0xfff000 && r.skip(8) {
	}
	for !r.isMark() && r.skip(1) {
	}
}

// readTable reads a Huffman table.
func (r *bitReader) readTable() (*table, error) {
	type entry struct {
		code
		bits uint32
	}
	entries := make([]entry, r.last(8)+1)
	for i := range entries {
		e := &entries[i]
		length := r.last(8) + 1
		e.bits = r.last(16)
		e.length, e.change = byte(length), byte(r.last(8))
		if length > longestCode {
			return nil, corrupt("the length of a code")
		}
		if r.ended {
			return nil, corrupt("a table")
		}
	}
	t := &table{}
	for i := range t {
		t[i] = entries[len(entries)-1].code // Bits without a code are the same as the last code.
	}
	for i := len(entries) - 1; i >= 0; i-- { // The first code has priority.
		if e, size := entries[i], uint32(1)<<(longestCode-entries[i].length); e.bits%size == 0 {
			for j := range size {
				t[e.bits+j] = e.code
			}
		}
	}
	return t, nil
}

// addDifferences reads the differences from the smaller size, and adds them to the components.
//
// Parameters:
//   - s: the file. The position is the start of a sector.
//   - height: the number of rows of the current size.
func (p *photo) addDifferences(s *format.Source, height int) error {
	// The first 32 bits are empty, thus the reader does not need a special start.
	r := bitReader{Source: s, count: 32}
	count := 1
	if p.width > tableWidth {
		count = len(p.chroma) + 1
	}
	var tables [4]*table // The fourth number is not used in files.
	for i := range count {
		var err error
		if tables[i], err = r.readTable(); err != nil {
			return err
		}
	}
	r.skip(16)
	r.skip(16)
	r.findMark()
	component, row := 0, 0
	to := p.luma // The rest of the component.
	for !r.ended {
		if r.isMark() {
			r.skip(16)
			if row = int(r.next >> 9 & 0x1fff); row == height && !r.ended {
				return nil
			}
			r.skip(8)
			component = int(r.next >> 30)
			r.skip(16)
			switch component {
			case 0:
				to = p.luma[min(row*p.width, len(p.luma)):]
			case 1:
				return corrupt("the number of a component")
			default:
				data := p.chroma[component-2]
				to = data[min(row/2*p.width, len(data)):]
				component--
			}
			continue
		}
		t := tables[component]
		if row > height || t == nil {
			r.findMark()
			continue
		}
		if len(to) == 0 {
			return corrupt("the length of a row")
		}
		c := t[r.next>>(32-longestCode)]
		to[0] = byte(min(max(int(to[0])+int(int8(c.change)), 0), 255))
		to = to[1:]
		r.skip(int(c.length))
	}
	return corrupt("the size of the file")
}
