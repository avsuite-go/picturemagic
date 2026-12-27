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

// Changed: ported to Go from mini.cc and bitstream.cc in libheif 1.23.7.

package heif

// bits reads numbers with any number of bits from a part of a file. After the end, all bits are zero.
type bits struct {
	data  []byte
	place int // The number of the next bit.
}

// next returns the next bits as a number. The first bit has the highest value.
//
// Parameters:
//   - n: the number of bits, up to 32.
func (b *bits) next(n int) int {
	v := 0
	for ; n > 0; n-- {
		v <<= 1
		if i := b.place / 8; i < len(b.data) {
			v |= int(b.data[i]>>(7-b.place%8)) & 1
		}
		b.place++
	}
	return v
}

// flag returns the next bit.
func (b *bits) flag() bool { return b.next(1) != 0 }

// choose returns one of two numbers of bits, and then reads a number with these bits.
//
// Parameters:
//   - long: selects the larger number of bits.
//   - more, few: the two numbers of bits.
func (b *bits) choose(long bool, more, few int) int {
	if long {
		return b.next(more)
	}
	return b.next(few)
}

// small has the contents of the box "mini". This box replaces the full structure of a file with only one image.
type small struct {
	full, alpha, cicp, light, icc, exif, xmp, compressed bool
	subsampling, orientation, width, height, depth       int
	color                                                Color
	brightness                                           *Light

	mainConfig, alphaConfig, profile       []byte
	mainData, alphaData, exifData, xmpData []byte
}

// These are the numbers of the items that a small file gets.
const (
	smallMain  = 1
	smallAlpha = 2
	smallEXIF  = 6
	smallXMP   = 7
)

// readSmall makes the items of a file with the small structure.
func (f *File) readSmall(b box) error {
	s, err := parseSmall(b.data)
	if err != nil {
		return err
	}
	kinds := map[string]string{"avif": "av01", "heic": "hvc1"}
	kind := kinds[f.small]
	if kind == "" {
		return unsupported("small files with the brand %q", f.small)
	}
	turn := orientations[s.orientation]
	// add makes an item with its data. The new item gets the properties that the decoder needs.
	add := func(id uint32, kind string, data []byte, properties ...any) *Item {
		item := &Item{file: f, id: id, kind: kind, hidden: id != smallMain, described: true, data: data}
		item.properties = append(properties, turn...)
		f.addItem(item)
		return item
	}
	stored := size{s.width, s.height}
	decoder := func(data []byte) (any, error) {
		if len(data) == 0 {
			return other(true), nil
		}
		return readConfig(box{kind: codecs[kind], data: data})
	}
	main, err := decoder(s.mainConfig)
	if err != nil {
		return err
	}
	image := add(smallMain, kind, s.mainData, main, stored, s.color)
	if s.icc {
		image.properties = append(image.properties, profile(s.profile))
	}
	if s.brightness != nil {
		image.properties = append(image.properties, *s.brightness)
	}
	toMain := func(kind string) []reference { return []reference{{kind: kind, to: []uint32{smallMain}}} }
	if len(s.alphaData) > 0 {
		c, err := decoder(s.alphaConfig)
		if err != nil {
			return err
		}
		add(smallAlpha, kind, s.alphaData, c, stored, auxiliary(alphaNames[2])).references = toMain("auxl")
	}
	if s.exif {
		add(smallEXIF, "Exif", s.exifData).references = toMain("cdsc")
	}
	if s.xmp {
		item := add(smallXMP, "mime", s.xmpData)
		item.content, item.references = "application/rdf+xml", toMain("cdsc")
		if s.compressed {
			item.encoding = "deflate"
		}
	}
	return f.connect(smallMain)
}

// orientations has the transformations for each of the eight usual orientations of an image. The index 0 is not used.
var orientations = [9][]any{
	2: {Mirror(true)},
	3: {Rotation(180)},
	4: {Mirror(false)},
	5: {Rotation(270), Mirror(true)},
	6: {Rotation(270)},
	7: {Rotation(270), Mirror(false)},
	8: {Rotation(90)},
}

// parseSmall reads the box "mini".
//
// Parameters:
//   - data: the contents of the box.
func parseSmall(data []byte) (*small, error) {
	b, s := &bits{data: data}, &small{depth: 8}
	b.next(2) // The version.
	codec, float := b.flag(), b.flag()
	s.full, s.alpha, s.cicp, s.light = b.flag(), b.flag(), b.flag(), b.flag()
	s.icc, s.exif, s.xmp = b.flag(), b.flag(), b.flag()
	s.subsampling, s.orientation = b.next(2), b.next(3)+1
	large := b.flag()
	s.width, s.height = b.choose(large, 15, 7)+1, b.choose(large, 15, 7)+1
	b.skipSubsampling(s.subsampling)
	if err := b.skipDepth(float); err != nil {
		return nil, err
	}
	if s.alpha {
		b.next(1) // The colors are multiplied by alpha. The reader of ImageMagick ignores this.
	}
	switch {
	case s.cicp:
		s.color = Color{Primaries: uint16(b.next(8)), Transfer: uint16(b.next(8)), Matrix: uint16(b.next(8))}
	case s.icc:
		s.color = Color{Primaries: 2, Transfer: 2, Matrix: 6}
	default:
		s.color = Color{Primaries: 1, Transfer: 13, Matrix: 6}
	}
	if !s.cicp && s.subsampling == 0 {
		s.color.Matrix = 2
	}
	s.color.Full = s.full
	if codec {
		b.next(32)
		b.next(32)
	}
	gain, tone := false, false
	if s.light {
		var err error
		if gain, tone, err = s.readLight(b, large); err != nil {
			return nil, err
		}
	}
	return s, s.readParts(b, gain, tone)
}

