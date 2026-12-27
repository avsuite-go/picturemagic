// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from track.cc, track_visual.cc, chunk.cc and seq_boxes.cc in libheif 1.23.7.

package heif

import (
	"iter"
	"slices"
)

// maxFrames is the highest number of frames of a track.
const maxFrames = 18_000_000

// Track is an image sequence or a video.
type Track struct {
	// Width and Height are the size of the frames that the file gives.
	Width, Height int
	// Scale is the number of ticks in a second.
	Scale int

	file    *File
	id      uint32
	handler string // The four characters that tell the purpose of the track.
	purpose string // The purpose of a track that belongs to a different one, such as alpha.
	masters []uint32
	alpha   *Track
	entries []sampleEntry
	samples []sample
}

// sampleEntry describes a group of frames.
type sampleEntry struct {
	config        *config
	color         *Color
	icc           []byte
	width, height int
}

// sample is the data of a frame.
type sample struct {
	offset, size uint64
	duration     int
	entry        int // The index of its description.
}

// Frame is one image of a track.
type Frame struct {
	*Picture
	Duration int    // The time before the next frame, in ticks.
	ICC      []byte // The color profile, or nil.
}

// IsImages tells if the track is an image sequence. Other tracks are videos, or belong to a different track.
func (t *Track) IsImages() bool { return t.handler == "pict" }

// readMovie reads the information about the tracks.
func (f *File) readMovie(b box) error {
	parts, err := children(b.data, maxChildren)
	if err != nil {
		return err
	}
	if _, found := find(parts, "mvhd"); !found {
		return corrupt("the file has no box \"mvhd\"")
	}
	for _, b := range parts {
		if b.kind != "trak" {
			continue
		}
		t, err := f.readTrack(b)
		if err != nil {
			return err
		}
		if t == nil {
			continue
		}
		compare := func(t *Track, id uint32) int { return int(int64(t.id) - int64(id)) }
		if i, found := slices.BinarySearchFunc(f.Tracks, t.id, compare); !found {
			f.Tracks = slices.Insert(f.Tracks, i, t)
		}
	}
	for _, t := range f.Tracks {
		for _, other := range f.Tracks {
			if t.IsImages() && other.handler == "auxv" && slices.Contains(alphaNames, other.purpose) &&
				slices.Contains(other.masters, t.id) {
				t.alpha = other
			}
		}
	}
	return nil
}

// boxes finds the boxes that must be in a part of a file.
type boxes struct {
	list []box
	err  error
}

// find returns a box. It keeps an error if the box is not there.
//
// Parameters:
//   - kind: the type of the box.
func (l *boxes) find(kind string) box {
	b, found := find(l.list, kind)
	if !found && l.err == nil {
		l.err = corrupt("the track has no box %q", kind)
	}
	return b
}

// open returns the boxes inside a box.
//
// Parameters:
//   - kind: the type of the box.
func (l *boxes) open(kind string) *boxes {
	b := l.find(kind)
	if l.err != nil {
		return &boxes{err: l.err}
	}
	list, err := children(b.data, maxChildren)
	return &boxes{list, err}
}

// numbers reads a list of numbers from a box. It keeps an error if the box does not have them.
//
// Parameters:
//   - kind: the type of the box.
//   - highest: the highest version of the box.
func (l *boxes) numbers(kind string, highest int) (r *reader, version int) {
	b := l.find(kind)
	if l.err != nil {
		return &reader{}, 0
	}
	r, version, _, err := b.full(highest)
	if err != nil {
		l.err = err
		return &reader{}, 0
	}
	return r, version
}

