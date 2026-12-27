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

// Changed: ported to Go from coders/cin.c in ImageMagick 7.1.2-39.

// Package cin reads and writes the files of the film scanner Cineon. The samples are the densities of the film.
package cin

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/film"
	"github.com/avsuite-go/picturemagic/internal/filetime"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{
		Name: "CIN", Description: "Cineon Image File", Single: true, Detect: isCIN, Decode: decode, Encode: encode,
	})
}

// mark is the first number of a file.
const mark = 0x802a5fd7

// These are the positions of the parts in the header.
const (
	atImage       = 4 // The position of the samples.
	atGeneric     = 8
	atIndustry    = 12
	atUser        = 16 // The number of bytes of the profile.
	atSize        = 20
	atVersion     = 24
	atFileName    = 32
	atFileDate    = 132
	atFileTime    = 144
	atOrientation = 192
	atComponents  = 193
	atChannels    = 196
	atPrimaries   = 420
	atPacking     = 681
	atOffset      = 716 // The vertical position of the image. It has a sign only for the writer.
	atName        = 720
	atDate        = 820
	atTime        = 832
	atGamma       = 980
	atFilm        = 1024
	headerSize    = 2048
)

// channelSize is the number of bytes with the information about one component. There are always eight of them.
const channelSize = 28

// profileName is the name of the profile for the data of the user.
const profileName = "dpx:user.data"

// known tells if a floating-point number is a value. The function gives the same result as ImageMagick, which only examines some of the
// low bits, and thus thinks that most simple numbers are not a value.
func known(v float32) bool { return uint32(math.Float64bits(float64(v))) != 0 }

// text returns the type of a field with a text.
//
// Parameters:
//   - size: the number of bytes.
func text(size int) film.Text { return film.Text{Size: size, Limit: size - 1, Always: true} }

// These are the types of the fields with a number.
var (
	signed   = film.Integer{Size: 4, Signed: true, Unknown: -1}
	unsigned = film.Integer{Size: 4, Unknown: -1} // Such a number always has a value.
	small    = film.Integer{Size: 1, Signed: true, Unknown: -1}
	real     = film.Float{Known: known}
)

// fields has the properties that the reader and the writer use.
var fields = []film.Field{
	{At: atFileName, Name: "file.filename", Kind: text(100)},
	{At: 452, Name: "image.label", Kind: text(200)},
	{At: 712, Name: "origination.x_offset", Kind: signed},
	{At: atName, Name: "origination.filename", Kind: text(100)},
	{At: 844, Name: "origination.device", Kind: text(64)},
	{At: 908, Name: "origination.model", Kind: text(32)},
	{At: 940, Name: "origination.serial", Kind: text(32)},
	{At: atFilm, Name: "film.id", Kind: small},
	{At: 1025, Name: "film.type", Kind: small},
	{At: 1026, Name: "film.offset", Kind: small},
	{At: 1028, Name: "film.prefix", Kind: unsigned},
	{At: 1036, Name: "film.format", Kind: text(32)},
	{At: 1068, Name: "film.frame_position", Kind: unsigned},
	{At: 1072, Name: "film.frame_rate", Kind: real},
	{At: 1076, Name: "film.frame_id", Kind: text(32)},
	{At: 1108, Name: "film.slate_info", Kind: text(200)},
}

// readFields has the properties that only the reader uses, because the writer replaces them.
var readFields = []film.Field{
	{At: atVersion, Name: "file.version", Kind: text(8)},
	{At: atFileDate, Name: "file.create_date", Kind: text(12)},
	{At: atFileTime, Name: "file.create_time", Kind: text(12)},
	{At: atOrientation, Name: "image.orientation", Kind: film.Integer{Size: 1, Unknown: 0xff}},
	{At: atOffset, Name: "origination.y_offset", Kind: unsigned},
	{At: atDate, Name: "origination.create_date", Kind: text(12)},
	{At: atTime, Name: "origination.create_time", Kind: text(12)},
}

// writeFields has the properties that only the writer uses.
var writeFields = []film.Field{
	{At: atOffset, Name: "origination.y_offset", Kind: signed},
	{At: 972, Name: "origination.x_pitch", Kind: real},
	{At: 976, Name: "origination.y_pitch", Kind: real},
	{At: 1032, Name: "film.count", Kind: unsigned},
}

