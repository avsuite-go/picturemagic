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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/codec"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/ifd"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxBlockSize is the number of bytes that a strip or a tile can always have. A larger block must not be much larger than the
// image, because a small damaged file can give a large size.
const maxBlockSize = 1 << 28

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	f, err := ifd.Open(s.Next(s.Left()))
	if err != nil {
		return nil, err
	}
	var images []*raster.Image
	visited := map[uint64]bool{}
	for offset := f.First; offset != 0; {
		if visited[offset] {
			return nil, corrupt("the list of the directories")
		}
		visited[offset] = true
		d, err := f.Directory(offset)
		if err != nil {
			return nil, err
		}
		ignoreTags(d, &o.Defines)
		offset = d.Next
		// A directory after the first one can have other information, such as the origin of the file.
		if len(images) > 0 && d.Find(tagWidth) == nil && d.Find(tagHeight) == nil {
			if visited[offset] {
				break
			}
			continue
		}
		m, err := readImage(f, d, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
	if len(images) == 0 {
		return nil, corrupt("the list of the directories")
	}
	if len(images) == 1 {
		images = append(images, readLayers(images[0], o)...)
	}
	return images, nil
}

// ignoreTags removes the tags that the caller does not want.
//
// Parameters:
//   - d: the directory.
//   - defines: the settings. The setting "tiff:ignore-tags" has the numbers of the tags, with commas between them.
func ignoreTags(d *ifd.Directory, defines *raster.Properties) {
	list, _ := defines.Get("tiff:ignore-tags")
	for text := range strings.SplitSeq(list, ",") {
		if id, err := strconv.ParseUint(strings.TrimSpace(text), 10, 16); err == nil {
			d.Tags = slices.DeleteFunc(d.Tags, func(t ifd.Tag) bool { return uint64(t.ID) == id })
		}
	}
}

// readImage reads one image.
//
// Parameters:
//   - f: the file.
//   - d: the directory of the image.
//   - o: the options.
func readImage(f *ifd.File, d *ifd.Directory, o *format.DecodeOptions) (*raster.Image, error) {
	p, err := newPage(f, d)
	if err != nil {
		return nil, err
	}
	l, err := newLoader(p, &o.Defines)
	if err != nil {
		return nil, err
	}
	if err := p.checkSize(); err != nil {
		return nil, err
	}
	if l.image, err = o.NewImage(p.width, p.height, l.space, l.more...); err != nil {
		return nil, err
	}
	readMetadata(l.image, p, &o.Defines)
	l.image.Depth, l.image.Type = p.bits, l.imageType()
	if l.hasAlpha() {
		l.image.Properties.Set("tiff:alpha", l.alphaName)
	}
	if err := l.load(); err != nil {
		return nil, err
	}
	return l.image, nil
}

// checkSize tells if the number of bytes in the file is sufficient for the image. It also examines the compression.
func (p *page) checkSize() error {
	var packed, size int64
	limit := int64(p.file.Size())
	for i, n := range p.counts {
		packed += int64(min(n, uint64(limit)))
		size += int64(p.size(p.blockWidth, p.rows(i)))
	}
	block := int64(p.size(p.blockWidth, p.blockHeight))
	if block > maxBlockSize && block/4 > int64(p.size(p.width, p.height)) {
		return format.ErrLimit
	}
	return codec.Check(p.method, min(packed, limit), size)
}

// block returns the description of the strips or the tiles for the decoder.
func (p *page) block() *codec.Block {
	b := &codec.Block{
		Method:    p.method,
		Predictor: integer(p.dir, tagPredictor, 1),
		Width:     p.blockWidth,
		Samples:   p.blockSamples(),
		Bits:      p.bits,
		Float:     p.format == formatFloat,
		RowBytes:  p.rowBytes(),
		BigEndian: p.file.BigEndian(),
		Reversed:  integer(p.dir, tagFillOrder, 1) == 2,
		TwoRows:   integer(p.dir, tagGroup3Options, 0)&1 != 0,
		Luminance: p.photometric == photoLogL,
	}
	b.JPEG.ToRGB = p.toRGB
	if t := p.dir.Find(tagJPEGTables); t != nil {
		b.JPEG.Tables = t.Data
	}
	if t := p.dir.Find(tagLercParameters); t != nil {
		extra, _ := t.Integer(1)
		b.LERC.Extra = uint32(extra)
	}
	b.LERC.Alpha = !p.separate && len(p.extras) > 0 && p.extras[len(p.extras)-1] == extraUnassociated
	if p.isLog() {
		b.Bits, b.Float = 8, false
	}
	return b
}

// load reads all blocks in parallel, and then completes the pixels.
func (l *loader) load() error {
	b := l.block()
	failures := make([]error, len(l.offsets))
	var buffers sync.Pool // The rows of samples for each goroutine.
	parallel.Tasks(len(l.offsets), func(i int) {
		src := l.file.Range(l.offsets[i], l.counts[i])
		if len(src) == 0 {
			failures[i] = corrupt("strip " + strconv.Itoa(i))
			return
		}
		dst := make([]byte, l.size(l.blockWidth, l.rows(i)))
		if failures[i] = b.Decode(dst, src); failures[i] != nil {
			return
		}
		row, _ := buffers.Get().([]float32)
		if row == nil {
			row = make([]float32, l.blockWidth*l.blockSamples())
		}
		plane, position := i/(l.across()*l.down()), i%(l.across()*l.down())
		l.put(dst, row, position%l.across()*l.blockWidth, position/l.across()*l.blockHeight, plane)
		buffers.Put(row) //nolint:staticcheck // A slice in a pool costs one small allocation for each block.
	})
	if err := errors.Join(failures...); err != nil {
		return err
	}
	l.finish()
	return nil
}
