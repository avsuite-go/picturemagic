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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

package psd

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes the full picture and the layers. It is the function [format.Format.Encode].
func encode(out io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	images, err := Unify(images, o)
	if err != nil {
		return err
	}
	m := images[0]
	if m.Width() > maxLargeSide || m.Height() > maxLargeSide {
		return fmt.Errorf("%d×%d pixels: %w", m.Width(), m.Height(), format.ErrLimit)
	}
	w := &writer{document: documentOf(m), EncodeOptions: o, order: binary.BigEndian}
	w.large = strings.EqualFold(o.Name, "PSB") || m.Width() > maxSmallSide || m.Height() > maxSmallSide
	parts := [][]byte{append(w.header(m), appendResources(nil, m)...)}
	if setting, found := o.Defines.Get("psd:write-layers"); found && isFalse(setting) {
		parts = append(parts, w.appendSize(nil, 0))
	} else {
		layers, err := w.layers(m, images[1:])
		if err != nil {
			return err
		}
		size := 4 // The size of the other information about the layers. It is 0.
		for _, p := range layers {
			size += len(p)
		}
		parts = append(append(append(parts, w.appendSize(nil, size)), layers...), make([]byte, 4))
	}
	picture, err := w.picture(m)
	if err != nil {
		return err
	}
	for _, p := range append(parts, picture...) {
		if _, err := out.Write(p); err != nil {
			return err
		}
	}
	return nil
}

// header returns the start of a file with the size, the type and the palette.
//
// Parameters:
//   - m: the full picture.
func (w *writer) header(m *raster.Image) []byte {
	version := uint16(1)
	if w.large {
		version = 2
	}
	b := w.order.AppendUint16([]byte(signature), version)
	b = append(b, make([]byte, 6)...)
	b = w.order.AppendUint16(b, uint16(len(w.components(m))))
	b = w.order.AppendUint32(b, uint32(m.Height()))
	b = w.order.AppendUint32(b, uint32(m.Width()))
	b = w.order.AppendUint16(b, uint16(w.depth))
	b = w.order.AppendUint16(b, uint16(w.mode))
	if w.mode != modeIndexed {
		return w.order.AppendUint32(b, 0)
	}
	b = w.order.AppendUint32(b, 3*maxPalette)
	table := make([]byte, 3*maxPalette) // First all red values, then all green values, and then all blue values.
	for i, c := range m.Palette {
		table[i] = raster.To8(c.Red)
		table[maxPalette+i] = raster.To8(c.Green)
		table[2*maxPalette+i] = raster.To8(c.Blue)
	}
	return append(b, table...)
}

// appendResources adds the resolution and the profiles of a file.
//
// Parameters:
//   - b: the function adds the bytes to this slice.
//   - m: the full picture.
func appendResources(b []byte, m *raster.Image) []byte {
	var resources []byte
	kept, _ := m.Profiles.Get("8bim")
	icc, _ := m.Profiles.Get("icc")
	if m.Resolution.X > 0 && m.Resolution.Y > 0 {
		kept = removeResource(kept, resourceResolution)
		resources = appendResource(resources, resourceResolution, resolutionOf(m.Resolution))
	}
	if len(icc) > 0 {
		kept = removeResource(kept, resourceICC)
	}
	resources = append(resources, kept...)
	resources = append(resources, make([]byte, len(kept)%2)...)
	if len(icc) > 0 {
		resources = appendResource(resources, resourceICC, icc)
	}
	return append(binary.BigEndian.AppendUint32(b, uint32(len(resources))), resources...)
}

// appendResource adds one resource without a name.
//
// Parameters:
//   - b: the function adds the bytes to this slice.
//   - id: the number that tells what the resource is.
//   - data: the contents.
func appendResource(b []byte, id uint16, data []byte) []byte {
	b = binary.BigEndian.AppendUint16(append(b, blockMark...), id)
	b = binary.BigEndian.AppendUint32(append(b, 0, 0), uint32(len(data)))
	return append(append(b, data...), make([]byte, len(data)%2)...)
}

// resolutionOf returns the resource for a resolution. It has the pixels per inch, and the unit that a program shows.
func resolutionOf(r raster.Resolution) []byte {
	unit, factor := uint16(1), 65536.0
	if r.Unit == raster.PixelsPerCentimeter {
		unit, factor = 2, 2.54*65536
	}
	var b []byte
	for _, v := range []float64{r.X, r.Y} {
		b = binary.BigEndian.AppendUint32(b, uint32(int64(float64(factor*v)+0.5)))
		b = binary.BigEndian.AppendUint16(b, unit) // The unit of the resolution.
		b = binary.BigEndian.AppendUint16(b, unit) // The unit of the width or of the height.
	}
	return b
}

// removeResource returns the resources without the first one with a given number. It does not change damaged data.
//
// Parameters:
//   - data: the resources.
//   - id: the number.
func removeResource(data []byte, id int) []byte {
	for r := (reader{data: data, order: binary.BigEndian}); ; {
		start := r.at
		if !strings.EqualFold(r.key(), blockMark) {
			return data
		}
		found := r.uint16()
		r.next(int(r.byte()) | 1)
		if r.next(r.uint32()); r.short {
			return data
		}
		if r.at%2 != start%2 && r.at < len(data) {
			r.at++
		}
		if found == id {
			return append(data[:start:start], data[r.at:]...)
		}
	}
}

// picture returns the parts of a file with the full picture. Its compression is RLE or none, because other programs do not know ZIP here.
//
// Parameters:
//   - m: the full picture.
func (w *writer) picture(m *raster.Image) ([][]byte, error) {
	method, _ := w.method(m)
	if method == compressZip {
		method = compressRLE
	}
	var channels []packed
	for _, c := range w.components(m) {
		p, err := w.pack(m, c, method, 0)
		if err != nil {
			return nil, err
		}
		channels = append(channels, p)
	}
	parts := [][]byte{w.appendMethod(nil, channels...)}
	for _, c := range channels {
		parts = append(parts, c.data)
	}
	return parts, nil
}
