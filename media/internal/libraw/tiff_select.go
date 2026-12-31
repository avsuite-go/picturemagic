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
	"math"
	"math/bits"
	"slices"
	"strings"
)

// useIfd takes the description of the raw picture from a TIFF directory.
//
// Parameters:
//   - d: the directory.
func (lr *libRaw) useIfd(d *tiffIfd) {
	u := &lr.unpacker
	lr.sizes.rawWidth, lr.sizes.rawHeight = d.tWidth, d.tHeight
	u.tiffBps, u.tiffCompress, u.tiffSampleformat = uint32(d.bps), uint32(d.comp), uint32(d.sampleFormat)
	u.dataOffset, u.dataSize = d.offset, d.bytes
	u.tiffSamples = uint32(d.samples)
	u.tileWidth, u.tileLength = uint32(d.tTileWidth), uint32(d.tTileLength)
	lr.ident.tiffFlip = d.tFlip
	lr.other.shutter = d.tShutter
}

// hasSize tells if the size of the picture is possible.
func (d *tiffIfd) hasSize() bool {
	return d.tWidth >= 1 && d.tWidth <= 65535 && d.tHeight >= 1 && d.tHeight <= 65535
}

// isRGBA tells if the directory has a usual color picture with an alpha channel.
func (d *tiffIfd) isRGBA() bool {
	return d.phint == photometricRGB && d.hasExtraSamples && d.samples > 3
}

// applyTiff selects the directories with the raw picture and with the thumbnail, and the decoder.
func (lr *libRaw) applyTiff() {
	in, u := lr.source.input, &lr.unpacker
	u.thumbMisc = 16
	if lr.source.toffset != 0 {
		in.seek(lr.source.toffset, 0)
		var jh jhead
		if lr.ljpegStart(&jh, true) && jh.bits < 17 && jh.wide < 0x10000 && jh.high < 0x10000 {
			u.thumbMisc, lr.thumb.twidth, lr.thumb.theight = uint32(jh.bits), uint16(jh.wide), uint16(jh.high)
		}
	}
	ifds := lr.tiffIfd[:lr.ident.tiffNifds]
	for i := len(ifds) - 1; i >= 0; i-- {
		if ifds[i].tShutter != 0 {
			lr.other.shutter = ifds[i].tShutter
		}
		ifds[i].tShutter = lr.other.shutter
	}
	raw, samples := 0, 0
	if lr.id.dngVersion != 0 {
		raw, samples = lr.selectDNG(ifds)
	} else {
		raw, samples = lr.selectRaw(ifds)
	}
	if u.isNikonTransfer != 0 && raw >= 0 && u.tiffCompress == 1 {
		lr.fixNikonTransfer(&ifds[raw])
	}
	if u.tileWidth == 0 {
		u.tileWidth = math.MaxInt32
	}
	if u.tileLength == 0 {
		u.tileLength = math.MaxInt32
	}
	for i := len(ifds) - 1; i >= 0; i-- {
		if ifds[i].tFlip != 0 {
			lr.ident.tiffFlip = ifds[i].tFlip
		}
	}
	if raw >= 0 && lr.loadRaw == loadNone {
		lr.selectLoader(&ifds[raw])
	}
	if lr.id.dngVersion == 0 && (!lr.isRawFormat(ifds, raw) || raw >= 0 && ifds[raw].isRGBA()) {
		lr.id.rawCount = 0
	}
	lr.selectThumbnails(ifds, raw, samples)
}

