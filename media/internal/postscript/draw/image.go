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

package draw

import (
	"bytes"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/imagelibs/jpeg"
	"github.com/avsuite-go/picturemagic/media/internal/postscript"
	"github.com/go-pdfkit/reader"
)

// maxSide is the largest width and height of a picture.
const maxSide = 1 << 20

// maxLetter is the largest number of samples of a mask that gets smooth edges as a letter.
const maxLetter = 1 << 20

// picture is a picture in a program.
type picture struct {
	width, height int
	bits          int       // The number of bits of a sample.
	matrix        matrix    // Changes the coordinates of the page to those of the picture.
	decode        []float64 // The values of the smallest and the largest sample of each component, or nil for the usual ones.
	smooth        bool      // The program asks for an interpolation between the pixels.
	sources       []postscript.Object
	key           []float64 // The colors that are transparent, or nil.
	least         [2]int    // The smallest width and height in the PDF file. A mask can have more pixels than its picture.
}

// readPicture reads the dictionary of the operator "image".
func readPicture(d *postscript.Dict) (*picture, error) {
	i := &picture{width: d.Integer("Width", 0), height: d.Integer("Height", 0), bits: d.Integer("BitsPerComponent", 1)}
	m, err := numbersOf(d, "ImageMatrix", 6)
	if err != nil {
		return nil, err
	}
	i.matrix = matrix(m)
	if o, found := d.Get("Decode"); found {
		if i.decode, err = floats(o); err != nil {
			return nil, err
		}
	}
	if o, found := d.Get("MaskColor"); found {
		if i.key, err = floats(o); err != nil {
			return nil, err
		}
	}
	o, _ := d.Get("Interpolate")
	i.smooth, _ = o.Value.(bool)
	source, _ := d.Get("DataSource")
	i.sources = []postscript.Object{source}
	if o, _ := d.Get("MultipleDataSources"); o.Value == true {
		list, ok := source.Value.(postscript.Array)
		if !ok {
			return nil, postscript.ErrTypeCheck
		}
		i.sources = list
	}
	return i, i.check()
}

// check examines the size of the picture.
func (i *picture) check() error {
	switch i.bits {
	case 1, 2, 4, 8, 12, 16:
	default:
		return postscript.ErrRangeCheck
	}
	if i.width < 0 || i.height < 0 {
		return postscript.ErrRangeCheck
	}
	if i.width > maxSide || i.height > maxSide {
		return postscript.ErrLimitCheck
	}
	return nil
}

// supply is a function that gives the next bytes of a picture. The result is empty at the end.
type supply func() ([]byte, error)

// supplier returns the function for a data source, which is a file, a string or a procedure.
func (p *painter) supplier(o postscript.Object) (supply, error) {
	switch v := o.Value.(type) {
	case *postscript.File:
		buffer := make([]byte, 4096)
		return func() ([]byte, error) {
			n, err := v.Read(buffer)
			if n > 0 || err == io.EOF {
				err = nil
			}
			return buffer[:n], err
		}, nil
	case postscript.String:
		return func() ([]byte, error) { return v, nil }, nil // The operator uses the string again and again.
	case postscript.Array:
		return func() ([]byte, error) {
			if err := p.in.Call(o); err != nil {
				return nil, err
			}
			return postscript.Pop[postscript.String](p.in)
		}, nil
	}
	return nil, postscript.ErrTypeCheck
}

// readAll returns all bytes of a data source.
func (p *painter) readAll(o postscript.Object) ([]byte, error) {
	switch v := o.Value.(type) {
	case postscript.String:
		return v, p.in.Use(len(v))
	case *postscript.File:
		var b bytes.Buffer
		for {
			n, err := io.CopyN(&b, v, 1<<16)
			if limit := p.in.Use(int(n)); limit != nil {
				return nil, limit
			}
			if err == io.EOF {
				return b.Bytes(), nil
			} else if err != nil {
				return nil, err
			}
		}
	}
	return nil, postscript.ErrTypeCheck
}

