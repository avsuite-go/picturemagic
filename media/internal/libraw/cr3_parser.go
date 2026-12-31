// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from cr3_parser.cpp in LibRaw 0.22.3.

package libraw

import "slices"

// cr3Kind tells what a box of a CR3 file has.
type cr3Kind int

const (
	cr3Unknown   cr3Kind = iota
	cr3Container         // other boxes
	cr3Leaf              // data
	cr3Mixed             // data or other boxes
)

// cr3Kinds has the known boxes. The names of the container boxes come from the standard for MP4
// files, and from Canon.
var cr3Kinds = makeCR3Kinds()

// makeCR3Kinds makes the table of the known boxes.
func makeCR3Kinds() map[string]cr3Kind {
	kinds := map[string]cr3Kind{}
	for _, list := range []struct {
		kind  cr3Kind
		names string
	}{
		{cr3Container, "dinfedtsfiiniproiprpmdiamecomeremframinfmoofmoovmvexpaenschisinfskipstblstsdstrktapttraftrakCCTPCRAW"},
		{cr3Leaf, "cdsccolrdimgfreefrmaftyphdlrhvcCiinfilocinfeipcoipmairefirotispemetamvhdpitmpixischmthmbtkhdurl urn " +
			"JPEGCDI1CMP1CNCVCCDTCTBOCMT1CMT2CMT3CMT4CNOPTHMBco64mdatmdhdnmhdstscstszsttsvmhd"},
		{cr3Mixed, "drefuuid"},
	} {
		for names := list.names; names != ""; names = names[4:] {
			kinds[names[:4]] = list.kind
		}
	}
	return kinds
}

// The identifiers of the uuid boxes.
const (
	cr3CanonID   = "\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48"
	cr3PreviewID = "\xea\xf4\x2b\x5e\x1c\x98\x4b\x88\xb9\xfb\xb7\xdc\x40\x6e\x4d\x16"
	cr3XMPID     = "\xbe\x7a\xcf\xcb\x97\xa9\x42\xe8\x9c\x71\x99\x94\x91\xe3\xaf\xac"
)

// maxCR3Depth is the largest number of boxes in each other, and maxCR3Tracks the largest number
// of tracks.
const (
	maxCR3Depth  = 32
	maxCR3Tracks = 16
)

// cr3Media tells what a track of a CR3 file has.
type cr3Media int

const (
	cr3Nothing cr3Media = iota
	cr3Raw
	cr3Jpeg
	cr3Notes // metadata of the camera for each picture
)

// cr3Track is a track of a CR3 file. A photo has different pictures in different tracks.
type cr3Track struct {
	crxHeader
	media    cr3Media
	isMeta   bool // true if the type of the track is metadata
	format   string
	pictures int   // the number of pictures
	size     int   // the length of the first picture
	offset   int64 // the position of the first picture
}

// cr3Box is a box of a CR3 file.
type cr3Box struct {
	path       string // the names of the box and of the boxes around it
	start, end int64  // the positions of its data
}

// size gives the length of the data.
func (b cr3Box) size() int64 { return b.end - b.start }

// cr3Parser reads the structure of a CR3 file.
type cr3Parser struct {
	*libRaw
	tracks []cr3Track
}

// parseCR3 reads the metadata of a CR3 file, and selects the picture.
func (lr *libRaw) parseCR3() {
	p := &cr3Parser{libRaw: lr}
	lr.id.maker = "Canon"
	order := lr.unpacker.order
	ok := p.parseBoxes("", 0, lr.source.input.size(), 0)
	lr.unpacker.order = order
	if ok && len(p.tracks) > 0 {
		p.selectTracks()
	}
}

// track gives the current track, or nil.
func (p *cr3Parser) track() *cr3Track {
	if n := len(p.tracks); n > 0 {
		return &p.tracks[n-1]
	}
	return nil
}

// parseBoxes reads the boxes in a part of the file. It gives false if there is an error, or if
// the last box is not known.
//
// Parameters:
//   - path: the names of the boxes around this part.
//   - start, end: the positions of the part.
//   - depth: the number of boxes around this part.
func (p *cr3Parser) parseBoxes(path string, start, end int64, depth int) bool {
	in := p.source.input
	if depth >= maxCR3Depth {
		return true
	}
	ok := true
	for at := start; at+8 <= end && at+8 < in.size(); {
		p.unpacker.order = 0x4d4d
		in.seek(at, 0)
		size, name := int64(p.get4()), string(in.next(4))
		kind := cr3Kinds[name]
		if ok = kind != cr3Unknown; !ok && depth == 0 && len(p.tracks) > 0 {
			return true
		}
		box := cr3Box{path: path + name, start: at + 8}
		switch size {
		case 0: // The box continues to the end of the file.
			if depth > 0 {
				return false
			}
			size = end - at
		case 1:
			if at+16 > end {
				return false
			}
			size = int64(p.get4()&0x7fffffff)<<32 | int64(p.get4())
			box.start += 8
		}
		box.end = at + size
		if box.end < box.start {
			return false
		}
		if name == "trak" {
			if len(p.tracks) == maxCR3Tracks {
				return ok
			}
			p.tracks = append(p.tracks, cr3Track{})
		}
		inner, good := p.parseBox(box)
		if !good {
			return false
		}
		if kind == cr3Container || inner > 0 && kind == cr3Mixed {
			if inner >= 0 && !p.parseBoxes(box.path, box.start+inner, box.end, depth+1) {
				return false
			}
		}
		at += size
	}
	return ok
}

