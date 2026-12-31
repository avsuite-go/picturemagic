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

// Changed: ported to Go from MagickCore/shear.c and MagickCore/distort.c in ImageMagick 7.1.2-39.

package transform

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Rotate turns an image to the right by any angle. The result contains the full image. The new areas at the corners get the
// background in the metadata of the image.
//
// Parameters:
//   - degrees: the angle.
//   - options: the settings. The function ignores Fit and Virtual.
func Rotate(m *raster.Image, degrees float64, options DistortOptions) (*raster.Image, error) {
	angle := math.Mod(degrees, 360)
	if angle != angle {
		return nil, fmt.Errorf("the angle is %v: %w", degrees, ErrArguments)
	}
	if angle < -45 {
		angle += 360
	}
	turns := 0
	for ; angle > 45; turns++ {
		angle -= 90
	}
	if angle = radians(angle); math.Abs(math.Tan(angle/2)) < epsilon && math.Abs(math.Sin(angle)) < epsilon {
		return Quarter(m, turns)
	}
	options.Fit, options.Virtual = true, VirtualBackground
	return Distort(m, DistortScaleRotateTranslate, []float64{degrees}, options)
}

// Shear moves each row of an image, and then each column. The distance is proportional to the position of the row or the column. A
// rectangle becomes a parallelogram. The new areas get the background in the metadata of the image.
//
// Parameters:
//   - degreesX: the angle between the sides of the image and a vertical line.
//   - degreesY: the angle between the top of the image and a horizontal line.
func Shear(m *raster.Image, degreesX, degreesY float64) (*raster.Image, error) {
	for _, v := range []float64{degreesX, degreesY} {
		if v != 0 && !(math.Mod(v, 90) != 0) || v != v || math.IsInf(v, 0) {
			return nil, fmt.Errorf("the angle is %v: %w", v, ErrArguments)
		}
	}
	x, y := -math.Tan(radians(math.Mod(degreesX, 360))), math.Tan(radians(math.Mod(degreesY, 360)))
	if x == 0 && y == 0 {
		return Quarter(m, 0)
	}

	// Add a border that is large enough for the moved pixels.
	width, height := float64(m.Width()), float64(m.Height())
	sheared := m.Width() + toInt(math.Floor(float64(math.Abs(x)*height)+0.5))
	borderX := limit(toInt(math.Ceil(width + (float64(math.Abs(x)*height)-width)/2 - 0.5)))
	borderY := limit(toInt(math.Ceil(height + (float64(math.Abs(y)*float64(sheared))-height)/2 - 0.5)))
	hasAlpha := m.Has(raster.Alpha)
	source, err := m.Direct(true, false)
	if err != nil {
		return nil, err
	}
	if source, err = direct(source, true, !m.Background.IsGray()); err != nil {
		return nil, err
	}
	// The components of the background are the samples, also for CMYK.
	work, err := source.NewFilled(m.Width()+2*borderX, m.Height()+2*borderY, m.Background)
	if err != nil {
		return nil, err
	}
	draw(work, source, -borderX, -borderY, true)
	// The usual composition method of ImageMagick makes sure that the samples are between black and white.
	for i, v := range work.Pix {
		work.Pix[i] = min(max(v, 0), raster.Max)
	}

	n, stride := len(work.Channels()), work.Width()*len(work.Channels())
	background := make([]float64, n)
	for c, v := range colorSamples(work, m.Background) {
		background[c] = float64(v)
	}
	parallel.Rows(m.Height(), func(first, last int) {
		for row := first; row < last; row++ {
			line := work.Row((work.Height()-m.Height())/2 + row)
			shearLine(line, n, work.Width(), borderX, m.Width(), float64(x*(float64(row)-height/2)), background)
		}
	})
	left := (work.Width() - sheared) / 2
	parallel.Rows(sheared, func(first, last int) {
		for column := first; column < last; column++ {
			line := work.Pix[(left+column)*n:]
			shearLine(line, stride, work.Height(), borderY, m.Height(), float64(y*(float64(column)-float64(sheared)/2)), background)
		}
	})

	// Remove the parts of the border that are not necessary.
	area := shearedArea(work, x, y, width, height)
	work.Page = raster.Page{}
	result, err := Crop(work, area[0], area[1], area[2], area[3])
	if err != nil {
		return nil, err
	}
	result.Page = raster.Page{X: m.Page.X, Y: m.Page.Y}
	if hasAlpha {
		return result, nil
	}
	return result.Arrange(result.Space)
}

