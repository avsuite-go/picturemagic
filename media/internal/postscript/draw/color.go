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
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/postscript"
)

// maxInks is the largest number of components of a color.
const maxInks = 32

// color is a color for the PDF file: gray with one component, RGB with three components, or CMYK with four components.
type color []float64

// deviceNames has the names of the color spaces of a PDF file for the number of their components.
var deviceNames = map[int]string{1: "/DeviceGray", 3: "/DeviceRGB", 4: "/DeviceCMYK"}

// operator returns the command that selects the color.
//
// Parameters:
//   - stroke: the color is for lines.
func (c color) operator(stroke bool) string {
	name := map[int]string{1: " g", 3: " rg", 4: " k"}[len(c)]
	if stroke {
		name = map[int]string{1: " G", 3: " RG", 4: " K"}[len(c)]
	}
	return pdffile.Numbers(c...) + name
}

// rgb returns the color with three components, as the language defines the conversion.
func (c color) rgb() color {
	switch len(c) {
	case 1:
		return color{c[0], c[0], c[0]}
	case 4:
		return color{1 - min(1, c[0]+c[3]), 1 - min(1, c[1]+c[3]), 1 - min(1, c[2]+c[3])}
	}
	return c
}

// gray returns the color with one component.
func (c color) gray() color {
	if len(c) == 1 {
		return c
	}
	v := c.rgb()
	return color{0.3*v[0] + 0.59*v[1] + 0.11*v[2]}
}

// cmyk returns the color with four components.
func (c color) cmyk() color {
	switch len(c) {
	case 1:
		return color{0, 0, 0, 1 - c[0]}
	case 4:
		return c
	}
	k := 1 - max(c[0], c[1], c[2])
	return color{1 - c[0] - k, 1 - c[1] - k, 1 - c[2] - k, k}
}

// space is a color space.
type space interface {
	inks() int // The number of components.
	// first returns the color after the operator "setcolorspace".
	first() []float64
	// decode returns the usual values of the smallest and the largest sample of a picture for each component.
	decode(bits int) []float64
	// color changes the components to a color for the PDF file.
	color(p *painter, inks []float64) (color, error)
}

// device is a color space that a PDF file has also. The value is the number of components.
type device int

func (d device) inks() int                                       { return int(d) }
func (d device) decode(int) []float64                            { return unitRanges(int(d)) }
func (d device) color(_ *painter, inks []float64) (color, error) { return clampAll(inks), nil }
func (d device) first() []float64 {
	c := make([]float64, d)
	if d == 4 {
		c[3] = 1
	}
	return c
}

// unitRanges returns the range from 0 to 1 for some components.
func unitRanges(n int) []float64 { return bytesToFloats(bytes.Repeat([]byte{0, 1}, n)) }

// bytesToFloats changes the type of some numbers.
func bytesToFloats(b []byte) []float64 {
	list := make([]float64, len(b))
	for i, v := range b {
		list[i] = float64(v)
	}
	return list
}

// clampAll limits components to the range from 0 to 1.
func clampAll(inks []float64) color {
	c := make(color, len(inks))
	for i, v := range inks {
		c[i] = min(max(v, 0), 1)
	}
	return c
}

// indexed is a color space with a table.
type indexed struct {
	base  space
	last  int
	table []byte            // The components of all colors, or nil.
	find  postscript.Object // The procedure that gives the components, if there is no table.
}

func (s *indexed) inks() int                 { return 1 }
func (s *indexed) first() []float64          { return []float64{0} }
func (s *indexed) decode(bits int) []float64 { return []float64{0, float64(int(1)<<bits - 1)} }
func (s *indexed) color(p *painter, inks []float64) (color, error) {
	i, n := min(max(int(inks[0]), 0), s.last), s.base.inks()
	if s.table == nil {
		c, err := p.evaluate(s.find, n, float64(i))
		if err != nil {
			return nil, err
		}
		return s.base.color(p, c)
	}
	if len(s.table) < (i+1)*n {
		return nil, postscript.ErrRangeCheck
	}
	ranges := s.base.decode(8)
	c := make([]float64, n)
	for j := range c {
		c[j] = ranges[2*j] + float64(s.table[i*n+j])/math.MaxUint8*(ranges[2*j+1]-ranges[2*j])
	}
	return s.base.color(p, c)
}

