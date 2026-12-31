// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from open.cpp and init_close_utils.cpp in LibRaw 0.22.3.

package libraw

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"strings"
)

// newLibRaw makes the state for one file.
//
// Parameters:
//   - data: the file.
func newLibRaw(data []byte) *libRaw {
	lr := &libRaw{options: DefaultOptions()}
	lr.source.input = &input{data: data}
	lr.unpacker.order = 0x4949
	lr.unpacker.thumbFormat = internalThumbnailJpeg
	lr.id.filters, lr.sizes.flip, lr.ident.tiffFlip = unknownFilters, unknownFlip, unknownFlip
	lr.id.colors, lr.id.rawCount = 3, 1
	lr.out.rawColor = true
	lr.sizes.pixelAspect = 1
	lr.color.camMul, lr.color.preMul = [4]float32{0, 1, 0, 0}, [4]float32{1, 1, 1, 0}
	for i := range lr.color.rgbCam {
		lr.color.rgbCam[i][i] = 1
	}
	for i := range lr.color.curve {
		lr.color.curve[i] = uint16(i)
	}
	lr.notes.canon.defaultCropAbsolute.l, lr.notes.canon.defaultCropAbsolute.t = -1, -1
	lr.notes.hasselblad.nIFDCM = [2]int{-1, -1}
	for i := range lr.tiffIfd {
		lr.tiffIfd[i].dng.balance = [4]float32{1, 1, 1, 1}
	}
	return lr
}

// guard changes the panic of a decoder to an error. A decoder also stops with a run-time error
// if a corrupt file gives an index that is not in the data.
//
// Parameters:
//   - err: the result of the function that has this function as its deferred call.
func guard(err *error) {
	switch r := recover().(type) {
	case nil:
	case runtime.Error:
		*err = errCorrupt
	case error:
		*err = r
	default:
		panic(r)
	}
}

// madeBy tells if a maker made the camera.
//
// Parameters:
//   - maker: a constant cameramaker….
func (lr *libRaw) madeBy(maker int) bool { return lr.id.makerIndex == maker }

// modelIn tells if the name of the camera starts with one of some texts, without regard to case.
//
// Parameters:
//   - prefixes: the texts.
func (lr *libRaw) modelIn(prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return hasPrefixFold(lr.id.model, p) })
}

// open reads the description of the picture.
func (lr *libRaw) open() {
	if lr.source.input.size() > maxFileSize {
		panic(errTooBig)
	}
	lr.identify()
	if (lr.out.fujiWidth != 0 || lr.unpacker.fujiLayout != 0) && lr.id.dngVersion == 0 {
		switch lr.loadRaw {
		case loadUnpacked, loadUnpackedFujiDBP, loadUnpackedFujiF700s20:
		default:
			panic(errUnsupported)
		}
	}
	lr.removeDeepThumbnails()
	lr.addThumbnail()
	if lr.loadRaw == loadNikon {
		lr.nikonReadCurve()
	}
	switch {
	case lr.madeBy(cameramakerNikon):
		lr.fixNikon()
	case lr.madeBy(cameramakerCanon):
		lr.fixCanon()
	case lr.madeBy(cameramakerKodak):
		lr.fixKodak()
	case lr.madeBy(cameramakerFujifilm):
		lr.fixFuji()
	case lr.madeBy(cameramakerPentax):
		lr.fixPentax()
	}
	if lr.loadRaw == loadPanasonic {
		lr.fixPanasonic()
	}
	lr.alignMargins()
	if lr.id.dngVersion != 0 {
		lr.fixDng()
	} else {
		lr.fixOthers()
	}
	if lr.loadRaw == loadNikonYuv {
		lr.useNikonSmallRaw()
	}
	lr.color.whiteBalanced = lr.loadRaw == loadNikonLoadSraw || lr.loadRaw == loadSonyYcbcr && lr.madeBy(cameramakerSony) ||
		lr.madeBy(cameramakerCanon) && lr.notes.canon.multishot[0] >= 8 && lr.notes.canon.multishot[1] > 0 ||
		lr.madeBy(cameramakerNikon) && lr.notes.nikon.exposureMode == 1 ||
		lr.madeBy(cameramakerPentax) && lr.notes.pentax.multiExposure
	lr.setPanasonicBlack()
	lr.readProfile()
	if lr.id.rawCount < 1 || lr.loadRaw == loadNone {
		panic(errUnsupported)
	}
	if lr.loadRaw == loadKodakYcbcr {
		lr.sizes.height += lr.sizes.height & 1
		lr.sizes.width += lr.sizes.width & 1
	}
}

