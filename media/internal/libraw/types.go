// Copyright 2008-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from libraw_types.h and libraw_internal.h in LibRaw 0.22.3.

package libraw

// ph1 has the tags of a Phase One file: the compression, the positions of the key and the black levels, and the place
// where the parts of the sensor meet.
type ph1 struct {
	format   int
	keyOff   int
	tag21a   int
	tBlack   int
	splitCol int
	blackCol int
	splitRow int
	blackRow int
	tag210   float32
}

// internalOutputParams has the facts about the sensor that change the conversion.
type internalOutputParams struct {
	rawColor  bool // true if the program does not know the colors of the camera
	zeroIsBad bool // true if a zero in the raw data is a missing sample
	fujiWidth uint16
	mixGreen  bool // true if the picture has two green samples for each pixel
}

// iparams identifies the camera and describes its color filters.
type iparams struct {
	maker           string
	model           string
	software        string
	normalizedModel string
	makerIndex      int
	rawCount        uint32
	dngVersion      uint32
	colors          int
	filters         uint32
	xtrans          [6][6]byte
	xtransAbs       [6][6]byte
	cdesc           string
	xmpdata         []byte
	bodySerial      string
}

// rawInsetCrop is the part of the raw picture that the camera uses for its own pictures.
type rawInsetCrop struct {
	cleft   uint16
	ctop    uint16
	cwidth  uint16
	cheight uint16
}

// imageSizes has the size of the raw data, and the position and the size of the visible part.
type imageSizes struct {
	rawHeight   int
	rawWidth    int
	height      int
	width       int
	topMargin   int
	leftMargin  int
	rawPitch    uint32
	pixelAspect float64
	flip        int
	mask        [8][4]int
	crop        rawInsetCrop
}

// area is a rectangle: top, left, bottom and right.
type area struct {
	t int16
	l int16
	b int16
	r int16
}

// canonMakernotes has the information in the notes of Canon cameras.
type canonMakernotes struct {
	makernotesFlip      int
	wbi                 int     // the number of the white balance setting
	firmware            float64 // the version of the firmware
	channelBlackLevel   [4]uint32
	averageBlackLevel   uint32
	sensorWidth         int16
	sensorHeight        int16
	recordMode          int16
	multishot           [4]uint32
	defaultCropAbsolute area
}

// hasselbladMakernotes has the information in the notes of Hasselblad cameras.
type hasselbladMakernotes struct {
	sensorCode    int
	sensorSubCode int
	coatingCode   int
	uncropped     bool
	format        int    // the program or the camera that made the file
	nIFDCM        [2]int // the numbers of the directories that have the color matrix
	mnColorMatrix [4][3]float64
}

// fujiInfo has the information in the notes of Fujifilm cameras.
type fujiInfo struct {
	hasDirectory        bool // true if the file has the directory of the camera
	cropMode            uint16
	rafDataGeneration   int // 0 (unknown), 1 to 4, or fujiCompact
	rawWidth, rawHeight int
}

// olympusMakernotes has the information in the notes of Olympus cameras.
type olympusMakernotes struct {
	coding     [20]uint16 // the parameters of the compression
	validBits  uint16
	colorSpace uint16
}

// pentaxMakernotes has the information in the notes of Pentax cameras.
type pentaxMakernotes struct {
	multiExposure bool
	daylight      [4]uint16 // the white balance for daylight
}

// ricohMakernotes has the information in the notes of Ricoh cameras.
type ricohMakernotes struct {
	lensUnit int // the lens unit of the GXR camera, or 0
}

// samsungMakernotes has the information in the notes of Samsung cameras.
type samsungMakernotes struct {
	key [11]uint32 // the key of the metadata
}

// sonyInfo has the information in the notes of Sony cameras.
type sonyInfo struct {
	isSigmaLens      bool
	prdTotalBps      uint16
	prdActiveBps     uint16
	prdStorageMethod uint16 // 82: with padding, 89: without padding
	prdBayerPattern  uint16 // 1: RGGB, 4: GBRG
}

// colordata has the tone curve, the black and white levels, the white balance and the color matrices.
type colordata struct {
	curve                [65536]uint16
	cblack               [4104]uint32
	black                uint32
	dataMaximum          uint32
	maximum              uint32
	linearMax            [4]uint32
	fmaximum             float32
	white                [8][8]uint16
	camMul               [4]float32
	preMul               [4]float32
	cmatrix              [3][4]float32
	rgbCam               [3][4]float32
	camXyz               [4][3]float32
	phaseOneData         ph1
	flashUsed            float32
	canonEv              float32
	model2               string
	uniqueCameraModel    string
	localizedCameraModel string
	originalRawFileName  string
	profile              []byte
	whiteBalanced        bool
	dngWhite             [4]uint32 // the white level of each color in a DNG file
	hasMatrix            bool      // true if the table has a color matrix for the camera
}

// thumbnail has the size of the selected thumbnail.
type thumbnail struct {
	twidth  uint16
	theight uint16
	tlength uint32
}

// gpsInfo is the position of the camera.
type gpsInfo struct {
	known                     bool
	latitude, longitude       [3]float32 // the degrees, the minutes and the seconds
	latitudeRef, longitudeRef byte
	altitude                  float32
	altitudeRef               byte // 1 if the camera is below the sea level
}