// readTrack reads the information about a track. The result is nil if the track has no images.
func (f *File) readTrack(b box) (*Track, error) {
	list, err := children(b.data, maxChildren)
	if err != nil {
		return nil, err
	}
	t, track := &Track{file: f}, &boxes{list: list}
	media := track.open("mdia")
	handler, _ := media.numbers("hdlr", 255)
	handler.next(4)
	switch t.handler = string(handler.next(4)); {
	case media.err != nil:
		return nil, media.err
	case t.handler != "pict" && t.handler != "vide" && t.handler != "auxv":
		return nil, nil
	}
	header, version := track.numbers("tkhd", 1)
	header.next(8 + 8*version)
	t.id = header.u32()
	scale, version := media.numbers("mdhd", 1)
	scale.next(8 + 8*version)
	t.Scale = int(scale.u32())
	table := media.open("minf").open("stbl")
	for _, l := range []*boxes{track, media, table} {
		if l.err != nil {
			return nil, l.err
		}
	}
	if references, found := find(list, "tref"); found {
		inner, err := children(references.data, maxChildren)
		if err != nil {
			return nil, err
		}
		link, _ := find(inner, "auxl")
		for r := (reader{data: link.data}); len(r.data) >= 4; {
			t.masters = append(t.masters, r.u32())
		}
	}
	if err := t.readEntries(table); err != nil {
		return nil, err
	}
	return t, t.readSamples(table)
}

// readEntries reads the descriptions of the frames.
//
// Parameters:
//   - table: the boxes with the information about the frames.
func (t *Track) readEntries(table *boxes) error {
	r, _ := table.numbers("stsd", 0)
	if r.u32(); table.err != nil {
		return table.err
	}
	list, err := children(r.data, maxSampleEntries)
	if err != nil {
		return err
	}
	for _, b := range list {
		kind := map[string]string{"hvc1": "hvcC", "hev1": "hvcC", "av01": "av1C", "avc1": "avcC"}[b.kind]
		const start = 78 // The size of the fields before the other boxes.
		if kind == "" || len(b.data) < start {
			return unsupported("tracks of the type %q", b.kind)
		}
		size := reader{data: b.data[24:]}
		e := sampleEntry{width: int(size.u16()), height: int(size.u16())}
		inner, err := children(b.data[start:], maxChildren)
		if err != nil {
			return err
		}
		for _, b := range inner {
			switch b.kind {
			case "auxi":
				if r, _, _, err := b.full(0); err == nil {
					t.purpose = r.text()
				}
			case "colr", kind:
				p, err := readProperty(b)
				if err != nil {
					return err
				}
				switch p := p.(type) {
				case Color:
					e.color = &p
				case profile:
					e.icc = p
				case config:
					e.config = &p
				}
			}
		}
		if e.config == nil {
			return corrupt("the track has no box %q", kind)
		}
		t.entries = append(t.entries, e)
	}
	return nil
}

// readSamples reads the positions and the times of the frames.
//
// Parameters:
//   - table: the boxes with the information about the frames.
func (t *Track) readSamples(table *boxes) error {
	sizes, _ := table.numbers("stsz", 0)
	fixed, count := sizes.u32(), int(sizes.u32())
	chunks, _ := table.numbers("stsc", 0)
	places, _ := table.numbers("stco", 0)
	times, _ := table.numbers("stts", 0)
	if table.err != nil {
		return table.err
	}
	if count > maxFrames || fixed != 0 && count > len(t.file.data) {
		return tooLarge("the track has %d frames", count)
	}
	if fixed == 0 && count > len(sizes.data)/4 {
		return corrupt("the box \"stsz\" is not complete")
	}
	groups := make([][3]int, min(int(chunks.u32()), len(chunks.data)/12))
	for i := range groups {
		groups[i] = [3]int{int(chunks.u32()), int(chunks.u32()), int(chunks.u32())}
		if g := groups[i]; g[1] == 0 || g[2] == 0 || g[2] > len(t.entries) || i > 0 && g[0] <= groups[i-1][0] {
			return corrupt("the box \"stsc\" has a number that is not possible")
		}
	}
	t.samples = make([]sample, 0, count)
	group := -1
	for i := range min(int(places.u32()), len(places.data)/4) {
		for group+1 < len(groups) && groups[group+1][0] <= i+1 {
			group++
		}
		if group < 0 || len(t.samples)+groups[group][1] > count {
			return corrupt("the numbers of frames in the track are not the same")
		}
		if i == 0 {
			first := t.entries[groups[group][2]-1]
			t.Width, t.Height = first.width, first.height
		}
		offset := uint64(places.u32())
		for range groups[group][1] {
			s := sample{offset: offset, size: uint64(fixed), entry: groups[group][2] - 1}
			if fixed == 0 {
				s.size = uint64(sizes.u32())
			}
			t.samples = append(t.samples, s)
			offset += s.size
		}
	}
	total := 0
	for range min(int(times.u32()), len(times.data)/8) {
		n, duration := int(times.u32()), int(times.u32())
		if n > count-total {
			return corrupt("the box \"stts\" has too many frames")
		}
		for i := range n {
			if total+i < len(t.samples) {
				t.samples[total+i].duration = duration
			}
		}
		total += n
	}
	if len(t.samples) != count || total != count {
		return corrupt("the numbers of frames in the track are not the same")
	}
	return nil
}