// maxThumbnails is the largest number of thumbnails that the program lists.
const maxThumbnails = 8

// listThumbnail adds a thumbnail to the list, if there is space.
//
// Parameters:
//   - t: the thumbnail.
func (lr *libRaw) listThumbnail(t thumbnailItem) {
	if len(lr.thumbs) < maxThumbnails {
		lr.thumbs = append(lr.thumbs, t)
	}
}

// removeDeepThumbnails deletes the thumbnails with more than 8 bits of new Nikon cameras.
func (lr *libRaw) removeDeepThumbnails() {
	if !lr.madeBy(cameramakerNikon) || len(lr.thumbs) <= 1 ||
		!lr.modelIn("Z 8", "Z6_3") && !strings.EqualFold(lr.id.model, "Z f") {
		return
	}
	kept := slices.DeleteFunc(slices.Clone(lr.thumbs), func(t thumbnailItem) bool { return t.tmisc&0x1f > 8 })
	if len(kept) == 0 {
		lr.thumbs = lr.thumbs[:1]
		return
	}
	if len(kept) < len(lr.thumbs) {
		size := func(t thumbnailItem) int64 { return int64(t.twidth) * int64(t.theight) * int64(t.tmisc&0x1f) }
		t := slices.MaxFunc(kept, func(a, b thumbnailItem) int { return cmp.Compare(size(a), size(b)) })
		lr.source.toffset, lr.thumb.tlength, lr.unpacker.thumbFormat = t.toffset, t.tlength, t.tformat
		lr.thumb.twidth, lr.thumb.theight, lr.unpacker.thumbMisc = t.twidth, t.theight, t.tmisc
	}
	lr.thumbs = kept
}

// selectedThumbnail gives the thumbnail that is the best one for a preview.
func (lr *libRaw) selectedThumbnail() thumbnailItem {
	return thumbnailItem{
		toffset: lr.source.toffset, tlength: lr.thumb.tlength, tformat: lr.unpacker.thumbFormat,
		tmisc: lr.unpacker.thumbMisc, twidth: lr.thumb.twidth, theight: lr.thumb.theight,
	}
}

// addThumbnail adds the selected thumbnail to the list, if it is not there.
func (lr *libRaw) addThumbnail() {
	selected := lr.selectedThumbnail()
	listed := slices.ContainsFunc(lr.thumbs, func(t thumbnailItem) bool {
		return t.toffset == selected.toffset && t.tlength == selected.tlength
	})
	if !listed || selected.tlength == 0 && selected.toffset == 0 {
		lr.listThumbnail(selected)
	}
}

// divideBlack divides all black levels.
//
// Parameters:
//   - n: the divisor.
func (lr *libRaw) divideBlack(n uint32) {
	lr.color.black /= n
	levels := lr.color.cblack[:]
	for c := range 4 {
		levels[c] /= n
	}
	for i := range levels[6:][:levels[4]*levels[5]] {
		levels[6+i] /= n
	}
}

