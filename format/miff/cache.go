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

// Changed: ported to Go from coders/mpc.c and from PersistPixelCache in MagickCore/cache.c in ImageMagick 7.1.2-39.

package miff

import (
	"bufio"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the values at the start of each header in an MPC file. The signature is a number that ImageMagick calculates from its version
// and from the type of its samples. The port writes the number of the usual version for 64-bit computers, which has the same samples.
const (
	cacheIdentifier = "MagickPixelCache"
	cacheSignature  = "762599890"
)

// cacheExtension is the extension of the second file, which has the samples.
const cacheExtension = ".cache"

// These are the number of bytes of a sample, and the number to which the start of each image in the second file is a multiple.
const (
	sampleSize = 4
	pageSize   = 4096
)

// These errors tell why the second file cannot be used.
var (
	errNoCache   = errors.New("the format MPC needs a file name, because it has two files")
	errSignature = errors.New("a different version of the program wrote the file")
)

// init registers the formats. CACHE is only the name of the second file.
func init() {
	const description = "Magick Pixel Cache image format"
	format.Register(
		&format.Format{Name: "MPC", Description: description, Detect: begins(cacheIdentifier), Decode: decodeCache, Encode: encodeCache},
		&format.Format{Name: "CACHE", Module: "MPC", Description: description, PrefixOnly: true, Hidden: true},
	)
}

// decodeCache reads all images of an MPC file. It is the function [format.Format.Decode].
func decodeCache(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if o.Beside == nil {
		return nil, errNoCache
	}
	cache, err := o.Beside(cacheExtension)
	if err != nil {
		return nil, err
	}
	return readAll(s, cacheIdentifier, func(h *header) (*raster.Image, error) {
		if h.signature != cacheSignature {
			return nil, errSignature
		}
		h.readProfiles(s)
		depth := h.depth
		h.depth = min(wholeDepth(depth), 16) // This is the largest depth of the palette.
		palette, err := h.readPalette(s)
		if err != nil {
			return nil, err
		}
		h.depth = depth
		channels := len(h.space.Channels()) + 2 // This is the largest number.
		if h.width > math.MaxInt/sampleSize/2/channels/h.height || h.width > len(cache)/sampleSize/h.height {
			return nil, errPixels
		}
		m, err := h.newImage(palette, o)
		if err != nil {
			return nil, err
		}
		m.Type = h.kind
		if len(m.Pix)*sampleSize > len(cache) {
			return nil, errPixels
		}
		n := len(m.Pix) / m.Height()
		parallel.Rows(m.Height(), func(y, end int) {
			for i := y * n; i < end*n; i++ {
				m.Pix[i] = math.Float32frombits(binary.LittleEndian.Uint32(cache[i*sampleSize:]))
			}
		})
		size := len(m.Pix) * sampleSize
		cache = cache[min(size+pageSize-size%pageSize, len(cache)):]
		return m, checkNumbers(m)
	})
}

// checkNumbers returns an error if a pixel has the number of a color that is not in the palette.
//
// Parameters:
//   - m: the image.
func checkNumbers(m *raster.Image) error {
	index, n := m.Offset(raster.Index), len(m.Channels())
	if index < 0 {
		return nil
	}
	var wrong atomic.Bool
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end && !wrong.Load(); y++ {
			row := m.Row(y)
			for i := index; i < len(row); i += n {
				if !(row[i] >= 0 && row[i] < float32(len(m.Palette))) { // A sample that is not a number is also wrong.
					wrong.Store(true)
				}
			}
		}
	})
	if wrong.Load() {
		return errNumber
	}
	return nil
}

// encodeCache writes an MPC file and its second file. It is the function [format.Format.Encode].
func encodeCache(out io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if o.Beside == nil {
		return errNoCache
	}
	file := bufio.NewWriter(out)
	var cache []byte
	end := 0 // The end of the last image, which has no empty bytes after it.
	for i, m := range images {
		w := &writer{Writer: file, Image: m, isCache: true, compression: cmp.Or(o.Compression, m.Compression), quality: m.Quality}
		w.palette = m.Has(raster.Index) && len(m.Palette) > 0
		w.channels = append(w.channels, m.Space.Channels()...)
		if m.Has(raster.Alpha) {
			w.channels = append(w.channels, raster.Alpha)
		}
		if w.palette {
			w.channels = append(w.channels, raster.Index)
		}
		w.header(i, len(images))
		w.writeProfiles()
		if w.palette {
			w.writePalette(min(wholeDepth(m.Depth), 16))
		}
		cache = append(cache, w.samples()...)
		end = len(cache)
		cache = append(cache, make([]byte, pageSize-end%pageSize)...) // As in ImageMagick, there is always one empty byte or more.
	}
	if err := file.Flush(); err != nil {
		return err
	}
	if err := o.Beside(cacheExtension, cache[:end]); err != nil {
		return fmt.Errorf("the second file: %w", err)
	}
	return nil
}

// samples returns the samples of the image as they are in the memory of ImageMagick.
func (w *writer) samples() []byte {
	n, parts := len(w.Channels()), len(w.channels)
	data := make([]byte, w.Width()*w.Height()*parts*sampleSize)
	parallel.Rows(w.Height(), func(y, end int) {
		for ; y < end; y++ {
			row, to := w.Row(y), data[y*w.Width()*parts*sampleSize:]
			for i, c := range w.channels {
				from := w.Offset(c)
				for x := range w.Width() {
					binary.LittleEndian.PutUint32(to[(x*parts+i)*sampleSize:], math.Float32bits(row[x*n+from]))
				}
			}
		}
	})
	return data
}
