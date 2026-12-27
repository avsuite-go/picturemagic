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

// Changed: ported to Go from coders/xcf.c in ImageMagick 7.1.2-39.
// Changed: ported to Go from coders/dcm.c in ImageMagick 7.1.2-39.

package dcm

import (
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jp2"  // For the frames.
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the frames.
	"github.com/avsuite-go/picturemagic/raster"
)

// files reads the frames that are JPEG or JPEG 2000 files.
func (r *reader) files() error {
	if err := r.table(); err != nil {
		return err
	}
	name := "JPEG"
	if r.compression == raster.CompressionJPEG2000 {
		name = "J2K"
	}
	for range r.frames {
		t, length := r.tag(), int(r.Little32())
		switch {
		case length > len(r.data) || r.Short():
			return corrupt("the end of the file is missing")
		case t == tagSequenceEnd:
			return nil
		case t != tagItem:
			return corrupt("the start of a frame")
		}
		data, err := r.fragments(length)
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return nil
		}
		images, err := format.Find(name).Decode(format.NewSource(data), r.o)
		if err != nil {
			return err
		}
		for name, value := range r.properties.All {
			images[0].Properties.Set(name, value)
		}
		r.images = append(r.images, images...)
	}
	return nil
}

// fragments reads all parts of a frame.
//
// Parameters:
//   - length: the number of bytes of the first part.
func (r *reader) fragments(length int) ([]byte, error) {
	var data []byte
	for {
		part := r.Next(length)
		if part == nil {
			return nil, corrupt("the end of the file is missing")
		}
		data = append(data, part...)
		if n := len(data); n >= 2 && isEnd(data[n-2:]) || n >= 3 && isEnd(data[n-3:]) {
			return data, nil
		}
		start := r.tell()
		t := r.tag()
		length = int(r.Little32())
		if r.Short() || t != tagItem || length > len(r.data) || len(data) > 0 && isStart(r.data[r.tell():][:min(length, r.Left())]) {
			r.seek(start)
			return data, nil
		}
	}
}

// isEnd tells if data starts with the marker for the end of a JPEG or JPEG 2000 file.
func isEnd(data []byte) bool { return data[0] == 0xff && data[1] == 0xd9 }

// isStart tells if data starts as a JPEG file or a JPEG 2000 file.
func isStart(data []byte) bool {
	return len(data) >= 4 && data[0] == 0xff && data[2] == 0xff && (data[1] == 0xd8 || data[1] == 0x4f && data[3] == 0x51)
}