// fixNikon selects the decoder and the levels for a Nikon camera.
func (lr *libRaw) fixNikon() {
	s, size := &lr.sizes, lr.unpacker.dataSize
	if lr.modelIn("Z") || strings.EqualFold(lr.id.model, "D6") {
		if int64((s.rawWidth*7/4+15)/16*16*s.rawHeight) == size {
			lr.loadRaw = loadNikon14bit
		}
		if int64((s.rawWidth*21/4+15)/16*16*s.rawHeight) == size {
			lr.loadRaw = loadNikon14bit
			lr.id.filters = 0
		}
	}
	if lr.loadRaw == loadPacked && lr.unpacker.loadFlags == 0 && size*2 == int64(s.rawHeight*s.rawWidth*3) &&
		(lr.modelIn("D810") || strings.EqualFold(lr.id.model, "D4S")) {
		lr.unpacker.loadFlags = 80
	}
	switch lr.loadRaw {
	case loadNikon, loadPacked, loadNikonLoadPaddedPackedRaw:
		if lr.unpacker.tiffBps == 12 && !strings.HasPrefix(lr.id.model, "COOLPIX") {
			lr.color.maximum = 4095
			lr.divideBlack(4)
		}
	}
}

// useNikonSmallRaw prepares the decoder for the small raw files of Nikon.
func (lr *libRaw) useNikonSmallRaw() {
	lr.loadRaw = loadNikonLoadSraw
	lr.color.black = 0
	clear(lr.color.cblack[:])
	lr.id.filters, lr.id.colors, lr.unpacker.tiffSamples = 0, 3, 3
	for i := range 3073 {
		x := float64(i) / 3072
		y := 1 - math.Exp(float64(5.79342238397656e-02*x)-float64(3.28163551282665*x*x)+float64(8.43136004842678*x*x*x)-float64(1.03533181861023e+01*x*x*x*x))
		lr.color.curve[i] = uint16(int(max(y, 0) * 16383))
	}
	lr.color.rgbCam = [3][4]float32{{1}, {0, 1}, {0, 0, 1}}
}

// fixCanon sets the size of the sensor for the small raw files of Canon.
func (lr *libRaw) fixCanon() {
	s, notes := &lr.sizes, &lr.notes.canon
	if lr.loadRaw != loadCanonSraw || s.rawWidth <= 0 {
		return
	}
	ratio := float32(s.rawHeight) / float32(s.rawWidth)
	if (ratio < 0.57 || ratio > 0.75) && notes.sensorHeight > 1 && notes.sensorWidth > 1 {
		crop := &notes.defaultCropAbsolute
		s.rawWidth, s.rawHeight = int(notes.sensorWidth), int(notes.sensorHeight)
		s.leftMargin, s.topMargin = int(crop.l), int(crop.t)
		s.width, s.height = int(crop.r)-int(crop.l)+1, int(crop.b)-int(crop.t)+1
	} else if s.rawWidth == 4032 && s.rawHeight == 3402 && strings.EqualFold(lr.id.model, "EOS 80D") {
		s.rawWidth, s.rawHeight = 4536, 3024
		s.leftMargin, s.topMargin = 28, 8
		s.width, s.height = s.rawWidth-s.leftMargin, s.rawHeight-s.topMargin
	} else {
		return
	}
	lr.unpacker.loadFlags |= 256
	s.rawPitch = uint32(8 * s.rawWidth)
}

// fixKodak sets the levels for the Canon cameras that Kodak made.
func (lr *libRaw) fixKodak() {
	if lr.loadRaw == loadLosslessJpeg && lr.notes.canon.recordMode != 0 && lr.modelIn("EOS D2000", "EOS D6000") {
		lr.color.black, lr.color.maximum = 0, 4501
		clear(lr.color.cblack[:])
		clear(lr.sizes.mask[:])
		lr.sizes.mask[0][3] = 1 // This prevents the search for masked areas.
		lr.unpacker.loadFlags |= 512
	}
}

// fixFuji selects the decoder for a Fuji camera.
func (lr *libRaw) fixFuji() {
	if lr.id.dngVersion != 0 {
		return
	}
	s := &lr.sizes
	if lr.loadRaw == loadUnpacked {
		pixels, size := int64(s.rawWidth)*int64(s.rawHeight), lr.unpacker.dataSize
		switch {
		case pixels*2 != size && pixels*7/4 == size:
			lr.loadRaw = loadFuji14bit
		case pixels*2 != size,
			lr.id.normalizedModel == "X-H2S" && lr.source.input.size() < size+lr.unpacker.dataOffset:
			lr.parseFujiCompressedHeader()
		}
	}
	if strings.HasPrefix(lr.id.model, "S20Pro") || strings.HasPrefix(lr.id.model, "F700") {
		s.rawWidth /= 2
		lr.loadRaw = loadUnpackedFujiF700s20
	}
}