// selectDNG selects the raw picture of a DNG file: the first main picture. It gives the index of
// the directory or -1, and the number of samples that a thumbnail must have.
//
// Parameters:
//   - ifds: the directories.
func (lr *libRaw) selectDNG(ifds []tiffIfd) (raw, samples int) {
	raw, count := -1, 0
	for i := range ifds {
		d := &ifds[i]
		if !d.hasSize() {
			continue
		}
		samples = max(1, min(max(samples, pick(d.samples == 2, 1, d.samples)), 3))
		if d.newsubfiletype != 0 || d.phint != photometricCFA && d.phint != photometricLinearRaw {
			continue
		}
		if raw < 0 {
			raw = i
		}
		// The Super CCD sensors of Fujifilm have two pictures with different sensitivity.
		count += pick(d.samples == 2, 2, 1)
	}
	lr.id.rawCount = uint32(count)
	if raw < 0 {
		return raw, samples
	}
	d, first := &ifds[raw], &ifds[0]
	lr.useIfd(d)
	lr.out.fujiWidth = uint16(d.tFujiWidth)
	if d.samples == 2 {
		return raw, samples
	}
	lr.id.filters = d.tFilters
	if d.phint == photometricLinearRaw {
		lr.id.filters = 0
	} else if d.tFilters == 0 && first.phint == photometricCFA {
		lr.id.filters = first.tFilters
	}
	s := &lr.sizes
	s.width, s.height, s.topMargin, s.leftMargin = d.tVwidth, d.tVheight, d.tTm, d.tLm
	switch {
	case d.dng.white != nil && d.dng.white[0] != 0:
		lr.color.maximum = d.dng.white[0]
	case d.sampleFormat <= 2 && d.bps > 0 && d.bps < 32:
		lr.color.maximum = 1<<d.bps - 1
	case d.sampleFormat == 3:
		lr.color.maximum = 1
	}
	return raw, samples
}

// selectRaw selects the raw picture of a TIFF file that is not a DNG file: the picture with the
// largest number of bits. It gives the index of the directory or -1, and the number of samples
// that a thumbnail must have.
//
// Parameters:
//   - ifds: the directories.
func (lr *libRaw) selectRaw(ifds []tiffIfd) (raw, samples int) {
	raw = -1
	sony := lr.isSony()
	ties := 0 // The number of pictures with the largest size.
	for i := range ifds {
		d := &ifds[i]
		if sony && d.bps > 33 && d.samples == 1 { // Some files have a wrong number of bits.
			d.bps = 14
			if d.dng.white != nil && d.dng.white[0] > 0 && d.dng.white[0] < 1<<15 {
				d.bps = bits.Len32(d.dng.white[0])
			}
		}
	}
	for i := range ifds {
		d := &ifds[i]
		if !d.hasSize() {
			continue
		}
		samples = min(max(samples, d.samples), 3)
		largest, size := int64(lr.sizes.rawWidth)*int64(lr.sizes.rawHeight), int64(d.tWidth)*int64(d.tHeight)
		if lr.unpacker.tiffBps != 0 {
			largest *= int64(lr.unpacker.tiffBps)
			size *= int64(d.bps)
		}
		preview := sony && d.bps == 8 && d.phint == photometricYCbCr && d.comp == 7 && d.samples == 3 && d.newsubfiletype == 1
		jpeg := d.comp == 6 && d.samples == 3 && !(sony && d.bps >= 12)
		if d.isRGBA() || preview || jpeg || d.bps < 0 || d.bps >= 33 || d.samples >= 13 || size == 0 || size < largest {
			continue
		}
		if size > largest {
			ties = 1
		} else if ties++; ties != 1 {
			continue
		}
		lr.useIfd(d)
		raw = i
	}
	if lr.id.rawCount == 1 && ties != 0 {
		lr.id.rawCount = uint32(ties)
	}
	return raw, samples
}

// fixNikonTransfer finds the correct number of bits in a file of the program Nikon Transfer.
//
// Parameters:
//   - d: the directory of the raw picture.
func (lr *libRaw) fixNikonTransfer(d *tiffIfd) {
	switch d.bps {
	case 16:
		d.bps = 14
		if int64(lr.sizes.rawWidth)*int64(lr.sizes.rawHeight)*3 == d.bytes*2 {
			d.bps = 12
		}
		lr.unpacker.tiffBps = uint32(d.bps)
	case 8: // A color picture, as in the files of a film scanner
		lr.unpacker.isNikonTransfer = 2
		lr.unpacker.coolscanGamma = 2.2
	}
}

// isCoolscan tells if the file comes from a Nikon film scanner.
func (lr *libRaw) isCoolscan() bool {
	return strings.HasPrefix(lr.id.software, "Nikon Scan") || lr.unpacker.isNikonTransfer == 2 || containsFold(lr.id.model, "COOLSCAN")
}

