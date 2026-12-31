// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from unpack_thumb.cpp and thumb_utils.cpp in LibRaw 0.22.3.

package libraw

import (
	"bytes"
	"encoding/binary"
)

// Thumbnail is a small picture in a raw file.
type Thumbnail struct {
	Format        ThumbnailFormat // what Data contains
	Width, Height int             // the size, in pixels
	Colors        int             // the number of samples for each pixel of a bitmap
	Data          []byte          // the file, or the 8-bit samples of a bitmap
}

// ThumbnailFormat is the type of the data of a thumbnail.
type ThumbnailFormat int

// The types of thumbnails.
const (
	ThumbnailJPEG ThumbnailFormat = iota
	ThumbnailBitmap
	ThumbnailOther // a file that is not a JPEG file
)

// The sizes of the thumbnails that LibRaw accepts.
const (
	minThumbnail = 64
	maxThumbnail = 512 << 20
)

// checkThumbnail stops if the size of a thumbnail is not correct.
//
// Parameters:
//   - size: the size, in bytes or pixels.
func checkThumbnail(size int) {
	if size < minThumbnail {
		panic(errNoThumbnail)
	}
	if size > maxThumbnail {
		panic(errUnsupported)
	}
}

// thumbnail reads a thumbnail.
//
// Parameters:
//   - t: its position and its size.
func (lr *libRaw) thumbnail(t thumbnailItem) *Thumbnail {
	if t.toffset == 0 && (t.tlength == 0 || lr.loadRaw != loadBroadcom) {
		panic(errNoThumbnail)
	}
	if t.tformat == internalThumbnailKodakThumb || t.tformat == internalThumbnailKodakYcbcr || t.tformat == internalThumbnailKodakRGB {
		return lr.kodakThumbnail(t)
	}
	if end := t.toffset + int64(t.tlength); end < 1 || end > lr.source.input.size()+16384 {
		panic(errNoThumbnail)
	}
	lr.source.input.seek(t.toffset, 0)
	p := &Thumbnail{Format: ThumbnailBitmap, Width: int(t.twidth), Height: int(t.theight), Colors: int(t.tmisc >> 5 & 7)}
	pixels := p.Width * p.Height
	switch t.tformat {
	case internalThumbnailJpeg, internalThumbnailJpegxl:
		checkThumbnail(int(t.tlength))
		p.Colors, p.Data = 3, lr.readThumbnail(int(t.tlength))
		if t.tformat == internalThumbnailJpegxl || lr.loadRaw == loadCRX && len(p.Data) > 0xe0 &&
			bytes.HasPrefix(p.Data, []byte{0, 0, 0}) && hasBytes(p.Data[4:], "CISZ", 4) { // H.265 data
			p.Format = ThumbnailOther
			return p
		}
		first := [2]byte(p.Data)
		p.Data[0], p.Data[1] = 0xff, 0xd8 // Some cameras write other values.
		if !hasJPEGHeader(p.Data) {
			copy(p.Data, first[:])
			p.Format = ThumbnailOther
			return p
		}
		p.Format = ThumbnailJPEG
	case internalThumbnailLayer:
		lr.layerThumbnail(p, t.tmisc>>8 != 0)
	case internalThumbnailRollei:
		checkThumbnail(pixels)
		p.Colors, p.Data = 3, make([]byte, 3*pixels)
		samples := make([]uint16, pixels)
		lr.readShorts(samples)
		for i, v := range samples {
			p.Data[i*3], p.Data[i*3+1], p.Data[i*3+2] = byte(v<<3), byte(v>>5<<2), byte(v>>11<<3)
		}
	case internalThumbnailPPM:
		if t.tmisc&31 > 15 {
			panic(errNoThumbnail)
		}
		checkThumbnail(pixels)
		lr.ppmThumbnail(p, t)
	case internalThumbnailPpm16:
		if t.tmisc&31 > 23 {
			panic(errNoThumbnail)
		}
		checkThumbnail(pixels)
		size := pixels * p.Colors
		checkThumbnail(size)
		samples := make([]uint16, size)
		lr.readShorts(samples)
		p.Data = make([]byte, size)
		for i, v := range samples {
			p.Data[i] = byte(v >> 8)
		}
	default:
		panic(errUnsupported)
	}
	return p
}

// hasJPEGHeader tells if data has the start of a JPEG file: a frame header and a scan header.
//
// Parameters:
//   - data: the data.
func hasJPEGHeader(data []byte) bool {
	frame := false
	for at := 2; at+4 <= len(data); {
		if data[at] != 0xff || data[at+1] == 0xff {
			at++
			continue
		}
		switch mark := data[at+1]; {
		case mark == 0xda:
			return frame
		case mark == 0 || mark == 0xd8 || mark == 0xd9:
			return false
		case mark >= 0xc0 && mark <= 0xcf && mark != 0xc4 && mark != 0xc8 && mark != 0xcc:
			frame = true
		}
		at += 2 + int(binary.BigEndian.Uint16(data[at+2:]))
	}
	return false
}

// readThumbnail reads the data of a thumbnail. Behind the end of the file the data is zero.
//
// Parameters:
//   - size: the number of bytes.
func (lr *libRaw) readThumbnail(size int) []byte {
	data := make([]byte, size)
	lr.source.input.read(data)
	return data
}

