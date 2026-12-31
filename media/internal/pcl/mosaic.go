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

package pcl

import (
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// mosaic collects thin rectangles that touch each other. Some printer drivers make a picture from such rectangles. A program that mixes
// the edge of each rectangle with the page makes such a picture too light or too dark. Thus the package draws a mosaic as a picture.
type mosaic struct {
	pieces    []piece
	low, high shape.Point   // The corners of the area with all pieces.
	area      *pdffile.Clip // The limit of the painted area for all pieces.
	dot       float64       // The smallest width or height of a piece.
}

// piece is one rectangle with a color that hides the page.
type piece struct {
	low, high shape.Point
	color     [3]byte
}

const (
	mosaicPieces = 8       // A mosaic has at least this number of pieces.
	mosaicPixels = 1 << 24 // The largest number of pixels in the picture of a mosaic.
)

// thinPiece returns the rectangle if an area is a thin rectangle that hides the page.
//
// Parameters:
//   - area, with: refer to [sheet.paint].
//   - pixel: the size of a pixel of the page.
func thinPiece(area *shape.Path, with ink, pixel float64) (p piece, ok bool) {
	corners := area.Segments
	if with.tile != nil || with.alpha < 1 || len(corners) != 5 {
		return p, false
	}
	for i, c := range corners[:4] {
		next := corners[(i+1)%4]
		if (c.Points[0].X != next.Points[0].X) == (c.Points[0].Y != next.Points[0].Y) || i > 0 && c.Kind != 'l' {
			return p, false
		}
	}
	p.low, p.high = area.Box(shape.Identity)
	p.color = with.color
	return p, min(p.high.X-p.low.X, p.high.Y-p.low.Y) < pixel && corners[4].Kind == 'h'
}

// add adds a rectangle. It returns false if the rectangle does not touch the other pieces, or has a different limit.
func (m *mosaic) add(p piece, limit *pdffile.Clip) bool {
	dot := min(p.high.X-p.low.X, p.high.Y-p.low.Y)
	if len(m.pieces) == 0 {
		m.low, m.high, m.dot, m.area = p.low, p.high, dot, limit
	} else if m.area != limit || p.low.X > m.high.X+dot || p.low.Y > m.high.Y+dot || p.high.X < m.low.X-dot || p.high.Y < m.low.Y-dot {
		return false
	}
	m.low = shape.Pt(min(m.low.X, p.low.X), min(m.low.Y, p.low.Y))
	m.high = shape.Pt(max(m.high.X, p.high.X), max(m.high.Y, p.high.Y))
	m.dot = min(m.dot, dot)
	m.pieces = append(m.pieces, p)
	return true
}

// dense returns true if the pieces are a picture, and not only some lines.
func (m *mosaic) dense() bool {
	area := 0.0
	for _, p := range m.pieces {
		area += (p.high.X - p.low.X) * (p.high.Y - p.low.Y)
	}
	return len(m.pieces) >= mosaicPieces && area >= (m.high.X-m.low.X)*(m.high.Y-m.low.Y)/4
}

// finishMosaic draws the collected rectangles.
func (s *sheet) finishMosaic() error {
	m := s.mosaic
	s.mosaic = mosaic{}
	if len(m.pieces) == 0 {
		return nil
	}
	defer func(before *pdffile.Clip) { s.area = before }(s.area)
	s.area = m.area
	if !m.dense() {
		for _, p := range m.pieces {
			var area shape.Path
			area.Rectangle(shape.Identity, p.low.X, p.low.Y, p.high.X-p.low.X, p.high.Y-p.low.Y)
			if err := s.fill(&area, false, ink{color: p.color, alpha: 1}); err != nil {
				return err
			}
		}
		return nil
	}
	size := shape.Pt(m.high.X-m.low.X, m.high.Y-m.low.Y)
	dot := max(m.dot, s.options.Pixel/16, math.Sqrt(size.X*size.Y/mosaicPixels))
	count := func(length float64) int { return int(max(math.Round(length/dot), 1)) }
	width, height := count(size.X), count(size.Y)
	colors := &samples.Picture{Width: width, Height: height, Components: 3, Pix: make([]byte, 3*width*height)}
	shades := &samples.Picture{Width: width, Height: height, Components: 1, Pix: make([]byte, width*height)}
	for _, p := range m.pieces {
		// The first row of the picture is at the top of the page.
		left, right := int(math.Round((p.low.X-m.low.X)/dot)), int(math.Round((p.high.X-m.low.X)/dot))
		top, bottom := int(math.Round((m.high.Y-p.high.Y)/dot)), int(math.Round((m.high.Y-p.low.Y)/dot))
		right, bottom = min(right, width), min(bottom, height)
		if err := s.spend(max(right-left, 0) * max(bottom-top, 0)); err != nil {
			return err
		}
		for y := top; y < bottom; y++ {
			for x := left; x < right; x++ {
				copy(colors.Pix[3*(y*width+x):], p.color[:])
				shades.Pix[y*width+x] = math.MaxUint8
			}
		}
	}
	return s.show(colors, shades, shape.Matrix{size.X, 0, 0, size.Y, m.low.X, m.low.Y})
}
