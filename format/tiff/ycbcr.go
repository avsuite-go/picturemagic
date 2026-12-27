// Copyright (c) 1988-1997 Sam Leffler
// Copyright (c) 1991-1997 Silicon Graphics, Inc.
// The libtiff notice is in the file NOTICE.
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

// Changed: ported to Go from tif_color.c and tif_getimage.c in libtiff 4.5.1.

package tiff

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// video changes YCbCr with 8 bits to red, green and blue. The tables have the parts of the result for each component.
type video struct {
	subX, subY     int
	luma           [256]int32
	red, blue      [256]int32
	greenR, greenB [256]int32 // These values have 16 bits after the binary point.
}

// fraction is the number of bits after the binary point in the calculations.
const fraction = 16

// newVideo calculates the tables for an image.
func newVideo(p *page) (*video, error) {
	if p.bits != 8 || p.format == formatFloat || p.samples != 3 {
		return nil, fmt.Errorf("YCbCr with %d samples and %d bits: %w", p.samples, p.bits, format.ErrUnsupported)
	}
	weights, err := p.reals(tagYCbCrCoefficients, 0.299, 0.587, 0.114)
	if err != nil {
		return nil, err
	}
	limits, err := p.reals(tagReferenceBlack, 0, 255, 128, 255, 128, 255)
	if err != nil {
		return nil, err
	}
	if weights[1] == 0 {
		return nil, corrupt("the weights of YCbCr")
	}
	v := &video{subX: p.subX, subY: p.subY}
	fixed := func(f float32) int32 { return int32(float64(clamped(f, 0, 2))*(1<<fraction) + 0.5) }
	red, blue := 2-2*weights[0], 2-2*weights[2]
	d1, d2 := fixed(red), -fixed(weights[0]*red/weights[1])
	d3, d4 := fixed(blue), -fixed(weights[2]*blue/weights[1])
	const half = 1 << (fraction - 1)
	for i := range 256 {
		cr := scaled(i-128, limits[4]-128, limits[5]-128, 127)
		cb := scaled(i-128, limits[2]-128, limits[3]-128, 127)
		v.red[i] = (d1*cr + half) >> fraction
		v.blue[i] = (d3*cb + half) >> fraction
		v.greenR[i], v.greenB[i] = d2*cr, d4*cb+half
		v.luma[i] = scaled(i, limits[0], limits[1], 255)
	}
	return v, nil
}

// reals returns the values of a tag with floating-point numbers.
//
// Parameters:
//   - id: the number of the tag.
//   - usual: the values for a missing tag. They also give the number of values.
func (p *page) reals(id uint16, usual ...float32) ([]float32, error) {
	t := p.dir.Find(id)
	if t == nil || t.Count < len(usual) {
		return usual, nil
	}
	for i := range usual {
		v, _ := t.Real(i)
		if !(math.Abs(v) < math.MaxInt32-128) {
			return nil, corrupt(fmt.Sprintf("the tag %d", id))
		}
		usual[i] = float32(v)
	}
	return usual, nil
}

// clamped returns a value in a range. NaN gives the start of the range.
func clamped(v, low, high float32) float32 {
	if !(v >= low) {
		return low
	}
	return min(v, high)
}

// scaled changes a component of a pixel to its usual range.
//
// Parameters:
//   - code: the value in the file.
//   - black, white: the values in the file for no intensity and for full intensity.
//   - limit: the usual value for full intensity.
func scaled(code int, black, white, limit float32) int32 {
	distance := white - black
	if distance == 0 {
		distance = 1
	}
	return int32(clamped(float32(int32(code)-int32(black))*limit/distance, -128*32, 128*32))
}

// color returns the samples for a pixel.
//
// Parameters:
//   - y, cb, cr: the components in the file.
func (v *video) color(y, cb, cr byte) (red, green, blue float32) {
	sample := func(i int32) float32 { return raster.From8(uint8(max(0, min(i, 255)))) }
	luma := v.luma[y]
	return sample(luma + v.red[cr]), sample(luma + (v.greenB[cb]+v.greenR[cr])>>fraction), sample(luma + v.blue[cb])
}

// change converts a pixel that has the three components as samples.
func (v *video) change(p []float32) {
	p[0], p[1], p[2] = v.color(raster.To8(p[0]), raster.To8(p[1]), raster.To8(p[2]))
}

// put copies the pixels of a block where all components are together. Several pixels have the same colors. The luminance values of
// such a group are first, and then Cb and Cr come.
//
// Parameters:
//   - m: the image.
//   - data: the block without compression.
//   - left, top: the position of the block in the image.
//   - width, height: the size of the part that is in the image.
//   - full: the width of the block.
func (v *video) put(m *raster.Image, data []byte, left, top, width, height, full int) {
	n, luma := len(m.Channels()), v.subX*v.subY
	group := luma + 2
	rowBytes := (full + v.subX - 1) / v.subX * group
	for y := range height {
		out := m.Row(top + y)[left*n:]
		groups := data[y/v.subY*rowBytes:]
		first := y % v.subY * v.subX
		for x := range width {
			g := groups[x/v.subX*group:][:group]
			p := out[x*n:][:3]
			p[0], p[1], p[2] = v.color(g[first+x%v.subX], g[luma], g[luma+1])
		}
	}
}
