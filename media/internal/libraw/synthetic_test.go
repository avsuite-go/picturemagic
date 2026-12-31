// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

package libraw

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"slices"
)

// The types of the values in a TIFF directory of the tests.
type (
	rationals []uint32
	signed    []int32 // signed rationals
	offsets   []uint32
	pictures  []entry // a directory inside the directory
)

// entry is a tag of a TIFF directory. The type of the value selects the type in the file.
type entry struct {
	tag   uint16
	value any
}

// tiffFile makes a file with the structure of TIFF.
//
// Parameters:
//   - order: the byte order.
//   - magic: the number after the mark of the byte order, which is 42 in a usual file.
//   - data: the raw data. It starts at the position dataStart.
//   - tags: the tags of the first directory.
func tiffFile(order binary.ByteOrder, magic uint16, data []byte, tags []entry) []byte {
	const dataStart = rawStart
	b := make([]byte, 8, dataStart+len(data))
	copy(b, "II")
	if order == binary.BigEndian {
		copy(b, "MM")
	}
	order.PutUint16(b[2:], magic)
	first := uint32(0)
	b, first = appendDirectory(b, order, tags)
	order.PutUint32(b[4:], first)
	if len(b) > dataStart {
		panic("the tags of the test file are too long")
	}
	return append(b[:dataStart], data...)
}

// rawStart is the position of the raw data in the files of the tests.
const rawStart = 0x1000

// appendDirectory adds a directory and its values to a file, and gives the position of the directory.
//
// Parameters:
//   - b: the file.
//   - order: the byte order.
//   - tags: the tags. The function puts them in the correct sequence.
func appendDirectory(b []byte, order binary.ByteOrder, tags []entry) ([]byte, uint32) {
	tags = slices.Clone(tags)
	slices.SortStableFunc(tags, func(a, b entry) int { return int(a.tag) - int(b.tag) })
	out, _ := order.(binary.AppendByteOrder)
	directory := out.AppendUint16(nil, uint16(len(tags)))
	for _, t := range tags {
		var value []byte
		typ, count := uint16(0), 0
		switch v := t.value.(type) {
		case string:
			typ, count, value = 2, len(v)+1, append([]byte(v), 0)
		case []byte:
			typ, count, value = 1, len(v), v
		case int:
			typ, count, value = 4, 1, out.AppendUint32(nil, uint32(v))
		case uint16:
			typ, count, value = 3, 1, out.AppendUint16(nil, v)
		case []uint16:
			typ, count = 3, len(v)
			for _, n := range v {
				value = out.AppendUint16(value, n)
			}
		case offsets:
			typ, count = 4, len(v)
			for _, n := range v {
				value = out.AppendUint32(value, n)
			}
		case rationals:
			typ, count = 5, len(v)/2
			for _, n := range v {
				value = out.AppendUint32(value, n)
			}
		case signed:
			typ, count = 10, len(v)/2
			for _, n := range v {
				value = out.AppendUint32(value, uint32(n))
			}
		case pictures:
			var at uint32
			b, at = appendDirectory(b, order, v)
			typ, count, value = 4, 1, out.AppendUint32(nil, at)
		}
		directory = out.AppendUint16(directory, t.tag)
		directory = out.AppendUint16(directory, typ)
		directory = out.AppendUint32(directory, uint32(count))
		if len(value) > 4 {
			directory = out.AppendUint32(directory, uint32(len(b)))
			b = append(b, value...)
			b = append(b, make([]byte, len(b)&1)...)
		} else {
			directory = append(directory, append(value, 0, 0, 0, 0)[:4]...)
		}
	}
	directory = append(directory, 0, 0, 0, 0)
	return append(b, directory...), uint32(len(b))
}