// isCIN tells if a file has this format.
func isCIN(start []byte) bool { return len(start) >= 4 && binary.BigEndian.Uint32(start) == mark }

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// stride returns the number of bytes of a row.
//
// Parameters:
//   - count: the number of samples in the row.
//   - depth: the number of bits of a sample.
func stride(count, depth int) int { return film.Stride(count, depth, depth != 16) }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	header := s.Next(atFilm)
	if header == nil || !isCIN(header) {
		return nil, invalid("header")
	}
	number := func(at int) int64 { return int64(binary.BigEndian.Uint32(header[at:])) }
	offset, userSize := number(atImage), number(atUser)
	const smallest = 712
	if offset < smallest {
		return nil, invalid("position of the samples")
	}
	var profile []byte
	if offset > headerSize && userSize != 0 {
		header = s.Next(headerSize - atFilm)
		if header == nil || userSize > int64(s.Left()) {
			return nil, invalid("header")
		}
		profile = s.Next(int(userSize))
		s.Seek(0)
		header = s.Next(headerSize)
	}
	if position := int64(max(atFilm, len(header)+len(profile))); position < offset {
		s.Seek(int(min(offset, int64(s.Size()))))
	} else {
		s.Seek(int(position))
	}

	depth, width, height := int(header[atChannels+2]), number(atChannels+4), number(atChannels+8)
	r := film.Rows{Filled: true, Components: []samples.Component{samples.Red, samples.Green, samples.Blue}}
	kind := raster.TrueColor
	if header[atComponents] == 1 {
		r.Components, kind = []samples.Component{samples.Gray}, raster.Grayscale
		if depth == 1 {
			kind = raster.Bilevel
		}
	}
	if depth == 0 || depth > 64 || width == 0 || height == 0 || width > int64(s.Left())*8 {
		return nil, invalid("size")
	}
	size := stride(r.Count(int(width)), depth)
	if height > int64(s.Left()/size) {
		return nil, invalid("samples")
	}
	r.Encoding = samples.NewEncoding(&o.Defines, depth, false)
	r.LittleEndian = false
	if !r.Fits(int(width), size) {
		return nil, fmt.Errorf("floating-point samples with %d bits: %w", depth, format.ErrUnsupported)
	}
	m, err := o.NewImage(int(width), int(height), raster.Log)
	if err != nil {
		return nil, err
	}
	m.Type, m.Depth = kind, depth
	if kind != raster.TrueColor {
		for i := range m.Pix {
			m.Pix[i] = raster.Max // The file gives only red, and ImageMagick does not change the background in green and blue.
		}
	}
	m.Orientation = film.Orientation(int(header[atOrientation]))
	film.Read(m, header, binary.BigEndian, fields)
	film.Read(m, header, binary.BigEndian, readFields)
	m.SetProfile(profileName, profile)
	r.Read(m, s.Next(size*m.Height()), size)
	return []*raster.Image{m}, nil
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	if m.Width() > math.MaxUint32 || m.Height() > math.MaxUint32 {
		return format.ErrLimit
	}
	if m.Space != raster.Log {
		var err error
		if m, err = colors.Convert(m, raster.Log, colors.Options{}); err != nil {
			return err
		}
	}
	profile, _ := m.Profiles.Get(profileName)
	const block = 0x2000
	userSize := (len(profile) + block - 1) / block * block
	if userSize > math.MaxInt32 {
		return format.ErrLimit
	}
	file := make([]byte, headerSize+userSize)
	writeHeader(file, m, o)
	copy(file[headerSize:], profile)
	if _, err := w.Write(file); err != nil {
		return err
	}
	r := film.Rows{Filled: true, Components: []samples.Component{samples.Red, samples.Green, samples.Blue}}
	r.Encoding = samples.NewEncoding(&o.Defines, m.Depth, false)
	r.LittleEndian = false
	_, err := w.Write(r.Write(m, stride(r.Count(m.Width()), r.Depth)))
	return err
}

// writeHeader writes the header of a file.
//
// Parameters:
//   - file: the space before the samples.
//   - m: the image.
//   - o: the options.
func writeHeader(file []byte, m *raster.Image, o *format.EncodeOptions) {
	order := binary.BigEndian
	put := func(at, v int) { order.PutUint32(file[at:], uint32(v)) }
	putFloat := func(at int, v float64) { order.PutUint32(file[at:], math.Float32bits(float32(v))) }
	const part = 0x400 // The size of the two parts of the header.
	put(0, mark)
	put(atImage, len(file))
	put(atGeneric, part)
	put(atIndustry, part)
	put(atUser, len(file)-headerSize)
	put(atSize, 4*m.Width()*m.Height()+len(file))
	copy(file[atVersion:], "V4.5")

	// ImageMagick drops the last letter of "UTC" in the first time.
	now := filetime.Now()
	date, clock := now.Format("2006:01:02"), now.Format("15:04:05UTC")
	copy(file[atFileDate:], date)
	copy(file[atFileTime:], clock[:len(clock)-1])
	copy(file[atDate:], date)
	copy(file[atTime:], clock)

	file[atComponents] = 3
	const highest = 2.048
	for at := atChannels; at < atChannels+8*channelSize; at += channelSize {
		file[at+2] = byte(m.Depth)
		put(at+4, m.Width())
		put(at+8, m.Height())
		putFloat(at+20, float64(int64(raster.DepthMax(m.Depth))))
		putFloat(at+24, highest)
	}
	p := m.Primaries()
	for i, v := range []raster.Point{p.White, p.Red, p.Green, p.Blue} {
		putFloat(atPrimaries+8*i, v.X)
		putFloat(atPrimaries+8*i+4, v.Y)
	}
	const packing = 5
	file[atPacking] = packing
	putFloat(atGamma, m.Gamma)

	for name, at := range map[string]int{"file.filename": atFileName, "origination.filename": atName} {
		if _, found := film.Value(m, o, name); !found {
			text(100).Put(file[at:], order, o.Path)
		}
	}
	film.Write(file, order, fields, m, o)
	film.Write(file, order, writeFields, m, o)
}