// layerThumbnail reads a bitmap that has all samples of a color together.
//
// Parameters:
//   - p: the thumbnail.
//   - greenFirst: true if the order of the colors is green, red, blue.
func (lr *libRaw) layerThumbnail(p *Thumbnail, greenFirst bool) {
	pixels := p.Width * p.Height
	if p.Colors != 1 && p.Colors != 3 {
		panic(errUnsupported)
	}
	checkThumbnail(pixels)
	data := lr.readThumbnail(p.Colors * pixels)
	if p.Colors == 1 {
		p.Data = data
		return
	}
	order := [3]int{0, 1, 2}
	if greenFirst {
		order = [3]int{1, 0, 2}
	}
	p.Data = make([]byte, len(data))
	for c, layer := range order {
		for i, v := range data[layer*pixels:][:pixels] {
			p.Data[i*3+c] = v
		}
	}
}

// ppmThumbnail reads a bitmap with 8-bit samples.
//
// Parameters:
//   - p: the thumbnail.
//   - t: its position and its size.
func (lr *libRaw) ppmThumbnail(p *Thumbnail, t thumbnailItem) {
	pixels := p.Width * p.Height
	size := int(t.tlength)
	if size == 0 {
		size = pixels * p.Colors
	}
	if dir := lr.findIfd(t.toffset); size < pixels*p.Colors && dir != nil {
		// The thumbnail has more than one strip.
		if strips := min(len(dir.stripByteCounts), len(dir.stripOffsets)); strips > 0 {
			size = 0
			for _, n := range dir.stripByteCounts[:strips] {
				size += int(n)
			}
			checkThumbnail(size)
			if size == pixels || size == pixels*3 {
				p.Colors = size / pixels
			}
			p.Data = make([]byte, size)
			for i, to := 0, p.Data; i < strips; i++ {
				n, at := dir.stripByteCounts[i], dir.stripOffsets[i]
				if at >= 0 && n > 0 && n <= int64(len(to)) && at+n <= lr.source.input.size() {
					lr.source.input.seek(at, 0)
					lr.source.input.read(to[:n])
					to = to[n:]
				}
			}
			return
		}
	}
	checkThumbnail(size)
	p.Data = lr.readThumbnail(size)
}

// kodakThumbnail decodes a thumbnail that has the format of Kodak raw pictures.
//
// Parameters:
//   - t: its position and its size.
func (lr *libRaw) kodakThumbnail(t thumbnailItem) *Thumbnail {
	const largest = 8192
	pixels := int(t.twidth) * int(t.theight)
	if t.toffset < 0 || t.twidth < 16 || t.twidth > largest || t.theight < 16 || t.theight > largest {
		panic(errCorrupt)
	}
	if t.toffset+int64(pixels/3) > lr.source.input.size()+16384 {
		panic(errEnd)
	}
	small := *lr // The copy keeps the values of the raw picture.
	small.sizes.width, small.sizes.height = int(t.twidth), int(t.theight)
	small.unpacker.loadFlags, small.unpacker.thumbMisc, small.id.filters = 12, t.tmisc, 0
	if t.tformat == internalThumbnailKodakYcbcr {
		small.sizes.width += small.sizes.width & 1
		small.sizes.height += small.sizes.height & 1
	}
	small.image = make([][4]uint16, small.sizes.width*small.sizes.height)
	small.source.input.seek(t.toffset, 0)
	switch t.tformat {
	case internalThumbnailKodakYcbcr:
		small.kodakYcbcrLoadRaw()
	case internalThumbnailKodakRGB:
		small.kodakRgbLoadRaw()
	default:
		small.kodakThumbLoadRaw()
	}
	small.scaleThumbnail()
	return small.bitmap()
}

// thumbnailMatrix changes the colors of a Kodak camera to sRGB.
var thumbnailMatrix = [3][3]float32{
	{2.81761312, -1.98369181, 0.166078627}, {-0.111855984, 1.73688626, -0.625030339}, {-0.0379119813, -0.891268849, 1.92918086},
}

// scaleThumbnail applies the white balance to a Kodak thumbnail, changes its colors to sRGB, and
// counts the samples.
func (lr *libRaw) scaleThumbnail() {
	pre := &lr.color.preMul
	smallest := float64(min(pre[0], pre[1], pre[2]))
	var scale [4]float32
	for c := range 3 {
		scale[c] = float32(float64(pre[c]) / smallest * 65535.0 / float64(lr.color.maximum))
	}
	scale[3] = scale[1]
	convert := !lr.madeBy(cameramakerCanon)
	lr.countRows(lr.id.colors, func(line [][4]uint16) {
		for i := range line {
			p := &line[i]
			for c, v := range p {
				p[c] = uint16(clip(int(float32(v) * scale[c])))
			}
			if !convert {
				continue
			}
			r, g, b := float32(p[0]), float32(p[1]), float32(p[2])
			for c, m := range thumbnailMatrix {
				p[c] = uint16(clip(int(float32(m[0]*r) + float32(m[1]*g) + float32(m[2]*b))))
			}
		}
	})
}

// bitmap gives the picture as a thumbnail in the correct position, with a curve for good brightness.
func (lr *libRaw) bitmap() *Thumbnail {
	lr.gammaCurve(0.45, 4.5, encodeGamma, lr.whiteLevel())
	width, height, flip := lr.sizes.width, lr.sizes.height, lr.sizes.flip
	p := &Thumbnail{Format: ThumbnailBitmap, Width: width, Height: height, Colors: lr.id.colors}
	if flip&4 != 0 {
		p.Width, p.Height = height, width
	}
	p.Data = make([]byte, 0, width*height*p.Colors)
	for y := range p.Height {
		for x := range p.Width {
			row, col := y, x
			if flip&4 != 0 {
				row, col = col, row
			}
			if flip&2 != 0 {
				row = height - 1 - row
			}
			if flip&1 != 0 {
				col = width - 1 - col
			}
			for _, v := range lr.image[row*width+col][:p.Colors] {
				p.Data = append(p.Data, byte(lr.color.curve[v]>>8))
			}
		}
	}
	return p
}
