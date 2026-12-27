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

// Changed: ported to Go from KmeansImage in MagickCore/quantize.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// ClusterOptions has the settings of [Cluster].
type ClusterOptions struct {
	Colors     int     // The number of colors, not more than [MaxColors].
	Iterations int     // The largest number of calculations of the palette.
	Tolerance  float64 // The calculation stops if the sum of the differences changes by this value or less.
	Seeds      []Spec  // The first palette. With nil, it comes from [Reduce]. Random colors replace those that are missing.
}

// cluster is the sum of the pixels with one palette color.
type cluster struct {
	sum               [raster.Alpha + 1]float64 // The index is the channel.
	count, distortion float64
}

// centers is a palette for the calculations.
type centers struct {
	colors [][raster.Alpha + 1]float64
	specs  []Spec // The depth and the use of alpha for each color.
}

// Cluster returns the image with a palette. It calculates the palette many times until each color is the mean of the pixels that use
// it (k-means). The property "dominant-color" is the color of the most pixels.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Cluster(m *raster.Image, o ClusterOptions) (*raster.Image, error) {
	if o.Colors < 1 || o.Iterations < 1 {
		return m.Clone(), nil
	}
	if o.Colors > MaxColors {
		return nil, raster.ErrSize
	}
	start, err := startCenters(m, &o)
	if err != nil {
		return nil, err
	}
	result, err := m.NewSpace(m.Space, raster.Index)
	if err != nil {
		return nil, err
	}
	result.Type = raster.TypeUnknown

	var totals []cluster
	before := 0.0
	for range o.Iterations {
		totals = start.assign(result, m)
		distortion := 0.0
		for i, t := range totals {
			factor := number.Reciprocal(t.count)
			for channel, sum := range t.sum {
				if channel != int(raster.Alpha) || m.Has(raster.Alpha) {
					start.colors[i][channel] = factor * raster.Max * sum
				}
			}
			distortion += t.distortion
		}
		if math.Abs(distortion-before) <= o.Tolerance {
			break
		}
		before = distortion
	}

	most := 0
	for i := range totals {
		v := &start.colors[i]
		start.specs[i].Color = raster.Color{
			Red: float32(v[raster.Red]), Green: float32(v[raster.Green]), Blue: float32(v[raster.Blue]), Black: float32(v[raster.Black]),
			Alpha: float32(v[raster.Alpha]),
		}
		if totals[i].count > totals[most].count {
			most = i
		}
	}
	result.Properties.Set("dominant-color", start.specs[most].Hex())
	for _, c := range start.specs {
		if !c.HasAlpha {
			c.Alpha = raster.Max
		}
		result.Palette = append(result.Palette, c.Color)
	}
	applyPalette(result)
	return result, nil
}

// startCenters returns the first palette for [Cluster].
//
// Parameters:
//   - m, o: refer to [Cluster].
func startCenters(m *raster.Image, o *ClusterOptions) (*centers, error) {
	specs := slices.Clone(o.Seeds[:min(len(o.Seeds), o.Colors)])
	if o.Seeds == nil {
		reduction := ReduceOptions{Colors: o.Colors, Dither: NoDither, Space: &m.Space}
		t := newTree(&reduction, treeDepth(&reduction), o.Colors, m.Has(raster.Alpha))
		if _, err := t.classify(m); err != nil {
			return nil, err
		}
		t.reduce()
		for _, c := range t.palette() {
			specs = append(specs, Spec{Color: c, Space: m.Space, Depth: m.Depth, HasAlpha: true})
		}
	} else {
		random := func() float32 { return float32(raster.Max * rand.Float64()) }
		for len(specs) < o.Colors {
			c := raster.Color{Red: random(), Green: random(), Blue: random(), Black: random(), Alpha: raster.Max}
			specs = append(specs, Spec{Color: c, Space: m.Space, Depth: 8})
		}
	}
	result := &centers{specs: specs, colors: make([][raster.Alpha + 1]float64, len(specs))}
	for i, c := range specs {
		result.colors[i] = [...]float64{float64(c.Red), float64(c.Green), float64(c.Blue), float64(c.Black), float64(c.Alpha)}
	}
	return result, nil
}