// imgother has the settings of the camera.
type imgother struct {
	isoSpeed  float32
	shutter   float32
	aperture  float32
	focalLen  float32
	timestamp int64
	gps       gpsInfo
}

// rawdata holds the samples of the sensor: one, three or four for each pixel.
type rawdata struct {
	rawImage    []uint16
	color4Image [][4]uint16
	color3Image [][3]uint16
	ph1Cblack   [][2]int16
	ph1Rblack   [][2]int16
}

// makernotes has the information of the camera makers that the program needs later.
type makernotes struct {
	canon            canonMakernotes
	hasselblad       hasselbladMakernotes
	fuji             fujiInfo
	olympus          olympusMakernotes
	sony             sonyInfo
	pentax           pentaxMakernotes
	ricoh            ricohMakernotes
	samsung          samsungMakernotes
	nikon            nikonMakernotes
	phaseOneFirmware string // the text about the firmware of a Phase One digital back
}

// nikonMakernotes has the information in the notes of Nikon cameras.
type nikonMakernotes struct {
	exposureMode int
}

// internalData has the file and the position of the data that is not part of the picture.
type internalData struct {
	input         *input
	profileOffset int64
	profileLength uint32
	toffset       int64
	panaBlack     [4]uint32
}

// unpackerData has the position and the format of the raw data.
type unpackerData struct {
	order                   int16
	srawMul                 [4]uint16
	cr2Slice                [3]uint16
	kodakCbpp               uint32
	stripOffset             int64
	dataOffset              int64
	metaOffset              int64
	metaLength              uint32
	dataSize                int64
	thumbMisc               uint32
	thumbFormat             int
	fujiLayout              uint32
	tiffSamples             uint32
	tiffBps                 uint32
	tiffCompress            uint32
	tiffSampleformat        uint32
	zeroAfterFf             uint32
	tileWidth               uint32
	tileLength              uint32
	loadFlags               uint32
	fujiTotalLines          int
	fujiTotalBlocks         int
	fujiBlockWidth          int
	fujiBits                int
	fujiRawType             int
	fujiLossless            int
	panaEncoding            int
	panaBpp                 int
	pana8                   pana8Tags
	isNikonTransfer         uint32
	coolscanGamma           float32 // gamma value of a file of a Nikon film scanner, or 0
	rawStride               uint16
	crx                     crxHeader
	inPictureNotes          bool // true for the notes of one picture of a CR3 file
	inHasselbladNotes       bool
	isOlympus               bool
	isSony                  bool
	isPanaRaw               bool
	isPentaxRicohMakernotes bool // true for a Ricoh camera with the notes of Pentax
	hasBadOffsets           bool // true for an Olympus DNG file with wrong offsets in the notes
}

// jhead is the header of a JPEG picture without loss, with the state of its decoder.
type jhead struct {
	algo    int
	bits    int
	high    int
	wide    int
	clrs    int
	sraw    int
	psv     int
	restart int
	vpred   [6]int
	quant   [64]uint16
	idct    [64]uint16
	huff    [20][]uint16
	row     []uint16
}

// pana8Tags has the tags of the Panasonic compression version 8.
type pana8Tags struct {
	tag39                [6]uint32
	tag3A                [6]uint16
	tag3B                uint16
	initial              [4]uint16
	tag40a               [17]uint16
	tag40b               [17]uint16
	tag41                [17]uint16
	stripeCount          uint16
	stripeOffsets        [5]int64
	stripeLeft           [5]uint16
	stripeCompressedSize [5]uint32
	stripeWidth          [5]uint16
	stripeHeight         [5]uint16
}

// bitState holds the bits that a decoder read before it needed them.
type bitState[T uint32 | uint64] struct {
	bitbuf T
	vbits  int
	reset  bool // True after a marker in JPEG data.
}

// decoderState holds the data that the decoders keep between two calls.
type decoderState struct {
	getbits bitState[uint32]
	ph1Bits bitState[uint64]
}

const (
	unknownLens    = 1<<64 - 1 // no lens identifier
	unknownFlip    = -1        // no orientation
	unknownFilters = 1<<32 - 1 // no color filter pattern
	maxFileSize    = 1<<31 - 1 // the largest permitted file
)

// identifyData is the information that finds the camera model.
type identifyData struct {
	olympusExifCfa uint32
	uniqueId       uint64
	tiffNifds      int
	tiffFlip       int
	metadataBlocks int
}

// lensInfo describes the lens.
type lensInfo struct {
	exifMaxAp               float32
	focalLengthIn35mmFormat uint16
	makernotes              lensNotes
}

// lensNotes is the information of the camera maker about the lens.
type lensNotes struct {
	features           string // the letters after the name of the lens
	minFocal, maxFocal float32
	maxAp4MinFocal     float32
	maxAp4MaxFocal     float32
	lensFStops         float32
}

// thumbnailItem describes a thumbnail in the file.
type thumbnailItem struct {
	tformat int
	twidth  uint16
	theight uint16
	tlength uint32
	tmisc   uint32 // the number of bits, and the number of colors in the bits 5 and higher
	toffset int64
}
