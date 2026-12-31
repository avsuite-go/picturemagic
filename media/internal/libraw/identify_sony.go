// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from identify.cpp in LibRaw 0.22.3.

package libraw

import "strings"

// sonySize is the size of the picture for the width of the raw data. A negative width is the
// number of columns to remove from the raw data. A height of 0 does not change the height.
type sonySize struct{ rawWidth, width, height int }

// sonyCamera has the sizes of the pictures of some cameras.
type sonyCamera struct {
	ids   []uint64
	sizes []sonySize
	other int // the number of columns to remove for each other size
}

// sonyCameras has the cameras whose files have different sizes for each type of compression.
var sonyCameras = []sonyCamera{
	{
		ids:   []uint64{sonyILCE7RM5, sonyILCE7CR, sonyILXLR1},
		sizes: []sonySize{{6304, 0, 0}, {6656, 6272, 4180}, {9728, 9566, 6374}, {5120, 4776, 3180}, {9600, -36, 0}},
		other: 32,
	},
	{
		ids:   []uint64{sonyILCE9M3},
		sizes: []sonySize{{6048, -36, 0}, {6144, 6012, 4020}, {4096, 3944, 2644}, {3072, 3016, 2008}, {3968, 3948, 0}},
		other: 32,
	},
	{
		ids:   []uint64{sonyZVE1},
		sizes: []sonySize{{4608, 4256, 2846}},
	},
	{
		ids: []uint64{sonyILCE1},
		sizes: []sonySize{
			{8704, 8660, 5784}, {8672, -12, 0}, {6144, 5636, 3768}, {5664, -28, 0}, {5632, -4, 3756}, {4608, 4332, 2892},
		},
	},
	{
		ids:   []uint64{sonyILCE7M4, sonyILCE7CM2, sonyILMEFX2},
		sizes: []sonySize{{7168, 7028, 4688}, {4736, 4692, 0}, {5120, 4624, 3080}, {3584, 3516, 2344}, {7040, -12, 0}},
	},
	{
		ids:   []uint64{sonyILCE6700, sonyZVE10M2, sonyILMEFX30},
		sizes: []sonySize{{6656, 6240, 4168}},
		other: 32,
	},
}

// useSize sets the size of the picture of a camera that is in the list. It gives false if the
// camera has no special size.
//
// Parameters:
//   - s: the sizes of the file.
//   - id: the number of the camera.
func (c *sonyCamera) useSize(s *imageSizes, id uint64) bool {
	for _, camera := range c.ids {
		if camera != id {
			continue
		}
		for _, size := range c.sizes {
			if size.rawWidth != s.rawWidth {
				continue
			}
			if size.width < 0 {
				s.width = s.rawWidth + size.width
			} else if size.width > 0 {
				s.width = size.width
			}
			if size.height != 0 {
				s.height = size.height
			}
			return true
		}
		if c.other != 0 {
			s.width = s.rawWidth - c.other
		}
		return true
	}
	return false
}

// setSonySize sets the size, the levels and the filters for the Sony cameras.
func (lr *libRaw) setSonySize() {
	s, u, color, model := &lr.sizes, &lr.unpacker, &lr.color, lr.id.model
	if s.rawWidth > 3888 && color.black == 0 && color.cblack[0] == 0 {
		color.black = 512
		if lr.loadRaw != loadSonyArw2 {
			color.black = 128 << (u.tiffBps - 12)
		}
	}
	switch model {
	case "DSC-F828":
		s.width, s.leftMargin, s.mask[1][3] = 3288, 5, -17
		u.dataOffset, lr.loadRaw = 862144, loadSony
		lr.id.filters, lr.id.colors, lr.id.cdesc = 0x9c9c9c9c, 4, "RGBE"
		return
	case "DSC-V3":
		s.width, s.leftMargin, s.mask[0][1] = 3109, 59, 9
		u.dataOffset, lr.loadRaw = 787392, loadSony
		return
	}
	if lr.ident.uniqueId == sonyILCE7RM5 || lr.ident.uniqueId == sonyILCE7CR || lr.ident.uniqueId == sonyILXLR1 {
		sonyCameras[0].useSize(s, lr.ident.uniqueId)
		return
	}
	switch s.rawWidth {
	case 3984: // DSC-R1
		s.width, u.order = 3925, bigEndian
		return
	case 4288: // ILCE-7S and DSLR-A700
		s.width -= 32
		return
	case 4600: // DSLR-A350
		if model == "DSLR-A350" {
			s.height -= 4
		}
		color.black = 0
		return
	case 4928: // DSLR-A580, NEX-5N and others
		if s.height < 3280 {
			s.width -= 8
		}
		return
	case 5504: // DSC-RX100, ILCE-5000 and others
		s.width -= pick(s.height > 3664, 8, 32)
		return
	}
	if sonyCameras[1].useSize(s, lr.ident.uniqueId) {
		return
	}
	switch s.rawWidth {
	case 6048: // ILCE-7, ILCE-6000 and others
		s.width -= 24
		if strings.Contains(lr.id.normalizedModel, "RX1") || strings.Contains(lr.id.normalizedModel, "A99") {
			s.width -= 6
		}
		return
	case 7392: // ILCE-7R
		s.width -= 30
		return
	case 8000, 9600: // ILCE-7RM2, ILCE-7RM4 and others
		s.width -= 32
		return
	}
	for i := range sonyCameras {
		if sonyCameras[i].useSize(s, lr.ident.uniqueId) {
			return
		}
	}
	if model == "DSLR-A100" {
		if s.width == 3880 {
			s.height--
			s.rawWidth++
			s.width = s.rawWidth
		} else {
			s.height -= 4
			s.width -= 4
			u.order, u.loadFlags = bigEndian, 2
		}
		lr.id.filters = 0x61616161
	}
}
