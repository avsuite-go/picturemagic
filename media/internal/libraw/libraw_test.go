// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

package libraw

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sample is a file for the tests, and the hash of the picture that LibRaw 0.22.3 makes from it.
type sample struct {
	name string
	want string
	file func() []byte
}

// The size of the sensor in most of the files.
const (
	testWidth, testHeight = 96, 64
	testPixels            = testWidth * testHeight
)

// plain returns a function that makes a file of a camera with random data.
//
// Parameters:
//   - maker, model: the camera.
//   - width: the number of samples in a row.
//   - bits, compression: the format of the data.
//   - size: the length of the data.
//   - more: other tags.
func plain(maker, model string, width, bits, compression, size int, more ...entry) func() []byte {
	return func() []byte {
		return tiffFile(little, 42, noise(size), rawTags(maker, model, width, testHeight, bits, compression, size, more...))
	}
}

// dng returns a function that makes a DNG file.
//
// Parameters:
//   - bits, compression: the format of the data.
//   - data: gives the data.
//   - more: other tags.
func dng(bits, compression int, data func() []byte, more ...entry) func() []byte {
	return func() []byte {
		b := data()
		return tiffFile(little, 42, b, dngTags(testWidth, testHeight, bits, compression, len(b), more...))
	}
}

var little, big = binary.LittleEndian, binary.BigEndian

// bayer gives the samples of the scene behind the most usual color filters.
//
// Parameters:
//   - top: the largest sample.
func bayer(top int) []uint16 { return mosaic(testWidth, testHeight, top, "01", "12") }

// These are the tags of the color filters.
var (
	bayerTags = []entry{{0x828d, []uint16{2, 2}}, {0x828e, []byte{0, 1, 1, 2}}}
	transTags = []entry{{0x828d, []uint16{6, 6}}, {0x828e, []byte{1, 2, 1, 1, 0, 1, 0, 1, 0, 2, 1, 2, 1, 2, 1, 1, 0, 1, 1, 0, 1, 1, 2, 1, 2, 1, 2, 0, 1, 0, 1, 0, 1, 1, 2, 1}}}
	trans     = []string{"121101", "010212", "121101", "101121", "212010", "101121"}
)

// tiles returns the tags of a file with one tile.
//
// Parameters:
//   - size: the length of the data.
func tiles(size int) []entry {
	return []entry{{0x142, testWidth}, {0x143, testHeight}, {0x144, rawStart}, {0x145, size}}
}

