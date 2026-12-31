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

// Changed: ported to Go from MagickCore/fx.c in ImageMagick 7.1.2-39.

package fx

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/random"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// machine calculates a [Program]. Each goroutine must have its own machine.
type machine struct {
	*Program
	x, y      int
	channel   raster.Channel
	stack     []float64
	variables []float64
	a, b, c   float64 // The arguments of the instruction. If there are no arguments, a is the last result.
	d, e      float64
	random    *random.Generator
	samplers  []*transform.Sampler
	solid     []*transform.Sampler // The samplers for the intensity. Only here, a method that gives the background has an effect.
	light     []func(row []float32) float64
	exact     []bool // For a position in the middle of a pixel, the image gives the samples of this pixel without a change.
}

// The errors of a program.
var (
	errZero  = errors.New("divide by zero")
	errStack = errors.New("the expression does not have one result")
)

// newMachine makes a machine. The variables are 0.
func (p *Program) newMachine() (*machine, error) {
	m := &machine{Program: p, variables: make([]float64, p.variables), random: random.New(p.o.Seed),
		light: make([]func([]float32) float64, len(p.o.Images))}
	for range 21 { // The C program does not use the first numbers.
		m.random.Next()
	}
	for i, image := range p.o.Images {
		s, err := transform.NewSampler(image.Image, image.Virtual, image.Interpolation)
		if err != nil {
			return nil, err
		}
		m.solid = append(m.solid, s)
		if image.Interpolation == transform.InterpolateBackground {
			if s, err = transform.NewSampler(image.Image, image.Virtual, transform.InterpolateBilinear); err != nil {
				return nil, err
			}
		}
		m.samplers = append(m.samplers, s)
		bilinear := image.Interpolation == transform.InterpolateUnknown || image.Interpolation == transform.InterpolateBilinear
		m.exact = append(m.exact, bilinear && !p.views[i].Image().Has(raster.Alpha))
		m.light[i] = colors.Meter(p.views[i].Image())
	}
	return m, nil
}

// run calculates the value of one sample. Usually, the range is from 0 to 1.
//
// Parameters:
//   - channel: the channel of the sample, or [All].
//   - x, y: the position of the pixel.
func (m *machine) run(channel raster.Channel, x, y int) (float64, error) {
	number.ClearUpperHalves() // The program can contain functions such as pow.
	m.x, m.y, m.channel, m.stack, m.a = x, y, channel, m.stack[:0], 0
	for at := 0; at < len(m.code); at++ {
		i := &m.code[at]
		if !m.take(i.arguments) {
			return 0, errStack
		}
		switch i.kind {
		case constant:
			m.a = i.value
		case color:
			m.a = i.color[min(int(channel), len(i.color)-1)]
			if channel == All {
				m.a = i.color[raster.Red]
			}
		case unary:
			m.a = i.unary(m.a)
		case binary:
			m.a = i.binary(m.a, m.b)
		case divide:
			if i.unary != nil {
				m.b = i.unary(m.b)
			}
			if math.Abs(m.b) < epsilon {
				return 0, errZero
			}
			m.a = i.binary(m.a, m.b)
		case shift:
			if m.b < -0.5 || toBits(m.b) >= 64 {
				return 0, fmt.Errorf("undefined shift %g", m.b)
			}
			m.a = i.binary(m.a, m.b)
		case perform:
			var err error
			if m.a, err = i.call(m, i); err != nil {
				return 0, err
			}
		case load:
			m.a = m.variables[i.target]
		case store:
			m.variables[i.target] = m.a
		case reduce, update:
			if i.kind == reduce && math.Abs(m.a) < epsilon {
				return 0, errZero
			}
			m.a = i.binary(m.variables[i.target], m.a)
			m.variables[i.target] = m.a
		case increase:
			m.a = m.variables[i.target]
			m.variables[i.target] += i.value
		case jumpZero:
			if math.Abs(m.a) < epsilon {
				at = i.target - 1
			}
		case jump:
			at = i.target - 1
		case empty:
			m.stack = m.stack[:0]
		}
		if !i.silent {
			m.stack = append(m.stack, m.a)
		}
	}
	switch len(m.stack) {
	case 0:
		return m.a, nil
	case 1:
		return m.stack[0], nil
	}
	return 0, errStack
}

