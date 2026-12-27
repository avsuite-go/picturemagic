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

// Changed: ported to Go from coders/mat.c in ImageMagick 7.1.2-39.

package mat

import (
	"encoding/binary"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// longestName is the highest number of bytes for the name of a matrix.
const longestName = 0xffff

// number tells how a file of the level 4 stores the numbers of a matrix.
type number struct {
	depth         int
	float, signed bool
}

// numbers has the types of numbers. Other types are the same as the last one.
var numbers = [...]number{{depth: 64, float: true}, {depth: 32, float: true}, {depth: 16, signed: true}, {depth: 16, signed: true}, {depth: 8}}

// readLevel4 reads a file without the text at the start. Each matrix has only a short header.
//
// Parameters:
//   - data: the file.
//   - o: the options.
func readLevel4(data []byte, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for s := format.NewSource(data); s.Left() >= 4; {
		// The four digits are the order of the bytes, the type of the numbers, a zero, and the kind of the matrix.
		kind := s.Little32()
		if kind > 9999 || kind%100 != 0 {
			break
		}
		next, little := s.Big32, kind < 1000
		if little {
			next = s.Little32
		}
		rows, columns, imaginary, name := int(next()), int(next()), next(), int(next())
		if imaginary > 1 {
			break
		}
		if name > longestName || rows == 0 || columns == 0 || rows > len(data) || columns > len(data) {
			return nil, corrupt("the size of a matrix")
		}
		s.Next(name)
		n := numbers[min(int(kind/100%10), len(numbers)-1)]
		size := rows * n.depth / 8
		if s.Left()/size < columns*int(1+imaginary) {
			return nil, corrupt("a matrix")
		}
		e := samples.NewEncoding(&o.Defines, n.depth, little)
		e.Depth, e.Float, e.LittleEndian, e.Scale = n.depth, n.float, little, 1
		m, err := newMatrix(o, rows, columns, raster.GRAY, e)
		if err != nil {
			return nil, err
		}
		m.readPlane(s.Next(size*columns), samples.Gray)
		if n.signed {
			m.shiftSigned()
		}
		if imaginary == 1 {
			m.readImaginary4(s.Next(size*columns), size)
		}
		result, err := m.finish(n.depth)
		if err != nil {
			return nil, err
		}
		images = append(images, result)
	}
	return images, nil
}

// readImaginary4 reads the imaginary parts of a matrix of the level 4. If the numbers do not have 64 bits, ImageMagick always reads
// them as the type float32. It also ignores the order of the bytes.
//
// Parameters:
//   - data: the bytes of all rows.
//   - size: the number of bytes of a row.
func (m *matrix) readImaginary4(data []byte, size int) {
	order, values, single := binary.LittleEndian, make([]float64, m.Width()), m.encoding.Depth < 64
	row := make([]byte, max(size, 4*m.Width())) // The bytes after a short row are 0.
	for y := range m.Height() {
		copy(row, data[y*size:(y+1)*size])
		for x := range values {
			if single {
				values[x] = float64(math.Float32frombits(order.Uint32(row[4*x:])))
			} else {
				values[x] = math.Float64frombits(order.Uint64(row[8*x:]))
			}
		}
		m.addImaginary(y, values, 0, 0, single)
	}
}