// samples are the files of the tests.
var samples = []sample{
	{"dng-16", "96x64 c3 b51a8a0a90370715", dng(16, 1, func() []byte { return words(bayer(65535), little) }, bayerTags...)},
	{"dng-12", "96x64 c3 8b3b392e1b9d2738", dng(12, 1, func() []byte { return packed(bayer(4095), testWidth, 12) }, bayerTags...)},
	{"dng-xtrans", "516x516 c3 bcc2d1761500b6bf", func() []byte {
		const size = 516 // The method needs 512 rows and columns.
		b := packed(mosaic(size, size, 16383, trans...), size, 14)
		return tiffFile(little, 42, b, dngTags(size, size, 14, 1, len(b), transTags...))
	}},
	{"dng-lossless", "96x64 c3 dfbfc2d14589e70", func() []byte {
		b := lossless(bayer(16383), testWidth, 14, 2)
		return tiffFile(big, 42, b, dngTags(testWidth, testHeight, 14, 7, len(b), append(tiles(len(b)), bayerTags...)...))
	}},
	{"dng-deflate-16", "96x64 c3 c8a9e2b7eb5ef9ca", floatDNG(16, 3)},
	{"dng-deflate-24", "96x64 c3 acd301b4dc14354e", floatDNG(24, 34894)},
	{"dng-deflate-32", "96x64 c3 ab2b09d02479cab", floatDNG(32, 34895)},
	{"dng-half", "96x64 c3 d7e56e05ea30086c", dng(16, 1, func() []byte { return noise(testPixels * 2) }, append([]entry{{0x153, uint16(3)}}, bayerTags...)...)},
	{"dng-24", "96x64 c3 b29c1b9ae0396942", dng(24, 1, func() []byte { return noise(testPixels * 3) }, append([]entry{{0x153, uint16(3)}}, bayerTags...)...)},
	{"dng-float", "96x64 c3 c22aa3053001cbe7", dng(32, 1, func() []byte { return floats(bayer(65535)) }, append([]entry{{0x153, uint16(3)}}, bayerTags...)...)},
	{"dng-lossy", "96x64 c3 b7594ee26347bb5", func() []byte {
		b := photo(testWidth, testHeight)
		return tiffFile(little, 42, b, dngTags(testWidth, testHeight, 8, 34892, len(b), append(tiles(len(b)), entry{0x115, uint16(3)}, entry{0x106, uint16(34892)})...))
	}},
	{"nikon-12", "88x64 c3 245a962f27749b5a", plain("NIKON CORPORATION", "NIKON D2X", testWidth, 12, 34713, testPixels*3/2)},
	{"nikon-16", "92x64 c3 3e32bbcbfec9a06c", plain("NIKON CORPORATION", "NIKON D3", testWidth, 14, 34713, testPixels*2)},
	{"nikon-compressed", "92x64 c3 ae9fc6437cbb263c", plain("NIKON CORPORATION", "NIKON D3", testWidth, 14, 34713, 9000)},
	{"nikon-yuv", "50x64 c3 a4fb524c159e9177", plain("NIKON CORPORATION", "NIKON D800", testWidth, 14, 34713, testPixels*3)},
	{"nikon-padded", "94x64 c3 b6490d405909ba6b", plain("NIKON CORPORATION", "NIKON D3", testWidth+2, 12, 34713, 160*testHeight)},
	{"nikon-z", "96x64 c3 9c6ca05a8fa61b31", plain("NIKON CORPORATION", "NIKON Z 6", testWidth, 14, 34713, 176*testHeight)},
	{"sony-arw", "92x68 c3 f85c819ea7d5e015", plain("SONY", "DSLR-A100", testWidth, 12, 32767, 9000)},
	{"sony-arw2", "96x64 c3 1939bc748d446ae5", plain("SONY", "ILCE-6000", testWidth, 12, 32767, testPixels)},
	{"sony-plain", "96x64 c3 4a58a238ec6f3ec6", plain("SONY", "ILCE-7M2", testWidth, 14, 1, testPixels*2)},
	{"samsung", "96x64 c3 dab5f1cd58023332", plain("SAMSUNG", "NX300", testWidth, 12, 32770, testPixels*3/2)},
	{"samsung-2", "96x64 c3 9bff9f4ac52dcd89", plain("SAMSUNG", "NX300", testWidth, 14, 32772, testPixels*4, entry{0xa010, rawStart})},
	{"pentax", "96x64 c3 68685c488793c325", plain("PENTAX", "PENTAX K-5", testWidth, 14, 65535, testPixels*2)},
	{"olympus-plain", "96x64 c3 5f7e2303ede0399e", plain("OLYMPUS IMAGING CORP.", "E-1", testWidth, 12, 1, testPixels*3/2)},
	{"kodak-65000", "96x64 c3 aaabd7b66e103153", plain("Kodak", "DCS Pro 14N", testWidth, 12, 65000, testPixels*2)},
	{"kodak-262", "96x64 c1 dcef651760a2595e", plain("Kodak", "DCS760M", testWidth, 8, 262, testPixels*8)},
	{"canon-cr2", "96x64 c3 236aa27bebea4c68", func() []byte {
		b := lossless(bayer(16383), testWidth, 14, 2)
		return tiffFile(little, 42, b, rawTags("Canon", "Canon EOS 5D Mark II", testWidth, testHeight, 14, 6, len(b)))
	}},
	{"epson", "96x64 c3 51b127fed225e3be", plain("SEIKO EPSON CORP.", "R-D1", testWidth, 12, 1, testPixels*3/2)},
	{"kodak-65000-ycc", "96x64 c3 ce5605b488af68f2", plain("Kodak", "DCS Pro 14N", testWidth, 12, 65000, testPixels*4, entry{0x106, uint16(photometricYCbCr)}, entry{0x212, []uint16{2, 2}})},
	{"kodak-65000-rgb", "96x64 c3 5f8c19b8a9fbd762", plain("Kodak", "DCS Pro 14N", testWidth, 12, 65000, testPixels*6, entry{0x106, uint16(photometricRGB)})},
	{"kodak-c603", "96x64 c3 51037676b2e4892e", func() []byte {
		tags := rawTags("Kodak", "C603", testWidth, testHeight, 24, 1, 0, entry{0x106, uint16(photometricRGB)}, entry{0x115, uint16(3)})
		return tiffFile(little, 42, noise(testPixels*3), tags)
	}},
	{"kodak-dc120", "1301x976 c3 659866470e44db3d", func() []byte {
		return tiffFile(little, 42, noise(848*976), rawTags("Kodak", "DC120 ZOOM Digital Camera", 848, 976, 8, 1, 848*976))
	}},
	{"nikon-coolscan", "96x64 c3 97ce16c5356a9a90", plain("Nikon", "Nikon SUPER COOLSCAN 5000 ED", testWidth, 14, 1, testPixels*6, entry{0x106, uint16(photometricRGB)}, entry{0x115, uint16(3)})},
	{"nikon-yuv-large", "92x64 c3 390123cdfb9a2d5d", plain("NIKON CORPORATION", "NIKON D3", testWidth, 14, 34713, testPixels*3)},
	{"nikon-stripes", "96x64 c3 58421f73cf431af3", func() []byte {
		const rows = 16
		tags := rawTags("NIKON CORPORATION", "NIKON Z 6", testWidth, testHeight, 12, 34713, 0, entry{0x116, rows},
			entry{0x111, offsets{rawStart, 0x2000, 0x3000, 0x4000}}, entry{0x117, offsets{testWidth * rows * 3 / 2, testWidth * rows * 3 / 2, testWidth * rows * 3 / 2, 2000}})
		return tiffFile(little, 42, noise(0x4000), tags)
	}},
	{"sony-arq", "64x64 c3 351830114e49179f", plain("SONY", "ILCE-7RM3", testWidth, 14, 1, testPixels*8, entry{0x115, uint16(4)})},
	{"sony-lossless", "96x64 c3 1427537ba787c294", func() []byte {
		b := lossless(bayer(16383), testWidth*2, 14, 4)
		return tiffFile(little, 42, b, rawTags("SONY", "ILCE-1", testWidth, testHeight, 14, 7, len(b), tiles(len(b))...))
	}},
	{"sony-f828", "3287x2460 c3 8ed58ab56d46dd15", func() []byte {
		tags := rawTags("SONY", "DSC-F828", 3360, 2460, 14, 1, 1000)
		return tiffFile(little, 42, noise(862144-rawStart+3360*2460*2), tags)
	}},
	{"panasonic", "96x64 c3 d99cebafcce319ca", panasonic(4, testWidth, 0x8000)},
	{"panasonic-6", "110x64 c3 6b347f1ac6b94379", panasonic(6, 110, 160*testHeight)},
	{"panasonic-6-12", "112x64 c3 67180923598fcbc3", panasonic(6, 112, 128*testHeight)},
	{"panasonic-7", "90x64 c3 a61fb0d37d310a0f", panasonic(7, 90, 160*testHeight)},
	{"phase-one-1", "96x64 c3 c780ea567f8bb707", phaseOneFile(1)},
	{"phase-one-2", "96x64 c3 4fe094856aa8aa98", phaseOneFile(2)},
	{"phase-one-3", "96x64 c3 67de8525b21466cf", phaseOneFile(3)},
	{"phase-one-5", "96x64 c3 8b93bbc5fe50ede7", phaseOneFile(5)},
	{"phase-one-6", "96x64 c3 82e18746af1678ce", phaseOneFile(6)},
	{"phase-one-8", "96x64 c3 ae5a138491139d29", phaseOneFile(8)},
	{"canon-600", "854x613 c3 7d3d498626533991", func() []byte {
		return tiffFile(little, 42, noise(896*613*5/4), rawTags("Canon", "Canon PowerShot 600", 896, 613, 10, 1, 896*613*5/4))
	}},
	{"fuji-f700", "200x48 c3 107ea2ee53fd6a5d", fuji("F700", 200, 200*48*4)},
	{"fuji-dbp", "5440x32 c3 3ed619a75fb4399b", fuji("DBP for GX680", 5504, 5504*48*2)},
	{"leaf-hdr", "96x64 c3 10a400ac5d923789", func() []byte {
		b := little.AppendUint32(nil, rawStart+64)
		for i := range 2 {
			b = little.AppendUint32(b, uint32(rawStart+64+(i+1)*testPixels*2))
		}
		b = append(append(b, make([]byte, 64-len(b))...), noise(testPixels*6)...)
		tags := rawTags("Leaf", "Leaf Aptus 22", testWidth, testHeight, 16, 1, len(b), entry{0x115, uint16(3)}, entry{0x142, testWidth}, entry{0x143, testHeight}, entry{0x144, offsets{rawStart, 0}})
		return tiffFile(big, 42, b, tags)
	}},
	{"sinar-4shot", "96x64 c3 e2fdd182012cb060", func() []byte {
		b := make([]byte, 16, 16+testPixels*8)
		for i := range 4 {
			little.PutUint32(b[i*4:], uint32(rawStart+16+i*testPixels*2))
		}
		b = append(b, noise(testPixels*8)...)
		tags := rawTags("Sinar", "Sinarback 54", testWidth, testHeight, 16, 1, len(b), entry{0x142, testWidth}, entry{0x143, testHeight}, entry{0x144, offsets{rawStart, rawStart + 4, rawStart + 8, rawStart + 12}})
		return tiffFile(little, 42, b, tags)
	}},
	{"rollei", "1300x1029 c3 e658e19610bdbdb4", func() []byte {
		head := "DSC-Image\nDAT=29.02.2004\nTIM=12:34:56\nHDR=512\nX  =1316\nY  =1030\nTX =16\nTY =16\nAPT=2.8\nSPE=0.01\nFOCLEN=10\nBLKOFS=9\nORI=1\nEOHD\n"
		return append(append([]byte(head), make([]byte, 512+512-len(head))...), noise(1316*1030*5/4)...)
	}},
	{"smal-6", "96x64 c3 a3dab7ceb526970e", func() []byte {
		b := append(make([]byte, 16), noise(testPixels*2)...)
		b[2] = 6
		little.PutUint32(b[8:], uint32(len(b)))
		little.PutUint16(b[12:], testHeight)
		little.PutUint16(b[14:], testWidth)
		little.PutUint16(b[16:], 32)
		return b
	}},
	{"smal-9", "96x64 c3 68685c488793c325", func() []byte {
		b := append(make([]byte, 0x200), noise(testPixels*2)...)
		b[2] = 9
		little.PutUint32(b[3:], uint32(len(b)))
		little.PutUint32(b[7:], 0x200)
		little.PutUint16(b[11:], testHeight)
		little.PutUint16(b[13:], testWidth)
		b[67], b[71], b[78] = 0, 0x20, 4
		return b
	}},
	{"android-tight", "1296x1096 c3 41b1b7d551377090", func() []byte { return noise(2842624) }},
	{"android-loose", "2532x1902 c3 c59e27cc38e23f0e", func() []byte { return noise(9631728) }},
	{"minolta-rd175", "1534x986 c3 a265e8816ff9c7b6", func() []byte { return noise(1138688) }},
	{"broadcom", "3280x2464 c3 b3ef398fb2936aee", func() []byte {
		const size = 0x9cb600
		b := tiffFile(little, 42, nil, []entry{{0x10f, "RaspberryPi"}, {0x110, "RP_imx219"}})
		b = append([]byte("\xff\xd8\xff\xe0\x00\x04\x00\x00\xff\xe1\x10\x08Exif\x00\x00"), b...)
		raw := append(make([]byte, 0x8000), noise(size-0x8000)...)
		copy(raw, "BRCM")
		little.PutUint16(raw[0xd0:], 3280)
		little.PutUint16(raw[0xd2:], 2464)
		return append(b, raw...)
	}},
	{"quicktake-100", "640x480 c3 38541cc0be95c9a2", func() []byte {
		b := make([]byte, 736, 736+640*480)
		copy(b, "qktk")
		big.PutUint16(b[544:], 480)
		big.PutUint16(b[546:], 640)
		return append(b, noise(640*480)...)
	}},
	{"nokia", "96x64 c3 32d0843972ddf904", func() []byte {
		b := make([]byte, 512)
		copy(b, "NOKIARAW")
		little.PutUint32(b[300:], 512)
		little.PutUint32(b[304:], testPixels*5/4)
		little.PutUint16(b[308:], testWidth)
		little.PutUint16(b[310:], testHeight)
		return append(b, noise(testPixels*5/4)...)
	}},
}

