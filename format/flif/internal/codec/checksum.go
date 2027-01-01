// Copyright 2010-2016 Jon Sneyers and Pieter Wuille
// Copyright 2026 The PictureMagic authors
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from image/image.hpp and image/crc32k.cpp in FLIF 0.3.

package codec

import (
	"encoding/binary"
	"hash/crc32"
)

const (
	block = 64  // The number of bytes that the C++ program puts into the checksum in one step.
	ahead = 256 // The number of bytes after the last step of this kind.
)

// codeChecksum codes the checksum of the first frame. It returns an error if the checksum in the file is different.
//
// Some builds of the C++ program take the bytes of each word in the opposite order, but not at the end of a plane. A file from such a
// build is also correct.
//
// Parameters:
//   - c: the coder.
func (m *Movie) codeChecksum(c *coder) error {
	usual := uint32(m.Width)<<16 + uint32(m.Height)
	opposite := usual
	for p := range m.Frames[0].Planes {
		data := m.planeBytes(p)
		usual = crc32.Update(usual, crc32.IEEETable, data)
		for i := 0; len(data)-i/block*block >= block+ahead; i += 4 {
			binary.LittleEndian.PutUint32(data[i:], binary.BigEndian.Uint32(data[i:]))
		}
		opposite = crc32.Update(opposite, crc32.IEEETable, data)
	}
	high := c.uniform(0, 1<<16-1, int32(usual>>16))
	low := c.uniform(0, 1<<16-1, int32(usual&0xffff))
	if sum := uint32(high)<<16 | uint32(low); sum != usual && sum != opposite {
		return invalid("checksum")
	}
	return nil
}

// planeBytes returns the samples of a plane as in the memory of the C++ program. Hidden pixels are black.
//
// Parameters:
//   - p: the number of the plane.
func (m *Movie) planeBytes(p int) []byte {
	f := m.Frames[0]
	plane := f.Planes[p]
	if f.constant[p] {
		return binary.LittleEndian.AppendUint16(nil, uint16(plane[0]))
	}
	size := 1 // The first plane and alpha have no sign. The other planes need one more bit for the differences of colors.
	if m.bigDepth() {
		size = 2
	}
	if p == 1 || p == 2 {
		size *= 2
	}
	data := make([]byte, 0, size*len(plane))
	for i, v := range plane {
		if m.hidden && p < alpha && f.Planes[alpha][i] == 0 {
			v = 0
		}
		switch size {
		case 1:
			data = append(data, byte(v))
		case 2:
			data = binary.LittleEndian.AppendUint16(data, uint16(v))
		default:
			data = binary.LittleEndian.AppendUint32(data, uint32(v))
		}
	}
	return data
}
