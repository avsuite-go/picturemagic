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

// Changed: ported to Go from box.cc, nclx.cc, hevc_boxes.cc, avif_boxes.cc and avc_boxes.cc in libheif 1.23.7.

package heif

import (
	"math"
	"strings"
)

// Rotation is a property that turns the image. The value is the angle in degrees, against the direction of a clock.
type Rotation int

// Mirror is a property that changes the direction of an image. It is true if left becomes right, and false if top becomes bottom.
type Mirror bool

// Light has the brightness of an image with a high range, in candelas per square meter.
type Light struct{ MaxContent, MaxAverage int }

// size is a property with the number of pixels of the image before the transformations.
type size struct{ width, height int }

// profile is a property with an ICC profile.
type profile []byte

// auxiliary is a property that tells the purpose of an image that belongs to a different image, such as alpha.
type auxiliary string

// scaling is a property that changes the size of an image. The package cannot do this.
type scaling struct{}

// other is a property that the package does not need. The value tells if libheif knows it.
type other bool

// config is a property with the start information for a decoder.
type config struct {
	kind         string // The type of the box.
	data         []byte
	luma, chroma int // The number of bits of the samples.
}

// knownProperties has the types of the boxes that libheif can read, but that do not change the result of the package.
const knownProperties = "free skip pixi pasp lsel a1op a1lx mdcv amve ndwt cclv cmin cmex udes jpgC vvcC j2kH uncC cmpC icef cpat splz " +
	"sbpm snuc cloc cmpd mskC itai taic elng pymd tilC rref uuid prfr"

// readProperty changes a box to a property. The type of the result is one of the types in this file.
func readProperty(b box) (any, error) {
	r := &reader{data: b.data}
	switch b.kind {
	case "ispe":
		r, _, _, err := b.full(0)
		if err != nil {
			return nil, err
		}
		s := size{int(r.u32()), int(r.u32())}
		return s, r.check(b.kind)
	case "irot":
		return Rotation(int(r.u8()&3) * 90), r.check(b.kind)
	case "imir":
		return Mirror(r.u8()&1 != 0), r.check(b.kind)
	case "clap":
		return readAperture(r)
	case "colr":
		return readColor(b)
	case "auxC":
		r, _, _, err := b.full(0)
		if err != nil {
			return nil, err
		}
		return auxiliary(r.text()), nil
	case "clli":
		l := Light{int(r.u16()), int(r.u16())}
		if r.short { // A damaged box does not make the image unusable.
			return other(true), nil
		}
		return l, nil
	case "iscl":
		return scaling{}, nil
	case "hvcC", "av1C", "avcC":
		return readConfig(b)
	}
	return other(strings.Contains(knownProperties, b.kind)), nil
}

// readColor reads a box with the meaning of the colors. The result is a [Color] or a profile.
func readColor(b box) (any, error) {
	r := &reader{data: b.data}
	switch kind := string(r.next(4)); kind {
	case "nclx", "nclc":
		c := Color{Primaries: r.u16(), Transfer: r.u16(), Matrix: r.u16()}
		if kind == "nclx" {
			c.Full = r.u8()&0x80 != 0
		} else {
			c.Full = c.Matrix == 0
		}
		return c, r.check(b.kind)
	case "prof", "rICC":
		if len(r.data) > maxProfile {
			return nil, tooLarge("the color profile")
		}
		return profile(r.data), nil
	}
	return nil, corrupt("the type of the color profile is not known")
}

// readConfig reads the start information for a decoder.
func readConfig(b box) (config, error) {
	c, r := config{kind: b.kind, data: b.data, luma: 8, chroma: 8}, &reader{data: b.data}
	switch b.kind {
	case "hvcC":
		start := [23]byte{}
		copy(start[:], r.next(16))
		copy(start[16:], r.next(7))
		c.luma, c.chroma = int(start[17]&7)+8, int(start[18]&7)+8
		skipUnits(r, int(start[22]), func() int { r.u8(); return int(r.u16()) })
	case "av1C":
		if b.open {
			return c, corrupt("the box av1C has no size")
		}
		if flags := r.next(4)[2]; flags&0x40 != 0 {
			c.luma = 10
			if flags&0x20 != 0 {
				c.luma = 12
			}
			c.chroma = c.luma
		}
	case "avcC":
		start := r.next(5)
		skipUnits(r, 1, func() int { return int(r.u8() & 0x1f) })
		skipUnits(r, 1, func() int { return int(r.u8()) })
		switch start[1] { // Only these profiles have the additional information.
		case 66, 77, 88:
		default:
			if extra := *r; len(extra.data) >= 4 {
				values := extra.next(4)
				c.luma, c.chroma = int(values[1]&7)+8, int(values[2]&7)+8
			}
		}
	}
	return c, r.check(b.kind)
}