// skipSubsampling ignores the position of the color samples.
//
// Parameters:
//   - subsampling: the number that tells which color samples the image has.
func (b *bits) skipSubsampling(subsampling int) {
	if subsampling == 1 || subsampling == 2 {
		b.next(1)
	}
	if subsampling == 1 {
		b.next(1)
	}
}

// skipDepth ignores the number of bits of a sample, because the data for the decoder also has this number.
//
// Parameters:
//   - float: the samples are floating-point numbers.
func (b *bits) skipDepth(float bool) error {
	if float {
		if b.next(2) == 3 {
			return corrupt("the number of bits of a sample is not possible")
		}
	} else if b.flag() {
		b.next(3)
	}
	return nil
}

// readLight reads the information for a high range of brightness. The results tell if the file has a second image with more
// brightness, and if that image has a color profile.
//
// Parameters:
//   - b: the source.
//   - large: the numbers for the size of an image have more bits.
func (s *small) readLight(b *bits, large bool) (gain, tone bool, err error) {
	if gain = b.flag(); gain {
		if !b.flag() {
			b.choose(large, 15, 7)
			b.choose(large, 15, 7)
		}
		b.next(9)
		subsampling := b.next(2)
		b.skipSubsampling(subsampling)
		if err := b.skipDepth(b.flag()); err != nil {
			return false, false, err
		}
		tone = b.flag()
		if b.flag() {
			b.next(25)
		}
	}
	s.brightness = b.readBrightness()
	if gain {
		b.readBrightness()
	}
	return gain, tone, nil
}

// readBrightness reads a group of descriptions of the brightness. It returns the only one that the package uses, or nil.
func (b *bits) readBrightness() *Light {
	var result *Light
	light, master, volume, ambient, reference, white := b.flag(), b.flag(), b.flag(), b.flag(), b.flag(), b.flag()
	if light {
		result = &Light{b.next(16), b.next(16)}
	}
	if master {
		b.place += 8*16 + 2*32
	}
	if volume {
		b.next(2)
		count := 6*b.next(1) + b.next(1) + b.next(1) + b.next(1)
		b.place += 2 + 32*count
	}
	if ambient {
		b.place += 32 + 2*16
	}
	if reference {
		b.place += 2 * (32 + 2*16)
	}
	if white {
		b.place += 32
	}
	return result
}

// readParts reads the sizes of the parts with data, and then finds the parts.
//
// Parameters:
//   - b: the source.
//   - gain, tone: refer to [small.readLight].
func (s *small) readParts(b *bits, gain, tone bool) error {
	longMeta := (s.icc || s.exif || s.xmp || gain) && b.flag()
	longConfig, longData := b.flag(), b.flag()
	// field reads a size if a part is there.
	field := func(there, long bool, more, few, add int) int {
		if !there {
			return 0
		}
		return b.choose(long, more, few) + add
	}
	icc := field(s.icc, longMeta, 20, 10, 1)
	toneICC := field(tone, longMeta, 20, 10, 1)
	gainInfo := field(gain, longMeta, 20, 10, 0)
	gainData := field(gain, longData, 28, 15, 0)
	gainConfig := field(gainData > 0, longConfig, 12, 3, 0)
	mainConfig := field(true, longConfig, 12, 3, 0)
	mainData := field(true, longData, 28, 15, 1)
	alphaData := field(s.alpha, longData, 28, 15, 0)
	alphaConfig := field(alphaData > 0, longConfig, 12, 3, 0)
	s.compressed = (s.exif || s.xmp) && b.flag()
	exif := field(s.exif, longMeta, 20, 10, 1)
	xmp := field(s.xmp, longMeta, 20, 10, 1)

	rest := b.data[min((b.place+7)/8, len(b.data)):]
	total := mainConfig + alphaConfig + gainConfig + icc + toneICC + gainInfo + alphaData + gainData + mainData + exif + xmp
	if total > len(rest) {
		return corrupt("the box \"mini\" is not complete")
	}
	take := func(n int) []byte {
		part := rest[:n:n]
		rest = rest[n:]
		return part
	}
	s.mainConfig, s.alphaConfig = take(mainConfig), take(alphaConfig)
	take(gainConfig)
	s.profile = take(icc)
	take(toneICC + gainInfo)
	s.alphaData = take(alphaData)
	take(gainData)
	s.mainData, s.exifData, s.xmpData = take(mainData), take(exif), take(xmp)
	if len(s.alphaConfig) == 0 {
		s.alphaConfig = s.mainConfig
	}
	return nil
}