// floatDNG returns a function that makes a DNG file with compressed floating-point samples.
//
// Parameters:
//   - bits: the number of bits of a sample.
//   - predictor: the number of the predictor in the TIFF format.
func floatDNG(bits, predictor int) func() []byte {
	return func() []byte {
		data := noise(testPixels * bits / 8)
		if bits == 32 { // Random bytes are not always a number.
			data = make([]byte, testPixels*4)
			for i, v := range floats(bayer(65535)) {
				data[i/4%testWidth+(3-i%4)*testWidth+i/4/testWidth*testWidth*4] = v
			}
		}
		b := deflated(data)
		tags := append(tiles(len(b)), entry{0x153, uint16(3)}, entry{0x13d, uint16(predictor)})
		return tiffFile(little, 42, b, dngTags(testWidth, testHeight, bits, 8, len(b), append(tags, bayerTags...)...))
	}
}

// panasonic returns a function that makes a Panasonic file with random data.
//
// Parameters:
//   - encoding: the version of the compression.
//   - width: the number of samples in a row.
//   - size: the length of the data.
func panasonic(encoding, width, size int) func() []byte {
	return func() []byte {
		bits := 14
		if encoding == 6 && width%11 != 0 {
			bits = 12
		}
		return tiffFile(little, 0x55, noise(size), []entry{
			{0x01, []byte("0410")}, {0x02, uint16(width)}, {0x03, uint16(testHeight)}, {0x04, uint16(0)}, {0x05, uint16(0)}, {0x06, uint16(testHeight)}, {0x07, uint16(width)},
			{0x09, uint16(2)}, {0x0a, uint16(bits)}, {0x0e, uint16(16383)}, {0x0f, uint16(16383)}, {0x10, uint16(16383)}, {0x17, uint16(200)},
			{0x1c, uint16(512)}, {0x1d, uint16(512)}, {0x1e, uint16(512)}, {0x24, uint16(500)}, {0x25, uint16(256)}, {0x26, uint16(400)},
			{0x2d, uint16(encoding)}, {0x10f, "Panasonic"}, {0x110, "DC-S1"}, {0x117, size}, {0x118, rawStart},
		})
	}
}