// read returns the samples of a picture. Each row starts at a new byte. If the data has fewer rows, the picture becomes less high.
//
// Parameters:
//   - i: the picture.
//   - inks: the number of components of a pixel.
func (p *painter) read(i *picture, inks int) ([]byte, error) {
	if len(i.sources) != 1 && len(i.sources) != inks {
		return nil, postscript.ErrRangeCheck
	}
	row := (i.width*i.bits*inks/len(i.sources) + 7) / 8
	planes := make([][]byte, len(i.sources))
	sources := make([]supply, len(i.sources))
	for j, o := range i.sources {
		var err error
		if sources[j], err = p.supplier(o); err != nil {
			return nil, err
		}
	}
	size := row * i.height
	// The procedures of a program can depend on the sequence: each one gives some bytes, and then the next one.
	for ended := false; !ended; {
		ended = true
		for j, next := range sources {
			if len(planes[j]) >= size {
				continue
			}
			part, err := next()
			if err != nil {
				return nil, err
			}
			part = part[:min(len(part), size-len(planes[j]))]
			if err := p.in.Use(len(part)); err != nil {
				return nil, err
			}
			planes[j] = append(planes[j], part...)
			ended = ended && len(part) == 0
		}
	}
	for _, o := range i.sources {
		if f, ok := o.Value.(*postscript.File); ok {
			f.Finish()
		}
	}
	rows := 0
	if row > 0 {
		rows = min((len(planes[0])+row-1)/row, i.height)
	}
	i.height = rows
	for j := range planes {
		planes[j] = append(planes[j], make([]byte, max(rows*row-len(planes[j]), 0))...)[:rows*row]
	}
	if len(planes) == 1 {
		return planes[0], nil
	}
	return i.interleave(planes, row), nil
}

// interleave puts the samples of the components of each pixel together.
//
// Parameters:
//   - planes: the samples of each component.
//   - row: the number of bytes in a row of a plane.
func (i *picture) interleave(planes [][]byte, row int) []byte {
	w := bitWriter{}
	readers := make([]bitReader, len(planes))
	for y := range i.height {
		for j, plane := range planes {
			readers[j] = bitReader{data: plane[y*row:][:row]}
		}
		for range i.width {
			for j := range readers {
				w.write(readers[j].next(i.bits), i.bits)
			}
		}
		w.align()
	}
	return w.data
}

// bitReader reads samples with some bits.
type bitReader struct {
	data []byte
	at   int // The number of bits before the next sample.
}

// next returns the next sample.
//
// Parameters:
//   - bits: its size. The value is 1, 2, 4, 8, 12 or 16.
func (r *bitReader) next(bits int) int {
	v := 0
	for left := bits; left > 0; {
		n := min(left, 8-r.at&7)
		part := int(r.data[r.at>>3]) >> (8 - r.at&7 - n) & (1<<n - 1)
		v = v<<n | part
		r.at += n
		left -= n
	}
	return v
}

// bitWriter writes samples with some bits.
type bitWriter struct {
	data []byte
	free int // The number of bits in the last byte that have no sample.
}

// write adds a sample.
//
// Parameters:
//   - v: the sample.
//   - bits: its size.
func (w *bitWriter) write(v, bits int) {
	for bits > 0 {
		if w.free == 0 {
			w.data = append(w.data, 0)
			w.free = 8
		}
		n := min(bits, w.free)
		w.free -= n
		bits -= n
		w.data[len(w.data)-1] |= byte(v >> bits & (1<<n - 1) << w.free)
	}
}

// align makes the next sample start at a new byte.
func (w *bitWriter) align() { w.free = 0 }

// place returns the matrix for a picture in the PDF file. There, a picture is a square with the size 1.
//
// Parameters:
//   - i: the picture.
//   - height: the number of rows that the file has.
func (p *painter) place(i *picture, height int) (matrix, bool) {
	inverse, ok := i.matrix.invert()
	if !ok {
		return inverse, false
	}
	return matrix{float64(i.width), 0, 0, -float64(height), 0, float64(height)}.then(inverse).then(p.matrix), true
}

// draw paints a picture.
//
// Parameters:
//   - i: the picture.
//   - dictionary: the entries of the dictionary in the PDF file, without the size.
//   - data: the samples.
func (p *painter) draw(i *picture, dictionary string, data []byte) error {
	m, ok := p.place(i, i.height)
	if !ok {
		return postscript.ErrUndefinedResult
	}
	before := len(p.commands)
	if i.width == 0 || i.height == 0 || p.hidden > 0 || p.null {
		return nil
	}
	p.canvas.limit(p.clip)
	name := p.resource("XObject", streamObject(p.pictureText(i)+dictionary, data))
	p.commands = append(append(append(p.commands, "q "...), numbers(m[:]...)...), " cm "+name+" Do Q\n"...)
	return p.painted(before)
}

