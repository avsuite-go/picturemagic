// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from tiff.cpp in LibRaw 0.22.3.

package libraw

import (
	"slices"
	"strconv"
	"strings"
)

// The values of the entry about the meaning of the samples.
const (
	photometricRGB       = 2
	photometricYCbCr     = 6
	photometricCFA       = 32803
	photometricLinearRaw = 34892
)

// tiffIfd describes the picture of a TIFF directory.
type tiffIfd struct {
	tWidth, tHeight         int
	bps                     int // the number of bits of a sample
	comp                    int // the compression
	phint                   int // the meaning of the samples
	tFlip                   int
	samples                 int
	hasExtraSamples         bool
	offset                  int64
	bytes                   int64
	tTileWidth, tTileLength int
	sampleFormat            int
	predictor               int
	rowsPerStrip            int
	stripOffsets            []int64 // the positions of the strips, if there is more than one
	stripByteCounts         []int64
	tFilters                uint32
	tVwidth, tVheight       int
	tLm, tTm                int
	tFujiWidth              int
	tShutter                float32
	newsubfiletype          int
	dng                     dngInfo
}

// ifdReader reads the entries of a TIFF directory.
type ifdReader struct {
	*libRaw
	d            *tiffIfd // the description of the picture
	index        int      // the number of the directory
	base         int64    // the position that the offsets count from
	imaconLength int
	cfa          []byte  // the pattern of the color filters
	cfaColors    [4]byte // the numbers of the colors in the pattern
	sony         sonySR2
	dngMatrices
}

// parseTiff reads all directories of a TIFF file.
//
// Parameters:
//   - base: the start of the TIFF file, that the offsets count from.
func (lr *libRaw) parseTiff(base int64) bool {
	in := lr.source.input
	in.seek(base, 0)
	lr.unpacker.order = int16(lr.get2())
	if lr.unpacker.order != 0x4949 && lr.unpacker.order != 0x4d4d {
		return false
	}
	lr.get2()
	for {
		offset := int64(int32(lr.get4()))
		if offset == 0 || offset+base > in.size() {
			return true
		}
		in.seek(offset+base, 0)
		if !lr.parseTiffIfd(base) {
			return true
		}
	}
}

// parseTiffIfd reads a TIFF directory at the current position of the file. It gives false if the
// directory is not correct, or if there are too many.
//
// Parameters:
//   - base: the position that the offsets count from.
func (lr *libRaw) parseTiffIfd(base int64) bool {
	if lr.ident.tiffNifds >= len(lr.tiffIfd) {
		return false
	}
	r := &ifdReader{libRaw: lr, index: lr.ident.tiffNifds, base: base, cfa: make([]byte, 16), cfaColors: [4]byte{0, 1, 2, 3}}
	r.d = &lr.tiffIfd[r.index]
	r.dngMatrices.init()
	lr.ident.tiffNifds++
	count := int(lr.get2())
	if count > 512 {
		return false
	}
	for t := range lr.entries(base, 0, count) {
		done := false
		if lr.unpacker.isPanaRaw {
			done = r.parsePanasonicTag(t)
		} else {
			done = r.parseStartTag(t)
		}
		if !done && !r.parsePictureTag(t) && !r.parseCameraTag(t) && !r.parseDNGTag(t) {
			r.parsePrivateTag(t)
		}
	}
	r.sony.parse(lr, 0, noteInRaw)
	r.useMatrices()
	return true
}

// parseStartTag reads the entries that have a different function in Panasonic files. It gives
// false if the entry is not one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseStartTag(t tiffTag) bool {
	switch t.id {
	case 0x0001:
		if t.length == 4 {
			r.unpacker.isPanaRaw = r.get4() != 0
		}
	case 0x000b:
		r.readSoftware()
	case 0x001c, 0x001d, 0x001e:
		r.color.cblack[t.id-0x001c] = uint32(r.get2())
		r.color.cblack[3] = r.color.cblack[1]
	case 0x0111, 0x0201, 0xf007: // StripOffsets, JPEGInterchangeFormat, and the offset of Fujifilm
		r.readPictureOffset(t)
	default:
		return false
	}
	return true
}

// readPictureOffset reads the position of the data of the picture.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) readPictureOffset(t tiffTag) {
	if t.id == 0x0111 || t.id == 0x0118 {
		r.d.stripOffsets = r.readStrips(t, r.base)
	}
	r.d.offset = int64(r.get4()) + r.base
	r.readJpegSize()
}