// assign finds the nearest color for each pixel.
//
// Parameters:
//   - target: the function writes the numbers of the colors to the channel [raster.Index] of this image.
//   - m: the image with the pixels.
//
// It returns the sums of the pixels for each color.
func (c *centers) assign(target, m *raster.Image) []cluster {
	// The number of parts does not change with the number of processors. Thus the rounding of the sums is the same on each computer.
	const parts, memory = 256, 1 << 20
	count := max(min(parts, m.Height(), memory/len(c.colors)), 1)
	sums := make([]cluster, count*len(c.colors))
	reader, index := newPixels(m, false), target.Offset(raster.Index)
	hue := m.Space.IsHue()
	parallel.Tasks(count, func(part int) {
		group := sums[part*len(c.colors) : (part+1)*len(c.colors)]
		for y := part * m.Height() / count; y < (part+1)*m.Height()/count; y++ {
			out, step := target.Row(y), len(target.Channels())
			for row := m.Row(y); len(row) >= reader.size; {
				p := reader.components(row)
				best, distance := c.nearest(&p, reader.black >= 0, hue)
				run := reader.same(row)
				row = row[run*reader.size:]
				for ; run > 0; run-- {
					out[index], out = float32(best), out[step:]
					if distance != distance { // This is not a number. It must not change the palette.
						continue
					}
					t := &group[best]
					for i, v := range p {
						t.sum[i] += scale * v
					}
					t.count++
					t.distortion += distance
				}
			}
		}
	})
	for i := len(c.colors); i < len(sums); i++ {
		t := &sums[i%len(c.colors)]
		for channel, v := range sums[i].sum {
			t.sum[channel] += v
		}
		t.count += sums[i].count
		t.distortion += sums[i].distortion
	}
	return sums[:len(c.colors)]
}

// nearest returns the number of the nearest color, and the square of the distance.
//
// Parameters:
//   - p: the color of the pixel. The index is the channel.
//   - inks: the color has the four inks of CMYK.
//   - hue: the first component is an angle.
func (c *centers) nearest(p *[raster.Alpha + 1]float64, inks, hue bool) (best int, distance float64) {
	opacity := scale * p[raster.Alpha]
	for i := range c.colors {
		q := &c.colors[i]
		alpha := q[raster.Alpha]
		if !c.specs[i].HasAlpha {
			alpha = raster.Max
		}
		d := scale * (p[raster.Alpha] - alpha)
		sum, factor := d*d, opacity*(scale*alpha)
		if inks {
			d = scale * (p[raster.Black] - q[raster.Black])
			sum += float64(factor * d * d)
			factor *= scale * (raster.Max - p[raster.Black])
			factor *= scale * (raster.Max - q[raster.Black])
		}
		d = scale * (p[raster.Red] - q[raster.Red])
		if hue {
			if d = math.Abs(d); d > 0.5 {
				d = 1 - d
			}
			d *= 2
		}
		sum = float64(3*sum) + float64(factor*d*d)
		d = scale * (p[raster.Green] - q[raster.Green])
		sum += float64(factor * d * d)
		d = scale * (p[raster.Blue] - q[raster.Blue])
		sum += float64(factor * d * d)
		if i == 0 || sum < distance {
			best, distance = i, sum
		}
		if distance <= epsilon {
			break
		}
	}
	return best, distance
}

// components returns the first pixel of a row. The index is the channel.
func (x *pixels) components(row []float32) [raster.Alpha + 1]float64 {
	p := [...]float64{float64(row[x.red]), float64(row[x.green]), float64(row[x.blue]), 0, raster.Max}
	if x.black >= 0 {
		p[raster.Black] = float64(row[x.black])
	}
	if x.alpha >= 0 {
		p[raster.Alpha] = float64(row[x.alpha])
	}
	return p
}

// same returns the number of pixels at the start of a row that have exactly the same samples.
func (x *pixels) same(row []float32) int {
	n := 1
	for rest := row[x.size:]; len(rest) >= x.size && slices.Equal(row[:x.size], rest[:x.size]); rest = rest[x.size:] {
		n++
	}
	return n
}