// pictureText returns the first entries of the dictionary for a picture.
func (p *painter) pictureText(i *picture) string {
	return fmt.Sprintf("/Subtype/Image/Width %d/Height %d/Interpolate %t", i.width, i.height, i.smooth)
}

// drawImage paints a picture with the colors of a color space.
//
// Parameters:
//   - i: the picture.
//   - s: the color space.
//   - mask: more entries for the dictionary in the PDF file.
func (p *painter) drawImage(i *picture, s space, mask string) error {
	if _, ok := s.(patternSpace); ok {
		return postscript.ErrTypeCheck
	}
	inks := s.inks()
	data, err := p.read(i, inks)
	if err != nil || p.fixed {
		return err
	}
	if i.decode == nil {
		i.decode = s.decode(i.bits)
	}
	if len(i.decode) < 2*inks {
		return postscript.ErrRangeCheck
	}
	if len(i.key) == inks { // One color, not a range of colors.
		key := make([]float64, 0, 2*inks)
		for _, v := range i.key {
			key = append(key, v, v)
		}
		i.key = key
	}
	if len(i.key) == 2*inks {
		mask = p.keyMask(i, inks, data)
	}
	small := i.width < i.least[0] || i.height < i.least[1]
	columns, rows := 1, 1
	if i.smooth && mask == "" {
		columns, rows = p.surplus(i)
	}
	if _, ok := s.(device); !ok || i.bits == 12 || small || columns*rows > 1 {
		if data, inks, err = p.convert(i, s, data); err != nil {
			return err
		}
		if small && i.width > 0 && i.height > 0 {
			if data, err = p.enlarge(i, data, inks); err != nil {
				return err
			}
		}
		if columns*rows > 1 {
			data = i.reduce(data, inks, columns, rows)
		}
		return p.draw(i, fmt.Sprintf("/ColorSpace%s/BitsPerComponent 8%s", deviceNames[inks], mask), data)
	}
	return p.draw(i, fmt.Sprintf("/ColorSpace%s/BitsPerComponent %d/Decode[%s]%s", deviceNames[inks], i.bits,
		numbers(i.decode[:2*inks]...), mask), data)
}

// enlarge repeats the pixels of a picture until it has the smallest permitted size.
//
// Parameters:
//   - i: the picture. It receives the new size.
//   - data: the samples with 8 bits.
//   - inks: the number of components.
func (p *painter) enlarge(i *picture, data []byte, inks int) ([]byte, error) {
	width, height := max(i.width, i.least[0]), max(i.height, i.least[1])
	if err := p.in.Use(width * height * inks); err != nil {
		return nil, err
	}
	out := make([]byte, 0, width*height*inks)
	for y := range height {
		row := data[y*i.height/height*i.width*inks:]
		for x := range width {
			out = append(out, row[x*i.width/width*inks:][:inks]...)
		}
	}
	i.resize(width, height, float64(width)/float64(i.width), float64(height)/float64(i.height))
	return out, nil
}

// resize changes the size and the coordinates of a picture to those of its new pixels.
//
// Parameters:
//   - width, height: the new size.
//   - x, y: the number of new pixels for each old pixel.
func (i *picture) resize(width, height int, x, y float64) {
	i.matrix = i.matrix.then(matrix{x, 0, 0, y})
	i.width, i.height = width, height
}

// surplus returns the number of columns and rows of a picture that are in one pixel of the page.
//
// Parameters:
//   - i: the picture.
func (p *painter) surplus(i *picture) (columns, rows int) {
	m, ok := p.place(i, i.height)
	if !ok {
		return 1, 1
	}
	count := func(size int, x, y float64) int {
		return int(max(1, min(float64(size), float64(size)*p.pixel/math.Hypot(x, y))))
	}
	return count(i.width, m[0], m[1]), count(i.height, m[2], m[3])
}