// phaseOneFile returns a function that makes a file of a Phase One digital back with random data.
//
// Parameters:
//   - version: the version of the compression.
func phaseOneFile(version int) func() []byte {
	return func() []byte {
		const table = 0x800 // the positions of the rows
		var b []byte
		for _, v := range []uint32{0x49494949, 0x52617700, 16, 0, 0, 0} {
			b = little.AppendUint32(b, v)
		}
		tags := [][3]int{{0x108, 0, testWidth}, {0x109, 0, testHeight}, {0x10a, 0, 0}, {0x10b, 0, 0}, {0x10c, 0, testWidth}, {0x10d, 0, testHeight},
			{0x10e, 0, version}, {0x10f, testPixels * 2, rawStart}, {0x110, 16, 0x700}, {0x112, 0, 0x1234}, {0x21c, testHeight * 4, table},
			{0x21d, 0, 100}, {0x222, 0, 48}, {0x223, 256, 0x900}, {0x224, 0, 32}, {0x225, 384, 0xa00}}
		little.PutUint32(b[16:], uint32(len(tags)))
		for _, t := range tags {
			for _, v := range [4]int{t[0], 1, t[1], t[2]} {
				b = little.AppendUint32(b, uint32(v))
			}
		}
		b = append(b, make([]byte, rawStart-len(b))...)
		copy(b[0x700:], "II\x00\x00\x00\x00\x00\x00\x10")
		for row := range testHeight {
			little.PutUint32(b[table+row*4:], uint32(row*testWidth*2))
		}
		for i := range 512 {
			b[0x900+i] = byte(i * 7 % 64 * (1 - i%2))
		}
		data := noise(testPixels*2 + 4000)
		data[3] = 0x48 // The first bits must be a code that sets the lengths.
		if version == 6 {
			for row := range testHeight {
				copy(data[row*testWidth*2:], phaseOneRow(row))
			}
		}
		return append(b, data...)
	}
}

