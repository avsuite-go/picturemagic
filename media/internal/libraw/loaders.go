// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from decoder_info.cpp in LibRaw 0.22.3.

package libraw

// loaderFlags are the properties of a decoder.
type loaderFlags uint8

const (
	fixedMaximum loaderFlags = 1 << iota // The white level is correct.
	ownBuffer                            // The decoder makes the buffer for the samples.
	fullRows                             // The decoder of a picture with all colors gives the full rows of the sensor.
	directColors                         // The decoder writes to the buffer with four colors for each pixel.
)

// flagsOfLoaders has the decoders with special properties.
var flagsOfLoaders = map[loader]loaderFlags{
	loadAndroidTight:      fixedMaximum,
	loadAndroidLoose:      fixedMaximum,
	loadCanon600:          fixedMaximum,
	loadNikonCoolscan:     fixedMaximum,
	loadNikonLoadSraw:     fixedMaximum,
	loadNikonYuv:          fixedMaximum,
	loadRollei:            fixedMaximum,
	loadUnpackedReversed:  fixedMaximum,
	loadBroadcom:          fixedMaximum,
	loadNokia:             fixedMaximum,
	loadEightBit:          fixedMaximum,
	loadKodakC330:         fixedMaximum,
	loadKodakC603:         fixedMaximum,
	loadKodak262:          fixedMaximum,
	loadKodakYcbcr:        fixedMaximum,
	loadKodakRgb:          fixedMaximum,
	loadSmalV6:            fixedMaximum,
	loadSmalV9:            fixedMaximum,
	loadLosslessDng:       directColors,
	loadPackedDng:         directColors,
	loadSonyYcbcr:         fullRows,
	loadSonyArq:           fullRows,
	loadDeflateDng:        ownBuffer,
	loadUncompressedFpDng: ownBuffer,
}

// has tells if a decoder has a property.
//
// Parameters:
//   - flag: the property.
func (l loader) has(flag loaderFlags) bool { return flagsOfLoaders[l]&flag != 0 }

// loader names a function that decodes the raw picture.
type loader int

const (
	loadNone        loader = iota
	loadUnsupported        // a compression that this package does not have
	loadAndroidLoose
	loadAndroidTight
	loadBroadcom
	loadCanon600
	loadCanon
	loadCanonSraw
	loadCRX
	loadDeflateDng
	loadEightBit
	loadFuji14bit
	loadFujiCompressed
	loadHasselbladFull
	loadHasselblad
	loadImaconFull
	loadKodak262
	loadKodak65000
	loadKodakC330
	loadKodakC603
	loadKodakDc120
	loadKodakJpeg
	loadKodakRadc
	loadKodakRgb
	loadKodakYcbcr
	loadLeafHdr
	loadLosslessDng
	loadLosslessJpeg
	loadLossyDng
	loadMinoltaRd175
	loadNikon14bit
	loadNikonCoolscan
	loadNikonLoadPaddedPackedRaw
	loadNikon
	loadNikonLoadSraw
	loadNikonLoadStripedPackedRaw
	loadNikonYuv
	loadNokia
	loadOlympus
	loadPackedDng
	loadPacked
	loadPanasonicC6
	loadPanasonicC7
	loadPanasonicC8
	loadPanasonic
	loadPentax
	loadPhaseOne
	loadPhaseOneC
	loadPhaseOneS
	loadQuicktake100
	loadRollei
	loadSamsung2
	loadSamsung3
	loadSamsung
	loadSinar4shot
	loadSmalV6
	loadSmalV9
	loadSonyArq
	loadSonyArw2
	loadSonyArw
	loadSonyLjpeg
	loadSony
	loadSonyYcbcr
	loadUncompressedFpDng
	loadUnpacked
	loadUnpackedFujiDBP
	loadUnpackedFujiF700s20
	loadUnpackedReversed
)