// tint is a color space for special inks. A procedure changes them to a different color space.
type tint struct {
	names   int
	base    space
	convert postscript.Object
	none    bool // All inks have the name "None", and thus are not visible.
}

func (s *tint) inks() int            { return s.names }
func (s *tint) decode(int) []float64 { return unitRanges(s.names) }
func (s *tint) first() []float64 {
	c := make([]float64, s.names)
	for i := range c {
		c[i] = 1
	}
	return c
}
func (s *tint) color(p *painter, inks []float64) (color, error) {
	c, err := p.evaluate(s.convert, s.base.inks(), clampAll(inks)...)
	if err != nil {
		return nil, err
	}
	return s.base.color(p, c)
}

// patternSpace is the color space for patterns.
type patternSpace struct {
	space // The color space for the patterns that have no color, or nil.
}

func (s patternSpace) inks() int {
	if s.space == nil {
		return 0
	}
	return s.space.inks()
}
func (s patternSpace) first() []float64     { return make([]float64, s.inks()) }
func (s patternSpace) decode(int) []float64 { return nil }
func (s patternSpace) color(p *painter, inks []float64) (color, error) {
	if s.space == nil {
		return nil, postscript.ErrTypeCheck
	}
	return s.space.color(p, inks)
}

// evaluate calls a procedure that changes numbers to different numbers.
//
// Parameters:
//   - procedure: the procedure.
//   - n: the number of results.
//   - values: the operands.
func (p *painter) evaluate(procedure postscript.Object, n int, values ...float64) ([]float64, error) {
	for _, v := range values {
		if err := p.in.Push(float32(v)); err != nil {
			return nil, err
		}
	}
	if err := p.in.Call(procedure); err != nil {
		return nil, err
	}
	return p.popList(n)
}

// popList takes some numbers from the stack.
//
// Parameters:
//   - n: the number of them.
func (p *painter) popList(n int) ([]float64, error) {
	list := make([]float64, n)
	targets := make([]*float64, n)
	for i := range list {
		targets[i] = &list[i]
	}
	return list, p.in.PopNumbers(targets...)
}

// parseSpace reads a color space.
//
// Parameters:
//   - o: its name, or an array with the name and the parameters.
//   - depth: the number of color spaces that contain this one.
func (p *painter) parseSpace(o postscript.Object, depth int) (space, error) {
	if depth > 4 {
		return nil, postscript.ErrLimitCheck
	}
	list, ok := o.Value.(postscript.Array)
	if !ok {
		list = postscript.Array{o}
	}
	if len(list) == 0 {
		return nil, postscript.ErrRangeCheck
	}
	name, ok := list[0].Value.(postscript.Name)
	if !ok {
		return nil, postscript.ErrTypeCheck
	}
	need := func(n int) bool { return len(list) >= n }
	switch name {
	case "DeviceGray":
		return device(1), nil
	case "DeviceRGB":
		return device(3), nil
	case "DeviceCMYK":
		return device(4), nil
	case "Pattern":
		if !need(2) {
			return patternSpace{}, nil
		}
		base, err := p.parseSpace(list[1], depth+1)
		return patternSpace{base}, err
	case "Indexed":
		if !need(4) {
			break
		}
		base, err := p.parseSpace(list[1], depth+1)
		if err != nil {
			return nil, err
		}
		last, ok := list[2].Value.(int)
		if !ok || last < 0 || last > 4095 {
			return nil, postscript.ErrRangeCheck
		}
		s := &indexed{base: base, last: last, find: list[3]}
		if text, ok := list[3].Value.(postscript.String); ok {
			s.table = text
		}
		return s, nil
	case "Separation", "DeviceN":
		if !need(4) {
			break
		}
		base, err := p.parseSpace(list[2], depth+1)
		if err != nil {
			return nil, err
		}
		names, ok := list[1].Value.(postscript.Array)
		if !ok {
			names = list[1:2]
		}
		if len(names) == 0 || len(names) > maxInks {
			return nil, postscript.ErrRangeCheck
		}
		s := &tint{names: len(names), base: base, convert: list[3], none: true}
		for _, n := range names {
			s.none = s.none && n.Value == postscript.Name("None")
		}
		return s, nil
	case "CIEBasedA", "CIEBasedABC", "CIEBasedDEF", "CIEBasedDEFG":
		if d, ok := list[len(list)-1].Value.(*postscript.Dict); ok && need(2) {
			return newMeasured(d, map[postscript.Name]int{"CIEBasedA": 1, "CIEBasedABC": 3, "CIEBasedDEF": 3, "CIEBasedDEFG": 4}[name],
				strings.HasPrefix(string(name), "CIEBasedDEF"))
		}
	case "ICCBased":
		if d, ok := list[len(list)-1].Value.(*postscript.Dict); ok && need(2) {
			if n := d.Integer("N", 0); deviceNames[n] != "" {
				return device(n), nil
			}
			return nil, postscript.ErrRangeCheck
		}
	default:
		if known, found := p.in.Category("ColorSpace").Get(name); found && !need(2) {
			return p.parseSpace(known, depth+1)
		}
		return nil, postscript.ErrUndefined
	}
	return nil, postscript.ErrRangeCheck
}

