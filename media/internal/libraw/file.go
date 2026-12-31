// Copyright 2008-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from libraw_types.h and libraw_c_api.cpp in LibRaw 0.22.3.

// Package libraw reads the raw files of digital cameras.
//
// The package is a port of the parts of LibRaw that a reader needs. [Open] reads the description of a file, and
// [File.Decode] makes the picture from the samples of the sensor.
//
// The file DETAILS.md of the module gives the technical information.
package libraw

// File is an open raw file.
type File struct {
	Info
	lr *libRaw
}

// Info describes a raw file.
type Info struct {
	Maker, Model    string  // the names of the camera
	Software        string  // the program or the firmware that made the file
	Serial          string  // the serial number of the camera
	Time            int64   // the time of the photo in seconds from 1970, without a time zone, or 0
	ISO             float32 // the sensitivity
	Shutter         float32 // the exposure time in seconds
	Aperture        float32 // the f-number
	FocalLength     float32 // the focal length in millimeters
	FocalLength35mm int     // the focal length for a 35 mm camera with the same view, or 0
	Balance         [4]float32
	Lens            Lens
	GPS             *GPS // the position of the camera, or nil

	Width, Height       int // the size of the picture before the orientation is applied
	RawWidth, RawHeight int // the size of the sensor
	Left, Top           int // the position of the picture on the sensor
	Flip                int // the orientation of the picture on the sensor, as a number of LibRaw

	ICC, XMP   []byte // the color profile and the XMP data, or nil
	Thumbnails int    // the number of thumbnails
}

// Lens describes a lens. The values that are not known are 0.
type Lens struct {
	Features           string  // the letters after the name of the lens
	MinFocal, MaxFocal float32 // the range of the focal lengths in millimeters
	MaxAperture        float32 // the smallest f-number from the EXIF data
	ApertureAtMinFocal float32 // the smallest f-number at the shortest focal length
	ApertureAtMaxFocal float32 // the smallest f-number at the longest focal length
	Stops              float32 // the number of aperture steps
}

// GPS is a position on the earth.
type GPS struct {
	Latitude, Longitude       [3]float32 // the degrees, the minutes and the seconds
	LatitudeRef, LongitudeRef byte       // the letters N, S, E and W, or 0
	Altitude                  float32    // the height in meters
	Below                     bool       // true if the altitude is below the sea level
}

// Open reads the description of a raw file.
//
// Parameters:
//   - data: the file. The package does not change it.
func Open(data []byte) (f *File, err error) {
	defer guard(&err)
	lr := newLibRaw(data)
	lr.open()
	return &File{Info: lr.info(), lr: lr}, nil
}

// Thumbnail reads the thumbnail that LibRaw selects. This is usually the largest one.
func (f *File) Thumbnail() (t *Thumbnail, err error) {
	defer guard(&err)
	return f.lr.thumbnail(f.lr.selectedThumbnail()), nil
}

// ThumbnailAt reads a thumbnail.
//
// Parameters:
//   - i: the index, less than the number of thumbnails.
func (f *File) ThumbnailAt(i int) (t *Thumbnail, err error) {
	defer guard(&err)
	return f.lr.thumbnail(f.lr.thumbs[i]), nil
}

// Decode makes the picture. Call it only one time for a file.
//
// Parameters:
//   - o: the settings.
func (f *File) Decode(o Options) (p *Picture, err error) {
	defer guard(&err)
	lr := f.lr
	lr.options = o
	lr.unpack()
	lr.process()
	p = lr.picture()
	p.Damage = lr.damage
	return p, nil
}

// info collects the description of the file.
func (lr *libRaw) info() Info {
	s, o, c, l := &lr.sizes, &lr.other, &lr.color, &lr.lens
	i := Info{
		Maker: lr.id.maker, Model: lr.id.model, Software: lr.id.software, Serial: lr.id.bodySerial,
		Time: o.timestamp, ISO: o.isoSpeed, Shutter: o.shutter, Aperture: o.aperture,
		FocalLength: o.focalLen, FocalLength35mm: int(l.focalLengthIn35mmFormat), Balance: c.camMul,
		Lens: Lens{
			Features: l.makernotes.features, MinFocal: l.makernotes.minFocal, MaxFocal: l.makernotes.maxFocal,
			MaxAperture: l.exifMaxAp, ApertureAtMinFocal: l.makernotes.maxAp4MinFocal,
			ApertureAtMaxFocal: l.makernotes.maxAp4MaxFocal, Stops: l.makernotes.lensFStops,
		},
		Width: s.width, Height: s.height, RawWidth: s.rawWidth, RawHeight: s.rawHeight,
		Left: s.leftMargin, Top: s.topMargin, Flip: s.flip,
		ICC: c.profile, XMP: lr.id.xmpdata, Thumbnails: len(lr.thumbs),
	}
	if g := &o.gps; g.known {
		i.GPS = &GPS{
			Latitude: g.latitude, Longitude: g.longitude, LatitudeRef: g.latitudeRef, LongitudeRef: g.longitudeRef,
			Altitude: g.altitude, Below: g.altitudeRef == 1,
		}
	}
	return i
}