// take moves the arguments of an instruction from the stack to the machine. It returns false if there are not sufficient arguments.
func (m *machine) take(count int) bool {
	rest := len(m.stack) - count
	if rest < 0 {
		return false
	}
	values := m.stack[rest:]
	m.stack = m.stack[:rest]
	switch count {
	case 1:
		m.a = values[0]
	case 2:
		m.a, m.b = values[0], values[1]
	case 3:
		m.a, m.b, m.c = values[0], values[1], values[2]
	case 5:
		m.a, m.b, m.c, m.d, m.e = values[0], values[1], values[2], values[3], values[4]
	}
	return true
}

// The next functions are the special functions of an expression. For the parameters, refer to [special].

// selectChannel is the function channel(). It has one argument for each channel.
func (m *machine) selectChannel(*instruction) (float64, error) {
	if m.channel > raster.Alpha {
		return 0, nil
	}
	return [...]float64{raster.Red: m.a, raster.Green: m.b, raster.Blue: m.c, raster.Black: m.d, raster.Alpha: m.e}[m.channel], nil
}

// debug is the function debug(). It writes its argument to the log.
func (m *machine) debug(i *instruction) (float64, error) {
	if m.o.Log != nil {
		fmt.Fprintf(m.o.Log, "%s[%d,%d].[%d]: %s=%s\n", m.o.Images[m.o.Index].Name, m.x, m.y, m.channel, i.text,
			number.Format(m.a, m.o.Precision))
	}
	return m.a, nil
}

// time is the function magicktime().
func (m *machine) time(*instruction) (float64, error) { return float64(time.Now().Unix()), nil }

// luma is the symbol "luma". It is not the same as the intensity of the image, because the settings have no effect.
func (m *machine) luma(*instruction) (float64, error) {
	p := m.views[m.o.Index].At(m.x, m.y)
	r, g, b := m.views[m.o.Index].Image().ColorOffsets()
	return unit * (float64(0.212656*float64(p[r])) + float64(0.715158*float64(p[g])) + float64(0.072186*float64(p[b]))), nil
}

// symbol is a symbol for a channel of the current pixel, such as "r". Without a channel for the symbol, alpha is 1 and black is 0.
func (m *machine) symbol(i *instruction) (float64, error) {
	image := m.views[m.o.Index].Image()
	switch {
	case i.channel == channel(raster.Alpha) && !image.Has(raster.Alpha):
		return 1, nil
	case i.channel == channel(raster.Black) && !image.Has(raster.Black):
		return 0, nil
	}
	return m.pixel(m.o.Index, i), nil
}

// image is the function "u" with the number of an image, such as "u[1]".
func (m *machine) image(i *instruction) (float64, error) {
	index, err := m.index()
	if err != nil {
		return 0, err
	}
	return m.of(index, i), nil
}

// first is the function "u" for the first image.
func (m *machine) first(i *instruction) (float64, error) { return m.of(0, i), nil }

// second is the function "v".
func (m *machine) second(i *instruction) (float64, error) { return m.of(1, i), nil }

// current is the function "s".
func (m *machine) current(i *instruction) (float64, error) { return m.of(m.o.Index, i), nil }

// measure is an attribute of the current image, such as "mean".
func (m *machine) measure(i *instruction) (float64, error) { return m.of(m.o.Index, i), nil }

// point is the function "p" with a position.
func (m *machine) point(i *instruction) (float64, error) { return m.between(m.o.Index, m.a, m.b, i) }

// secondPoint is the function "v.p".
func (m *machine) secondPoint(i *instruction) (float64, error) { return m.between(1, m.a, m.b, i) }

// imagePoint is the function "u.p" with the number of an image.
func (m *machine) imagePoint(i *instruction) (float64, error) {
	index, err := m.index()
	if err != nil {
		return 0, err
	}
	return m.between(index, m.b, m.c, i)
}

