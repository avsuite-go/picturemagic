// Copyright 2008-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from libraw_types.h in LibRaw 0.22.3.

package libraw

// libRaw holds the state of one file.
type libRaw struct {
	id        iparams
	sizes     imageSizes
	color     colordata
	other     imgother
	lens      lensInfo
	options   Options
	notes     makernotes
	thumb     thumbnail
	thumbs    []thumbnailItem
	rawData   rawdata
	image     [][4]uint16
	histogram histogram

	source   internalData
	out      internalOutputParams
	unpacker unpackerData
	ident    identifyData
	tls      decoderState

	tiffIfd [10]tiffIfd
	loadRaw loader
	damage  int64 // the first position with wrong data in the file, or 0
}
