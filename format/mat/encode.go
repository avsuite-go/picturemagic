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

// Changed: ported to Go from coders/mat.c in ImageMagick 7.1.2-39.

package mat

import (
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// platform returns the name of the operating system for the header.
func platform() string {
	switch runtime.GOOS {
	case "windows":
		return "PCWIN"
	case "darwin":
		return "MAC"
	}
	return "LNX86"
}

// encode writes one matrix for each image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	now := time.Now().UTC()
	text := fmt.Sprintf("MATLAB 5.0 MAT-file, Platform: %s, Created on: %s%2d:%2d:%2d %d\x00",
		platform(), now.Format("Mon Jan _2 "), now.Hour(), now.Minute(), now.Second(), now.Year())
	if _, err := fmt.Fprintf(w, "%-*s\x00\x01IM", textSize, text); err != nil {
		return err
	}
	for _, m := range images {
		if err := write(w, m, o); err != nil {
			return err
		}
	}
	return nil
}

// write writes one matrix.
//
// Parameters:
//   - w: the destination.
//   - m: the image.
//   - o: the options.
func write(w io.Writer, m *raster.Image, o *format.EncodeOptions) error {
	if !m.Space.IsSRGBCompatible() {
		var err error
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return err
		}
	}
	planes, components := 1, []samples.Component{samples.Gray}
	sizes := []uint32{8, uint32(m.Height()), uint32(m.Width())}
	if m.GrayType() == raster.TypeUnknown {
		planes, components = 3, []samples.Component{samples.Red, samples.Green, samples.Blue}
		sizes = append(sizes, 3, 0)
		sizes[0] = 12
	}
	count := planes * m.Width() * m.Height()
	padding := -count & 7
	header := []uint32{typeMatrix, uint32(count + padding + 36 + 4*len(sizes)), typeUint32, 8, classDouble, 0, typeInt32}
	// The name of the matrix is "M".
	header = append(append(header, sizes...), 1<<16|typeInt8, 'M', typeUint8, uint32(count))
	if err := binary.Write(w, binary.LittleEndian, header); err != nil {
		return err
	}
	turned, err := transform.Transpose(m)
	if err != nil {
		return err
	}
	e := samples.NewEncoding(&o.Defines, 8, true)
	pack, values, row := e.Packer(), make([]float32, m.Height()), make([]byte, e.RowSize(m.Height()))
	for _, c := range components {
		for y := range turned.Height() {
			e.Gather(values, turned, y, c, 1)
			pack(row, values)
			if _, err := w.Write(row[:m.Height()]); err != nil {
				return err
			}
		}
	}
	_, err = w.Write(make([]byte, padding))
	return err
}