// parseBox reads the data of a box. It gives the distance to the boxes in this box, or -1 if
// their data is not of interest.
//
// Parameters:
//   - box: the box. The position of the file is at its data.
func (p *cr3Parser) parseBox(box cr3Box) (inner int64, ok bool) {
	in, t := p.source.input, p.track()
	switch box.path {
	case "uuid":
		p.parseMainID(box)
	case "moovuuid":
		if string(in.next(16)) == cr3CanonID {
			return 16, true
		}
	case "moovuuidCCTP":
		return 12, true
	case "moovuuidCMT1", "moovuuidCMT2", "moovuuidCMT3", "moovuuidCMT4":
		return 0, p.parseMetadata(box)
	case "moovuuidTHMB":
		if box.size() > 16 {
			head := in.next(16)
			if len(head) == 16 {
				p.listJpeg(in.tell(), int(box.size()-16), head[4:])
			}
		}
	case "moovtrakmdiahdlr":
		in.seek(8, 1)
		t.isMeta = string(in.next(4)) == "meta"
	case "moovtrakmdiaminfstbl":
		t.format = ""
	case "moovtrakmdiaminfstblstsd":
		if box.size() < 16 {
			return 0, false
		}
		in.seek(12, 1)
		if t.format = string(in.next(4)); t.format != "CRAW" {
			return -1, true
		}
		return 8, box.size() >= 44
	case "moovtrakmdiaminfstblstsdCRAW":
		return 82, true
	case "moovtrakmdiaminfstblstsdCRAWCMP1":
		b := in.next(int(min(box.size(), 85)))
		if len(b) < 40 {
			return 0, false
		}
		if h, ok := parseCRXHeader(b); ok {
			t.crxHeader, t.media = h, cr3Raw
		}
	case "moovtrakmdiaminfstblstsdCRAWJPEG":
		t.media = cr3Jpeg
	case "moovtrakmdiaminfstblstsz":
		in.seek(4, 1)
		size := int(p.get4())
		t.pictures = int(int32(p.get4()))
		if size == 0 {
			size = int(p.get4()) // The first number of the table.
		}
		t.size = size
	case "moovtrakmdiaminfstblco64":
		in.seek(8, 1)
		t.offset = int64(p.get4())<<32 | int64(p.get4())
	}
	return 0, true
}

// parseMainID reads a uuid box outside of the other boxes: the XMP metadata, or the preview.
//
// Parameters:
//   - box: the box. The position of the file is at its data.
func (p *cr3Parser) parseMainID(box cr3Box) {
	const previewHeader = 48
	in := p.source.input
	switch string(in.next(16)) {
	case cr3XMPID:
		if box.size() > 16 && box.size() < 1<<20 {
			p.id.xmpdata = in.next(int(box.size() - 16))
		}
	case cr3PreviewID:
		if box.size() <= previewHeader {
			return
		}
		head := in.next(previewHeader - 16)
		if len(head) == previewHeader-16 && string(head[12:16]) == "PRVW" {
			p.source.toffset, p.thumb.tlength = in.tell(), uint32(box.size()-previewHeader)
			p.listJpeg(in.tell(), int(p.thumb.tlength), head[22:])
		}
	}
}

// parseMetadata reads a box with a TIFF directory.
//
// Parameters:
//   - box: the box. The position of the file is at its data.
func (p *cr3Parser) parseMetadata(box cr3Box) bool {
	if !p.startsTiff() {
		return false
	}
	switch box.path[len(box.path)-1] {
	case '1':
		p.parseTiffIfd(box.start)
	case '2':
		p.parseExif(box.start)
	case '3':
		p.source.input.seek(box.start-4, 0) // The function looks for the name of the box.
		p.parseMakernote(box.start, 0, noteInRaw)
	case '4':
		p.parseGps(box.start)
	}
	return true
}

