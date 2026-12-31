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

// Changed: ported to Go from coders/ept.c in ImageMagick 7.1.2-39.

package ps

import (
	"bytes"
	"encoding/binary"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

const (
	previewMark   = 0xc6d3d0c5 // The first number of a file with a preview.
	previewHeader = 30         // The number of bytes before the document.
	previewSide   = 512        // The largest width and height of a preview.
	previewColors = 256
)

// encodePreview writes a PostScript document and a small TIFF image, for the programs that do not know PostScript. It is the function
// [format.Format.Encode] of the formats EPT.
func encodePreview(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	var document, picture bytes.Buffer
	level := o.Name[len("EPT"):] // The number of the level, or an empty text.
	if err := format.Encode(&document, images, "EPS"+level, o); err != nil {
		return err
	}
	m, err := reduce(images[0])
	if err != nil {
		return err
	}
	options := *o
	options.Compression = raster.CompressionNone
	if err := format.Encode(&picture, []*raster.Image{m}, "TIFF", &options); err != nil {
		return err
	}
	header := make([]byte, 0, previewHeader)
	for _, v := range []int{previewMark, previewHeader, document.Len(), 0, 0, previewHeader + document.Len(), picture.Len()} {
		header = binary.LittleEndian.AppendUint32(header, uint32(v))
	}
	header = append(header, 0xff, 0xff) // There is no checksum.
	_, err = w.Write(bytes.Join([][]byte{header, document.Bytes(), picture.Bytes()}, nil))
	return err
}

// reduce makes the preview, which is a small image with a palette.
//
// Parameters:
//   - m: the image.
func reduce(m *raster.Image) (*raster.Image, error) {
	if side := max(m.Width(), m.Height()); side > previewSide {
		scale := previewSide / float64(side)
		size := func(v int) int { return max(int(float64(scale*float64(v))+0.5), 1) }
		var err error
		if m, err = transform.Resize(m, size(m.Width()), size(m.Height()), transform.FilterOptions{}); err != nil {
			return nil, err
		}
	}
	if m.Has(raster.Index) && len(m.Palette) <= previewColors {
		return m, nil
	}
	return colors.Reduce(m, colors.ReduceOptions{Colors: previewColors})
}