// readStrips reads the positions or the lengths of the strips. It does not change the position of
// the file, and gives nil if there is only one strip.
//
// Parameters:
//   - t: the entry.
//   - base: the number to add to each value.
func (r *ifdReader) readStrips(t tiffTag, base int64) []int64 {
	if t.length <= 1 || t.length >= 16384 {
		return nil
	}
	in := r.source.input
	defer in.seek(in.tell(), 0)
	strips := make([]int64, t.length)
	for i := range strips {
		strips[i] = int64(r.get4()) + base
	}
	return strips
}

// readSoftware reads the name of the program that made the file. Some programs write files that
// are not raw files.
func (lr *libRaw) readSoftware() {
	lr.id.software = lr.source.input.gets(64)
	for _, name := range []string{"Adobe", "dcraw", "UFRaw", "Bibble"} {
		if strings.HasPrefix(lr.id.software, name) {
			lr.id.rawCount = 0
		}
	}
	if lr.id.software == "Digital Photo Professional" {
		lr.id.rawCount = 0
	}
}

// isSony tells if the name of the camera maker starts with Sony.
func (lr *libRaw) isSony() bool { return hasPrefixFold(lr.id.maker, "Sony") }

// readJpegSize finds the size of a picture that is a JPEG file without other information.
func (r *ifdReader) readJpegSize() {
	d := r.d
	var jh jhead
	if d.bps != 0 || d.offset <= 0 {
		return
	}
	r.source.input.seek(d.offset, 0)
	if !r.ljpegStart(&jh, true) {
		return
	}
	sony := r.id.dngVersion == 0 && strings.EqualFold(r.id.maker, "SONY") && d.comp == 7
	d.comp, d.bps = 6, jh.bits
	switch {
	case sony && d.phint == photometricCFA:
		d.samples = 1
		return
	case sony && d.phint == photometricYCbCr && d.samples == 3:
		return
	}
	d.tWidth, d.tHeight, d.samples = jh.wide, jh.high, jh.clrs
	if jh.sraw == 0 && jh.clrs&1 == 0 {
		d.tWidth *= jh.clrs
	}
	if d.tWidth > 4*d.tHeight && jh.clrs&1 == 0 {
		d.tWidth /= 2
		d.tHeight *= 2
	}
	order := r.unpacker.order
	r.parseTiff(d.offset + 12)
	r.unpacker.order = order
}

// parsePictureTag reads the entries that describe the picture. It gives false if the entry is not
// one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parsePictureTag(t tiffTag) bool {
	in, d, u := r.source.input, r.d, &r.unpacker
	number := func() int { return int(int32(r.getint(t.typ))) }
	switch t.id {
	case 0x00fe: // NewSubfileType
		d.newsubfiletype = int(int32(r.getreal(t.typ)))
	case 0x0100, 0xf001: // ImageWidth
		d.tWidth = number()
	case 0x0101, 0xf002: // ImageLength
		d.tHeight = number()
	case 0x0102, 0xf003: // BitsPerSample
		if d.samples == 0 || t.id != 0x0102 {
			d.samples = t.length & 7
		}
		d.bps = number()
		if u.tiffBps < uint32(d.bps) {
			u.tiffBps = uint32(d.bps)
		}
	case 0x0103: // Compression
		d.comp = number()
	case 0x0106: // PhotometricInterpretation
		d.phint = int(r.get2())
	case 0x0112: // Orientation
		d.tFlip = int("50132467"[r.get2()&7] - '0')
	case 0x0115: // SamplesPerPixel
		d.samples = number() & 7
	case 0x0116: // RowsPerStrip
		d.rowsPerStrip = number()
	case 0x0117, 0x0202, 0xf008: // StripByteCounts, JPEGInterchangeFormatLength
		if t.id == 0x0117 {
			d.stripByteCounts = r.readStrips(t, 0)
		}
		d.bytes = int64(r.get4())
	case 0x013d: // Predictor
		d.predictor = number()
	case 0x0142: // TileWidth
		d.tTileWidth = number()
	case 0x0143: // TileLength
		d.tTileLength = number()
	case 0x0144: // TileOffsets
		if d.offset = in.tell(); t.length <= 1 {
			d.offset = int64(r.get4())
		}
		if t.length == 1 {
			d.tTileWidth, d.tTileLength = 0, 0
		}
		if t.length == 4 {
			r.loadRaw = loadSinar4shot
			r.id.rawCount = 5
		}
	case 0x0145: // TileByteCounts
		if d.bytes = in.tell(); t.length <= 1 {
			d.bytes = int64(r.get4())
		}
	case 0x014a: // SubIFDs
		r.readSubIfds(t.length)
	case 0x0152: // ExtraSamples
		d.hasExtraSamples = true
	case 0x0153: // SampleFormat
		d.sampleFormat = number()
	case 0x828d: // CFARepeatPatternDim
		if rows, cols := r.get2(), r.get2(); rows == 6 && cols == 6 {
			r.useXTrans()
		}
	case 0x828e, 0xfd09: // CFAPattern
		switch {
		case t.id == 0x828e && r.id.filters == xtransFilters:
			r.readXTrans()
		case t.length == 36:
			r.useXTrans()
			r.id.colors = 3
			r.readXTrans()
		case t.length > 0:
			r.readFilters(t.length)
		}
	default:
		return false
	}
	return true
}

