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

// Changed: ported to Go from coders/debug.c in ImageMagick 7.1.2-39.

package txt

import (
	"fmt"
	"io"
	"strconv"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// debugSignature is the start of the first line of an image.
const debugSignature = "# ImageMagick pixel debugging:"

// encodeDebug writes the exact samples of the images, without a change to the depth of the image. It is the function
// [format.Format.Encode].
func encodeDebug(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		e := newWriter(m)
		if _, err := fmt.Fprintf(w, "%s %d,%d,%d,%s\n", debugSignature, m.Width(), m.Height(), e.limit, e.space()); err != nil {
			return err
		}
		if err := e.rows(w, e.exact); err != nil {
			return err
		}
	}
	return nil
}

// exact adds the lines of a row, such as "0,1: 65535,0,0", to a buffer. A gray pixel has three equal samples.
func (e *writer) exact(b []byte, y int) []byte {
	const digits = 17 // A number with this precision gives the same sample again.
	row, n := e.m.Row(y), len(e.m.Channels())
	for x := range e.m.Width() {
		b = append(position(b, x, y), ':', ' ')
		pixel := row[x*n : (x+1)*n]
		if e.m.Space.IsGray() {
			b = append(strconv.AppendFloat(b, float64(pixel[0]), 'g', digits, 64), ',')
			b = append(strconv.AppendFloat(b, float64(pixel[0]), 'g', digits, 64), ',')
		}
		for i, c := range e.m.Channels() {
			if c > raster.Alpha {
				break
			}
			if i > 0 {
				b = append(b, ',')
			}
			b = strconv.AppendFloat(b, float64(pixel[i]), 'g', digits, 64)
		}
		b = append(b, '\n')
	}
	return b
}