// index returns the position of an image from the first argument. A negative number counts from the end of the list.
func (m *machine) index() (int, error) {
	n := len(m.o.Images)
	v := math.Floor(m.a + 0.5)
	if v < 0 {
		v += float64(n)
	}
	if !(v >= 0 && v < float64(n)) {
		return 0, fmt.Errorf("there is no image %g in a list of %d", v, n)
	}
	return int(v), nil
}

// of returns a sample or an attribute of an image.
//
// Parameters:
//   - index: the position of the image in the list.
//   - i: the instruction with the channel and the attribute.
func (m *machine) of(index int, i *instruction) float64 {
	switch {
	case i.attribute == nil:
		return m.pixel(index, i)
	case i.attribute.number != nil:
		return i.attribute.number(m.Program, index)
	}
	wanted := raster.Channel(i.channel)
	switch i.channel {
	case noChannel:
		wanted = All
	case thisChannel:
		wanted = m.channel
	}
	s := m.statistics[index]()
	if wanted == All {
		return i.attribute.measured(&s.Overall)
	}
	for c := range s.Channels {
		if s.Channels[c].Channel == wanted {
			return i.attribute.measured(&s.Channels[c].Values)
		}
	}
	return i.attribute.measured(&missing)
}

// pixel returns a sample of the pixel at the current position.
//
// Parameters:
//   - index: the position of the image in the list.
//   - i: the instruction with the channel.
func (m *machine) pixel(index int, i *instruction) float64 {
	p, image := m.views[index].At(m.x, m.y), m.views[index].Image()
	if i.channel.virtual() {
		if i.channel == intensityChannel {
			return unit * m.light[index](p)
		}
		r, g, b := image.ColorOffsets()
		return hsl(i.channel, float64(p[r]), float64(p[g]), float64(p[b]))
	}
	return unit * float64(p[max(image.Offset(m.sampled(i)), 0)]) // The C program uses the first channel if a channel is missing.
}

// sampled returns the channel of the samples for an instruction.
func (m *machine) sampled(i *instruction) raster.Channel {
	switch {
	case i.channel < noChannel && i.channel != channel(All):
		return raster.Channel(i.channel)
	case m.channel == All:
		return raster.Red
	}
	return m.channel
}

// between returns a sample at a position that can be between the pixels.
//
// Parameters:
//   - index: the position of the image in the list.
//   - x, y: the position.
//   - i: the instruction with the channel. It tells if the position starts at the current pixel.
func (m *machine) between(index int, x, y float64, i *instruction) (float64, error) {
	if !i.absolute {
		x, y = float64(m.x)+x, float64(m.y)+y
	}
	if column, row := int(x), int(y); m.exact[index] && !i.channel.virtual() && float64(column) == x && float64(row) == y {
		image := m.views[index].Image()
		if offset := image.Offset(m.sampled(i)); offset >= 0 {
			return unit * float64(m.views[index].At(column, row)[offset]), nil
		}
	}
	samplers := m.samplers
	if i.channel == intensityChannel {
		samplers = m.solid
	}
	color, ok := samplers[index].At(x, y)
	if !ok {
		return 0, fmt.Errorf("the position %g,%g is too far from the image", x, y)
	}
	switch {
	case i.channel == intensityChannel:
		image := m.views[index].Image()
		p := make([]float32, len(image.Channels()))
		for j, c := range image.Channels() {
			if int(c) < len(color) {
				p[j] = float32(color[c])
			}
		}
		return unit * m.light[index](p), nil
	case i.channel.virtual():
		return hsl(i.channel, color[raster.Red], color[raster.Green], color[raster.Blue]), nil
	}
	return unit * color[m.sampled(i)], nil
}

// hsl returns the hue, the saturation or the lightness of a color.
//
// Parameters:
//   - c: selects the result.
//   - red, green, blue: the samples of the color.
func hsl(c channel, red, green, blue float64) float64 {
	hue, saturation, lightness := colors.HSL(red, green, blue)
	switch c {
	case hueChannel:
		return hue
	case saturationChannel:
		return saturation
	}
	return lightness
}