// measured is a color space that a program defines with the values X, Y and Z of the CIE.
type measured struct {
	n           int
	ranges      []float64 // The range of each component.
	decodeABC   []postscript.Object
	matrixABC   [9]float64
	decodeLMN   []postscript.Object
	matrixLMN   [9]float64
	white       [3]float64
	table       *table
	decodeTable []postscript.Object
}

// table is a table with colors. It has a dimension for each component.
type table struct {
	size   []int
	data   [][]byte  // The strings for all values but the last two.
	input  []float64 // The ranges of the components after their procedures.
	output []float64 // The ranges of the results.
}

// newMeasured reads the dictionary of a color space.
//
// Parameters:
//   - d: the dictionary.
//   - n: the number of components.
//   - withTable: the color space uses a table to make its first components.
func newMeasured(d *postscript.Dict, n int, withTable bool) (*measured, error) {
	s := &measured{n: n, matrixLMN: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}, white: [3]float64{0.9505, 1, 1.089}}
	s.matrixABC = s.matrixLMN
	s.decodeLMN = procedures(d, "DecodeLMN")
	copyList(s.matrixLMN[:], d, "MatrixLMN")
	copyList(s.white[:], d, "WhitePoint")
	if s.white[0] <= 0 || s.white[1] <= 0 || s.white[2] <= 0 {
		return nil, postscript.ErrRangeCheck
	}
	s.ranges = unitRanges(n)
	if n == 1 {
		s.matrixABC = [9]float64{1, 1, 1}
		if o, found := d.Get("DecodeA"); found {
			s.decodeABC = []postscript.Object{o}
		}
		copyList(s.matrixABC[:3], d, "MatrixA")
		copyList(s.ranges, d, "RangeA")
		return s, nil
	}
	s.decodeABC = procedures(d, "DecodeABC")
	copyList(s.matrixABC[:], d, "MatrixABC")
	if !withTable {
		copyList(s.ranges, d, "RangeABC")
		return s, nil
	}
	suffix := postscript.Name("DEFG"[:n])
	copyList(s.ranges, d, "Range"+suffix)
	s.decodeTable = procedures(d, "Decode"+suffix)
	s.table = &table{input: unitRanges(n), output: unitRanges(3)}
	copyList(s.table.input, d, "Range"+postscript.Name("HIJK"[:n]))
	copyList(s.table.output, d, "RangeABC")
	return s, s.table.read(d, n)
}