// phaseOneRow makes a row of a file with the Phase One "S" compression: correct codes for the lengths, and random differences.
//
// Parameters:
//   - row: the number of the row.
func phaseOneRow(row int) (b []byte) {
	random, buffer, n := noise(testWidth*2+row), uint64(6), 16 // The differences have 6 bits.
	for block := range testWidth / 8 {
		codes, bits := uint64(0b1010_1), 5 // The lengths do not change.
		if block == 0 {
			codes, bits = 0b0010_0010_1, 9
		}
		buffer, n = buffer<<bits|codes, n+bits
		for i := range 8 {
			buffer, n = buffer<<6|uint64(random[block*8+i]&63), n+6
			for ; n >= 32; n -= 32 {
				b = little.AppendUint32(b, uint32(buffer>>(n-32)))
			}
		}
	}
	return little.AppendUint32(b, uint32(buffer<<(32-n)))
}

// fuji returns a function that makes a RAF file with random data.
//
// Parameters:
//   - model: the camera.
//   - width: the number of samples in a row.
//   - size: the length of the data.
func fuji(model string, width, size int) func() []byte {
	return func() []byte {
		b := make([]byte, 256)
		copy(b, "FUJIFILMCCD-RAW 0201FF393101")
		copy(b[0x1c:], model)
		big.PutUint32(b[84:], uint32(len(b)+size)) // the JPEG file with the EXIF data
		big.PutUint32(b[88:], rawStart+12)
		big.PutUint32(b[92:], 160)
		big.PutUint32(b[96:], 64)
		big.PutUint32(b[100:], 256)
		big.PutUint32(b[104:], uint32(size))
		big.PutUint32(b[160:], 3)
		for i, v := range []uint16{0x100, 4, 48, uint16(width), 0x121, 4, 48, uint16(width), 0x130, 4, 0x0c0c, 0} {
			big.PutUint16(b[164+i*2:], v)
		}
		b = append(append(b, noise(size)...), "\xff\xd8\xff\xe1\x10\x08Exif\x00\x00"...)
		return append(b, tiffFile(big, 42, nil, []entry{{0x10f, "FUJIFILM"}, {0x110, model}})...)
	}
}