// isRawFormat gives false if the picture of a TIFF file is a usual picture and not sensor data.
//
// Parameters:
//   - ifds: the directories.
//   - raw: the index of the directory with the picture, or -1.
func (lr *libRaw) isRawFormat(ifds []tiffIfd, raw int) bool {
	u, maker := &lr.unpacker, lr.id.maker
	leaf := strings.HasPrefix(maker, "Leaf")
	if lr.isCoolscan() {
		return true
	}
	if u.tiffBps == 8 && !strings.HasPrefix(maker, "Phase") && !leaf && !containsFold(maker, "Kodak") &&
		!strings.Contains(lr.color.model2, "DEBUG RAW") {
		return false
	}
	if u.tiffSamples != 3 || raw < 0 || ifds[raw].bytes == 0 {
		return true
	}
	sonyYCC := ifds[raw].comp == 6 && ifds[raw].phint == photometricYCbCr && u.tiffBps >= 12 && lr.isSony()
	return u.tiffBps == 16 && leaf || sonyYCC || u.tiffBps == 14 || u.tiffCompress&^15 == 32768
}

// selectLoader selects the decoder from the compression of the raw picture.
//
// Parameters:
//   - d: the directory of the raw picture.
func (lr *libRaw) selectLoader(d *tiffIfd) {
	u, dng := &lr.unpacker, lr.id.dngVersion != 0
	pixels := int64(lr.sizes.rawWidth) * int64(lr.sizes.rawHeight)
	sony := !dng && lr.isSony()
	switch u.tiffCompress {
	case 32767: // Sony ARW
		switch {
		case !dng && d.bytes == pixels:
			u.tiffBps = 14
			lr.loadRaw = loadSonyArw2
		case sony && d.bytes == pixels*2:
			u.tiffBps = 14
			lr.loadRaw = loadUnpacked
		case d.bytes*8 != pixels*int64(u.tiffBps):
			lr.sizes.rawHeight += 8
			lr.loadRaw = loadSonyArw
		default:
			u.loadFlags = 80
			lr.setUnpackedLoader(d)
		}
	case 32769:
		u.loadFlags++
		lr.setUnpackedLoader(d)
	case 32770, 32773: // Samsung
		lr.setUnpackedLoader(d)
	case 0, 1:
		lr.selectPlainLoader(d, pixels)
	case 6, 7, 99:
		losslessModel := strings.EqualFold(lr.id.model, "ILCE-1") || hasPrefixFold(lr.id.model, "ILCE-7") || hasPrefixFold(lr.id.model, "ILCE-9")
		sony = !dng && strings.EqualFold(lr.id.maker, "SONY")
		switch {
		case sony && u.tiffCompress == 6 && d.phint == photometricYCbCr && d.bps >= 12 && d.samples == 3:
			lr.loadRaw = loadSonyYcbcr
			lr.id.filters, lr.id.colors = 0, 3
		case sony && (u.tiffCompress == 6 || u.tiffCompress == 7 && losslessModel && u.tiffBps == 14 && u.tiffSamples == 1):
			lr.loadRaw = loadSonyLjpeg
		default:
			lr.loadRaw = loadLosslessJpeg
		}
	case 262:
		lr.loadRaw = loadKodak262
	case 34713:
		lr.selectNikonLoader(d, pixels)
	case 65535:
		lr.loadRaw = loadPentax
	case 65000: // Kodak DCR
		switch d.phint {
		case photometricRGB:
			lr.loadRaw, lr.id.filters = loadKodakRgb, 0
		case photometricYCbCr:
			lr.loadRaw, lr.id.filters = loadKodakYcbcr, 0
		case photometricCFA:
			lr.loadRaw = loadKodak65000
		}
	case 32867, 34892, 8:
	default: // This includes the DNG files with JPEG XL and with VC-5 data.
		if !dng || u.tiffCompress != 52546 && u.tiffCompress != 9 {
			lr.id.rawCount = 0
		}
	}
}