// read reads the entry "Table" of a dictionary.
//
// Parameters:
//   - d: the dictionary.
//   - n: the number of dimensions.
func (t *table) read(d *postscript.Dict, n int) error {
	o, _ := d.Get("Table")
	list, ok := o.Value.(postscript.Array)
	if !ok || len(list) != n+1 {
		return postscript.ErrTypeCheck
	}
	count, last := 1, 3
	for i, o := range list[:n] {
		size, ok := o.Value.(int)
		if !ok || size < 2 || size > 256 {
			return postscript.ErrRangeCheck
		}
		t.size = append(t.size, size)
		if i < n-2 {
			count *= size
		} else {
			last *= size
		}
	}
	rows := postscript.Array{list[n]}
	for range n - 2 {
		var next postscript.Array
		for _, o := range rows {
			part, _ := o.Value.(postscript.Array)
			next = append(next, part...)
		}
		rows = next
	}
	if len(rows) != count {
		return postscript.ErrRangeCheck
	}
	for _, o := range rows {
		s, ok := o.Value.(postscript.String)
		if !ok || len(s) < last {
			return postscript.ErrRangeCheck
		}
		t.data = append(t.data, s)
	}
	return nil
}

// at returns the color for some components. It interpolates between the colors of the table.
func (t *table) at(inks []float64) []float64 {
	n := len(t.size)
	index, part := make([]int, n), make([]float64, n)
	for i, v := range inks {
		low, high := t.input[2*i], t.input[2*i+1]
		position := min(max((v-low)/(high-low), 0), 1) * float64(t.size[i]-1)
		index[i] = min(int(position), t.size[i]-2)
		part[i] = position - float64(index[i])
	}
	out := make([]float64, 3)
	for corner := range 1 << n {
		weight, row, column := 1.0, 0, 0
		for i := range n {
			j := index[i]
			if corner>>i&1 != 0 {
				weight *= part[i]
				j++
			} else {
				weight *= 1 - part[i]
			}
			if i < n-2 {
				row = row*t.size[i] + j
			} else {
				column = column*t.size[i] + j
			}
		}
		if weight == 0 {
			continue
		}
		for c := range out {
			out[c] += weight * float64(t.data[row][column*3+c])
		}
	}
	for c := range out {
		out[c] = t.output[2*c] + out[c]/math.MaxUint8*(t.output[2*c+1]-t.output[2*c])
	}
	return out
}

// procedures returns the procedures of an array in a dictionary, or nil.
func procedures(d *postscript.Dict, name postscript.Name) []postscript.Object {
	o, _ := d.Get(name)
	list, _ := o.Value.(postscript.Array)
	return list
}

// copyList copies the numbers of an array in a dictionary, if they are correct.
//
// Parameters:
//   - to: receives the numbers.
//   - d: the dictionary.
//   - name: the key of the array.
func copyList(to []float64, d *postscript.Dict, name postscript.Name) {
	o, _ := d.Get(name)
	if list, err := floats(o); err == nil && len(list) == len(to) {
		copy(to, list)
	}
}

// floats returns the numbers of an array.
func floats(o postscript.Object) ([]float64, error) {
	list, ok := o.Value.(postscript.Array)
	if !ok {
		return nil, postscript.ErrTypeCheck
	}
	out := make([]float64, len(list))
	for i, v := range list {
		if out[i], ok = v.Number(); !ok {
			return nil, postscript.ErrTypeCheck
		}
	}
	return out, nil
}

func (s *measured) inks() int            { return s.n }
func (s *measured) decode(int) []float64 { return s.ranges }
func (s *measured) first() []float64 {
	c := make([]float64, s.n)
	for i := range c {
		c[i] = min(max(0, s.ranges[2*i]), s.ranges[2*i+1])
	}
	return c
}

