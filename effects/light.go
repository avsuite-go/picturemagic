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

// Changed: ported to Go from ShadeImage in MagickCore/effect.c, BlueShiftImage and ShadowImage in MagickCore/visual-effects.c, and
// RaiseImage in MagickCore/decorate.c in ImageMagick 7.1.2-39.

package effects

import (
	"errors"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/rows"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrBevel tells that an image is too small for the edge of [Raise].
var ErrBevel = errors.New("the image must be larger than its edge")

const epsilon = 1e-12

// eachRow calls a function for each row of an image. Several goroutines make the calls at the same time.
func eachRow(m *raster.Image, f func(y int, row []float32)) {
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			f(y, m.Row(y))
		}
	})
}

// Light is the direction of the light for [Shade], in degrees.
type Light struct {
	Azimuth   float64 // The direction in the plane of the image. The value 0 is the right side.
	Elevation float64 // The angle above the image.
}

// Shade shows the image as a surface in a light. Bright pixels are higher than dark pixels.
//
// Parameters:
//   - m: the image. It does not change.
//   - gray: the result has only the brightness of the surface. If this is false, the surface keeps the colors of the image.
//   - light: the direction of the light.
//   - o: the settings.
func Shade(m *raster.Image, gray bool, light Light, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result := m.Clone()
	azimuth, elevation := radians(light.Azimuth), radians(light.Elevation)
	lightX := raster.Max * math.Cos(azimuth) * math.Cos(elevation)
	lightY := raster.Max * math.Sin(azimuth) * math.Cos(elevation)
	lightZ := raster.Max * math.Sin(elevation)

	n := len(m.Channels())
	heights := newPlane(view, 1, 1, colors.Meter(m), func(v float64) float32 { return min(max(float32(v), 0), raster.Max) })
	offsets := result.Offsets(o.Channels)
	eachRow(result, func(y int, row []float32) {
		above, center, below := heights.row(y-1), heights.row(y), heights.row(y+1)
		for x := range m.Width() {
			// The vector (normalX, normalY, normalZ) is at right angles to the surface.
			const normalZ = 2.0 * raster.Max
			normalX := float64(above[x] + center[x] + below[x] - above[x+2] - center[x+2] - below[x+2])
			normalY := float64(below[x] + below[x+1] + below[x+2] - above[x] - above[x+1] - above[x+2])
			shade := lightZ
			if math.Abs(normalX) > epsilon || math.Abs(normalY) > epsilon {
				shade = 0
				if v := float64(normalX*lightX) + float64(normalY*lightY) + float64(normalZ*lightZ); v > epsilon {
					shade = v / math.Sqrt(float64(normalX*normalX)+float64(normalY*normalY)+normalZ*normalZ)
				}
			}
			for _, i := range offsets {
				v := &row[x*n+i]
				if gray {
					*v = raster.Sample(shade)
				} else {
					*v = raster.Sample(unit * shade * float64(*v))
				}
			}
		}
	})
	return result, nil
}

// unit changes a sample to a number from 0 to 1.
const unit = 1.0 / raster.Max

// Raise makes the edges brighter and darker, so that the image looks like a button.
//
// Parameters:
//   - m: the image. It does not change.
//   - width, height: the size of the edge in pixels.
//   - sunk: the button is lower than the area around it.
//   - o: the settings.
func Raise(m *raster.Image, width, height int, sunk bool, o Options) (*raster.Image, error) {
	columns, rows := m.Width(), m.Height()
	if width < 0 || height < 0 || width > (columns-1)/2 || height > (rows-1)/2 {
		return nil, ErrBevel
	}
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	result := m.Clone()
	front, back := float64(raster.Max), 0.0
	if sunk {
		front, back = back, front
	}
	offsets, n := result.Offsets(o.Channels), len(result.Channels())
	eachRow(result, func(y int, row []float32) {
		mix := func(from, to int, share, color float64) {
			for x := from; x < to; x++ {
				for _, i := range offsets {
					v := &row[x*n+i]
					*v = raster.Sample(unit * (float64(float64(*v)*share) + float64(color*(raster.Max-share))))
				}
			}
		}
		// The left side and the right side have a different factor from the top and the bottom.
		const side, end = 190 * 257, 135 * 257
		left, right, color := width, columns-width, 0.0
		edge := true
		switch {
		case y < height:
			left, color = y, front
		case y >= rows-height:
			left, color = rows-y, back
		default:
			edge = false
		}
		if edge { // The sides are triangles here.
			left = min(left, columns)
			right = max(columns-left, left)
			mix(left, right, end, color)
		}
		mix(0, left, side, front)
		mix(right, columns, side, back)
	})
	return result, nil
}

// BlueShift makes the colors look like a scene at night in the light of the moon.
//
// Parameters:
//   - m: the image. It does not change.
//   - factor: the brightness. The usual value is 1.5.
func BlueShift(m *raster.Image, factor float64) (*raster.Image, error) {
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	result, n := m.Clone(), len(m.Channels())
	r, g, b := m.ColorOffsets()
	eachRow(result, func(_ int, row []float32) {
		for ; len(row) >= n; row = row[n:] {
			red, green, blue := row[r], row[g], row[b]
			low, high := factor*float64(min(red, green, blue)), factor*float64(max(red, green, blue))
			shift := func(v float32) float32 { return raster.Sample(0.5 * (float64(0.5*(float64(v)+low)) + high)) }
			row[r], row[g], row[b] = shift(red), shift(green), shift(blue)
		}
	})
	return result, nil
}