// useXTrans sets the filter pattern of the X-Trans sensors, that has 6 x 6 samples.
func (r *ifdReader) useXTrans() { r.d.tFilters, r.id.filters = xtransFilters, xtransFilters }

// readXTrans reads the pattern of an X-Trans sensor.
func (r *ifdReader) readXTrans() {
	for i := range 36 {
		r.id.xtrans[i/6][i%6] = byte(r.source.input.getChar() & 3)
	}
}

// readSubIfds reads the directories that belong to the current directory.
//
// Parameters:
//   - count: the number of directories.
func (r *ifdReader) readSubIfds(count int) {
	in := r.source.input
	if r.id.model == "DSLR-A100" && r.d.tWidth == 3872 {
		r.loadRaw = loadSonyArw
		r.unpacker.dataOffset = int64(r.get4()) + r.base
		// The other entries describe a different picture.
		if r.index++; r.index >= len(r.tiffIfd) {
			panic(errCorrupt)
		}
		r.d = &r.tiffIfd[r.index]
		return
	}
	if strings.HasPrefix(r.id.maker, "Hasselblad") && r.unpacker.inHasselbladNotes {
		in.seek(4, 1)
		in.seek(int64(r.get4())+r.base, 0)
		r.parseTiffIfd(r.base)
		return
	}
	for range min(count, maxTags) {
		next := in.tell() + 4
		in.seek(int64(r.get4())+r.base, 0)
		if !r.parseTiffIfd(r.base) {
			return
		}
		in.seek(next, 0)
	}
}

// readFilters reads a pattern of color filters that has a maximum of 16 samples.
//
// Parameters:
//   - length: the number of samples.
func (r *ifdReader) readFilters(length int) {
	r.cfa = make([]byte, min(length, 16))
	r.source.input.read(r.cfa)
	r.id.colors = 0
	found := 0 // A bit for each color.
	for _, c := range r.cfa {
		if r.id.colors >= 4 {
			break
		}
		if c > 31 {
			continue
		}
		if found&(1<<c) == 0 {
			r.id.colors++
		}
		found |= 1 << c
	}
	switch found {
	case 1<<3 | 1<<4 | 1<<5: // Cyan, magenta and yellow
		copy(r.cfaColors[:], []byte{3, 4, 5})
	case 1<<1 | 1<<3 | 1<<4 | 1<<5: // Green, magenta, cyan and yellow
		r.cfaColors = [4]byte{5, 3, 4, 1}
	}
	r.setFilters()
}

// setFilters makes the filter number from the pattern and the numbers of its colors.
func (r *ifdReader) setFilters() {
	var number [256]uint32
	for c, color := range r.cfaColors[:r.id.colors] {
		number[color] = uint32(c)
	}
	r.id.cdesc = clipText(r.id.cdesc, r.id.colors)
	filters := uint32(0)
	for i := 15; i >= 0; i-- {
		filters = filters<<2 | number[r.cfa[i%len(r.cfa)]]
	}
	if filters == 0 {
		filters = unknownFilters
	}
	r.d.tFilters, r.id.filters = filters, filters
}