// noise gives bytes that are the same in each run.
//
// Parameters:
//   - n: the number of bytes.
func noise(n int) []byte {
	b := make([]byte, n)
	r := rand.New(rand.NewPCG(1, uint64(n)))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// scene gives the samples of a color picture with smooth areas, edges, lines and some noise.
//
// Parameters:
//   - width, height: the size.
//   - top: the largest sample.
func scene(width, height, top int) (pixels [][3]uint16) {
	r := rand.New(rand.NewPCG(2, 3))
	for y := range height {
		for x := range width {
			v := [3]float64{0.2 + 0.6*float64(x)/float64(width), 0.3 + 0.4*float64(y)/float64(height), 0.5}
			if square(x-width/2)+square(y-height/2) < square(height/4) {
				v = [3]float64{0.9, 0.25, 0.15}
			}
			if (x+y)%16 < 2 {
				v[0], v[1] = v[0]/3, v[1]/2
			}
			var p [3]uint16
			for c := range p {
				p[c] = uint16(max(0, min(1, v[c]+0.02*r.NormFloat64())) * float64(top))
			}
			pixels = append(pixels, p)
		}
	}
	return pixels
}

// mosaic gives the samples of the scene behind color filters.
//
// Parameters:
//   - width, height: the size.
//   - top: the largest sample.
//   - pattern: the rows of the filters, with the numbers 0 to 2 for red, green and blue.
func mosaic(width, height, top int, pattern ...string) []uint16 {
	samples := make([]uint16, width*height)
	for i, p := range scene(width, height, top) {
		row := pattern[i/width%len(pattern)]
		samples[i] = p[row[i%width%len(row)]-'0']
	}
	return samples
}

// packed writes samples with any number of bits. Each row starts at a new byte.
//
// Parameters:
//   - samples: the samples.
//   - width: the number of samples in a row.
//   - bits: the number of bits.
func packed(samples []uint16, width, bits int) (b []byte) {
	for row := range slices.Chunk(samples, width) {
		buffer, n := uint64(0), 0
		for _, v := range row {
			buffer = buffer<<bits | uint64(v)
			for n += bits; n >= 8; n -= 8 {
				b = append(b, byte(buffer>>(n-8)))
			}
		}
		if n > 0 {
			b = append(b, byte(buffer<<(8-n)))
		}
	}
	return b
}

// words writes samples as numbers with 16 bits.
//
// Parameters:
//   - samples: the samples.
//   - order: the byte order.
func words(samples []uint16, order binary.AppendByteOrder) (b []byte) {
	for _, v := range samples {
		b = order.AppendUint16(b, v)
	}
	return b
}

// lossless compresses samples as a JPEG picture without loss. All differences use a table with codes of 5 bits.
//
// Parameters:
//   - samples: the samples.
//   - width: the number of samples of a row of the picture.
//   - bits: the number of bits of a sample.
//   - components: the number of components. A row has width/components pixels.
func lossless(samples []uint16, width, bits, components int) []byte {
	height, columns := len(samples)/width, width/components
	b := []byte{0xff, 0xd8, 0xff, 0xc4, 0, 19 + 17, 0, 0, 0, 0, 0, 17, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	for i := range 17 {
		b = append(b, byte(i))
	}
	b = append(b, 0xff, 0xc3, 0, byte(8+3*components), byte(bits), byte(height>>8), byte(height), byte(columns>>8), byte(columns), byte(components))
	for c := range components {
		b = append(b, byte(c+1), 0x11, 0)
	}
	b = append(b, 0xff, 0xda, 0, byte(6+2*components), byte(components))
	for c := range components {
		b = append(b, byte(c+1), 0)
	}
	b = append(b, 1, 0, 0)
	buffer, n := uint64(0), 0
	put := func(v, bits int) {
		buffer = buffer<<bits | uint64(v)&(1<<bits-1)
		for n += bits; n >= 8; n -= 8 {
			if b = append(b, byte(buffer>>(n-8))); byte(buffer>>(n-8)) == 0xff {
				b = append(b, 0)
			}
		}
	}
	for i, v := range samples {
		before := 1 << (bits - 1)
		if i%width >= components {
			before = int(samples[i-components])
		} else if i >= width {
			before = int(samples[i-width])
		}
		difference := int(v) - before
		length := 0
		for abs(difference)>>length != 0 {
			length++
		}
		if put(length, 5); difference < 0 {
			difference--
		}
		put(difference, length)
	}
	put(0x7f, 7)
	return append(b, 0xff, 0xd9)
}

// deflated compresses data in the format of zlib.
//
// Parameters:
//   - data: the data.
func deflated(data []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(data)
	w.Close()
	return b.Bytes()
}

// photo gives the scene as a usual JPEG file.
//
// Parameters:
//   - width, height: the size.
func photo(width, height int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, width, height))
	for i, p := range scene(width, height, 255) {
		m.SetRGBA(i%width, i/width, color.RGBA{uint8(p[0]), uint8(p[1]), uint8(p[2]), 255})
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// floats writes the scene behind color filters as floating-point numbers in little-endian order.
//
// Parameters:
//   - samples: the samples.
func floats(samples []uint16) (b []byte) {
	for _, v := range samples {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)/65535))
	}
	return b
}

// rawTags gives the tags that a raw picture needs in most files.
//
// Parameters:
//   - maker, model: the camera.
//   - width, height: the size of the sensor.
//   - bits, compression: the format of the data.
//   - size: the length of the data.
//   - more: other tags.
func rawTags(maker, model string, width, height, bits, compression, size int, more ...entry) []entry {
	return append([]entry{
		{0x0fe, 0}, {0x100, width}, {0x101, height}, {0x102, uint16(bits)}, {0x103, uint16(compression)},
		{0x106, uint16(photometricCFA)}, {0x10f, maker}, {0x110, model}, {0x111, rawStart}, {0x112, uint16(1)}, {0x115, uint16(1)},
		{0x116, height}, {0x117, size}, {0x131, "Test 1.0"}, {0x132, "2024:02:29 12:34:56"},
		{0x8769, pictures{
			{0x829a, rationals{1, 250}}, {0x829d, rationals{28, 10}}, {0x8827, uint16(400)}, {0x9003, "2024:02:29 12:34:56"},
			{0x920a, rationals{50, 1}}, {0xa405, uint16(75)},
		}},
	}, more...)
}

// dngTags gives the tags of a DNG file.
//
// Parameters:
//   - width, height: the size of the sensor.
//   - bits, compression: the format of the data.
//   - size: the length of the data.
//   - more: other tags.
func dngTags(width, height, bits, compression, size int, more ...entry) []entry {
	return rawTags("Test Company", "Camera 1", width, height, bits, compression, size, append([]entry{
		{0xc612, []byte{1, 4, 0, 0}}, {0xc614, "Test Company Camera 1"},
		{0xc621, signed{6722, 10000, -635, 10000, -963, 10000, -4287, 10000, 12460, 10000, 2028, 10000, -908, 10000, 2162, 10000, 5668, 10000}},
		{0xc628, rationals{1, 2, 1, 1, 2, 3}}, {0xc65a, uint16(21)},
	}, more...)...)
}
