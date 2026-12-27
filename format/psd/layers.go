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
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// The numbers of the channels in the file that are not colors.
const (
	alphaID = -1
	maskID  = -2
)

// The flags of a mask.
const (
	maskRelative = 1 << iota // The position is relative to the layer.
	maskDisabled
)

// layer has the information of a layer before the reader reads its samples.
type layer struct {
	page     raster.Page // The size and the position.
	channels []channel
	key      string // The method for the colors.
	opacity  uint8
	hidden   bool
	mask     mask
	name     string
	info     []byte // The parts that ImageMagick does not know.

	start int // The position of the samples in the file.
	image *raster.Image
}

// channel is the place of one channel of a layer.
type channel struct{ id, size int }

// mask has the information of the opacity mask of a layer.
type mask struct {
	page       raster.Page
	background uint8 // The value outside of the area.
	flags      uint8
}

// layerReader reads the layers of a file.
type layerReader struct {
	reader
	document
	*format.DecodeOptions
	base     *raster.Image // The image that gives the layers their color space, palette and metadata.
	alpha    bool          // The full picture has an alpha channel, and thus also all layers.
	keepMask bool          // The caller wants the masks.
}

// ReadLayers reads the layers from the tag 37724 of a TIFF file. A damaged layer gives an error, and there are then no layers.
//
// Parameters:
//   - data: the contents of the tag after one of the keys "Layr", "Lr16" and "Lr32". They start with a size.
//   - m: the image of the file. The layers get its color space, depth, palette and metadata. It does not change.
//   - littleEndian: the order of the bytes in the file.
//   - o: the options.
func ReadLayers(data []byte, m *raster.Image, littleEndian bool, o *format.DecodeOptions) ([]*raster.Image, error) {
	d := documentOf(m)
	switch d.depth {
	case 1, 8, 16, 32:
	default:
		return nil, fmt.Errorf("layers with %d bits: %w", d.depth, format.ErrUnsupported)
	}
	return newLayerReader(reader{data: data, order: orderOf(littleEndian)}, d, m, o).read()
}

// newLayerReader returns a reader for layers.
//
// Parameters:
//   - r: the file at the position of the layers.
//   - d: the properties of the file.
//   - base: refer to [layerReader].
//   - o: the options.
func newLayerReader(r reader, d document, base *raster.Image, o *format.DecodeOptions) *layerReader {
	return &layerReader{reader: r, document: d, DecodeOptions: o, base: base, alpha: base.Has(raster.Alpha),
		keepMask: format.Enabled(&o.Defines, "psd:preserve-opacity-mask")}
}

// find moves to the first layer and returns the number of layers. It also finds out if the full picture has an alpha channel. The
// second result is false if the file has no layers.
func (r *layerReader) find() (count int, found bool) {
	if r.size() == 0 { // Files with more than 8 bits have the layers in a separate block.
		r.uint32()
		if r.key() != blockMark {
			return 0, false
		}
		key := r.key()
		if key == "Mt16" || key == "Mt32" || key == "Mtrn" {
			if r.size() != 0 {
				return 0, false
			}
			r.alpha = true
			if r.key() != blockMark {
				return 0, false
			}
			key = r.key()
		}
		if key != "Lr16" && key != "Lr32" || r.size() == 0 {
			return 0, false
		}
	}
	if count = r.int16(); count < 0 {
		count, r.alpha = -count, true
	}
	return count, true
}

