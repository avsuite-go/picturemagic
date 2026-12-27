// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from encoder_state-bitstream.c, cfg.c and nal.c in Kvazaar 2.3.2.

package kvazaar

import (
	"fmt"
	"math/bits"
)

// These are the types of the units in a file.
const (
	unitImage    = 19
	unitVideo    = 32
	unitSequence = 33
	unitPicture  = 34
	unitPrefix   = 39
	unitSuffix   = 40
)

// These are constants of the encoder that the file contains.
const (
	largestBuffer  = 15 // The number of images that a decoder must keep, minus 1.
	largestReorder = 15 // The number of images that can have a different order.
	orderBits      = 6  // The number of bits for the number of an image.
)

// encoderID identifies the text about the encoder.
var encoderID = [16]byte{0x32, 0xfe, 0x46, 0x6c, 0x98, 0x41, 0x42, 0x69, 0xae, 0x35, 0x6a, 0x91, 0x54, 0x9e, 0xf3, 0xf1}

// levels has the limits for the size of an image: the number of the level, the number of samples per second, and the number of samples.
var levels = [][3]int{
	{10, 552960, 36864}, {20, 3686400, 122880}, {21, 7372800, 245760}, {30, 16588800, 552960}, {31, 33177600, 983040},
	{40, 66846720, 2228224}, {41, 133693440, 2228224}, {50, 267386880, 8912896}, {51, 534773760, 8912896}, {52, 1069547520, 8912896},
	{60, 1069547520, 35651584}, {61, 2139095040, 35651584}, {62, 4278190080, 35651584},
}

// file writes all the units of the file.
//
// Parameters:
//   - s: the settings.
//   - rows: the coded rows.
func (m *image) file(s *settings, rows []*rowEncoder) []byte {
	w := new(bitWriter)
	w.start(unitVideo, true)
	m.writeVideo(w)
	w.start(unitSequence, true)
	m.writeSequence(w, s)
	w.start(unitPicture, true)
	writePicture(w, s)
	w.start(unitPrefix, false)
	m.writeText(w, s)
	w.start(unitImage, false)
	m.writeSlice(w, s, rows)
	for _, r := range rows {
		w.data = append(w.data, r.coder.out.data...)
	}
	w.start(unitSuffix, false)
	m.writeChecksum(w)
	return w.data
}

// writeProfile writes the functions and the memory that a decoder must have.
//
// Parameters:
//   - w: the writer.
func (m *image) writeProfile(w *bitWriter) {
	if m.hasChroma() {
		w.bits(1, 8)
		w.bits(3<<29, 32)
	} else {
		w.bits(4, 8)
		w.bits(1<<27, 32)
	}
	w.bits(0b1000, 4)
	if m.hasChroma() {
		w.bits(0, 32)
	} else {
		w.bits(0b1111110010<<22|1<<23, 32)
	}
	w.bits(0, 12)
	level := levels[len(levels)-1][0]
	for _, l := range levels {
		samples := m.width * m.height
		if m.width*m.width <= 8*l[2] && m.height*m.height <= 8*l[2] && samples <= l[2] && samples <= l[1]*25 {
			level = l[0]
			break
		}
	}
	w.bits(uint32(level*3), 8)
	w.bits(0, 16)
}

// writeVideo writes the parameters of the video.
//
// Parameters:
//   - w: the writer.
func (m *image) writeVideo(w *bitWriter) {
	w.bits(0, 4)
	w.bits(3, 2)
	w.bits(0, 6)
	w.bits(1, 3)
	w.flag(false)
	w.bits(0xffff, 16)
	m.writeProfile(w)
	w.flag(false)
	w.unsigned(largestBuffer)
	w.unsigned(largestReorder)
	w.unsigned(0)
	w.bits(0, 6)
	w.unsigned(0)
	w.bits(0, 2)
	w.finish()
}

// writeSequence writes the parameters of the sequence of images.
//
// Parameters:
//   - w: the writer.
//   - s: the settings.
func (m *image) writeSequence(w *bitWriter, s *settings) {
	w.bits(0, 4)
	w.bits(1, 3)
	w.flag(false)
	m.writeProfile(w)
	w.unsigned(0)
	w.unsigned(number(m.hasChroma()))
	w.unsigned(uint32(m.width))
	w.unsigned(uint32(m.height))
	w.flag(false) // The size has no edges that a decoder must remove.
	w.unsigned(0)
	w.unsigned(0)
	w.unsigned(orderBits - 4)
	w.flag(false)
	w.unsigned(largestBuffer)
	w.unsigned(largestReorder)
	w.unsigned(0)
	w.unsigned(0) // The smallest coding unit has 8 samples on each side.
	w.unsigned(deepestUnit)
	w.unsigned(0) // The smallest transform has 4 samples on each side.
	w.unsigned(3)
	w.unsigned(0)
	w.unsigned(0)
	w.flag(false)
	w.flag(false)
	w.flag(!s.Lossless)
	w.flag(false)
	w.unsigned(0)
	w.flag(false)
	w.flag(true) // The motion can come from a different image. This has no effect on one image.
	w.flag(false)
	w.flag(true)
	writeColors(w, s)
	w.flag(false)
	w.finish()
}