// shearedArea returns the rectangle that contains the image after the two steps of [Shear]. The numbers are the width, the height
// and the position.
//
// Parameters:
//   - work: the image with the border.
//   - x, y: the distance for each row and for each column.
//   - width, height: the size of the image without the border.
func shearedArea(work *raster.Image, x, y, width, height float64) [4]int {
	corner := func(px, py float64) (float64, float64) {
		px += float64(x * py)
		py += float64(y * px)
		return px + float64(work.Width())/2, py + float64(work.Height())/2
	}
	b := boundsOf(corner(-width/2, -height/2))
	b.add(corner(width/2, -height/2))
	b.add(corner(-width/2, height/2))
	b.add(corner(width/2, height/2))
	return [4]int{
		toInt(math.Floor(b.right - b.left + 0.5)), toInt(math.Floor(b.bottom - b.top + 0.5)),
		toInt(math.Ceil(b.left - 0.5)), toInt(math.Ceil(b.top - 0.5)),
	}
}

// shearLine moves a part of a row or a column. A pixel at a position between two pixels becomes a mix of its neighbors.
//
// Parameters:
//   - line: the samples, from the first pixel of the row or column.
//   - step: the distance between the samples of two pixels.
//   - size: the number of pixels in the row or column.
//   - start, count: the first pixel and the number of pixels to move.
//   - distance: the distance. If it is positive, the pixels move to a larger position.
//   - background: the color for the pixels that become free. Alpha is the last sample.
func shearLine(line []float32, step, size, start, count int, distance float64, background []float64) {
	if distance == 0 {
		return
	}
	// Start at the side of the target. Thus, the function does not write to a pixel before it reads the pixel.
	from, move := start, step
	room := start
	if distance > 0 {
		from, move = start+count-1, -step
		room = size - start - count
	}
	distance = math.Abs(distance)
	if !(distance < float64(size)) {
		return
	}
	whole := int(math.Floor(distance))
	if whole+1 > room {
		return
	}
	n, part := len(background), distance-float64(whole)
	read := from * step
	write := read - (whole+1)*move
	var buffers [2][5]float64
	previous, next := buffers[0][:n], buffers[1][:n]
	copy(previous, background)
	for range count {
		for c, v := range line[read : read+n] {
			next[c] = float64(v)
		}
		mixNeighbors(line[write:write+n], previous, next, part)
		previous, next = next, previous
		read += move
		write += move
	}
	mixNeighbors(line[write:write+n], previous, background, part)
	if n == len(buffers[0]) && count > 0 {
		// As in ImageMagick, the black sample of CMYK is the same as that of the pixel before, because the background is not CMYK.
		line[write+n-2] = line[write-move+n-2]
	}
	for range whole {
		write += move
		for c, v := range background {
			line[write+c] = sample(v)
		}
	}
}

// mixNeighbors calculates the color of a position between two pixels.
//
// Parameters:
//   - target: the function writes the pixel here.
//   - a, b: the two pixels. Alpha is the last sample.
//   - part: the part of the second pixel.
func mixNeighbors(target []float32, a, b []float64, part float64) {
	alpha := len(a) - 1
	front, back := unit*float64((1-part)*a[alpha]), unit*float64(part*b[alpha])
	sum := max(min(front+back, 1), 0)
	scale := number.Reciprocal(sum)
	for c := range alpha {
		target[c] = sample(scale * (float64(front*a[c]) + float64(back*b[c])))
	}
	target[alpha] = sample(raster.Max * sum)
}