// fixPanasonic selects the decoder for a new Panasonic camera, and sets the levels.
func (lr *libRaw) fixPanasonic() {
	encoding := lr.unpacker.panaEncoding
	if encoding < 6 || encoding > 8 {
		return
	}
	black := &lr.source.panaBlack
	copy(lr.color.cblack[:], []uint32{black[0], black[1], black[2], black[1], 0, 0})
	lr.color.black = 0
	lr.color.maximum = slices.Max(lr.color.linearMax[:3])
	// fits tells if the size of the data is correct for blocks of 16 bytes.
	width, height, size := lr.sizes.rawWidth, lr.sizes.rawHeight, lr.unpacker.dataSize
	fits := func(pixels int) bool {
		return width%pixels == 0 && int64(height)*int64(width/pixels*16) == size
	}
	valid := false
	switch encoding {
	case 6:
		if size == 0 {
			size = lr.source.input.size() - lr.unpacker.dataOffset
		}
		valid = fits(11) || fits(14)
		lr.loadRaw = loadPanasonicC6
	case 7:
		valid = fits(pick(lr.unpacker.panaBpp == 14, 9, 10))
		lr.loadRaw = loadPanasonicC7
	case 8:
		valid = lr.unpacker.pana8.stripeCount > 0
		lr.loadRaw = loadPanasonicC8
	}
	if !valid {
		panic(errUnsupported)
	}
}

// setPanasonicBlack uses the black levels of an old Panasonic file.
func (lr *libRaw) setPanasonicBlack() {
	black := lr.source.panaBlack
	if lr.loadRaw != loadPanasonic || !lr.madeBy(cameramakerPanasonic) || black[0] == 0 || black[1] == 0 || black[2] == 0 {
		return
	}
	add := uint32(0)
	switch lr.unpacker.panaEncoding {
	case 4:
		add = 15
	case 5:
		lr.out.zeroIsBad = false
	}
	copy(lr.color.cblack[:], []uint32{black[0] + add, black[1] + add, black[2] + add, black[1] + add})
	lr.color.black = takeSmallest(lr.color.cblack[:4])
}

// alignMargins moves the top left corner of the picture to the start of the color filter pattern.
func (lr *libRaw) alignMargins() {
	s := &lr.sizes
	if lr.madeBy(cameramakerFujifilm) && lr.id.filters == 9 {
		top, left := (s.topMargin+5)/6*6, (s.leftMargin+5)/6*6
		if top != s.topMargin || left != s.leftMargin {
			s.height -= top - s.topMargin
			s.width -= left - s.leftMargin
			s.topMargin, s.leftMargin = top, left
			lr.id.xtrans = lr.id.xtransAbs
		}
	} else if lr.out.fujiWidth == 0 && lr.id.filters >= 1000 {
		down, right := s.topMargin%2, s.leftMargin%2
		s.topMargin += down
		s.height -= down
		s.leftMargin += right
		s.width -= right
		if down+right != 0 {
			filters := uint32(0)
			for i := range 16 {
				filters |= uint32(lr.fc(i>>1+down, i&1+right)) << (i * 2)
			}
			lr.id.filters = filters
		}
	}
}