// parseCameraTag reads the entries about the camera and the photo. It gives false if the entry is
// not one of them.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseCameraTag(t tiffTag) bool {
	in, other := r.source.input, &r.other
	switch t.id {
	case 0x010f: // Make
		r.id.maker = in.gets(64)
	case 0x0110: // Model
		if !strings.HasPrefix(r.id.maker, "Hasselblad") || r.id.model == "" || r.notes.hasselblad.format == hfImacon {
			r.id.model = in.gets(64)
		}
	case 0x0131: // Software
		r.readSoftware()
	case 0x0132: // DateTime
		r.getTimestamp(false)
	case 0x02bc: // XMP
		switch t.typ {
		case exiftagTypeByte, exiftagTypeAscii, exiftagTypeSbyte, exiftagTypeUndefined:
			if t.length > 1 && t.length < 5100000 {
				r.id.xmpdata = in.next(t.length)
			}
		}
	case 0x829a: // ExposureTime
		other.shutter = r.getrealf(t.typ)
		r.d.tShutter = other.shutter
	case 0x8769: // ExifIFD
		in.seek(int64(r.get4())+r.base, 0)
		r.parseExif(r.base)
	case 0x8825: // GPSInfo
		in.seek(int64(r.get4())+r.base, 0)
		r.parseGps(r.base)
	case 0x8773, 0xc68f: // InterColorProfile, AsShotICCProfile
		r.source.profileOffset, r.source.profileLength = in.tell(), uint32(t.length)
	case 0x829d, 0x9205, 0x920a, 0xa405, 0xa431:
		r.parsePhotoTag(t)
	case 0xc62f: // CameraSerialNumber
		r.id.bodySerial = r.text(t, 64)
	default:
		return false
	}
	return true
}

// parsePhotoTag reads an entry that a TIFF directory and the Exif directory can have.
//
// Parameters:
//   - t: the entry.
func (lr *libRaw) parsePhotoTag(t tiffTag) {
	switch t.id {
	case 0x829d: // FNumber
		lr.other.aperture = lr.getrealf(t.typ)
	case 0x9205: // MaxApertureValue
		lr.lens.exifMaxAp = pow64(2, lr.getrealf(t.typ)/2)
	case 0x920a: // FocalLength
		lr.other.focalLen = lr.getrealf(t.typ)
	case 0xa405: // FocalLengthIn35mmFilm
		lr.lens.focalLengthIn35mmFormat = lr.get2()
	case 0xa431: // BodySerialNumber
		lr.id.bodySerial = lr.text(t, 64)
	}
}

// parsePrivateTag reads the entries that only some camera makers use.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parsePrivateTag(t tiffTag) {
	in, u, mul := r.source.input, &r.unpacker, &r.color.camMul
	switch t.id {
	case 0x0190:
		r.id.maker = "Sarnoff"
		r.color.maximum = 0xfff
	case 0x7010, 0x7200, 0x7201, 0x7221, 0x7250, 0x7303, 0x7313, 0x7310:
		r.parseSonyTag(t)
	case 0x827d, 0xfe02: // The second model name of Kodak
		if t.id == 0x827d || t.typ == exiftagTypeAscii {
			r.color.model2 = in.gets(64)
		}
	case 0x8290, 0xfe00:
		in.seek(int64(r.get4())+r.base, 0)
		r.parseKodakIfd(r.base)
	case 0x9102: // CompressedBitsPerPixel
		u.kodakCbpp = r.get4()
	case 0x9218: // The color matrix of old Kodak cameras
		r.out.rawColor = false
		for i := range 3 {
			r.getreal(t.typ)
			for c := range 3 {
				r.color.rgbCam[i][c] = r.getrealf(t.typ)
			}
		}
	case 0xfd04: // Kodak P-series
		if t.length >= 13 {
			in.seek(16, 1)
			u.dataOffset = int64(r.get4())
			in.seek(28, 1)
			u.dataOffset += int64(r.get4())
			r.loadRaw = loadPacked
		}
	case 0x8602, 0x8603, 0x8606, 0x85ff:
		r.parseLeafTag(t)
	case 0xa010: // Samsung
		u.stripOffset = int64(r.get4())
		switch r.d.comp {
		case 32770:
			r.loadRaw = loadSamsung
		case 32772:
			r.loadRaw = loadSamsung2
		case 32773:
			r.loadRaw = loadSamsung3
		}
	case 0xb4c3, 0xb4c7, 0xb4c2:
		r.parseImaconTag(t)
	case 0xc516, 0xc517: // Sinar
		if t.length >= 1 && t.length <= 2560000 {
			r.readSinarBalance(t.length)
		}
	case 0xc51a:
		if r.id.maker == "" {
			r.id.maker = "Hasselblad"
		}
	case 0xc634: // DNGPrivateData, and the private data of Sony
		r.parsePrivateData(t)
	case 0xc640: // The slices of a Canon CR2 file
		r.readShorts(u.cr2Slice[:])
	case 0xf000: // Fujifilm
		in.seek(int64(r.get4())+r.base, 0)
		r.parseTiffIfd(r.base)
	case 0xf006:
		if r.sizes.rawHeight = 0; r.d.bps <= 12 {
			r.loadRaw = loadPacked
			u.loadFlags = uint32(pick(r.get4() != 0, 24, 80))
		}
	case 0xf00e: // The white balance of Fujifilm
		for _, c := range [3]int{1, 0, 2} {
			mul[c] = float32(r.getint(t.typ))
		}
	}
}

