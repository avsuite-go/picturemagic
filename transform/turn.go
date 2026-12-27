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

// Changed: ported to Go from MagickCore/transform.c and MagickCore/shear.c in ImageMagick 7.1.2-39.

package transform

import "github.com/avsuite-go/picturemagic/raster"

// turn tells where a turned or mirrored image gets its pixels. All turns by 90 degrees and all mirrored images are a combination
// of these three steps, in this order.
type turn struct {
	swap    bool // Exchange the rows and the columns.
	mirrorX bool // Exchange left and right.
	mirrorY bool // Exchange top and bottom.
}

// Flip returns the image with the top at the bottom.
func Flip(m *raster.Image) (*raster.Image, error) { return turn{mirrorY: true}.apply(m, pageOf(m)) }

// Flop returns the image with the left side at the right.
func Flop(m *raster.Image) (*raster.Image, error) { return turn{mirrorX: true}.apply(m, pageOf(m)) }

// Transpose returns the image with its rows as columns. The pixel at the top left stays there.
func Transpose(m *raster.Image) (*raster.Image, error) {
	return turn{swap: true}.apply(m, ScalePage(m, m.Height(), m.Width()))
}

// Transverse returns the image with its rows as columns. The pixel at the top right stays there.
func Transverse(m *raster.Image) (*raster.Image, error) {
	return turn{true, true, true}.apply(m, ScalePage(m, m.Height(), m.Width()))
}

// Quarter turns the image clockwise in steps of 90 degrees.
//
// Parameters:
//   - turns: the number of steps. A negative number turns the image counterclockwise.
func Quarter(m *raster.Image, turns int) (*raster.Image, error) {
	steps := [4]turn{{}, {swap: true, mirrorX: true}, {mirrorX: true, mirrorY: true}, {swap: true, mirrorY: true}}
	return steps[turns&3].apply(m, pageOf(m))
}

// orientations has the turn that makes the view correct for each orientation.
var orientations = map[raster.Orientation]func(*raster.Image) (*raster.Image, error){
	raster.TopRight:    Flop,
	raster.BottomRight: func(m *raster.Image) (*raster.Image, error) { return Quarter(m, 2) },
	raster.BottomLeft:  Flip,
	raster.LeftTop:     Transpose,
	raster.RightTop:    func(m *raster.Image) (*raster.Image, error) { return Quarter(m, 1) },
	raster.RightBottom: Transverse,
	raster.LeftBottom:  func(m *raster.Image) (*raster.Image, error) { return Quarter(m, 3) },
}

// AutoOrient turns the image as its orientation tells, and sets the orientation to [raster.TopLeft].
func AutoOrient(m *raster.Image) (*raster.Image, error) {
	orient, found := orientations[m.Orientation]
	if !found {
		orient = func(m *raster.Image) (*raster.Image, error) { return Quarter(m, 0) }
	}
	result, err := orient(m)
	if err == nil {
		result.Orientation = raster.TopLeft
	}
	return result, err
}

// apply makes the new image.
//
// Parameters:
//   - m: the image.
//   - page: the page of the image before the turn.
func (t turn) apply(m *raster.Image, page raster.Page) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return t.move(m, page) })
}

// move does the work of [turn.apply] for an image without separate masks.
func (t turn) move(m *raster.Image, page raster.Page) (*raster.Image, error) {
	width, height := m.Width(), m.Height()
	if t.swap {
		width, height = height, width
		page = raster.Page{Width: page.Height, Height: page.Width, X: page.Y, Y: page.X}
	}
	result, err := m.NewLike(width, height)
	if err != nil {
		return nil, err
	}
	if t.mirrorX {
		page.X = page.Width - width - page.X
	}
	if t.mirrorY {
		page.Y = page.Height - height - page.Y
	}
	result.Page = page

	// A pixel of the result is start + x·stepX + y·stepY in the input.
	n := len(m.Channels())
	start, stepX, stepY := 0, n, m.Width()*n
	if t.swap {
		stepX, stepY = stepY, stepX
	}
	if t.mirrorX {
		start += (width - 1) * stepX
		stepX = -stepX
	}
	if t.mirrorY {
		start += (height - 1) * stepY
		stepY = -stepY
	}
	if stepX == n { // The rows stay the same.
		for y := range height {
			from := start + y*stepY
			copy(result.Row(y), m.Pix[from:from+width*n])
		}
		return result, nil
	}
	// Work on small blocks, so that the rows of the two images stay in the cache of the processor.
	const block = 32
	for top := 0; top < height; top += block {
		for left := 0; left < width; left += block {
			right := min(left+block, width)
			for y := top; y < min(top+block, height); y++ {
				copyPixels(result.Row(y)[left*n:right*n], m.Pix, start+left*stepX+y*stepY, stepX, n)
			}
		}
	}
	return result, nil
}

// copyPixels fills a part of a row with pixels that are at equal distances.
//
// Parameters:
//   - dst: the part of the row.
//   - src: the samples of the input.
//   - from: the position of the first pixel in the input.
//   - step: the distance between two pixels in the input.
//   - n: the number of channels.
func copyPixels(dst, src []float32, from, step, n int) {
	if n == 3 { // Color images are frequent, and this is two times as fast as the general loop.
		for ; len(dst) >= 3; dst = dst[3:] {
			p := src[from : from+3 : from+3]
			dst[0], dst[1], dst[2] = p[0], p[1], p[2]
			from += step
		}
		return
	}
	for ; len(dst) >= n; dst = dst[n:] {
		copy(dst[:n], src[from:from+n])
		from += step
	}
}