// hash gives the FNV hash of a picture.
//
// Parameters:
//   - p: the picture.
func hash(p *Picture) string {
	h := uint64(14695981039346656037)
	for _, v := range p.Samples {
		h = (h ^ uint64(v)) * 1099511628211
	}
	return fmt.Sprintf("%dx%d c%d %x", p.Width, p.Height, p.Colors, h)
}

// TestDecode examines all decoders with small files. With the variable LIBRAW_FILES, it writes the files to this directory.
func TestDecode(t *testing.T) {
	for _, s := range samples {
		t.Run(s.name, func(t *testing.T) {
			data := s.file()
			if directory := os.Getenv("LIBRAW_FILES"); directory != "" {
				if err := os.WriteFile(filepath.Join(directory, s.name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			examine(t, data, s.want, nil)
		})
	}
}

// examine decodes a file with the white balance of the camera and compares the picture.
//
// Parameters:
//   - t: the test.
//   - data: the file.
//   - want: the hash of the correct picture.
//   - change: changes the options, or nil.
func examine(t *testing.T, data []byte, want string, change func(o *Options)) {
	t.Helper()
	f, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	o := DefaultOptions()
	o.CameraWhiteBalance = true
	if change != nil {
		change(&o)
	}
	p, err := f.Decode(o)
	if err != nil {
		t.Fatal(err)
	}
	if got := hash(p); got != want {
		t.Errorf("the picture is %s, want %s", got, want)
	}
}

// TestQuality compares all methods for the missing colors with LibRaw.
func TestQuality(t *testing.T) {
	files := map[string]func() []byte{}
	for _, s := range samples {
		files[s.name] = s.file
	}
	for _, c := range []struct {
		file    string
		quality int
		want    string
	}{
		{"dng-12", 0, "96x64 c3 c868bcc033be650"},
		{"dng-12", 1, "96x64 c3 eb0e6b47dbfde637"},
		{"dng-12", 2, "96x64 c3 6d8844882fddbd35"},
		{"dng-12", 3, "96x64 c3 8b3b392e1b9d2738"},
		{"dng-12", 4, "96x64 c3 7bca9fbcac195fce"},
		{"dng-12", 11, "96x64 c3 12932a53b59d4995"},
		{"dng-12", 12, "96x64 c3 82560484e15dda35"},
		{"dng-xtrans", 1, "516x516 c3 f0a428131f7395a0"},
		{"dng-xtrans", 3, "516x516 c3 bcc2d1761500b6bf"},
	} {
		t.Run(fmt.Sprint(c.file, "-", c.quality), func(t *testing.T) {
			examine(t, files[c.file](), c.want, func(o *Options) { o.Quality = c.quality })
		})
	}
}

// TestPhotos compares the photos of rawsamples.ch with the results of LibRaw. The photos are not in the repository, because
// their license does not permit this. The variable LIBRAW_PHOTOS has the directory of the photos that you downloaded.
func TestPhotos(t *testing.T) {
	directory := os.Getenv("LIBRAW_PHOTOS")
	if directory == "" {
		t.Skip("the variable LIBRAW_PHOTOS is not set")
	}
	list, err := os.ReadFile("testdata/photos.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(list)) {
		name, want, _ := strings.Cut(strings.TrimSpace(line), " ")
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(directory, name))
			if err != nil {
				t.Skip(err)
			}
			examine(t, data, want, nil)
		})
	}
}

