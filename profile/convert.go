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

// Changed: ported to Go from ProfileImage in MagickCore/profile.c in ImageMagick 7.1.2-39.

package profile

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/imagelibs/lcms"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// numberSize is the number of bytes of a number for lcms.
const numberSize = 8

// model tells how the samples of a color space become the numbers for lcms: number = scale × (sample + offset). Full intensity of
// a sample is 1.
type model struct {
	space  raster.Colorspace
	layout uint32 // The format of a pixel in lcms.
	scale  [4]float64
	offset [4]float64
}

// models has the color spaces that an image can have.
var models = map[lcms.ColorSpaceSignature]model{
	lcms.SigCmykData: {space: raster.CMYK, layout: lcms.TypeCMYKDbl, scale: [4]float64{100, 100, 100, 100}},
	lcms.SigGrayData: {space: raster.GRAY, layout: lcms.TypeGrayDbl, scale: [4]float64{1}},
	lcms.SigLabData: {space: raster.Lab, layout: lcms.TypeLabDbl, scale: [4]float64{100, 255, 255},
		offset: [4]float64{0, -0.5, -0.5}},
	lcms.SigRgbData: {space: raster.SRGB, layout: lcms.TypeRGBDbl, scale: [4]float64{1, 1, 1}},
	lcms.SigXYZData: {space: raster.XYZ, layout: lcms.TypeXYZDbl, scale: [4]float64{1, 1, 1}},
}

// intents has the methods of lcms. The usual method is the perceptual one.
var intents = map[raster.Intent]uint32{
	raster.Saturation: lcms.IntentSaturation, raster.Perceptual: lcms.IntentPerceptual,
	raster.Absolute: lcms.IntentAbsoluteColorimetric, raster.Relative: lcms.IntentRelativeColorimetric,
}

// find returns the model for the colors of a profile.
func find(signature lcms.ColorSpaceSignature) (model, error) {
	result, found := models[signature]
	if !found {
		return result, fmt.Errorf("%w: %v", ErrUnsupported, signature)
	}
	return result, nil
}

// convert returns an image with the colors of a different profile. It keeps the profiles in the metadata.
//
// Parameters:
//   - m: the image. It does not change.
//   - from: the profile of the image, or a device link.
//   - to: the profile of the result. It is nil for a device link.
//   - o: the settings.
func convert(m *raster.Image, from, to *lcms.Profile, o Options) (*raster.Image, error) {
	source, err := find(from.GetColorSpace())
	if err != nil {
		return nil, err
	}
	signature := from.GetPCS()
	if to != nil {
		signature = to.GetColorSpace()
	}
	target, err := find(signature)
	if err != nil {
		return nil, err
	}
	flags := uint32(lcms.FlagsHighResPrecalc)
	if o.BlackPoint {
		flags |= lcms.FlagsBlackPointCompensation
	}
	transform, err := lcms.CreateTransform(from, source.layout, to, target.layout, intents[m.Intent], flags)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTransform, err)
	}
	result, err := m.NewSpace(target.space)
	if err != nil {
		return nil, err
	}
	reader, writer := newPort(m, source, false), newPort(result, target, true)
	if len(m.Space.Channels()) == 1 && target.space != raster.CMYK {
		// As in ImageMagick, the three colors go to the one channel of a gray image, and the last one stays.
		last := writer.parts[len(writer.parts)-1]
		for i := range writer.parts {
			last.sample = writer.parts[i].sample
			writer.parts[i] = last
		}
	}
	alpha := m.Offset(raster.Alpha)
	parallel.Rows(m.Height(), func(y, end int) {
		in, out := reader.buffer(m.Width()), writer.buffer(m.Width())
		for ; y < end; y++ {
			reader.read(in, m.Row(y))
			transform.DoTransform(in, out, uint32(m.Width()))
			writer.write(result.Row(y), out)
			if alpha >= 0 {
				copyChannel(result.Row(y)[result.Offset(raster.Alpha):], m.Row(y)[alpha:], writer.step, reader.step)
			}
		}
	})
	relabel(result, m.Space)
	return result, nil
}

// copyChannel copies the samples of one channel.
//
// Parameters:
//   - to, from: the samples, from the first one of the channel.
//   - toStep, fromStep: the number of samples of a pixel.
func copyChannel(to, from []float32, toStep, fromStep int) {
	for i, j := 0, 0; i < len(to); i, j = i+toStep, j+fromStep {
		to[i] = from[j]
	}
}

// port moves the samples of a row between an image and a buffer for lcms.
type port struct {
	step    int // The number of samples of a pixel.
	numbers int // The number of numbers of a pixel in the buffer.
	parts   []part
}

// part connects one sample of a pixel with one number: result = scale × value + offset.
type part struct {
	sample int // The position of the sample in the pixel. It is negative if the image does not have the channel.
	number int // The position of the number in the pixel.
	scale  float64
	offset float64
}

// newPort returns the port for the colors of an image.
//
// Parameters:
//   - m: the image.
//   - space: the color space of the numbers.
//   - inverse: makes samples from numbers.
func newPort(m *raster.Image, space model, inverse bool) port {
	r, g, b := m.ColorOffsets()
	samples := [...]int{r, g, b, m.Offset(raster.Black)}
	result := port{step: len(m.Channels()), numbers: len(space.space.Channels())}
	for i := range result.numbers {
		p := part{sample: samples[i], number: i, scale: space.scale[i], offset: space.offset[i]}
		if inverse {
			p.scale, p.offset = 1/p.scale, -p.offset
		}
		result.parts = append(result.parts, p)
	}
	return result
}

// buffer returns the memory for the numbers of a row.
func (p *port) buffer(width int) []byte { return make([]byte, numberSize*p.numbers*width) }

// read makes the numbers for the samples of a row.
//
// Parameters:
//   - buffer: the numbers.
//   - row: the samples.
func (p *port) read(buffer []byte, row []float32) {
	const unit = 1.0 / float64(raster.Max)
	size := numberSize * p.numbers
	for _, c := range p.parts {
		if c.sample < 0 { // The buffer has the value 0 from the start.
			continue
		}
		for i, j := c.sample, numberSize*c.number; i < len(row); i, j = i+p.step, j+size {
			v := c.scale * (float64(unit*float64(row[i])) + c.offset)
			binary.LittleEndian.PutUint64(buffer[j:], math.Float64bits(v))
		}
	}
}

// write makes the samples of a row from the numbers.
//
// Parameters:
//   - row: the samples.
//   - buffer: the numbers.
func (p *port) write(row []float32, buffer []byte) {
	size := numberSize * p.numbers
	for _, c := range p.parts {
		for i, j := c.sample, numberSize*c.number; i < len(row); i, j = i+p.step, j+size {
			v := math.Float64frombits(binary.LittleEndian.Uint64(buffer[j:]))
			row[i] = float32(raster.Max * (float64(c.scale*v) + c.offset))
		}
	}
}
