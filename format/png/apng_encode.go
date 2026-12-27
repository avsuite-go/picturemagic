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

package png

import (
	"io"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

// encodeFrames writes an APNG file. It is the function [format.Format.Encode]. One image gives a usual PNG file.
//
// Each frame after the first one has only the area that is different from the image before it, and replaces the pixels there. All
// frames have the same type, depth and palette, because the format permits only one header.
func encodeFrames(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if err := checkDefines(o); err != nil {
		return err
	}
	s := parseSettings(images[0], o)
	list, err := completeImages(images)
	if err != nil {
		return err
	}
	if len(list) == 1 {
		return encode(w, list, o)
	}
	p, readers, err := planImages(list, &s)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, signature); err != nil {
		return err
	}
	e := encoder{chunkWriter: chunkWriter{w: w}, m: list[0], settings: &s, plan: p}
	e.metadata()
	e.chunk("acTL", put32(uint32(len(list)), uint32(max(0, min(images[0].Animation.Iterations, math.MaxInt32)))))
	areas := make([]box, len(list))
	areas[0] = box{right: p.width, bottom: p.height}
	data := compressAll(len(list), func(w io.Writer, i int) error {
		if i == 0 {
			return p.rows(readers[0], &s).compress(w)
		}
		areas[i] = changed(list[i-1], list[i])
		m, err := areas[i].cut(list[i])
		if err != nil {
			return err
		}
		part := *p
		part.width, part.height = m.Width(), m.Height()
		r := newPixelReader(m, readers[i].round)
		return part.rows(&r, &s).compress(w)
	})
	number := uint32(0)
	next := func() []byte {
		number++
		return put32(number - 1)
	}
	noDelay := !slices.ContainsFunc(images, func(m *raster.Image) bool { return m.Animation.Delay > 0 })
	for i, m := range images {
		file := <-data[i]
		if e.err == nil {
			e.err = file.err
		}
		if e.err != nil {
			continue // Receive the other results, because their goroutines wait for this.
		}
		a, delay := areas[i], delayData(&m.Animation)
		if noDelay {
			delay = put16(1, 25) // ImageMagick does this, because 25 images in a second are usual.
		}
		// The last two values tell that the area stays for the next image, and that it replaces the pixels.
		e.chunk("fcTL", next(), put32(uint32(a.width()), uint32(a.height()), uint32(a.left), uint32(a.top)), delay, []byte{0, 0})
		for part := range slices.Chunk(file.data, partSize) {
			if i == 0 {
				e.chunk("IDAT", part)
			} else {
				e.chunk("fdAT", next(), part)
			}
		}
	}
	e.chunk("IEND")
	return e.err
}

// completeImages returns images that have the same size and the same channels, and a color space that a file can have.
//
// If each image is as large as the page, the images do not change. If not, they are the layers of an animation, and the function
// combines them.
func completeImages(images []*raster.Image) ([]*raster.Image, error) {
	list := make([]*raster.Image, len(images))
	complete, hasAlpha, hasColor := true, false, false
	for i, m := range images {
		var err error
		if list[i], err = prepare(m, &settings{}); err != nil {
			return nil, err
		}
		size := raster.Page{Width: images[0].Width(), Height: images[0].Height()}
		complete = complete && m.Width() == size.Width && m.Height() == size.Height && pageOf(m) == size
		hasAlpha = hasAlpha || m.Has(raster.Alpha)
		hasColor = hasColor || list[i].Has(raster.Green)
	}
	if len(list) == 1 {
		return list, nil
	}
	arrange := func() (err error) {
		for i := range list {
			if list[i], err = list[i].Direct(hasAlpha, hasColor); err != nil {
				return err
			}
		}
		return nil
	}
	if err := arrange(); err != nil || complete {
		return list, err
	}
	var err error
	if list, err = layers.Coalesce(list); err != nil {
		return nil, err
	}
	for _, m := range list {
		hasAlpha = hasAlpha || m.Has(raster.Alpha) // A disposed area is transparent.
	}
	return list, arrange()
}

// delayData returns the delay as a fraction of a second. The file has 16 bits for each part of the fraction. If they are not
// sufficient, the result is the nearest delay.
func delayData(a *raster.Animation) []byte {
	delay, ticks := max(a.Delay, 0), max(a.Ticks, 1)
	divisor := delay
	for rest := ticks; rest != 0; {
		divisor, rest = rest, divisor%rest
	}
	delay, ticks = delay/divisor, ticks/divisor
	if max(delay, ticks) > math.MaxUint16 {
		seconds := float64(delay) / float64(ticks)
		most := math.Max(1, math.Floor(math.MaxUint16/math.Max(seconds, 1)))
		delay, ticks = int(math.Min(math.Round(seconds*most), math.MaxUint16)), int(most)
	}
	return put16(uint16(delay), uint16(ticks))
}