// isOlympusFile tells if the file has the format of the Olympus cameras.
func (lr *libRaw) isOlympusFile() bool {
	return strings.HasPrefix(lr.id.maker, "OLYMPUS") || strings.HasPrefix(lr.id.maker, "OM Digi") ||
		hasPrefixFold(lr.id.maker, "CLAUSS") && hasPrefixFold(lr.id.model, "piX 5oo")
}

// selectPlainLoader selects the decoder for data without compression.
//
// Parameters:
//   - d: the directory of the raw picture.
//   - pixels: the number of samples of the sensor.
func (lr *libRaw) selectPlainLoader(d *tiffIfd, pixels int64) {
	u, dng := &lr.unpacker, lr.id.dngVersion != 0
	sony := !dng && lr.isSony()
	switch {
	case dng && u.tiffSampleformat == 3 && u.tiffBps > 8 && u.tiffBps%8 == 0 && u.tiffBps <= 32:
		lr.loadRaw = loadUncompressedFpDng
		return
	case sony && d.bytes == pixels*2:
		u.tiffBps = 14
		lr.loadRaw = loadUnpacked
		return
	case sony && d.samples == 4 && d.bytes == pixels*8: // Four exposures with a moved sensor
		u.tiffBps, u.tiffSamples = 14, 4
		lr.loadRaw = loadSonyArq
		lr.id.filters, lr.id.cdesc = 0, "RGBG"
		return
	case hasPrefixFold(lr.id.maker, "Nikon") && lr.isCoolscan():
		lr.loadRaw = loadNikonCoolscan
		lr.out.rawColor = true
		lr.id.colors, lr.id.filters = pick(u.tiffSamples == 3, 3, 1), 0
		return
	}
	if lr.isOlympusFile() && d.bytes*2 == pixels*3 {
		u.loadFlags = 24
	}
	if !dng && d.bytes*5 == pixels*8 {
		u.loadFlags, u.tiffBps = 81, 12
	}
	lr.setUnpackedLoader(d)
}

// setUnpackedLoader selects the decoder of raw data without compression from the bits of a sample.
//
// Parameters:
//   - d: the directory of the raw picture.
func (lr *libRaw) setUnpackedLoader(d *tiffIfd) {
	u := &lr.unpacker
	pixels := int64(lr.sizes.rawWidth) * int64(lr.sizes.rawHeight)
	switch u.tiffBps {
	case 8:
		lr.loadRaw = loadEightBit
	case 12:
		if d.phint == photometricRGB {
			u.loadFlags = 6
		}
		lr.loadRaw = loadPacked
		if hasPrefixFold(lr.id.maker, "NIKON") && hasPrefixFold(lr.id.model, "COOLPIX A1000") && u.dataSize == pixels*2 {
			lr.loadRaw = loadUnpacked
		}
	case 14, 16:
		if u.tiffBps == 14 {
			u.loadFlags = 0
		}
		lr.loadRaw = loadUnpacked
		if lr.isOlympusFile() && d.bytes*7 > pixels {
			lr.loadRaw = loadOlympus
		}
	}
}

// selectNikonLoader selects the decoder for a Nikon file from the size of the data.
//
// Parameters:
//   - d: the directory of the raw picture.
//   - pixels: the number of samples of the sensor.
func (lr *libRaw) selectNikonLoader(d *tiffIfd, pixels int64) {
	u := &lr.unpacker
	width, height := int64(lr.sizes.rawWidth), int64(lr.sizes.rawHeight)
	switch {
	case (width+9)/10*16*height == d.bytes:
		lr.loadRaw = loadPacked
		u.loadFlags = 1
	case pixels*3 == d.bytes*2:
		lr.loadRaw = loadPacked
		if strings.HasPrefix(lr.id.model, "N") {
			u.loadFlags = 80
		}
	case pixels*3 == d.bytes:
		lr.loadRaw = loadNikonYuv
		lr.gammaCurve(1/2.4, 12.92, decodeGamma, 4095)
		clear(lr.color.cblack[:])
		lr.id.filters = 0
	case pixels*2 == d.bytes:
		lr.loadRaw = loadUnpacked
		u.loadFlags = 4
		u.order = 0x4d4d
	case d.rowsPerStrip != 0 && len(d.stripOffsets) != 0 && len(d.stripOffsets) == len(d.stripByteCounts):
		lr.loadRaw = loadNikonLoadStripedPackedRaw
		for _, size := range d.stripByteCounts[:len(d.stripByteCounts)-1] {
			if size*2 != int64(d.rowsPerStrip)*width*3 {
				lr.loadRaw = loadNikon
				break
			}
		}
	case (width*3/2+15)/16*16*height == d.bytes:
		lr.loadRaw = loadNikonLoadPaddedPackedRaw
	default:
		lr.loadRaw = loadNikon
		lr.source.input.seek(d.offset, 0)
		if d.offset != 0 && lr.isNikonZ() && string(lr.source.input.next(4)) == "\xff\x10\xff\x50" {
			panic(errUnsupported) // This is JPEG XS data.
		}
	}
}

