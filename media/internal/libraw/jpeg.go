// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from dng.cpp and kodak_decoders.cpp in LibRaw 0.22.3.

package libraw

import "github.com/avsuite-go/imagelibs/jpeg"

// jpegPicture is a decoded JPEG picture.
type jpegPicture struct {
	width, height int
	colors        int
	pix           []byte
}

// decodeJPEG decodes a JPEG picture with 8 bits for each sample.
//
// Parameters:
//   - data: the file; it can have other data behind the picture.
//   - pixels: the largest permitted number of pixels.
func decodeJPEG(data []byte, pixels int) *jpegPicture {
	d := jpeg.NewDecoder(data)
	h, err := d.ReadHeader()
	if err != nil || h.Precision != 8 {
		panic(errData)
	}
	if h.Width*h.Height > pixels {
		panic(errTooBig)
	}
	out, err := d.Start(jpeg.DecodeOptions{})
	if err != nil {
		panic(errData)
	}
	p := &jpegPicture{width: out.Width, height: out.Height, colors: out.Components}
	p.pix = make([]byte, p.width*p.height*p.colors)
	if _, err := d.ReadRows(p.pix, p.width*p.colors, p.height); err != nil {
		panic(errData)
	}
	return p
}