// Shadow makes the shadow of an image. The shadow has the color of the background. The page of the result has the position of the shadow.
//
// Parameters:
//   - m: the image. It does not change.
//   - opacity: the opacity of the shadow in percent.
//   - sigma: the standard deviation of the blur.
//   - x, y: the distance between the image and its shadow in pixels.
//   - o: the settings.
func Shadow(m *raster.Image, opacity, sigma float64, x, y int, o Options) (*raster.Image, error) {
	border := float64(2*sigma) + 0.5
	if !(border < math.MaxInt32) {
		return nil, raster.ErrSize
	}
	space, edge := m.Space, max(int(border), 0)
	if space.IsGray() {
		space = raster.SRGB
	}
	source, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	if source, err = colors.Relabel(source, space, raster.Alpha); err != nil {
		return nil, err
	}
	color := m.Background
	color.Alpha = 0
	shadow, err := source.NewFilled(m.Width()+2*edge, m.Height()+2*edge, color)
	if err != nil {
		return nil, err
	}
	n, alpha := len(source.Channels()), source.Offset(raster.Alpha)
	eachRow(source, func(y int, row []float32) {
		out := shadow.Row(y + edge)[edge*n:]
		for i := alpha; i < len(row); i += n {
			out[i] = raster.Sample(float64(row[i]) * opacity / 100)
		}
	})
	result, err := morphology.Blur(shadow, 0, sigma, morphology.Options{Channels: raster.Select(raster.Alpha), Virtual: transform.VirtualEdge})
	if err != nil {
		return nil, err
	}
	page := m.Page
	if page.Width != 0 && page.Height != 0 { // The page grows with the image.
		page.Width += 2 * edge
		page.Height += 2 * edge
	}
	if page.Width == 0 {
		page.Width = result.Width()
	}
	if page.Height == 0 {
		page.Height = result.Height()
	}
	result.Page = raster.Page{Width: page.Width + x - edge, Height: page.Height + y - edge, X: page.X + x - edge, Y: page.Y + y - edge}
	return result, nil
}

// LocalContrast increases the difference between the brightness of a pixel and that of the area around it.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius: the size of the area. The value 500 is the longest side of the image.
//   - strength: the increase in percent.
//   - o: the settings.
func LocalContrast(m *raster.Image, radius, strength float64, o Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	size := float64(max(m.Width(), m.Height())) * 0.002 * math.Abs(radius)
	if !(size < math.MaxInt16) {
		return nil, raster.ErrSize
	}
	result, n, width := m.Clone(), len(m.Channels()), int(size)
	r, g, b := m.ColorOffsets()
	var offsets []int
	for c, i := range [...]int{raster.Red: r, raster.Green: g, raster.Blue: b} { // In a gray image, all of them are the same channel.
		if o.Channels.Has(raster.Channel(c)) && !slices.Contains(offsets, i) {
			offsets = append(offsets, i)
		}
	}
	luma := func(p []float32) float64 { return raster.Luma(p[r], p[g], p[b]) }
	lights := newPlane(view, 0, width, luma, func(v float64) float32 { return float32(v) })

	// The weights increase from 1 to width+1 and then decrease to 1.
	total := float64(float32((width + 1) * (width + 1)))
	weights := make([]float64, 2*width+1)
	for i := range weights {
		weights[i] = float64(min(i, 2*width-i) + 1)
	}
	parallel.Rows(m.Height(), func(y, end int) {
		sums, line := make([]float64, m.Width()), make([]float32, m.Width()+2*width)
		from := make([][]float32, len(weights))
		for ; y < end; y++ {
			for i := range from {
				from[i] = lights.row(y - width + i)
			}
			clear(sums)
			rows.MixSamples.Best(sums, from, weights)
			for x := range line {
				line[x] = float32(sums[mirror(x-width, m.Width())] / total)
			}
			for i := range from {
				from[i] = line[i:]
			}
			clear(sums)
			rows.MixSamples.Best(sums, from, weights)
			row, center := result.Row(y), lights.row(y)
			for x := range m.Width() {
				light := float64(center[x])
				factor := (light + float64((light-sums[x]/total)*(strength/100))) / light
				for _, i := range offsets {
					row[x*n+i] = raster.Sample(float64(row[x*n+i]) * factor)
				}
			}
		}
	})
	return result, nil
}

// mirror returns a position in a row for a position outside of it, as if there were mirrors at the first pixel and at the last pixel.
//
// Parameters:
//   - x: the position.
//   - size: the length of the row.
func mirror(x, size int) int {
	if size == 1 {
		return 0
	}
	if x = max(x, -x) % (2 * (size - 1)); x >= size {
		x = 2*(size-1) - x
	}
	return x
}