// read returns the layers from the bottom to the top. A layer without pixels is not in the result.
func (r *layerReader) read() ([]*raster.Image, error) {
	count, found := r.find()
	if !found {
		return nil, nil
	}
	if count == 0 {
		return nil, corrupt("the number of layers")
	}
	var list []*layer
	for range count {
		l, err := r.record()
		if err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	position := r.at
	for _, l := range list {
		l.start = position
		for _, c := range l.channels {
			position += c.size
		}
		if position < 0 || position > len(r.data) {
			return nil, corrupt("the size of a layer")
		}
	}
	list = slices.DeleteFunc(list, func(l *layer) bool { return l.page.Width == 0 || l.page.Height == 0 })
	for _, l := range list {
		if err := r.allocate(l); err != nil {
			return nil, err
		}
	}
	failures, images := make([]error, len(list)), make([]*raster.Image, len(list))
	parallel.Tasks(len(list), func(i int) {
		failures[i] = r.load(list[i])
		images[i] = list[i].image
	})
	return images, cmp.Or(failures...)
}

// record reads the information of a layer.
func (r *layerReader) record() (*layer, error) {
	l := &layer{}
	var ok bool
	if l.page, ok = r.box(); !ok {
		return nil, corrupt("the size of a layer")
	}
	if l.page.Width > maxLargeSide || l.page.Height > maxLargeSide {
		return nil, format.ErrLimit
	}
	count := r.uint16()
	if count > maxChannels {
		return nil, corrupt("the number of channels")
	}
	for range count {
		l.channels = append(l.channels, channel{r.int16(), r.size()})
	}
	if r.short || !r.isComplete(l) {
		return nil, corrupt("the channels of a layer")
	}
	if r.key() != blockMark {
		return nil, corrupt("the start of the method of a layer")
	}
	l.key = r.key()
	l.opacity = r.byte()
	r.byte() // The clipping has no effect in ImageMagick.
	l.hidden = r.byte()&2 != 0
	r.byte()
	if size := r.uint32(); size > 0 {
		end := r.at + size
		if err := r.details(l, end); err != nil {
			return nil, err
		}
	}
	if r.short {
		return nil, corrupt("the end of the file")
	}
	return l, nil
}

// box reads the position of an area. The second result is false if the size is negative.
func (r *layerReader) box() (raster.Page, bool) {
	top, left, bottom, right := r.int32(), r.int32(), r.int32(), r.int32()
	return raster.Page{X: left, Y: top, Width: right - left, Height: bottom - top}, right >= left && bottom >= top
}

// isComplete tells if a layer has a channel for each color component, and if the sizes of the channels are possible.
func (r *layerReader) isComplete(l *layer) bool {
	if l.page.Width == 0 || l.page.Height == 0 {
		return true
	}
	for _, c := range l.channels {
		if c.size < 2 || c.size >= len(r.data) {
			return false
		}
	}
	for id := range min(r.colors, 4) {
		if !slices.ContainsFunc(l.channels, func(c channel) bool { return c.id == id }) {
			return false
		}
	}
	return true
}

// details reads the mask, the name and the other information of a layer.
//
// Parameters:
//   - l: the layer.
//   - end: the position after the information.
func (r *layerReader) details(l *layer, end int) error {
	if size := r.uint32(); size > 0 {
		if size < 18 {
			return corrupt("the mask of a layer")
		}
		after := r.at + size
		l.mask.page, _ = r.box()
		l.mask.background, l.mask.flags = r.byte(), r.byte()
		if l.mask.flags&maskRelative == 0 {
			l.mask.page.X -= l.page.X
			l.mask.page.Y -= l.page.Y
		}
		r.next(after - r.at)
	}
	r.next(r.uint32()) // The blending ranges.
	start := r.at
	l.name, _, _ = strings.Cut(string(r.next(int(r.byte()))), "\x00")
	r.next((4 - (r.at-start)%4) % 4)
	if r.short || r.at > end {
		return corrupt("the information of a layer")
	}
	if l.info = r.next(end - r.at); r.short {
		return corrupt("the information of a layer")
	}
	if name, found := unicodeName(l.info); found {
		l.name = name
	}
	return nil
}

// allocate makes the image of a layer.
func (r *layerReader) allocate(l *layer) error {
	width, height := l.page.Width, l.page.Height
	for _, c := range l.channels {
		// The compression can make the data at most 1032 times smaller. A larger factor is an attack.
		if c.id >= 0 && c.id < r.colors && height*rowSize(width, r.depth)/1032 > c.size {
			return corrupt("the size of a layer")
		}
	}
	channels := len(r.base.Channels())
	hasAlpha := r.alpha || l.opacity != 255 || slices.ContainsFunc(l.channels, func(c channel) bool { return c.id == alphaID })
	if hasAlpha && !r.base.Has(raster.Alpha) {
		channels++
	}
	err := r.Reserve(1, width, height, channels)
	if err != nil {
		return err
	}
	var more []raster.Channel
	if hasAlpha {
		more = append(more, raster.Alpha)
	}
	if r.mode == modeIndexed {
		more = append(more, raster.Index)
	}
	if l.image, err = raster.New(width, height, r.base.Space, more...); err != nil {
		return err
	}
	m := l.image
	m.Depth, m.Palette, m.Metadata = r.base.Depth, slices.Clone(r.base.Palette), r.base.Metadata.Clone()
	m.Page = l.page
	m.Properties.Set("label", l.name)
	if len(l.info) > 0 {
		m.SetProfile(additionalInfo, l.info)
	}
	m.Layer = l.information()
	return nil
}

// information returns the values that ImageMagick keeps with a layer.
func (l *layer) information() *raster.Layer {
	info, visible := &raster.Layer{Compose: methodOf(l.key)}, 1
	if l.hidden {
		info.Compose, visible = "None", 0
	}
	info.Settings.Set("psd:layer.x", strconv.Itoa(l.page.X))
	info.Settings.Set("psd:layer.y", strconv.Itoa(l.page.Y))
	info.Settings.Set(layerOpacity, strconv.Itoa(257*int(l.opacity)))
	info.Settings.Set("psd:layer.visible", strconv.Itoa(visible))
	return info
}

// load reads the samples of a layer. Several goroutines can call it for different layers.
func (r *layerReader) load(l *layer) error {
	m, file := l.image, r.reader
	var planes []target
	var cover *plane
	position := l.start
	for _, c := range l.channels {
		file.at = position
		position += c.size
		width, height, isMask := l.page.Width, l.page.Height, c.id == maskID
		if isMask {
			width, height = l.mask.page.Width, l.mask.page.Height
			if l.mask.flags > 2 || l.mask.flags&maskDisabled != 0 && !r.keepMask || width < 1 || height < 1 {
				continue
			}
		}
		offset := r.offset(m, c.id)
		if offset < 0 && !isMask {
			continue
		}
		method := file.uint16()
		p, err := file.readPlane(width, height, r.sampleBits(r.base), method, c.size-2)
		if err != nil {
			return err
		}
		m.Compression = compressions[method]
		if isMask {
			cover = p
		} else {
			planes = append(planes, target{p, offset})
		}
	}
	if err := r.store(m, planes); err != nil {
		return err
	}
	r.applyOpacity(l, planes)
	if cover != nil {
		return r.applyMask(l, cover)
	}
	return nil
}

// applyOpacity completes the samples of a layer: it adds the alpha channel if the file has none, applies the opacity, and inverts the
// inks.
//
// Parameters:
//   - l: the layer.
//   - planes: the channels that the file has.
func (r *layerReader) applyOpacity(l *layer, planes []target) {
	m := l.image
	alpha := m.Offset(raster.Alpha)
	fill := alpha >= 0 && !slices.ContainsFunc(planes, func(t target) bool { return t.offset == alpha })
	opacity := float64(raster.From8(l.opacity))
	if !fill && opacity == raster.Max && r.mode != modeCMYK {
		return
	}
	m.EachPixel(func(p []float32) {
		if fill {
			p[alpha] = raster.Max
		}
		if opacity != raster.Max {
			p[alpha] = float32(1.0 / raster.Max * float64(p[alpha]) * opacity)
		}
		if r.mode == modeCMYK {
			invert(p[:4])
		}
	})
}

// invert replaces each sample by its opposite. The files have the value 0 for full ink.
func invert(p []float32) {
	for i, v := range p {
		p[i] = raster.Max - v
	}
}

// applyMask multiplies the alpha channel of a layer by its mask. It also keeps the mask, if the user wants this.
//
// Parameters:
//   - l: the layer.
//   - p: the samples of the mask.
func (r *layerReader) applyMask(l *layer, p *plane) error {
	page := l.mask.page
	size := int64(4 * page.Width * page.Height)
	if limit := r.Limits.Memory; limit > 0 && size > limit { // The mask is only for a short time in memory.
		return format.ErrLimit
	}
	m, err := raster.New(page.Width, page.Height, raster.GRAY)
	if err != nil {
		return err
	}
	if err := r.store(m, []target{{p, 0}}); err != nil {
		return err
	}
	m.Depth, m.Page, m.Compression = r.base.Depth, page, l.image.Compression
	outside := float32(0)
	if l.mask.background != 0 {
		outside = raster.Max
	}
	m.Background = raster.Color{Red: outside, Green: outside, Blue: outside, Alpha: raster.Max}
	disabled := l.mask.flags&maskDisabled != 0
	if !disabled {
		multiplyMask(l.image, m, false)
	}
	if r.keepMask {
		m.Page.X += l.page.X
		m.Page.Y += l.page.Y
		m.Layer = &raster.Layer{}
		if disabled {
			m.Layer.Compose = "None"
		}
		l.image.Layer.Mask = m
	}
	return nil
}

// multiplyMask multiplies the alpha channel of an image by a mask, or divides it.
//
// Parameters:
//   - m: the image. The function does nothing if it has no alpha channel.
//   - mask: the mask. Its page has its position relative to the image, and its background color is the value outside of its area.
//   - divide: do the opposite operation, thus remove the effect of the mask. Where the mask is 0, alpha does not change.
func multiplyMask(m, mask *raster.Image, divide bool) {
	alpha, n := m.Offset(raster.Alpha), len(m.Channels())
	if alpha < 0 {
		return
	}
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			var covered []float32
			if from := y - mask.Page.Y; from >= 0 && from < mask.Height() {
				covered = mask.Row(from)
			}
			row := m.Row(y)
			for x := range m.Width() {
				factor := float64(mask.Background.Red)
				if from := x - mask.Page.X; from >= 0 && from < len(covered) {
					factor = float64(covered[from])
				}
				v := &row[x*n+alpha]
				if !divide {
					*v = float32(factor * (1.0 / raster.Max * float64(*v)))
				} else if factor > 0 {
					*v = float32(float64(*v) / factor * raster.Max)
				}
			}
		}
	})
}
