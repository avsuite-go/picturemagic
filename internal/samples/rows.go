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

package samples

import (
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// ReadRows changes the bytes of a full image to samples. The components of a pixel are adjacent in the file, and the first row is
// at the top.
//
// Parameters:
//   - m: the image that receives the samples. It must have the channels of all components.
//   - data: the bytes of all rows. Each row has the size that [Layout.RowSize] gives.
//   - components: the components of a pixel in the file.
func (e *Encoding) ReadRows(m *raster.Image, data []byte, components ...Component) {
	parts, n := len(components), len(m.Channels())
	size, unpack := e.RowSize(m.Width()*parts), e.Unpacker()
	parallel.Rows(m.Height(), func(y, end int) {
		row := make([]float32, m.Width()*parts)
		for ; y < end; y++ {
			unpack(row, data[y*size:(y+1)*size])
			for i, c := range components {
				e.Scatter(m.Row(y)[m.Offset(c.Channel()):], row[i:], c, m.Width(), n, parts)
			}
		}
	})
}

// WriteRows returns the bytes of a full image, with the same order as in [Encoding.ReadRows].
//
// Parameters:
//   - m: the image. If it has no alpha channel, all pixels are opaque.
//   - components: the components of a pixel in the file.
func (e *Encoding) WriteRows(m *raster.Image, components ...Component) []byte {
	parts := len(components)
	size, pack := e.RowSize(m.Width()*parts), e.Packer()
	data := make([]byte, size*m.Height())
	parallel.Rows(m.Height(), func(y, end int) {
		row := make([]float32, m.Width()*parts)
		for ; y < end; y++ {
			for i, c := range components {
				e.Gather(row[i:], m, y, c, parts)
			}
			pack(data[y*size:(y+1)*size], row)
		}
	})
	return data
}