// reduce replaces blocks of pixels with their average color.
//
// Parameters:
//   - data: the samples with 8 bits.
//   - inks: the number of components.
//   - columns, rows: the size of a block. The last blocks of the picture can be smaller.
func (i *picture) reduce(data []byte, inks, columns, rows int) []byte {
	width, height := (i.width+columns-1)/columns, (i.height+rows-1)/rows
	out, sums := make([]byte, 0, width*height*inks), make([]int, width*inks)
	for y := range i.height {
		row := data[y*i.width*inks:][:i.width*inks]
		for x := range i.width {
			sum := sums[x/columns*inks:][:inks]
			for c, v := range row[x*inks:][:inks] {
				sum[c] += int(v)
			}
		}
		if y%rows < rows-1 && y < i.height-1 {
			continue
		}
		for k, sum := range sums {
			count := min(columns, i.width-k/inks*columns) * (y%rows + 1)
			out = append(out, byte((sum+count/2)/count))
		}
		clear(sums)
	}
	i.resize(width, height, 1/float64(columns), 1/float64(rows))
	return out
}

// keyMask adds a mask that hides the pixels with some colors. It returns the entry for the dictionary of the picture.
//
// Parameters:
//   - i: the picture.
//   - inks: the number of components.
//   - data: the samples.
func (p *painter) keyMask(i *picture, inks int, data []byte) string {
	w := bitWriter{}
	row := (i.width*i.bits*inks + 7) / 8
	for y := range i.height {
		r := bitReader{data: data[y*row:]}
		for range i.width {
			hidden := 1
			for j := range inks {
				if v := float64(r.next(i.bits)); v < i.key[2*j] || v > i.key[2*j+1] {
					hidden = 0
				}
			}
			w.write(hidden, 1)
		}
		w.align()
	}
	return fmt.Sprintf("/Mask %d 0 R", p.stream(p.pictureText(i)+"/ImageMask true/BitsPerComponent 1", w.data))
}

// convert changes the samples of a picture to samples with 8 bits in a color space that a PDF file has also. It returns the number of
// components of that color space.
//
// Parameters:
//   - i: the picture.
//   - s: its color space.
//   - data: the samples.
func (p *painter) convert(i *picture, s space, data []byte) (out []byte, components int, err error) {
	inks := s.inks()
	type key [maxInks]uint16
	known := map[key]string{} // Many pixels have the same color, and the procedures are slow.
	top := float64(int(1)<<i.bits - 1)
	row := (i.width*i.bits*inks + 7) / 8
	values := make([]float64, inks)
	for y := range i.height {
		r := bitReader{data: data[y*row:]}
		for range i.width {
			var k key
			for j := range inks {
				k[j] = uint16(r.next(i.bits))
			}
			text, found := known[k]
			if !found {
				for j := range values {
					values[j] = i.decode[2*j] + float64(k[j])/top*(i.decode[2*j+1]-i.decode[2*j])
				}
				c, err := s.color(p, values)
				if err != nil {
					return nil, 0, err
				}
				text = string(appendBytes(nil, c))
				if len(known) < 1<<18 {
					known[k] = text
				}
			}
			components = len(text)
			out = append(out, text...)
		}
	}
	if components == 0 {
		components = 1 // The picture has no pixels.
	}
	return out, components, p.in.Use(len(out))
}

// popPicture takes the operands of the older form of a picture operator from the stack.
//
// Parameters:
//   - bits: the number of bits of a sample, or 0 if it is an operand.
//   - sources: the number of data sources.
func (p *painter) popPicture(bits, sources int) (*picture, error) {
	i := &picture{bits: bits, sources: make([]postscript.Object, sources)}
	var err error
	for j := range i.sources {
		if i.sources[sources-1-j], err = p.in.PopObject(); err != nil {
			return nil, err
		}
	}
	if i.matrix, err = p.popMatrix(); err != nil {
		return nil, err
	}
	width, height, size := 0.0, 0.0, 0.0
	operands := []*float64{&width, &height, &size}
	if bits != 0 {
		operands = operands[:2]
	}
	if err := p.in.PopNumbers(operands...); err != nil {
		return nil, err
	}
	if bits == 0 {
		i.bits = int(size)
	}
	i.width, i.height = int(min(width, math.MaxInt32)), int(min(height, math.MaxInt32))
	return i, i.check()
}