func (s *measured) color(p *painter, inks []float64) (color, error) {
	apply := func(list []postscript.Object, values []float64) error {
		for i := range min(len(list), len(values)) {
			v, err := p.evaluate(list[i], 1, values[i])
			if err != nil {
				return err
			}
			values[i] = v[0]
		}
		return nil
	}
	v := make([]float64, max(len(inks), 3))
	copy(v, inks)
	if s.table != nil {
		if err := apply(s.decodeTable, v); err != nil {
			return nil, err
		}
		v = s.table.at(v[:s.n])
	}
	if err := apply(s.decodeABC, v); err != nil {
		return nil, err
	}
	v = multiply(&s.matrixABC, v)
	if err := apply(s.decodeLMN, v); err != nil {
		return nil, err
	}
	v = multiply(&s.matrixLMN, v)
	if s.n == 1 { // The white point does not change the color of a gray value.
		return clampAll([]float64{companded(v[1] / s.white[1])}), nil
	}
	const x, z = 0.9505, 1.089 // The white point of the color space sRGB.
	v = multiply(&[9]float64{3.2406, -0.9689, 0.0557, -1.5372, 1.8758, -0.2040, -0.4986, 0.0415, 1.0570},
		[]float64{v[0] / s.white[0] * x, v[1] / s.white[1], v[2] / s.white[2] * z})
	for i := range v {
		v[i] = companded(v[i])
	}
	return clampAll(v), nil
}

// multiply multiplies a matrix with three values. The matrix has its numbers column after column.
func multiply(m *[9]float64, v []float64) []float64 {
	out := make([]float64, 3)
	for i := range out {
		out[i] = m[i]*v[0] + m[3+i]*v[1] + m[6+i]*v[2]
	}
	return out
}

// companded changes a quantity of light to a value of the color space sRGB.
func companded(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// paint is a current color, or a pattern.
type paint struct {
	space   space
	object  postscript.Object // The operand of "setcolorspace".
	inks    []float64
	color   color
	pattern *pattern
	source  *postscript.Dict // The dictionary of the pattern.
}

// command returns the operators that select the color or the pattern in the PDF file.
//
// Parameters:
//   - d: the PDF file. It receives the color space of the pattern.
//   - stroke: the color is for lines.
func (c *paint) command(d *pdffile.Document, stroke bool) string {
	if c.pattern == nil {
		return c.color.operator(stroke)
	}
	space, select1, select2 := "/Pattern", " cs ", " scn"
	if stroke {
		select1, select2 = " CS ", " SCN"
	}
	inks := ""
	if !c.pattern.colored {
		space = d.Resource("ColorSpace", []byte("[/Pattern"+deviceNames[len(c.color)]+"]"))
		inks = pdffile.Numbers(c.color...) + " "
	}
	return space + select1 + inks + c.pattern.name + select2
}

// setColor selects a color of the current color space.
//
// Parameters:
//   - inks: its components.
func (p *painter) setColor(inks []float64) error {
	if p.fixed {
		return nil
	}
	c, err := p.paint.space.color(p, inks)
	if err != nil {
		return err
	}
	p.paint.inks, p.paint.color, p.paint.pattern, p.paint.source = inks, c, nil, nil
	return nil
}

// setSpace selects a color space.
//
// Parameters:
//   - s: the color space.
//   - o: the object of the program for it.
func (p *painter) setSpace(s space, o postscript.Object) error {
	if p.fixed {
		return nil
	}
	if s, ok := s.(patternSpace); ok {
		p.paint = paint{space: s, object: o, inks: s.first(), color: color{0}}
		return nil
	}
	before := p.paint
	p.paint = paint{space: s, object: o}
	if err := p.setColor(s.first()); err != nil {
		p.paint = before
		return err
	}
	return nil
}

// setDevice selects a color of a color space that a PDF file has also. An example is the operator "setgray".
//
// Parameters:
//   - inks: the components. Their number selects the color space.
func (p *painter) setDevice(inks ...float64) error {
	name := postscript.Name(deviceNames[len(inks)][1:])
	if err := p.setSpace(device(len(inks)), postscript.Literal(postscript.Array{postscript.Literal(name)})); err != nil {
		return err
	}
	return p.setColor(clampAll(inks))
}