// TestDamage examines that damaged files give an error or a picture, but do not stop the program.
func TestDamage(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for _, s := range samples {
		if s.name == "dng-xtrans" { // This file is too large for many tests.
			continue
		}
		good := s.file()
		for range 5 {
			data := slices.Clone(good)
			for range 1 + random.IntN(8) {
				data[random.IntN(min(len(data), rawStart+64))] = byte(random.Uint32())
			}
			data = data[:len(data)-random.IntN(2)*random.IntN(len(data))]
			f, err := Open(data)
			if err != nil {
				continue
			}
			o := DefaultOptions()
			o.MaxMemory = 64
			f.Decode(o) // The result can be an error.
			f.Thumbnail()
		}
	}
}

// BenchmarkDecode measures the usual method for the two types of color filters.
func BenchmarkDecode(b *testing.B) {
	const width, height = 3000, 2000
	for _, c := range []struct {
		name   string
		colors []string
		tags   []entry
	}{{"Bayer", []string{"01", "12"}, bayerTags}, {"XTrans", trans, transTags}} {
		data := words(mosaic(width, height, 16383, c.colors...), little)
		data = tiffFile(little, 42, data, dngTags(width, height, 16, 1, len(data), c.tags...))
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(width * height)
			for b.Loop() {
				f, err := Open(data)
				if err == nil {
					_, err = f.Decode(DefaultOptions())
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