// image is the operator "image".
func image(p *painter) error {
	o, err := p.in.PopObject()
	if err != nil {
		return err
	}
	d, ok := o.Value.(*postscript.Dict)
	if !ok {
		if err := p.in.PushObject(o); err != nil {
			return err
		}
		i, err := p.popPicture(0, 1)
		if err != nil {
			return err
		}
		return p.drawImage(i, device(1), "")
	}
	switch d.Integer("ImageType", 1) {
	case 1, 4:
		i, err := readPicture(d)
		if err != nil {
			return err
		}
		return p.drawImage(i, p.paint.space, "")
	case 3:
		return p.maskedImage(d)
	}
	return postscript.ErrRangeCheck
}

// maskedImage paints a picture with a mask, which has the type 3.
//
// Parameters:
//   - d: the dictionary.
func (p *painter) maskedImage(d *postscript.Dict) error {
	part := func(name postscript.Name) (*picture, error) {
		o, _ := d.Get(name)
		d, ok := o.Value.(*postscript.Dict)
		if !ok {
			return nil, postscript.ErrTypeCheck
		}
		if _, found := d.Get("DataSource"); !found {
			d = copyDict(d)
			d.Put("DataSource", postscript.Literal(postscript.String{}))
		}
		return readPicture(d)
	}
	i, err := part("DataDict")
	if err != nil {
		return err
	}
	mask, err := part("MaskDict")
	if err != nil {
		return err
	}
	inks := p.paint.space.inks()
	kind := d.Integer("InterleaveType", 3)
	var data []byte
	switch kind {
	case 3:
		if data, err = p.read(mask, 1); err != nil {
			return err
		}
	case 1, 2: // The mask is a part of the same data: a component of each pixel, or some rows before each row of the picture.
		if data, err = p.separate(i, mask, inks, kind); err != nil {
			return err
		}
	default:
		return postscript.ErrRangeCheck
	}
	decode := "0 1"
	if len(mask.decode) > 0 && mask.decode[0] != 0 {
		decode = "1 0"
	}
	i.least = [2]int{mask.width, mask.height}
	number := p.stream(p.pictureText(mask)+"/ImageMask true/BitsPerComponent 1/Decode["+decode+"]", data)
	return p.drawImage(i, p.paint.space, fmt.Sprintf("/Mask %d 0 R", number))
}

// separate divides the data of a picture that also contains its mask. It returns the mask, and changes the source of the picture.
//
// Parameters:
//   - i, mask: the picture and its mask.
//   - inks: the number of components of the picture.
//   - kind: the value 1 if the mask is the first component of each pixel, or 2 if its rows are before those of the picture.
func (p *painter) separate(i, mask *picture, inks, kind int) ([]byte, error) {
	if i.width == 0 || i.height == 0 || mask.height == 0 {
		return nil, postscript.ErrRangeCheck
	}
	var pixels, shape bitWriter
	if kind == 1 {
		data, err := p.read(i, inks+1)
		if err != nil {
			return nil, err
		}
		mask.width, mask.height = i.width, i.height
		row := (i.width*i.bits*(inks+1) + 7) / 8
		for y := range i.height {
			r := bitReader{data: data[y*row:]}
			for range i.width {
				shape.write(min(r.next(i.bits), 1), 1)
				for range inks {
					pixels.write(r.next(i.bits), i.bits)
				}
			}
			shape.align()
			pixels.align()
		}
	} else {
		if mask.height%i.height != 0 {
			return nil, postscript.ErrRangeCheck
		}
		row, maskRow := (i.width*i.bits*inks+7)/8, (mask.width+7)/8
		blocks := *i
		blocks.width, blocks.bits = maskRow*(mask.height/i.height)+row, 8
		data, err := p.read(&blocks, 1)
		if err != nil {
			return nil, err
		}
		i.height, mask.height = blocks.height, mask.height/i.height*blocks.height
		for y := range blocks.height {
			line := data[y*blocks.width:][:blocks.width]
			shape.data = append(shape.data, line[:blocks.width-row]...)
			pixels.data = append(pixels.data, line[blocks.width-row:]...)
		}
	}
	i.sources = []postscript.Object{postscript.Literal(postscript.String(pixels.data))}
	return shape.data, nil
}