// parseSonyTag reads the entries that only Sony files have.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseSonyTag(t tiffTag) {
	cblack, mul := r.color.cblack[:4], &r.color.camMul
	switch t.id {
	case 0x7010: // The tone curve has 5 parts. Each part is two times as steep as the part before.
		points := [6]int{5: 4095}
		for c := range 4 {
			points[c+1] = int(r.get2() >> 2 & 0xfff)
		}
		for i := range 5 {
			for j := points[i] + 1; j <= points[i+1]; j++ {
				r.color.curve[j] = r.color.curve[j-1] + 1<<i
			}
		}
	case 0x7200, 0x7201, 0x7221:
		r.sony.readTag(r.libRaw, t)
	case 0x7250:
		r.parseMinolta(r.source.input.tell())
		r.sizes.rawWidth = 0
	case 0x7303:
		for _, c := range [4]int{1, 0, 2, 3} {
			mul[c] = float32(r.get2())
		}
	case 0x7313:
		for _, c := range [4]int{0, 1, 3, 2} {
			mul[c] = float32(r.get2())
		}
	case 0x7310:
		r.readBlackLevels()
		r.color.black = takeSmallest(cblack)
	}
}

// parseLeafTag reads the entries of Leaf digital backs.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseLeafTag(t tiffTag) {
	in := r.source.input
	switch t.id {
	case 0x8602: // The white balance
		for _, c := range [4]int{1, 0, 3, 2} {
			if q := r.get2(); q != 0 {
				r.color.camMul[c] = 4096 / float32(q)
			}
		}
	case 0x8603: // The color matrix
		name := in.readText(7)
		r.id.software = overlay(r.id.software, 0, name)
		if !strings.HasPrefix(name, "MATRIX") {
			return
		}
		r.id.colors = 4
		r.out.rawColor = false
		for i := range 3 {
			for _, c := range [4]int{1, 0, 3, 2} {
				in.scanFloat(&r.color.rgbCam[i][c])
			}
		}
	case 0x8606, 0x85ff: // The metadata
		if t.id == 0x8606 {
			r.parseMos(in.tell(), maxLeafDepth)
		}
		r.id.maker = "Leaf"
	}
}