// load decodes the raw picture.
//
// Parameters:
//   - l: the decoder.
func (lr *libRaw) load(l loader) {
	switch l {
	case loadAndroidLoose:
		lr.androidLooseLoadRaw()
	case loadAndroidTight:
		lr.androidTightLoadRaw()
	case loadBroadcom:
		lr.broadcomLoadRaw()
	case loadCanon600:
		lr.canon600LoadRaw()
	case loadCanon:
		lr.canonLoadRaw()
	case loadCanonSraw:
		lr.canonSrawLoadRaw()
	case loadCRX:
		lr.loadCRX()
	case loadDeflateDng:
		lr.deflateDngLoadRaw()
	case loadEightBit:
		lr.eightBitLoadRaw()
	case loadFuji14bit:
		lr.fuji14bitLoadRaw()
	case loadFujiCompressed:
		lr.fujiCompressedLoadRaw()
	case loadHasselbladFull:
		lr.hasselbladFullLoadRaw()
	case loadHasselblad:
		lr.hasselbladLoadRaw()
	case loadImaconFull:
		lr.imaconFullLoadRaw()
	case loadKodak262:
		lr.kodak262LoadRaw()
	case loadKodak65000:
		lr.kodak65000LoadRaw()
	case loadKodakC330:
		lr.kodakC330LoadRaw()
	case loadKodakC603:
		lr.kodakC603LoadRaw()
	case loadKodakDc120:
		lr.kodakDc120LoadRaw()
	case loadKodakJpeg:
		lr.kodakJpegLoadRaw()
	case loadKodakRadc:
		lr.kodakRadcLoadRaw()
	case loadKodakRgb:
		lr.kodakRgbLoadRaw()
	case loadKodakYcbcr:
		lr.kodakYcbcrLoadRaw()
	case loadLeafHdr:
		lr.leafHdrLoadRaw()
	case loadLosslessDng:
		lr.losslessDngLoadRaw()
	case loadLosslessJpeg:
		lr.losslessJpegLoadRaw()
	case loadLossyDng:
		lr.lossyDngLoadRaw()
	case loadMinoltaRd175:
		lr.minoltaRd175LoadRaw()
	case loadNikon14bit:
		lr.nikon14bitLoadRaw()
	case loadNikonCoolscan:
		lr.nikonCoolscanLoadRaw()
	case loadNikonLoadPaddedPackedRaw:
		lr.nikonLoadPaddedPackedRaw()
	case loadNikon:
		lr.nikonLoadRaw()
	case loadNikonLoadSraw:
		lr.nikonLoadSraw()
	case loadNikonLoadStripedPackedRaw:
		lr.nikonLoadStripedPackedRaw()
	case loadNikonYuv:
		lr.nikonYuvLoadRaw()
	case loadNokia:
		lr.nokiaLoadRaw()
	case loadOlympus:
		lr.olympusLoadRaw()
	case loadPackedDng:
		lr.packedDngLoadRaw()
	case loadPacked:
		lr.packedLoadRaw()
	case loadPanasonicC6:
		lr.panasonicC6LoadRaw()
	case loadPanasonicC7:
		lr.panasonicC7LoadRaw()
	case loadPanasonicC8:
		lr.panasonicC8LoadRaw()
	case loadPanasonic:
		lr.panasonicLoadRaw()
	case loadPentax:
		lr.pentaxLoadRaw()
	case loadPhaseOne:
		lr.phaseOneLoadRaw()
	case loadPhaseOneC:
		lr.phaseOneLoadRawC()
	case loadPhaseOneS:
		lr.phaseOneLoadRawS()
	case loadQuicktake100:
		lr.quicktake100LoadRaw()
	case loadRollei:
		lr.rolleiLoadRaw()
	case loadSamsung2:
		lr.samsung2LoadRaw()
	case loadSamsung3:
		lr.samsung3LoadRaw()
	case loadSamsung:
		lr.samsungLoadRaw()
	case loadSinar4shot:
		lr.sinar4shotLoadRaw()
	case loadSmalV6:
		lr.smalV6LoadRaw()
	case loadSmalV9:
		lr.smalV9LoadRaw()
	case loadSonyArq:
		lr.sonyArqLoadRaw()
	case loadSonyArw2:
		lr.sonyArw2LoadRaw()
	case loadSonyArw:
		lr.sonyArwLoadRaw()
	case loadSonyLjpeg:
		lr.sonyLjpegLoadRaw()
	case loadSony:
		lr.sonyLoadRaw()
	case loadSonyYcbcr:
		lr.sonyYcbcrLoadRaw()
	case loadUncompressedFpDng:
		lr.uncompressedFpDngLoadRaw()
	case loadUnpacked:
		lr.unpackedLoadRaw()
	case loadUnpackedFujiDBP:
		lr.unpackedLoadRawFujiDBP()
	case loadUnpackedFujiF700s20:
		lr.unpackedLoadRawFujiF700s20()
	case loadUnpackedReversed:
		lr.unpackedLoadRawReversed()
	default:
		panic(errUnsupported)
	}
}
