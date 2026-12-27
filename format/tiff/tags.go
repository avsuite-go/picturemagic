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

package tiff

// These are the numbers of the tags in a directory.
const (
	tagSubfileType       = 254
	tagOldSubfileType    = 255
	tagWidth             = 256
	tagHeight            = 257
	tagBitsPerSample     = 258
	tagCompression       = 259
	tagPhotometric       = 262
	tagFillOrder         = 266
	tagDocumentName      = 269
	tagDescription       = 270
	tagMake              = 271
	tagModel             = 272
	tagStripOffsets      = 273
	tagOrientation       = 274
	tagSamplesPerPixel   = 277
	tagRowsPerStrip      = 278
	tagStripByteCounts   = 279
	tagXResolution       = 282
	tagYResolution       = 283
	tagPlanarConfig      = 284
	tagPageName          = 285
	tagXPosition         = 286
	tagYPosition         = 287
	tagGroup3Options     = 292
	tagResolutionUnit    = 296
	tagPageNumber        = 297
	tagSoftware          = 305
	tagDateTime          = 306
	tagArtist            = 315
	tagHostComputer      = 316
	tagPredictor         = 317
	tagWhitePoint        = 318
	tagPrimaries         = 319
	tagColorMap          = 320
	tagTileWidth         = 322
	tagTileHeight        = 323
	tagTileOffsets       = 324
	tagTileByteCounts    = 325
	tagInkSet            = 332
	tagExtraSamples      = 338
	tagSampleFormat      = 339
	tagMinSample         = 340
	tagMaxSample         = 341
	tagJPEGTables        = 347
	tagLercParameters    = 50674
	tagYCbCrCoefficients = 529
	tagYCbCrSubsampling  = 530
	tagReferenceBlack    = 532
	tagXMP               = 700
	tagImageID           = 32781
	tagCopyright         = 33432
	tagIPTC              = 33723
	tagPhotoshop         = 34377
	tagExif              = 34665
	tagICC               = 34675
	tagGPS               = 34853
	tagKodak33423        = 33423
	tagKodak36867        = 36867
	tagMicroscope        = 34118 // Information that some electron microscopes write.
	tagPhotoshopLayers   = 37724
)

// These are the values of the tag Photometric, which tells how the samples give a color.
const (
	whiteIsZero = 0
	blackIsZero = 1
	photoRGB    = 2
	photoIndex  = 3
	photoMask   = 4
	photoInks   = 5
	photoYCbCr  = 6
	photoLab    = 8
	photoLogL   = 32844
	photoLogLuv = 32845
)

// These are the values of the tag ExtraSamples, which tells what the samples after the colors contain.
const (
	extraUnknown      = 0
	extraAssociated   = 1 // An alpha channel. The file has the colors after their multiplication with it.
	extraUnassociated = 2 // An alpha channel.
)

// These are the values of the tag SampleFormat.
const (
	formatUnsigned = 1
	formatSigned   = 2
	formatFloat    = 3
)

// These are the values of the tag SubfileType.
const (
	subfileReduced = 1 // A small version of a different image.
	subfilePage    = 2
	subfileMask    = 4
)
