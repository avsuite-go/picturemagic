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
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/klauspost/compress/zlib"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// byteOrder is the order of the bytes in a file.
type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

// orderOf returns the order of the bytes.
func orderOf(littleEndian bool) byteOrder {
	if littleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

// writer makes the parts of a file. All images must have the type of the document.
type writer struct {
	document
	*format.EncodeOptions
	order byteOrder
	large bool // Refer to [reader.large].
}

// WriteLayers returns the contents of the tag 37724 of a TIFF file after the key "Layr". They start with a size. [Unify] must convert the
// images before.
//
// Parameters:
//   - m: the image of the file. It has the color space, the depth and the palette of all layers.
//   - layers: the layers from the bottom to the top. If there are none, the image becomes the only layer.
//   - littleEndian: the order of the bytes in the file.
//   - o: the options.
func WriteLayers(m *raster.Image, layers []*raster.Image, littleEndian bool, o *format.EncodeOptions) ([]byte, error) {
	w := &writer{document: documentOf(m), EncodeOptions: o, order: orderOf(littleEndian)}
	parts, err := w.layers(m, layers)
	return bytes.Join(parts, nil), err
}

// appendSize adds a size with 32 or 64 bits.
func (w *writer) appendSize(b []byte, size int) []byte {
	if w.large {
		return w.order.AppendUint64(b, uint64(size))
	}
	return w.order.AppendUint32(b, uint32(size))
}

// appendKey adds a name with four letters. Refer to [reader.key].
func (w *writer) appendKey(b []byte, key string) []byte {
	return w.order.AppendUint32(b, binary.BigEndian.Uint32([]byte(key)))
}

// appendBox adds the position of an area.
//
// Parameters:
//   - b: the function adds the bytes to this slice.
//   - m: the image with the size of the area.
func (w *writer) appendBox(b []byte, m *raster.Image) []byte {
	for _, v := range []int{m.Page.Y, m.Page.X, m.Page.Y + m.Height(), m.Page.X + m.Width()} {
		b = w.order.AppendUint32(b, uint32(int32(v)))
	}
	return b
}

// appendMethod adds the compression of a channel, and the sizes of the rows of all channels that follow.
//
// Parameters:
//   - b: the function adds the bytes to this slice.
//   - channels: the channels. They have the same compression.
func (w *writer) appendMethod(b []byte, channels ...packed) []byte {
	b = w.order.AppendUint16(b, uint16(channels[0].method))
	for _, c := range channels {
		for _, size := range c.sizes {
			if w.large {
				b = w.order.AppendUint32(b, uint32(size))
			} else {
				b = w.order.AppendUint16(b, uint16(size))
			}
		}
	}
	return b
}

// method returns the compression for an image, and the level of the compression ZIP.
//
// Parameters:
//   - m: the image.
func (w *writer) method(m *raster.Image) (method, level int) {
	level = zlib.DefaultCompression
	if w.Quality > 0 && w.Quality < 10 {
		level = w.Quality
	}
	switch cmp.Or(w.Compression, m.Compression) {
	case raster.CompressionRLE:
		return compressRLE, level
	case raster.CompressionZip:
		return compressZip, level
	}
	return compressNone, level
}

// layerWriter has the parts of one layer.
type layerWriter struct {
	image    *raster.Image // The image without the effects of the opacity and of the mask.
	opacity  uint8
	mask     *raster.Image
	record   []byte // The information of the layer.
	channels []packed
}

// layers returns the parts of a file with the layers. The first part starts with the size of all parts.
//
// Parameters:
//   - m, list: refer to [WriteLayers].
func (w *writer) layers(m *raster.Image, list []*raster.Image) ([][]byte, error) {
	if len(list) == 0 {
		list = []*raster.Image{m}
	}
	if len(list) > math.MaxInt16 {
		return nil, fmt.Errorf("%d layers: %w", len(list), format.ErrLimit)
	}
	layers, failures := make([]layerWriter, len(list)), make([]error, len(list))
	parallel.Tasks(len(list), func(i int) {
		layers[i].prepare(list[i])
		failures[i] = w.packLayer(&layers[i], i+1)
	})
	if err := cmp.Or(failures...); err != nil {
		return nil, err
	}
	count := len(layers)
	if m.Has(raster.Alpha) { // This tells that the full picture has an alpha channel.
		count = -count
	}
	head := w.order.AppendUint16(nil, uint16(int16(count)))
	parts := [][]byte{nil}
	for _, l := range layers {
		head = append(head, l.record...)
		for _, c := range l.channels {
			parts = append(parts, w.appendMethod(nil, c), c.data)
		}
	}
	size := len(head)
	for _, p := range parts {
		size += len(p)
	}
	if size%2 != 0 {
		parts = append(parts, []byte{0})
		size++
	}
	if !w.large && size > math.MaxUint32-headRoom {
		return nil, fmt.Errorf("layers with %d bytes: %w", size, format.ErrLimit)
	}
	parts[0] = append(w.appendSize(nil, size), head...)
	return parts, nil
}

// headRoom is sufficient for the sizes around the layers.
const headRoom = 16

// prepare removes the effects of the opacity and of the mask from the alpha channel, because the file has them separately.
//
// Parameters:
//   - m: the layer. It does not change.
func (l *layerWriter) prepare(m *raster.Image) {
	l.image, l.opacity = m, 255
	if m.Layer == nil {
		return
	}
	alpha, opacity := m.Offset(raster.Alpha), float64(raster.Max)
	if setting, found := m.Layer.Settings.Get(layerOpacity); found {
		v, _ := strconv.Atoi(setting)
		opacity = float64(min(max(v, 0), raster.Max))
		l.opacity = raster.To8(float32(opacity))
	}
	l.mask = m.Layer.Mask
	masked := l.mask != nil && !l.mask.Layer.Hidden()
	if alpha < 0 || opacity == raster.Max && !masked {
		return
	}
	l.image = m.Clone()
	if opacity > 0 && opacity < raster.Max {
		l.image.EachPixel(func(p []float32) { p[alpha] = float32(float64(raster.Max*float64(p[alpha])) / opacity) })
	}
	if masked {
		relative := *l.mask
		relative.Page.X -= m.Page.X
		relative.Page.Y -= m.Page.Y
		multiplyMask(l.image, &relative, true)
	}
}

// packLayer makes the channels and the information of a layer.
//
// Parameters:
//   - l: the layer. It receives the results.
//   - number: the number of the layer from 1. It is the name of a layer without a name.
func (w *writer) packLayer(l *layerWriter, number int) error {
	m := l.image
	method, level := w.method(m)
	add := func(m *raster.Image, c samples.Component) error {
		p, err := w.pack(m, c, method, level)
		l.channels = append(l.channels, p)
		return err
	}
	var ids []int
	for i, c := range w.components(m) {
		if c == samples.Alpha {
			i = alphaID
		}
		ids = append(ids, i)
		if err := add(m, c); err != nil {
			return err
		}
	}
	if l.mask != nil {
		ids = append(ids, maskID)
		if err := add(l.mask, samples.Gray); err != nil {
			return err
		}
	}
	b := w.order.AppendUint16(w.appendBox(nil, m), uint16(len(ids)))
	for i, id := range ids {
		c := l.channels[i]
		b = w.order.AppendUint16(b, uint16(int16(id)))
		b = w.appendSize(b, len(w.appendMethod(nil, c))+len(c.data))
	}
	b = w.appendKey(b, blockMark)
	flags, compose := byte(0), ""
	if m.Layer != nil {
		compose = m.Layer.Compose
	}
	if m.Layer.Hidden() {
		flags = 2
	}
	b = append(w.appendKey(b, keyOf(compose)), l.opacity, 0, flags, 0)
	details := w.details(l, number)
	l.record = append(w.order.AppendUint32(b, uint32(len(details))), details...)
	return nil
}

// details returns the mask, the name and the other information of a layer.
//
// Parameters:
//   - l, number: refer to [writer.packLayer].
func (w *writer) details(l *layerWriter, number int) []byte {
	var b []byte
	if m := l.mask; m == nil {
		b = w.order.AppendUint32(b, 0)
	} else {
		b = w.appendBox(w.order.AppendUint32(b, 20), m)
		background, flags := raster.To8(m.Background.Red), byte(0)
		if m.Layer.Hidden() {
			flags = maskDisabled
		}
		b = append(b, background, flags, 0, 0)
	}
	b = w.order.AppendUint32(b, 0) // There are no blending ranges.
	name, found := l.image.Properties.Get("label")
	if !found {
		name = "L" + strconv.Itoa(number)
	}
	name = name[:min(len(name), maxName)]
	b = append(append(b, byte(len(name))), name...)
	b = append(b, make([]byte, 3-len(name)%4)...)
	info, _ := l.image.Profiles.Get(additionalInfo)
	choice, _ := w.Defines.Get(additionalInfo)
	// The information can be from a file with a different order of the bytes. The names of its parts show this.
	if mark := w.appendKey(nil, blockMark); bytes.HasPrefix(info, mark) {
		b = append(b, selectInfo(slices.Clone(info), choice)...)
	}
	return b
}