// startsTiff reads the header of a TIFF file, and sets the byte order.
func (lr *libRaw) startsTiff() bool {
	lr.unpacker.order = int16(lr.get2())
	return (lr.unpacker.order == 0x4d4d || lr.unpacker.order == 0x4949) && lr.get2() == 42 && lr.get4() == 8
}

// listJpeg adds a JPEG thumbnail to the list, if it is not there.
//
// Parameters:
//   - offset, length: the position and the length of its data.
//   - size: the width and the height as 16-bit numbers, or nil.
func (lr *libRaw) listJpeg(offset int64, length int, size []byte) {
	if slices.ContainsFunc(lr.thumbs, func(t thumbnailItem) bool { return t.toffset == offset }) {
		return
	}
	t := thumbnailItem{tformat: internalThumbnailJpeg, toffset: offset, tlength: uint32(length), tmisc: 3<<5 | 8}
	if size != nil {
		t.twidth, t.theight = bytes2(0x4d4d, size), bytes2(0x4d4d, size[2:])
	}
	lr.listThumbnail(t)
}

// selectTracks selects the largest sensor data, and reads the thumbnails and the metadata of the
// other tracks.
func (p *cr3Parser) selectTracks() {
	for i := range p.tracks {
		if t := &p.tracks[i]; t.isMeta && t.format == "CTMD" && t.size != 0 && t.offset != 0 {
			t.media = cr3Notes
		}
	}
	// bitCount gives the number of bits of the sensor data in a track.
	bitCount := func(t *cr3Track) int {
		if t.media != cr3Raw {
			return 0
		}
		return t.bits * t.width * t.height
	}
	var raw *cr3Track
	largest, count := 0, 0 // The largest number of bits, and the number of tracks with this size.
	for i := range p.tracks {
		switch n := bitCount(&p.tracks[i]); {
		case n > largest:
			raw, largest, count = &p.tracks[i], n, 1
		case n == largest && n > 0:
			count++
			if p.tracks[i].pictures > 1 {
				raw = &p.tracks[i]
			}
		}
	}
	if raw == nil || raw.pictures > 1 && count > 1 {
		return // Several tracks with several pictures are not possible.
	}
	notes, jpegSize := 0, 0
	for _, t := range p.tracks {
		switch {
		case t.media == cr3Notes:
			p.parsePictureNotes(t.offset, int64(t.size))
			notes++
		case t.media == cr3Jpeg && t.size > jpegSize:
			jpegSize = t.size
			p.source.toffset, p.thumb.tlength = t.offset, uint32(t.size)
			p.listJpeg(t.offset, t.size, nil)
		}
	}
	p.id.rawCount = uint32(max(raw.pictures, count))
	p.unpacker.dataOffset, p.unpacker.dataSize = raw.offset, int64(raw.size)
	p.sizes.rawWidth, p.sizes.rawHeight = raw.width, raw.height
	p.loadRaw = loadCRX
	p.unpacker.crx = raw.crxHeader
	p.unpacker.tiffBps = uint32(pick(raw.encoding == 3, raw.medianBits, raw.bits))
	p.id.filters = [4]uint32{0x94949494, 0x61616161, 0x49494949, 0x16161616}[raw.layout]
	pixels := 0
	for _, d := range p.tiffIfd[:p.ident.tiffNifds] {
		if n := d.tWidth * d.tHeight; n > pixels {
			pixels, p.sizes.flip = n, d.tFlip
		}
	}
	if shot := p.notes.canon.multishot; notes == 1 && shot[0] != 0 && shot[1] != 0 {
		p.color.camMul = [4]float32{1024, 1024, 1024, 1024}
	}
}

// parsePictureNotes reads the metadata that the camera stores for each picture.
//
// Parameters:
//   - start, size: the position and the length of the metadata.
func (p *cr3Parser) parsePictureNotes(start, size int64) {
	in, u := p.source.input, &p.unpacker
	defer func(order int16) { u.order = order }(u.order)
	for at := int64(0); at+6 < size; {
		in.seek(start+at, 0)
		u.order = 0x4949
		length, kind := int64(p.get4()), p.get2()
		if length < 1 || at+length > size {
			return
		}
		for part := at + 12; kind >= 7 && kind <= 9 && part+8 < at+length; {
			u.order = 0x4949
			in.seek(start+part, 0)
			partLength, tag := int64(p.get4()), p.get4()
			if partLength < 8 || part+partLength > at+length {
				return
			}
			if tag == 0x927c {
				if !p.startsTiff() {
					return
				}
				if kind != 9 {
					in.seek(start+part+8, 0)
					u.inPictureNotes = true
					p.parseMakernote(start+part+8, 0, noteInRaw)
					u.inPictureNotes = false
				}
			}
			part += partLength
		}
		at += length
	}
}
