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
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	signature    = "MATLAB"
	textSize     = 124       // The number of bytes of the text at the start of a file.
	headerSize   = 128       // The text, the version, and the order of the bytes.
	largestBlock = 512 << 20 // The largest size of a matrix after the decompression.
)

// These are the types of the data in a file.
const (
	typeInt8 = iota + 1
	typeUint8
	typeInt16
	typeUint16
	typeInt32
	typeUint32
	typeSingle
	_
	typeDouble
	_
	_
	typeInt64
	typeUint64
	typeMatrix
	typeCompressed
)

// These are the classes of matrices that can be an image, and the flags of a matrix.
const (
	classCharacter = 4
	classDouble    = 6
	classUint64    = 15
	flagLogical    = 2
	flagComplex    = 8
)

// depths has the number of bits of each type of number.
var depths = map[uint32]int{
	typeInt8: 8, typeUint8: 8, typeInt16: 16, typeUint16: 16, typeInt32: 32, typeUint32: 32, typeInt64: 64, typeUint64: 64,
	typeSingle: 32, typeDouble: 64,
}

// isFloat tells if a type has floating-point numbers.
func isFloat(kind uint32) bool { return kind == typeSingle || kind == typeDouble }

// isSigned tells if a type has integers with a sign.
func isSigned(kind uint32) bool {
	return kind == typeInt8 || kind == typeInt16 || kind == typeInt32 || kind == typeInt64
}

// level5 reads one matrix of a file of the level 5.
type level5 struct {
	*format.Source
	options *format.DecodeOptions
	little  bool // The first byte of a number has the low bits.
	size    int  // The number of bytes of the matrix.
	file    int  // The number of bytes of the file.

	rows, columns int
	planes        int // The value is 1 for gray and 3 for color.
	frames        int
	gray          bool // The result has only one channel.
	flags         byte
	kind          uint32 // The type of the numbers.
}

// next16 reads a number with 16 bits.
func (r *level5) next16() uint16 {
	if r.little {
		return r.Little16()
	}
	return r.Big16()
}

// next32 reads a number with 32 bits.
func (r *level5) next32() uint32 {
	if r.little {
		return r.Little32()
	}
	return r.Big32()
}

// readLevel5 reads a file that starts with a text.
//
// Parameters:
//   - data: the file.
//   - o: the options.
func readLevel5(data []byte, o *format.DecodeOptions) ([]*raster.Image, error) {
	if len(data) < headerSize {
		return nil, corrupt("the header")
	}
	var little bool
	switch string(data[headerSize-2 : headerSize]) {
	case "IM":
		little = true
	case "MI":
	default:
		return nil, corrupt("the order of the bytes")
	}
	var images []*raster.Image
	for at := headerSize; len(data)-at >= 8; {
		r := &level5{Source: format.NewSource(data[at:]), options: o, little: little, file: len(data)}
		kind := r.next32()
		r.size = int(r.next32())
		if r.size+at >= len(data) {
			return nil, corrupt("the size of a matrix")
		}
		at += r.size + 8
		compressed := kind == typeCompressed
		if compressed {
			block := inflate(r.Next(min(r.size, r.Left())))
			r.Source, r.size = format.NewSource(block), len(block)
			kind = r.next32()
		}
		if kind != typeMatrix {
			continue
		}
		if err := r.readHeader(compressed); err != nil {
			return nil, err
		}
		for range r.frames {
			m, err := r.readImage()
			if err != nil {
				return nil, err
			}
			images = append(images, m)
			// ImageMagick also reads only the first frame of a compressed matrix.
			if compressed || len(data)-r.Left() >= at || r.Short() {
				break
			}
		}
		if !compressed && r.Short() { // The imaginary part is not complete.
			break
		}
	}
	return images, nil
}

// inflate decompresses a matrix. If the data has an error, the result has the bytes before it.
func inflate(data []byte) []byte {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	block, _ := io.ReadAll(io.LimitReader(r, largestBlock))
	return block
}

// readHeader reads all data before the numbers.
//
// Parameters:
//   - compressed: tells if the matrix was compressed. ImageMagick then reads the class and the flags from an incorrect position, and
//     thus ignores the flags.
func (r *level5) readHeader(compressed bool) error {
	r.next32()
	r.next32()
	kind := r.next32()
	r.next32()
	if compressed {
		r.next32()
	}
	r.next32()
	class := byte(kind)
	r.flags = byte(kind >> 8)
	sizes := r.next32()
	r.rows, r.columns = int(r.next32()), int(r.next32())
	r.planes, r.frames = 1, 1
	switch sizes {
	case 8:
	case 12:
		r.planes = int(r.next32())
		r.next32()
	case 16:
		r.planes = int(r.next32())
		r.frames = int(r.next32())
	default:
		return fmt.Errorf("the dimensions of a matrix: %w", format.ErrUnsupported)
	}
	if r.planes != 3 && (r.planes != 1 || sizes == 12) {
		return fmt.Errorf("the dimensions of a matrix: %w", format.ErrUnsupported)
	}
	r.gray = sizes == 8 && r.flags&flagComplex == 0
	r.next16()
	name := r.next16()
	if class != classCharacter && (class < classDouble || class > classUint64) {
		return fmt.Errorf("the class of a matrix: %w", format.ErrUnsupported)
	}
	switch {
	case name == 0: // The name is not adjacent to its size.
		length := int(r.next32())
		r.Next((length + 4) / 4 * 4)
	case name <= 4:
		r.Next(4)
	default:
		return corrupt("the name of a matrix")
	}
	r.kind = r.next32()
	r.next32()
	if r.Short() || r.frames == 0 {
		return corrupt("the header of a matrix")
	}
	return nil
}