// imageMask is the operator "imagemask". It paints the current color through a mask.
func imageMask(p *painter) error {
	o, err := p.in.PopObject()
	if err != nil {
		return err
	}
	var i *picture
	if d, ok := o.Value.(*postscript.Dict); ok {
		i, err = readPicture(d)
	} else {
		if err := p.in.PushObject(o); err != nil {
			return err
		}
		if i, err = p.popMask(); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	i.bits = 1
	data, err := p.read(i, 1)
	if err != nil || !p.visible() {
		return err
	}
	if p.fixed && i.width*i.height <= maxLetter {
		return p.fillMask(i, data)
	}
	p.set(&p.top().fill, p.paint.command(p.document, false))
	decode := "0 1"
	if len(i.decode) > 0 && i.decode[0] != 0 {
		decode = "1 0"
	}
	return p.draw(i, "/ImageMask true/BitsPerComponent 1/Decode["+decode+"]", data)
}

// fillMask paints the mask of a letter as an area with exact edges, because the edges of all other letters are also smooth. A usual mask
// gets only one sample for each pixel, as in Ghostscript.
//
// Parameters:
//   - i: the mask.
//   - data: its samples.
func (p *painter) fillMask(i *picture, data []byte) error {
	inverse, ok := i.matrix.invert()
	if !ok {
		return postscript.ErrUndefinedResult
	}
	painted := 0
	if len(i.decode) > 0 && i.decode[0] != 0 {
		painted = 1
	}
	m, area := inverse.then(p.matrix), &path{}
	type run struct{ start, end, top int } // Adjacent samples, which can continue in the next rows.
	var open, row []run
	for y := range i.height + 1 {
		row = row[:0]
		if y < i.height {
			r := bitReader{data: data[y*((i.width+7)/8):]}
			for x := range i.width {
				if r.next(1) != painted {
					continue
				}
				if last := len(row) - 1; last >= 0 && row[last].end == x {
					row[last].end++
				} else {
					row = append(row, run{x, x + 1, y})
				}
			}
		}
		k := 0
		for _, o := range open { // The two lists have the same order.
			for k < len(row) && row[k].start < o.start {
				k++
			}
			if k < len(row) && row[k].start == o.start && row[k].end == o.end {
				row[k].top = o.top
				continue
			}
			area.rectangle(m, float64(o.start), float64(o.top), float64(o.end-o.start), float64(y-o.top))
		}
		open, row = row, open
	}
	return p.fill(area, false)
}

// popMask takes the operands of the older form of the operator "imagemask" from the stack.
func (p *painter) popMask() (*picture, error) {
	source, err := p.in.PopObject()
	if err != nil {
		return nil, err
	}
	m, err := p.popMatrix()
	if err != nil {
		return nil, err
	}
	positive, err := postscript.Pop[bool](p.in)
	if err != nil {
		return nil, err
	}
	width, height := 0.0, 0.0
	if err := p.in.PopNumbers(&width, &height); err != nil {
		return nil, err
	}
	i := &picture{width: int(min(width, math.MaxInt32)), height: int(min(height, math.MaxInt32)), bits: 1, matrix: m,
		sources: []postscript.Object{source}}
	if positive {
		i.decode = []float64{1, 0}
	}
	return i, i.check()
}

// colorImage is the operator "colorimage".
func colorImage(p *painter) error {
	inks, err := postscript.Pop[int](p.in)
	if err != nil {
		return err
	}
	several, err := postscript.Pop[bool](p.in)
	if err != nil {
		return err
	}
	if deviceNames[inks] == "" {
		return postscript.ErrRangeCheck
	}
	sources := 1
	if several {
		sources = inks
	}
	i, err := p.popPicture(0, sources)
	if err != nil {
		return err
	}
	return p.drawImage(i, device(inks), "")
}

// late is a filter that decodes all its data at the first read. A program can make the filter before the data starts.
type late struct {
	decode func() ([]byte, error)
	data   *bytes.Reader
}

// Read implements [io.Reader].
func (l *late) Read(b []byte) (int, error) {
	if l.data == nil {
		data, err := l.decode()
		if err != nil {
			return 0, err
		}
		l.data = bytes.NewReader(data)
	}
	return l.data.Read(b)
}

// lateFilter makes a filter for the operator "filter".
//
// Parameters:
//   - decode: returns the decoded data of a file. The parameters are the dictionary of the filter, which can be nil.
func lateFilter(decode func(source *postscript.File, parameters *postscript.Dict) ([]byte, error)) func(*postscript.File,
	*postscript.Dict) (io.Reader, error) {
	return func(source *postscript.File, parameters *postscript.Dict) (io.Reader, error) {
		return &late{decode: func() ([]byte, error) { return decode(source, parameters) }}, nil
	}
}

// decodeJPEG is the filter "DCTDecode". It returns the samples of a JPEG picture.
//
// Parameters:
//   - source: the file. The filter reads it to the end of the picture.
//   - parameters: the dictionary of the filter. It can be nil.
func decodeJPEG(source *postscript.File, parameters *postscript.Dict) ([]byte, error) {
	data, err := readJPEG(source)
	if err != nil {
		return nil, postscript.ErrIO
	}
	d := jpeg.NewDecoder(data)
	header, err := d.ReadHeader()
	if err != nil {
		return nil, postscript.ErrIO
	}
	o := jpeg.DecodeOptions{MaxScans: 1000}
	if transform := parameters.Integer("ColorTransform", -1); transform >= 0 && !header.HasAdobe { // The picture has priority.
		switch {
		case len(header.Components) == 3 && transform == 0:
			o.SourceColorSpace = jpeg.ColorRGB
		case len(header.Components) == 3:
			o.SourceColorSpace = jpeg.ColorYCbCr
		case len(header.Components) == 4 && transform == 0:
			o.SourceColorSpace = jpeg.ColorCMYK
		case len(header.Components) == 4:
			o.SourceColorSpace = jpeg.ColorYCCK
		}
	}
	f, err := d.Start(o)
	if err != nil {
		return nil, postscript.ErrIO
	}
	row := f.Width * f.Components
	if row <= 0 || f.Height > (1<<30)/row {
		return nil, postscript.ErrLimitCheck
	}
	out := make([]byte, row*f.Height)
	for y := 0; y < f.Height; {
		n, err := d.ReadRows(out[y*row:], row, f.Height-y)
		if err != nil || n == 0 {
			break // The rest of the picture stays black.
		}
		y += n
	}
	return out, nil
}

// recorder keeps the bytes that a program reads from a file.
type recorder struct {
	file *postscript.File
	data []byte
	err  error // The first error. All later bytes are 0.
}

// next reads a byte.
func (r *recorder) next() byte {
	if r.err != nil {
		return 0
	}
	c, err := r.file.ReadByte()
	if err != nil {
		r.err = err
		return 0
	}
	r.data = append(r.data, c)
	return c
}

// marker reads the bytes before the next marker of a JPEG picture, and the marker.
func (r *recorder) marker() byte {
	c := r.next()
	for c != 0xff && r.err == nil {
		c = r.next()
	}
	for c == 0xff {
		c = r.next()
	}
	return c
}

// readJPEG reads the bytes of a JPEG picture, and leaves the bytes after it in the file. The picture can be incomplete.
func readJPEG(f *postscript.File) ([]byte, error) {
	const start, end = 0xd8, 0xd9
	r := recorder{file: f}
	if r.next() != 0xff || r.next() != start {
		return nil, postscript.ErrIO
	}
	for r.err == nil {
		c := r.marker()
		if c == end {
			break
		}
		if c <= 1 || c >= 0xd0 && c < start { // These have no contents.
			continue
		}
		size := int(r.next())<<8 | int(r.next())
		for range size - 2 {
			r.next()
		}
	}
	if r.err != nil && r.err != io.EOF {
		return nil, r.err
	}
	return r.data, nil
}

// decodeFax is the filter "CCITTFaxDecode".
//
// Parameters:
//   - source: the file.
//   - parameters: the dictionary of the filter. It can be nil.
func decodeFax(source *postscript.File, parameters *postscript.Dict) ([]byte, error) {
	data, err := io.ReadAll(source)
	if err != nil {
		return nil, err
	}
	options := reader.Dict{}
	if parameters != nil {
		for key, value := range parameters.All() {
			name, ok := key.Value.(postscript.Name)
			if !ok {
				continue
			}
			switch v := value.Value.(type) {
			case int:
				options[reader.Name(name)] = reader.Integer(v)
			case bool:
				options[reader.Name(name)] = reader.Bool(v)
			}
		}
	}
	filter := reader.Dict{"Filter": reader.Name("CCITTFaxDecode"), "DecodeParms": options}
	return reader.DecodeRecoveringLimit(filter, data, nil, 1<<30).Data, nil
}