// errStop tells a decoder that the program needs no more frames.
var errStop = corrupt("no more frames are necessary")

// Frames decodes the frames in the order in which a program shows them. The sequence stops after the first error.
func (t *Track) Frames() iter.Seq2[*Frame, error] {
	return func(yield func(*Frame, error) bool) {
		next := func() (*Picture, error, bool) { return nil, nil, false }
		if t.alpha != nil {
			var stop func()
			next, stop = iter.Pull2(t.alpha.pictures())
			defer stop()
		}
		i := 0
		for p, err := range t.pictures() {
			if err == nil && t.alpha != nil {
				alpha, failure, found := next()
				switch {
				case failure != nil:
					err = failure
				case !found: // libheif stops without an error.
					return
				default:
					p = p.withAlpha(alpha)
				}
			}
			if err != nil {
				yield(nil, err)
				return
			}
			s := t.samples[i]
			if !yield(&Frame{Picture: p, Duration: s.duration, ICC: t.entries[s.entry].icc}, nil) {
				return
			}
			i++
		}
	}
}

// pictures decodes the frames without the information of the file.
func (t *Track) pictures() iter.Seq2[*Picture, error] {
	return func(yield func(*Picture, error) bool) {
		count := 0
		emit := func(p *Picture) error {
			if count == len(t.samples) {
				return nil
			}
			if c := t.entries[t.samples[count].entry].color; c != nil && c.IsKnown() {
				p.meaning = *c
			}
			if count++; !yield(p, nil) {
				return errStop
			}
			return nil
		}
		err := t.decode(emit)
		if err == nil && count < len(t.samples) {
			err = corrupt("the track has %d frames, but the decoder found %d", len(t.samples), count)
		}
		if err != nil && err != errStop {
			yield(nil, err)
		}
	}
}

// decode gives the data of all frames to a decoder.
//
// Parameters:
//   - emit: gets the pictures.
func (t *Track) decode(emit func(*Picture) error) error {
	var d *decoder
	defer func() {
		if d != nil {
			d.close()
		}
	}()
	for i, s := range t.samples {
		if i == 0 || s.entry != t.samples[i-1].entry {
			if d != nil {
				if err := d.send(nil); err != nil {
					return err
				}
				d.close()
			}
			var err error
			if d, err = newDecoder(t.entries[s.entry].config, 0, emit); err != nil {
				return err
			}
		}
		size := uint64(len(t.file.data))
		if s.size == 0 || s.size > size || s.offset > size-s.size {
			return corrupt("the data of the frame %d is not in the file", i)
		}
		if err := d.send(t.file.data[s.offset:][:s.size:s.size]); err != nil {
			return err
		}
	}
	if d == nil {
		return nil
	}
	return d.send(nil)
}
