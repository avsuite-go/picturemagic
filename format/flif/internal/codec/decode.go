// Copyright 2010-2016 Jon Sneyers and Pieter Wuille
// Copyright 2026 The PictureMagic authors
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from flif-dec.cpp in FLIF 0.3.

package codec

import (
	"bytes"
	"fmt"
	"math"
	"strconv"

	"github.com/avsuite-go/picturemagic/format"
)

const (
	mark         = "FLIF"
	archiveMark  = "!<arch>\n"
	archiveEntry = 60 // The size of a header in an archive.
	archiveName  = "__image.flif/"
	maxFrames    = 50000
)

// file reads the header of a file.
type file struct {
	data []byte
	bad  bool // The data are not sufficient.
}

// next returns the next bytes. If there are not sufficient bytes, it returns an empty slice.
//
// Parameters:
//   - n: the number of bytes.
func (f *file) next(n int) []byte {
	if n < 0 || n > len(f.data) {
		f.bad, f.data = true, nil
		return nil
	}
	part := f.data[:n]
	f.data = f.data[n:]
	return part
}

// byte returns the next byte, or 0.
func (f *file) byte() int {
	if b := f.next(1); len(b) > 0 {
		return int(b[0])
	}
	return 0
}

// number returns a number with 7 bits in each byte.
func (f *file) number() int {
	v := 0
	for v < math.MaxInt32 {
		b := f.byte()
		v = v<<7 | b&127
		if b < 128 {
			return v
		}
	}
	f.bad = true
	return 0
}

// skipArchive finds the picture in an archive, which can also have other files.
func (f *file) skipArchive() {
	if !bytes.HasPrefix(f.data, []byte(archiveMark)) {
		return
	}
	f.next(len(archiveMark))
	for !f.bad {
		header := f.next(archiveEntry)
		if bytes.HasPrefix(header, []byte(archiveName)) || f.bad {
			return
		}
		size, err := strconv.Atoi(string(bytes.TrimSpace(header[48:58])))
		if err != nil || size < 0 {
			f.bad = true
			return
		}
		f.next(size + size&1)
	}
}

// Decode reads a file.
//
// Parameters:
//   - data: the file.
//   - quality: the reader stops when it has this percentage of the pixels. It gives approximate values to the others.
//   - reserve: tells if the images are not too large. Its parameters are the number of images, their width, their height and the number of
//     channels.
func Decode(data []byte, quality int, reserve func(count, width, height, channels int) error) (*Movie, error) {
	f := &file{data: data}
	f.skipArchive()
	if string(f.next(len(mark))) != mark {
		return nil, invalid("header")
	}
	o, m := &options{quality: int64(quality)}, &Movie{}
	kind, depth := f.byte()-' ', f.byte()
	animated := kind > 47
	if animated {
		kind -= 32
	}
	o.interlaced = kind/16 == 2
	channels := kind % 16
	m.Width, m.Height = f.number()+1, f.number()+1
	count := 1
	if animated {
		count = f.number() + 2
	}
	if f.bad || kind/16 != 1 && kind/16 != 2 || channels != 1 && channels != 3 && channels != 4 || depth < '0' || depth > '2' {
		return nil, invalid("header")
	}
	if err := m.readChunks(f); err != nil {
		return nil, err
	}
	if count > maxFrames {
		return nil, fmt.Errorf("%d frames: %w", count, format.ErrLimit)
	}
	if err := reserve(count, m.Width, m.Height, channels); err != nil {
		return nil, err
	}
	c := newReader(f.data)
	m.Max = 255
	switch depth {
	case '0':
		m.Max = 0
		for range channels {
			m.Max = max(m.Max, 1<<c.uniform(1, 16, 0)-1)
		}
	case '2':
		m.Max = 65535
	}
	m.makeFrames(count, channels)
	return m, m.decode(c, o)
}

// readChunks reads the metadata.
//
// Parameters:
//   - f: the file.
func (m *Movie) readChunks(f *file) error {
	m.Chunks = map[string][]byte{}
	for !f.bad {
		first := f.byte()
		if first == 0 {
			break
		}
		name := string(byte(first)) + string(f.next(3))
		switch {
		case first < ' ', first <= 'Z' && !f.bad:
			return fmt.Errorf("data of a newer format: %w", format.ErrUnsupported)
		}
		m.Chunks[name] = f.next(f.number())
	}
	if f.bad {
		return invalid("metadata")
	}
	return nil
}

// makeFrames makes empty frames.
//
// Parameters:
//   - count: the number of frames.
//   - channels: the number of planes.
func (m *Movie) makeFrames(count, channels int) {
	m.setRanges(channels)
	for range count {
		f := &Frame{}
		for range channels {
			f.Planes = append(f.Planes, make([]int32, m.Width*m.Height))
		}
		m.reset(f)
		m.Frames = append(m.Frames, f)
	}
}

// setRanges gives the full range to all planes.
//
// Parameters:
//   - channels: the number of planes.
func (m *Movie) setRanges(channels int) {
	ranges := make(fixed, channels)
	for p := range ranges {
		ranges[p].high = m.Max
	}
	m.colors = ranges
}

// reset gives all pixels of a frame to its shape.
//
// Parameters:
//   - f: the frame.
func (m *Movie) reset(f *Frame) {
	f.same, f.begin, f.end = -1, make([]int32, m.Height), make([]int32, m.Height)
	for y := range f.end {
		f.end[y] = int32(m.Width)
	}
}

// decode reads the data after the header.
//
// Parameters:
//   - c: the coder.
//   - o: the options.
func (m *Movie) decode(c *coder, o *options) error {
	hidden := m.channels() > alpha && c.flag(false)
	m.hidden = hidden
	if err := m.codeSettings(c, o); err != nil {
		return err
	}
	if err := m.readTransforms(c); err != nil {
		return err
	}
	if err := m.codePixels(c, o); err != nil {
		return err
	}
	return m.finish(c, hidden)
}

// finish changes the values of the planes back, and codes the checksum.
//
// Parameters:
//   - c: the coder.
//   - hidden: the colors of transparent pixels are not in the file.
func (m *Movie) finish(c *coder, hidden bool) error {
	complete := m.ready >= m.total
	for len(m.transforms) > 0 {
		m.undoLast()
	}
	m.hidden = hidden
	if complete && c.flag(true) {
		return m.codeChecksum(c)
	}
	return nil
}

// codePixels codes the predictor for the hidden pixels and all pixels.
//
// Parameters:
//   - c: the coder.
//   - o: the options.
func (m *Movie) codePixels(c *coder, o *options) error {
	r := m.all(alpha)
	if m.hidden && r.low <= 0 && o.interlaced {
		m.invisible = c.uniform(0, 2, m.invisible)
	}
	m.hidden = m.hidden && r.low <= 0 && r.high > 0 // Alpha has no special function if it is always 0 or never 0.
	m.makeConstant()
	m.total = m.count()
	return m.codeMain(c, o)
}