// readImage reads the numbers of one frame.
func (r *level5) readImage() (*raster.Image, error) {
	depth, float := depths[r.kind], isFloat(r.kind)
	if depth == 0 {
		return nil, fmt.Errorf("the type of the numbers: %w", format.ErrUnsupported)
	}
	size := r.rows * depth / 8
	if r.rows == 0 || r.columns == 0 || r.columns > r.size/size || r.rows > r.file || r.columns > r.file ||
		r.Left()/size/r.planes < r.columns {
		return nil, corrupt("the size of a matrix")
	}
	space := raster.SRGB
	if r.gray {
		space = raster.GRAY
	}
	e := samples.NewEncoding(&r.options.Defines, depth, r.little)
	e.LittleEndian = r.little
	if float {
		e.Float, e.Depth = true, depth
		e.Minimum, _ = r.limits(r.columns, size)
	}
	m, err := newMatrix(r.options, r.rows, r.columns, space, e)
	if err != nil {
		return nil, err
	}
	logical := depth == 8 && r.flags&flagLogical != 0
	components := []samples.Component{samples.Gray}
	if r.planes == 3 {
		components = []samples.Component{samples.Red, samples.Green, samples.Blue}
	}
	for _, c := range components {
		if data := r.Next(size * r.columns); logical {
			m.readLogical(data, c)
		} else {
			m.readPlane(data, c)
		}
	}
	if isSigned(r.kind) && !logical {
		m.shiftSigned()
	}
	if r.flags&flagComplex != 0 {
		r.readImaginary(m, size)
	}
	if logical {
		depth = 1
	}
	return m.finish(depth)
}

// readLogical copies the values "true" and "false", which have one byte for each value.
//
// Parameters:
//   - data: the bytes of all rows.
//   - c: the component.
func (m *matrix) readLogical(data []byte, c samples.Component) {
	for y := range m.Height() {
		clear(m.values)
		for x, v := range data[y*m.Width() : (y+1)*m.Width()] {
			if v != 0 {
				m.values[x] = raster.Max
			}
		}
		m.scatter(y, c)
	}
}

// row reads floating-point numbers. A number after the end of the data is 0. The second result tells if there are sufficient bytes.
//
// Parameters:
//   - values: the destination.
//   - size: the number of bytes of a row in the file.
func (r *level5) row(values []float64, size int) bool {
	clear(values)
	left := r.Left()
	data := r.Next(min(size, left))
	order := binary.ByteOrder(binary.BigEndian)
	if r.little {
		order = binary.LittleEndian
	}
	for x := range values {
		if r.kind == typeDouble && 8*x+8 <= len(data) {
			values[x] = math.Float64frombits(order.Uint64(data[8*x:]))
		} else if r.kind == typeSingle && 4*x+4 <= len(data) {
			values[x] = float64(math.Float32frombits(order.Uint32(data[4*x:])))
		}
	}
	return left >= size
}

// limits returns the lowest and the highest number of a plane. The function does not change the position in the file.
//
// Parameters:
//   - count: the number of rows.
//   - size: the number of bytes of a row in the file.
func (r *level5) limits(count, size int) (low, high float64) {
	before := *r.Source
	defer func() { *r.Source = before }()
	values := make([]float64, r.rows)
	for y := range count {
		r.row(values, size)
		if y == 0 {
			low, high = values[0], values[0]
		}
		for _, v := range values {
			if low > v {
				low = v
			}
			if high < v {
				high = v
			}
		}
	}
	return low, high
}

// readImaginary reads the imaginary parts of the numbers. If the data is not complete, the other rows do not change.
//
// Parameters:
//   - m: the image.
//   - size: the number of bytes of a row in the file.
func (r *level5) readImaginary(m *matrix, size int) {
	r.kind = r.next32()
	r.next32()
	if !isFloat(r.kind) {
		return
	}
	low, high := r.limits(r.columns, size)
	values := make([]float64, r.rows)
	for y := range r.columns {
		if !r.row(values, size) {
			r.Next(r.Left() + 1) // Then the function Short tells that data is missing.
			return
		}
		m.addImaginary(y, values, low, high, r.kind == typeSingle)
	}
}