// writeColors writes the meaning of the colors, and the time between two images.
//
// Parameters:
//   - w: the writer.
//   - s: the settings.
func writeColors(w *bitWriter, s *settings) {
	w.flag(false) // The pixels are square.
	w.flag(false)
	hasColors := s.Primaries != 2 || s.Transfer != 2 || s.Matrix != 2
	w.flag(s.FullRange || hasColors)
	if s.FullRange || hasColors {
		w.bits(5, 3)
		w.flag(s.FullRange)
		w.flag(hasColors)
		if hasColors {
			w.bits(uint32(s.Primaries), 8)
			w.bits(uint32(s.Transfer), 8)
			w.bits(uint32(s.Matrix), 8)
		}
	}
	w.bits(0, 5)
	w.flag(true)
	w.bits(25, 32)
	w.bits(1, 32)
	w.bits(0, 3)
}

// writePicture writes the parameters of the image.
//
// Parameters:
//   - w: the writer.
//   - s: the settings.
func writePicture(w *bitWriter, s *settings) {
	w.unsigned(0)
	w.unsigned(0)
	w.bits(0, 7)
	w.unsigned(0)
	w.unsigned(0)
	w.signed(s.Quantizer - 26)
	w.bits(0, 3)
	w.signed(0)
	w.signed(0)
	w.bits(0, 3)
	w.flag(s.Lossless)
	w.flag(false)
	w.flag(true) // The contexts of a row come from the row above.
	w.flag(false)
	w.flag(true)
	w.flag(false)
	w.flag(s.Lossless)
	if !s.Lossless {
		w.signed(0)
		w.signed(0)
	}
	w.flag(false)
	w.flag(false)
	w.unsigned(0)
	w.flag(false)
	w.flag(false)
	w.finish()
}

// writeText writes a text about the encoder and its settings.
//
// Parameters:
//   - w: the writer.
//   - s: the settings.
func (m *image) writeText(w *bitWriter, s *settings) {
	filter, offset := 1, 3
	if s.Lossless {
		filter, offset = 0, 0
	}
	text := fmt.Sprintf("Kvazaar HEVC Encoder v. 2.3.2-e5f407f - Copyleft 2012-2026 - https://ultravideo.fi/ - options: %dx%d deblock=%d:0:0 sao=%d "+
		"intra_period=64 qp=%d ref=4\x00", m.width, m.height, filter, offset, s.Quantizer)
	w.byte(5)
	w.byte(byte(len(encoderID) + len(text)))
	for _, value := range append(encoderID[:], text...) {
		w.byte(value)
	}
	w.finish()
}

// writeSlice writes the data before the coded rows.
//
// Parameters:
//   - w: the writer.
//   - s: the settings.
//   - rows: the coded rows.
func (m *image) writeSlice(w *bitWriter, s *settings, rows []*rowEncoder) {
	w.flag(true)
	w.flag(false)
	w.unsigned(0)
	w.unsigned(2)
	if !s.Lossless {
		w.flag(true)
		if m.hasChroma() {
			w.flag(true)
		}
	}
	w.signed(s.level - s.Quantizer)
	w.unsigned(uint32(len(rows) - 1))
	if len(rows) > 1 {
		longest := 0
		for _, r := range rows {
			longest = max(longest, len(r.coder.out.data))
		}
		size := bits.Len(uint(longest))
		w.unsigned(uint32(size - 1))
		for _, r := range rows[:len(rows)-1] {
			w.bits(uint32(len(r.coder.out.data)-1), size)
		}
	}
	w.finish()
}

// writeChecksum writes a checksum of the samples that a decoder gives.
//
// Parameters:
//   - w: the writer.
func (m *image) writeChecksum(w *bitWriter) {
	w.byte(132)
	w.byte(byte(1 + 4*len(m.decoded)))
	w.byte(2)
	for _, p := range m.decoded {
		sum := uint32(0)
		for y := range p.height {
			for x, value := range p.samples[y*p.stride:][:p.width] {
				sum += uint32(value ^ uint8(x) ^ uint8(y) ^ uint8(x>>8) ^ uint8(y>>8))
			}
		}
		w.bits(sum, 32)
	}
	w.finish()
}
