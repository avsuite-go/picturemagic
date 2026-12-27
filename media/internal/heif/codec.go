// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from decoder.cc, decoder_libde265.cc and decoder_dav1d.cc in libheif 1.23.7.

package heif

import (
	"strconv"

	"github.com/avsuite-go/ffmpeg/avcodec"
	_ "github.com/avsuite-go/ffmpeg/avcodec/dav1d" // The decoder for AVIF.
	_ "github.com/avsuite-go/ffmpeg/avcodec/h264"  // The decoder for AVCI.
	_ "github.com/avsuite-go/ffmpeg/avcodec/hevc"  // The decoder for HEIC.
	"github.com/avsuite-go/ffmpeg/avutil"
)

// decoders has the codec for each type of start information.
var decoders = map[string]avcodec.ID{"hvcC": avcodec.HEVC, "av1C": avcodec.AV1, "avcC": avcodec.H264}

// decoder changes compressed data to pictures.
type decoder struct {
	codec avcodec.Decoder
	emit  func(*Picture) error
	// ignoresColor is true if libheif does not read the meaning of the colors from the data of this codec.
	ignoresColor bool
}

// newDecoder makes a decoder.
//
// Parameters:
//   - c: the start information.
//   - threads: the number of processors that the decoder uses, or 0 for all.
//   - emit: gets the pictures.
func newDecoder(c *config, threads int, emit func(*Picture) error) (*decoder, error) {
	id := decoders[c.kind]
	description, err := avcodec.FindDecoder(id)
	if err != nil {
		return nil, unsupported("%v", err)
	}
	options := map[string]string{}
	if id != avcodec.H264 { // This decoder does not have the option.
		options["threads"] = strconv.Itoa(threads)
	}
	stream := &avcodec.Parameters{Type: avcodec.Video, ID: id, Extradata: c.data}
	codec, err := avcodec.OpenDecoder(description, stream, avutil.Rational{}, avutil.NewOptions(options))
	if err != nil {
		return nil, corrupt("%v", err)
	}
	return &decoder{codec, emit, id == avcodec.H264}, nil
}

// send gives compressed data to the decoder. The value nil gets the last pictures.
func (d *decoder) send(data []byte) error {
	var packet *avcodec.Packet
	if data != nil {
		packet = &avcodec.Packet{Data: data, Key: true, PTS: avutil.NoTimestamp, DTS: avutil.NoTimestamp}
	}
	var failed error
	err := d.codec.Decode(packet, func(f *avutil.Frame) error {
		p, err := fromFrame(f, !d.ignoresColor)
		if err == nil {
			err = d.emit(p)
		}
		failed = err
		return err
	})
	switch {
	case failed != nil:
		return failed
	case err != nil:
		return corrupt("%v", err)
	}
	return nil
}

// close releases the memory of the decoder.
func (d *decoder) close() { avcodec.Close(d.codec) }

// fromFrame copies a frame of the decoder to a picture.
//
// Parameters:
//   - f: the frame.
//   - known: use the meaning of the colors in the frame. If false, it stays unknown.
func fromFrame(f *avutil.Frame, known bool) (*Picture, error) {
	d := f.PixelFormat.Descriptor()
	if d.Components != 1 && d.Components != 3 {
		return nil, unsupported("pictures with the pixel format %v", f.PixelFormat)
	}
	p := &Picture{Width: f.Width - f.Crop.Left - f.Crop.Right, Height: f.Height - f.Crop.Top - f.Crop.Bottom, meaning: Color{
		Primaries: uint16(avutil.ColorCode(f.Color.Primaries)), Transfer: uint16(avutil.ColorCode(f.Color.Transfer)),
		Matrix: uint16(avutil.ColorCode(f.Color.Space)), Full: f.Color.Range == avutil.RangeFull,
	}}
	if !known {
		p.meaning = unknownColor
	}
	if d.Components == 3 {
		p.model, p.shiftX, p.shiftY = ycbcr, int(d.ChromaShiftX), int(d.ChromaShiftY)
	}
	for i := range int(d.Components) {
		width, height, left, top := p.Width, p.Height, f.Crop.Left, f.Crop.Top
		if i > 0 {
			width, height = (width+p.shiftX)>>p.shiftX, (height+p.shiftY)>>p.shiftY
			left, top = left>>p.shiftX, top>>p.shiftY
		}
		plane := newPlane(width, height, int(d.Component[i].Depth))
		for y := range height {
			copyRow(plane.Row(y), f.Data[i][(top+y)*f.Linesize[i]:], left, plane.Bits)
		}
		p.Color = append(p.Color, plane)
	}
	return p, nil
}

// copyRow copies the samples of one row.
//
// Parameters:
//   - row: the destination.
//   - data: the bytes of the source. A sample with more than 8 bits has two bytes, and the first byte has the low bits.
//   - left: the number of samples to ignore at the start.
//   - bits: the number of bits of a sample.
func copyRow(row []uint16, data []byte, left, bits int) {
	if bits > 8 {
		data = data[2*left:][:2*len(row)]
		for x := range row {
			row[x] = uint16(data[2*x]) | uint16(data[2*x+1])<<8
		}
		return
	}
	for x, v := range data[left:][:len(row)] {
		row[x] = uint16(v)
	}
}

// decodeStill returns the first picture in compressed data.
//
// Parameters:
//   - c: the start information for the decoder.
//   - data: the data.
//   - threads: refer to [newDecoder].
func decodeStill(c *config, data []byte, threads int) (*Picture, error) {
	if len(data) == 0 {
		return nil, corrupt("an image has no data")
	}
	var picture *Picture
	d, err := newDecoder(c, threads, func(p *Picture) error {
		if picture == nil {
			picture = p
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	defer d.close()
	if err = d.send(data); err == nil {
		err = d.send(nil)
	}
	if picture != nil { // libheif also shows an image that has some damage.
		return picture, nil
	}
	if err == nil {
		err = corrupt("an image has no picture")
	}
	return nil, err
}