// parseImaconTag reads the entries of Imacon digital backs.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parseImaconTag(t tiffTag) {
	in, s := r.source.input, &r.sizes
	switch t.id {
	case 0xb4c3:
		r.notes.hasselblad.format = hfImacon
		r.id.maker = "Imacon"
		r.unpacker.dataOffset = in.tell()
		r.imaconLength = t.length
		return
	case 0xb4c7:
		if r.imaconLength == 0 {
			return
		}
		in.seek(38, 1)
	}
	in.seek(40, 1)
	s.rawWidth, s.rawHeight = int(r.get4()), int(r.get4())
	s.leftMargin = int(r.get4() & 7)
	s.width = s.rawWidth - s.leftMargin - int(r.get4()&7)
	s.topMargin = int(r.get4() & 7)
	s.height = s.rawHeight - s.topMargin - int(r.get4()&7)
	if s.rawWidth == 7262 {
		s.leftMargin = 7
		if s.width, s.height = 7244, 5444; r.imaconLength == 234317952 {
			s.width, s.height = 7216, 5412
			r.id.filters = 0
		}
	}
	in.seek(52, 1)
	for c := range 3 {
		r.color.camMul[c] = r.getrealf(exiftagTypeFloat)
	}
	in.seek(114, 1)
	s.flip = int(r.get2()>>7) * 90
	if s.width*s.height*6 == r.imaconLength {
		if s.flip%180 == 90 {
			s.width, s.height = s.height, s.width
		}
		s.rawWidth, s.rawHeight = s.width, s.height
		s.leftMargin, s.topMargin, s.flip = 0, 0, 0
		r.id.filters = 0
	}
	megapixels := s.height * s.width / 1000000
	if megapixels == 32 {
		megapixels--
	}
	r.id.model = "Ixpress " + strconv.Itoa(megapixels) + "-Mp"
	r.loadRaw = loadImaconFull
	if r.id.filters != 0 {
		if s.leftMargin&1 != 0 {
			r.id.filters = 0x61616161
		}
		r.loadRaw = loadUnpacked
	}
	r.color.maximum = 0xffff
}

// readSinarBalance finds the white balance in the text of a Sinar file.
//
// Parameters:
//   - length: the length of the text.
func (r *ifdReader) readSinarBalance(length int) {
	text := r.source.input.next(length)
	if len(text) != length {
		panic(errCorrupt)
	}
	for line := range strings.Lines(cString(text)) {
		if values, found := strings.CutPrefix(line, "Neutral "); found {
			for c, v := range strings.Fields(values) {
				if c < 3 {
					r.color.camMul[c] = float32(atof(v))
				}
			}
		}
	}
}

// parsePrivateData reads the private data of a DNG file, or the raw data directory of a Sony file.
//
// Parameters:
//   - t: the entry.
func (r *ifdReader) parsePrivateData(t tiffTag) {
	in := r.source.input
	start, order := in.tell(), r.unpacker.order
	head := make([]byte, 8)
	copy(head, in.next(8))
	if string(head[:6]) == "Adobe\x00" {
		in.seek(start+6, 0)
		r.parseAdobeData(start, t.length)
	} else {
		if hasBytes(head, "RICOH\x00II", 8) || hasBytes(head, "RICOH\x00MM", 8) {
			r.unpacker.isPentaxRicohMakernotes = true
		}
		if hasBytes(head, "PENTAX \x00", 8) || hasBytes(head, "SAMSUNG\x00", 8) || r.unpacker.isPentaxRicohMakernotes {
			in.seek(start, 0)
			r.parseMakernote(r.base, 0, noteInCameraDNG)
		}
	}
	in.seek(start, 0)
	r.unpacker.order = order
	if r.id.dngVersion == 0 {
		at := int64(r.get4()) + r.base
		r.parseMinolta(at)
		in.seek(at, 0)
		r.parseTiffIfd(r.base)
	}
}

// parseAdobeData reads the private data that Adobe programs write. It has the notes of the camera
// maker, and possibly the metadata of the initial raw file.
//
// Parameters:
//   - start: the position of the data.
//   - length: the length of the data.
func (r *ifdReader) parseAdobeData(start int64, length int) {
	in := r.source.input
	r.unpacker.order = 0x4d4d
	for at := start + 6; at+8-start <= int64(length); {
		name := string(in.next(4))
		at += 8
		if name != "MakN" {
			continue
		}
		size := int64(r.get4())
		order := int16(r.get2())
		initial := int64(r.get4()) // The position in the initial raw file.
		r.unpacker.order = order
		next := in.tell() + size - 6
		r.parseMakernote(at+6-initial, 0, noteInAdobeDNG)
		in.seek(next, 0)
		switch string(in.next(4)) {
		case "RAF ":
			try(r.parseAdobeRAFMakernote)
		case "SR2 ":
			r.parseAdobeSR2()
		}
		return
	}
}

// readAt reads data from a position into a new buffer, and gives nil if the file is too short.
//
// Parameters:
//   - at: the position.
//   - size: the size of the data.
func (lr *libRaw) readAt(at int64, size int) []byte {
	lr.source.input.seek(at, 0)
	if at < 0 || at+int64(size) > lr.source.input.size() {
		return nil
	}
	return slices.Clone(lr.source.input.next(size))
}