// skipUnits moves a reader to the end of lists of units. Each unit starts with its size.
//
// Parameters:
//   - lists: the number of lists.
//   - count: reads the number of units at the start of a list.
func skipUnits(r *reader, lists int, count func() int) {
	for ; lists > 0 && !r.short; lists-- {
		for n := count(); n > 0 && !r.short; n-- {
			length := int(r.u16())
			if length > len(r.data) {
				r.data, r.short = nil, true
				return
			}
			r.data = r.data[length:]
		}
	}
}

// fraction is a number for the position of an aperture. The calculations are the same as in libheif, which lose some precision.
type fraction struct{ num, den int32 }

// readFraction makes a fraction from the numbers in a file. Large numbers lose precision, so that a sum cannot be too large.
//
// Parameters:
//   - num, den: the two numbers. The second must be positive.
func readFraction(num, den int32) fraction {
	const limit = 0x10000
	for den > limit || den > 1 && (num > limit || num < -limit) {
		num, den = num/2, den/2
	}
	return fraction{num, den}
}

// newFraction returns a fraction. It divides both numbers by two until they have 32 bits.
//
// Parameters:
//   - num, den: the two numbers.
func newFraction(num, den int64) fraction {
	half := func(v int64) int64 {
		if v < 0 {
			return (v - 1) / 2
		}
		return (v + 1) / 2
	}
	for num < math.MinInt32 || num > math.MaxInt32 || den < math.MinInt32 || den > math.MaxInt32 {
		num, den = half(num), half(den)
	}
	return fraction{int32(num), int32(den)}
}

// add returns the sum of two fractions.
func (f fraction) add(g fraction) fraction {
	if f.den == g.den {
		return newFraction(int64(f.num)+int64(g.num), int64(f.den))
	}
	return newFraction(int64(f.num)*int64(g.den)+int64(g.num)*int64(f.den), int64(f.den)*int64(g.den))
}

// subtract returns the difference of two fractions.
func (f fraction) subtract(g fraction) fraction {
	if f.den == g.den {
		return newFraction(int64(f.num)-int64(g.num), int64(f.den))
	}
	return newFraction(int64(f.num)*int64(g.den)-int64(g.num)*int64(f.den), int64(f.den)*int64(g.den))
}

// half returns one half of the fraction.
func (f fraction) half() fraction { return newFraction(int64(f.num), int64(f.den)*2) }

// integer returns the integer part.
func (f fraction) integer() int { return int(int64(f.num) / max(int64(f.den), 1)) }

// round returns the nearest integer.
func (f fraction) round() int {
	d := max(int64(f.den), 1)
	return int((int64(f.num) + d/2) / d)
}

// Aperture is a property that selects a part of the image.
type Aperture struct{ width, height, right, down fraction }

// readAperture reads the size of the part and the offset of its center.
func readAperture(r *reader) (Aperture, error) {
	var parts [4]fraction
	for i := range parts {
		num, den := r.u32(), r.u32()
		if den == 0 || den > math.MaxInt32 || i < 2 && num > math.MaxInt32 {
			return Aperture{}, corrupt("the clean aperture has a number that is not possible")
		}
		parts[i] = readFraction(int32(num), int32(den))
	}
	return Aperture{parts[0], parts[1], parts[2], parts[3]}, r.check("clap")
}

// Size returns the size of the part in pixels.
func (a Aperture) Size() (width, height int) { return a.width.round(), a.height.round() }

// Bounds returns the first and the last column and row of the part. They can be outside of the image.
//
// Parameters:
//   - width, height: the size of the image.
func (a Aperture) Bounds(width, height int) (left, top, right, bottom int) {
	// place returns the first and the last position in one direction. Only one of the two calculations of the start is rounded.
	place := func(length int, part, offset fraction, start func(fraction) int) (first, last int) {
		part = part.subtract(fraction{part.den, part.den})
		first = start(offset.add(readFraction(int32(length-1), 2)).subtract(part.half()))
		return first, newFraction(int64(part.num)+int64(first)*int64(part.den), int64(part.den)).round()
	}
	left, right = place(width, a.width, a.right, fraction.integer)
	top, bottom = place(height, a.height, a.down, fraction.round)
	return left, top, right, bottom
}
