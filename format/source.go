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

package format

import "encoding/binary"

// Source reads the bytes of a file in memory.
//
// If there are not sufficient bytes, a function returns zero values and goes to the end. Thus a reader can examine [Source.Short]
// after a group of numbers, and not after each number.
type Source struct {
	data     []byte
	position int
	short    bool
}

// NewSource returns a source at the start of a file.
func NewSource(data []byte) *Source { return &Source{data: data} }

// Size returns the number of bytes in the file.
func (s *Source) Size() int { return len(s.data) }

// Left returns the number of bytes after the current position.
func (s *Source) Left() int { return len(s.data) - s.position }

// Position returns the number of bytes before the current position.
func (s *Source) Position() int { return s.position }

// Seek goes to a different position. The result is false if the file is too short, and then the position is the end.
//
// Parameters:
//   - position: the number of bytes before the new position.
func (s *Source) Seek(position int) bool {
	if position < 0 || position > len(s.data) {
		s.position, s.short = len(s.data), true
		return false
	}
	s.position = position
	return true
}

// Short tells if a function tried to read after the end of the file.
func (s *Source) Short() bool { return s.short }

// Next returns the next bytes, or nil if there are not sufficient bytes. The caller must not change the result.
//
// Parameters:
//   - n: the number of bytes.
func (s *Source) Next(n int) []byte {
	if n < 0 || n > s.Left() {
		s.position, s.short = len(s.data), true
		return nil
	}
	s.position += n
	return s.data[s.position-n : s.position : s.position]
}

// Byte returns the next byte. The second result is false at the end of the file.
func (s *Source) Byte() (byte, bool) {
	if b := s.Next(1); b != nil {
		return b[0], true
	}
	return 0, false
}

// Big16 returns the next two bytes as a number. The first byte has the high bits.
func (s *Source) Big16() uint16 {
	if b := s.Next(2); b != nil {
		return binary.BigEndian.Uint16(b)
	}
	return 0
}

// Big32 returns the next four bytes as a number. The first byte has the high bits.
func (s *Source) Big32() uint32 {
	if b := s.Next(4); b != nil {
		return binary.BigEndian.Uint32(b)
	}
	return 0
}

// Little16 returns the next two bytes as a number. The first byte has the low bits.
func (s *Source) Little16() uint16 {
	if b := s.Next(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

// Little32 returns the next four bytes as a number. The first byte has the low bits.
func (s *Source) Little32() uint32 {
	if b := s.Next(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}