// fixDng corrects the white balance and the size of a DNG file.
func (lr *libRaw) fixDng() {
	s, model := &lr.sizes, lr.id.normalizedModel
	if colors := lr.id.colors; lr.id.filters == 0 && colors > 1 && colors < 5 {
		// The white level can be different for each color.
		var ranges [4]float32
		for c := range colors {
			ranges[c] = float32(lr.color.dngWhite[c] - lr.color.black - lr.color.cblack[c])
		}
		smallest, largest := slices.Min(ranges[:colors]), slices.Max(ranges[:colors])
		if smallest > 1 && largest < smallest*20 {
			for c := range colors {
				lr.color.camMul[c] /= ranges[c] / largest
				lr.color.preMul[c] /= ranges[c] / largest
			}
			lr.color.maximum = uint32(int64(float32(lr.color.cblack[0]) + largest))
		}
	}
	switch {
	case lr.madeBy(cameramakerPanasonic) && strings.EqualFold(model, "DMC-LX100"):
		s.width = 4288
	case lr.madeBy(cameramakerLeica) && strings.EqualFold(model, "SL2"):
		s.height -= 16
	case lr.madeBy(cameramakerLeica) && strings.EqualFold(model, "SL3"):
		switch s.rawWidth {
		case 9536:
			s.width -= 12
		case 7424:
			s.width -= 14
		case 5312:
			s.width -= 18
		}
	case lr.madeBy(cameramakerSony):
		switch {
		case s.rawWidth == 3984:
			s.width = 3925
		case s.rawWidth == 4288:
			s.width = s.rawWidth - 32
		case s.rawWidth == 4928 && s.height < 3280:
			s.width = s.rawWidth - 8
		case s.rawWidth == 5504:
			s.width = s.rawWidth - pick(s.height > 3664, 8, 32)
		}
	}
}

// fixOthers corrects the size and the levels of files that are not DNG files.
func (lr *libRaw) fixOthers() {
	switch {
	case lr.madeBy(cameramakerSony):
		lr.fixSony()
	case lr.madeBy(cameramakerLeaf) && lr.id.model == "Credo 50":
		lr.color.preMul = [4]float32{1 / 0.3984, 1, 1 / 0.7666, 1}
	}
}

// fixPentax corrects the white balance of the Samsung GX20.
func (lr *libRaw) fixPentax() {
	if lr.ident.uniqueId != samsungGX20 {
		return
	}
	daylight := &lr.notes.pentax.daylight
	scale := [4]float32{1, 1, 1, 1}
	if daylight[1] != 0 {
		scale[0], scale[2] = 1.0503, 2.2867
	}
	for c := range scale {
		lr.color.preMul[c] = float32(int(float32(daylight[c]) * scale[c]))
	}
}

// fixSony corrects the size and the levels of a Sony file.
func (lr *libRaw) fixSony() {
	s := &lr.sizes
	if lr.id.normalizedModel == "DSC-F828" {
		lr.color.camMul = [4]float32{0, 1, 0, 0}
	}
	if lr.loadRaw == loadSonyArq {
		s.width = s.rawWidth - pick(s.rawWidth > 12000, 64, 32)
	}
	// These are the crop modes of cameras with a full frame sensor.
	between := func(low, high int) bool { return s.rawWidth > low && s.rawWidth < high }
	is := func(name string) bool { return strings.EqualFold(lr.id.model, name) }
	if (lr.modelIn("ILCE-7RM") || is("ILCA-99M2")) && (s.rawWidth == 5216 || s.rawWidth == 6304) ||
		is("ILCE-7R") && between(4579, 5020) || is("ILCE-7") && s.rawWidth == 3968 ||
		(lr.modelIn("ILCE-7M") || is("ILCE-9") || lr.ident.uniqueId == sonySLTA99) && between(3750, 4120) ||
		lr.modelIn("ILCE-7S") && s.rawWidth == 2816 {
		s.width = s.rawWidth - 32
	}
	if lr.loadRaw == loadPacked {
		lr.color.maximum = min(lr.color.maximum, 4095)
		if lr.color.black > 256 || lr.color.cblack[0] > 256 {
			lr.divideBlack(4)
		}
	}
}

// readProfile reads the ICC color profile.
func (lr *libRaw) readProfile() {
	size := min(int64(lr.source.profileLength), lr.source.input.size()-lr.source.profileOffset)
	lr.color.profile = nil
	if lr.source.profileLength != 0 && size > 0 && size < 256<<20 {
		lr.source.input.seek(lr.source.profileOffset, 0)
		lr.color.profile = slices.Clone(lr.source.input.next(int(size)))
	}
}