// isNikonZ tells if the camera can write data with the "High efficiency" compression.
func (lr *libRaw) isNikonZ() bool {
	model := lr.id.model
	return strings.HasPrefix(model, "NIKON Z 9") || strings.HasPrefix(model, "NIKON Z 8") || model == "NIKON Z f" || model == "NIKON Z6_3"
}

// selectThumbnails finds the thumbnails, and selects the largest one.
//
// Parameters:
//   - ifds: the directories.
//   - raw: the index of the directory with the raw picture, or -1.
//   - samples: the number of samples of a thumbnail.
func (lr *libRaw) selectThumbnails(ifds []tiffIfd, raw, samples int) {
	// value tells how good a thumbnail is.
	value := func(width, height, depth int) int { return width * height / (depth*depth + 1) }
	thumb, u := &lr.thumb, &lr.unpacker
	var selected *tiffIfd
	for i := range ifds {
		d := &ifds[i]
		if i == raw || d.samples != samples && (d.comp != 7 || d.samples != 1) || d.bps <= 0 || d.bps >= 33 ||
			d.phint == photometricCFA || d.phint == photometricLinearRaw || d.comp == 52546 || d.comp == 34892 ||
			d.tWidth|d.tHeight < 0 || d.tWidth|d.tHeight >= 0x10000 {
			continue
		}
		if value(d.tWidth, d.tHeight, d.bps) > value(int(thumb.twidth), int(thumb.theight), int(u.thumbMisc)) {
			thumb.twidth, thumb.theight, thumb.tlength = uint16(d.tWidth), uint16(d.tHeight), uint32(d.bytes)
			lr.source.toffset, u.thumbMisc = d.offset, uint32(d.bps)
			selected = d
		}
		if d.bytes > 0 && !slices.ContainsFunc(lr.thumbs, func(t thumbnailItem) bool { return t.toffset == d.offset }) {
			lr.listThumbnail(thumbnailItem{
				tformat: lr.thumbnailFormat(d), toffset: d.offset, tlength: uint32(d.bytes),
				twidth: uint16(d.tWidth), theight: uint16(d.tHeight), tmisc: uint32(d.bps | d.samples<<5),
			})
		}
	}
	if selected != nil {
		u.thumbMisc |= uint32(selected.samples << 5)
		u.thumbFormat = lr.thumbnailFormat(selected)
	}
}

// thumbnailFormat gives the format of the thumbnail in a directory.
//
// Parameters:
//   - d: the directory.
func (lr *libRaw) thumbnailFormat(d *tiffIfd) int {
	switch d.comp {
	case 0:
		return internalThumbnailLayer
	case 1:
		switch {
		case d.bps <= 8:
			return internalThumbnailPPM
		case strings.HasPrefix(lr.id.maker, "Imacon"):
			return internalThumbnailPpm16
		case lr.id.dngVersion != 0 && d.phint == photometricYCbCr && d.bps == 12:
			return internalThumbnailDNGYcbcr
		}
		return internalThumbnailKodakThumb
	case 65000:
		return pick(d.phint == photometricYCbCr, internalThumbnailKodakYcbcr, internalThumbnailKodakRGB)
	}
	return internalThumbnailJpeg
}
