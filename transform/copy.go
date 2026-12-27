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

// Changed: ported to Go from CopyImagePixels in MagickCore/image.c in ImageMagick 7.1.2-39.

package transform

import (
	"image"

	"github.com/avsuite-go/picturemagic/raster"
)

// CopyOptions has the settings of [Copy].
type CopyOptions struct {
	Channels raster.Selection // The channels that change.
	Virtual  VirtualPixel     // The pixels outside of the source.
}

// Copy replaces a part of an image with pixels of a different image. It does not convert the colors.
//
// Parameters:
//   - m, source: the two images. They do not change. The function does not change the channels that the source does not have.
//   - area: the part of the source. It can be larger than the source.
//   - to: the position in the image. All pixels must be in the image.
func Copy(m, source *raster.Image, area image.Rectangle, to image.Point, o CopyOptions) (*raster.Image, error) {
	if target := area.Sub(area.Min).Add(to); to.X < 0 || to.Y < 0 || target.Max.X > m.Width() || target.Max.Y > m.Height() {
		return nil, raster.ErrSize
	}
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	view, err := NewView(source, o.Virtual)
	if err != nil {
		return nil, err
	}
	hasChannel := source.Has
	source = view.Image() // It can have more channels.
	result, step := m.Clone(), len(source.Channels())
	type pair struct{ to, from int }
	var pairs []pair
	for offset, c := range m.Channels() {
		if !m.Changes(o.Channels, c) {
			continue
		}
		switch {
		case hasChannel(c):
			pairs = append(pairs, pair{offset, source.Offset(c)})
		case c < raster.Black: // A gray image has the same sample for all colors.
			pairs = append(pairs, pair{offset, max(source.Offset(c), 0)})
		}
	}
	row, n := make([]float32, area.Dx()*step), len(m.Channels())
	for y := range area.Dy() {
		view.Read(row, area.Min.X, area.Min.Y+y)
		target := result.Row(to.Y + y)[to.X*n:]
		for x := range area.Dx() {
			for _, p := range pairs {
				target[x*n+p.to] = row[x*step+p.from]
			}
		}
	}
	return result, nil
}
