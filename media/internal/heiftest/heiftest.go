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

// Package heiftest makes HEIF files for tests. The files have small pictures from the directory testdata.
package heiftest

import (
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/heif"
)

//go:embed testdata/*.mp4
var files embed.FS

// Coded has the pictures of one file in testdata.
type Coded struct {
	Kind          string // The type of the data, such as "av01".
	Config        []byte // The box with the start information for the decoder.
	Width, Height int
	Frames        [][]byte
}

// Load reads the pictures of a file. It stops the program if there is no such file.
//
// Parameters:
//   - name: the name of the file in testdata, without ".mp4".
func Load(name string) Coded {
	data, err := files.ReadFile("testdata/" + name + ".mp4")
	if err != nil {
		panic(err)
	}
	table := find(data, "moov", "trak", "mdia", "minf", "stbl")
	entry := find(table, "stsd")[8:]
	const start = 8 + 78 // The size of the fields before the other boxes.
	c := Coded{Kind: string(entry[4:8]), Width: u16(entry[32:]), Height: u16(entry[34:])}
	kind := map[string]string{"av01": "av1C", "hvc1": "hvcC", "avc1": "avcC"}[c.Kind]
	c.Config = Box(kind, find(entry[start:u32(entry)], kind))
	// The file has one track, thus all pictures are in sequence from the first position.
	sizes, position := find(table, "stsz"), u32(find(table, "stco")[8:])
	for i := range u32(sizes[8:]) {
		size := u32(sizes[4:])
		if size == 0 {
			size = u32(sizes[12+4*i:])
		}
		c.Frames = append(c.Frames, data[position:][:size])
		position += size
	}
	return c
}

// find returns the contents of a box that is inside other boxes.
//
// Parameters:
//   - data: a list of boxes.
//   - path: the types of the boxes. Each one is inside the box before it.
func find(data []byte, path ...string) []byte {
	for ; len(data) >= 8; data = data[u32(data):] {
		if string(data[4:8]) == path[0] {
			if data = data[8:u32(data)]; len(path) > 1 {
				return find(data, path[1:]...)
			}
			return data
		}
	}
	panic(fmt.Sprintf("there is no box %q", path))
}

// u16 reads a number with 16 bits.
func u16(data []byte) int { return int(binary.BigEndian.Uint16(data)) }

// u32 reads a number with 32 bits.
func u32(data []byte) int { return int(binary.BigEndian.Uint32(data)) }

// Join makes a block from values, and Box makes a box.
var (
	Join = heif.Join
	Box  = heif.Box
)

// Size makes the property with the size of an image.
//
// Parameters:
//   - width, height: the size.
func Size(width, height int) []byte { return Box("ispe", 0, width, height) }

// Colors makes the property with the meaning of the colors.
//
// Parameters:
//   - primaries, transfer, matrix: the numbers from the standard H.273.
//   - full: true if the samples use the full range.
func Colors(primaries, transfer, matrix uint16, full bool) []byte {
	flag := byte(0)
	if full {
		flag = 0x80
	}
	return Box("colr", "nclx", primaries, transfer, matrix, flag)
}

// Rotate makes the property that rotates an image.
//
// Parameters:
//   - turns: the number of quarter turns to the left.
func Rotate(turns byte) []byte { return Box("irot", turns) }

// Mirror makes the property that mirrors an image.
//
// Parameters:
//   - axis: 1 exchanges left and right, and 0 exchanges top and bottom.
func Mirror(axis byte) []byte { return Box("imir", axis) }

// Crop makes the property that keeps a part of an image.
//
// Parameters:
//   - values: the numerator and the denominator of the width, the height, the horizontal offset and the vertical offset.
func Crop(values [8]int) []byte {
	var data []byte
	for _, v := range values {
		data = Join(data, v)
	}
	return Box("clap", data)
}

// AlphaName is the property that tells that an image has the alpha samples of a different one.
var AlphaName = Box("auxC", 0, "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha\x00")

// DepthName is the property that tells that an image has the distances of a different one.
var DepthName = Box("auxC", 0, "urn:mpeg:hevc:2015:auxid:2\x00")

// Link is a reference from one item to others.
type Link struct {
	Kind string
	To   []int // The numbers of the items. The first item in a file has the number 1.
}

// Item is an item of a file.
type Item struct {
	Kind       string
	Hidden     bool
	Data       []byte
	Properties [][]byte
	Links      []Link
}

// Picture returns an item with the first picture of a file in testdata.
//
// Parameters:
//   - name: the name, for [Load].
//   - more: the properties after the size and the start information.
func Picture(name string, more ...[]byte) Item {
	c := Load(name)
	return Item{Kind: c.Kind, Data: c.Frames[0], Properties: append([][]byte{Size(c.Width, c.Height), c.Config}, more...)}
}

// With returns a copy of an item with one more link.
//
// Parameters:
//   - kind: the type of the link.
//   - to: the numbers of the items.
func (i Item) With(kind string, to ...int) Item {
	i.Links = append(slices.Clip(i.Links), Link{kind, to})
	return i
}

// Hide returns a copy of an item that a program must not show alone.
func (i Item) Hide() Item {
	i.Hidden = true
	return i
}

// Grid returns an item that puts other items together.
//
// Parameters:
//   - columns, rows: the number of items in each direction.
//   - width, height: the size of the result.
//   - first: the number of the first item. The other items follow it.
//   - more: the properties after the size.
func Grid(columns, rows, width, height, first int, more ...[]byte) Item {
	parts := make([]int, columns*rows)
	for i := range parts {
		parts[i] = first + i
	}
	return Item{Kind: "grid", Data: Join(byte(0), byte(0), byte(rows-1), byte(columns-1), uint16(width), uint16(height)),
		Properties: append([][]byte{Size(width, height)}, more...), Links: []Link{{"dimg", parts}}}
}

// Overlay returns an item that puts other items on a background.
//
// Parameters:
//   - background: the red, green, blue and alpha samples of the background.
//   - width, height: the size of the result.
//   - parts: the number and the position of each item.
//   - more: the properties after the size.
func Overlay(background [4]uint16, width, height int, parts [][3]int, more ...[]byte) Item {
	data := Join(byte(0), byte(0), background[0], background[1], background[2], background[3], uint16(width), uint16(height))
	var numbers []int
	for _, p := range parts {
		numbers = append(numbers, p[0])
		data = Join(data, uint16(p[1]), uint16(p[2]))
	}
	return Item{Kind: "iovl", Data: data, Properties: append([][]byte{Size(width, height)}, more...), Links: []Link{{"dimg", numbers}}}
}

// Metadata returns an item that describes an image.
//
// Parameters:
//   - kind: the type: Exif or mime.
//   - data: the contents.
//   - image: the number of the image.
func Metadata(kind string, data []byte, image int) Item {
	return Item{Kind: kind, Hidden: true, Data: data, Links: []Link{{"cdsc", []int{image}}}}
}

// Track is an image sequence or a part of it.
type Track struct {
	Coded
	Handler  string // The purpose: pict, vide or auxv.
	Scale    int    // The number of ticks in a second.
	Duration []int  // The time of each frame.
	Boxes    []byte // More boxes in the description of the frames.
	Master   int    // The number of the track to which the track belongs, or 0. The first track has the number 1.
}

// File has the contents of a file.
type File struct {
	Brands  []string // The first one is the major brand.
	Primary int      // The number of the primary item. The value 0 selects the first one.
	Items   []Item
	Tracks  []Track
}

// Bytes returns the file.
func (f File) Bytes() []byte {
	brands := f.Brands
	if brands == nil {
		brands = []string{"heic", "mif1", "heic", "miaf"}
		if len(f.Items) > 0 && slices.ContainsFunc(f.Items, func(i Item) bool { return i.Kind == "av01" }) {
			brands = []string{"avif", "mif1", "avif", "miaf"}
		}
	}
	start := Box("ftyp", brands[0], 0)
	for _, b := range brands[1:] {
		start = append(start, b...)
	}
	binary.BigEndian.PutUint32(start, uint32(len(start)))
	// The size of the information does not depend on the positions, thus the first one gives the start of the data.
	position := len(start) + len(f.information(0)) + 8
	var data []byte
	for _, i := range f.Items {
		data = append(data, i.Data...)
	}
	for _, t := range f.Tracks {
		data = append(data, bytes.Join(t.Frames, nil)...)
	}
	return Join(start, f.information(position), Box("mdat", data))
}

// information makes the boxes before the data.
//
// Parameters:
//   - position: the position of the data in the file.
func (f File) information(position int) []byte {
	var result []byte
	if len(f.Items) > 0 {
		result = f.items(position)
		for _, i := range f.Items {
			position += len(i.Data)
		}
	}
	if len(f.Tracks) > 0 {
		movie := Box("mvhd", 0, 0, 0, 1000, 0, 0x10000, make([]byte, 76))
		for i, t := range f.Tracks {
			movie = Join(movie, t.box(i+1, position))
			position += len(bytes.Join(t.Frames, nil))
		}
		result = Join(result, Box("moov", movie))
	}
	return result
}

// items makes the box that describes the items.
//
// Parameters:
//   - position: the position of the data of the first item.
func (f File) items(position int) []byte {
	var entries, places, links, properties, uses []byte
	number := byte(0)
	for i, item := range f.Items {
		id := uint16(i + 1)
		flags := 2 << 24
		if item.Hidden {
			flags++
		}
		name := "\x00"
		if item.Kind == "mime" {
			name = "\x00application/rdf+xml\x00"
		}
		entries = Join(entries, Box("infe", flags, id, uint16(0), item.Kind, name))
		places = Join(places, id, uint16(0), uint16(1), position, len(item.Data))
		position += len(item.Data)
		for _, l := range item.Links {
			data := Join(id, uint16(len(l.To)))
			for _, to := range l.To {
				data = Join(data, uint16(to))
			}
			links = Join(links, Box(l.Kind, data))
		}
		if len(item.Properties) > 0 {
			uses = Join(uses, id, byte(len(item.Properties)))
		}
		for _, p := range item.Properties {
			number++
			use := number
			if slices.Contains([]string{"av1C", "hvcC", "avcC", "irot", "imir", "clap"}, string(p[4:8])) {
				use |= 0x80 // A reader must know this property.
			}
			properties, uses = Join(properties, p), append(uses, use)
		}
	}
	count := uint16(len(f.Items))
	described := 0
	for _, item := range f.Items {
		if len(item.Properties) > 0 {
			described++
		}
	}
	list := Join(0, Box("hdlr", 0, 0, "pict", make([]byte, 13)), Box("pitm", 0, uint16(max(f.Primary, 1))),
		Box("iloc", 0, byte(0x44), byte(0), count, places), Box("iinf", 0, count, entries),
		Box("iprp", Box("ipco", properties), Box("ipma", 0, described, uses)))
	if links != nil {
		list = Join(list, Box("iref", 0, links))
	}
	return Box("meta", list)
}

// box makes the box that describes a track.
//
// Parameters:
//   - id: the number of the track.
//   - position: the position of the first frame.
func (t Track) box(id, position int) []byte {
	total := 0
	times, sizes := Join(0, len(t.Duration)), Join(0, 0, len(t.Frames))
	for i, d := range t.Duration {
		total += d
		times, sizes = Join(times, 1, d), Join(sizes, len(t.Frames[i]))
	}
	entry := Box(t.Kind, make([]byte, 6), uint16(1), make([]byte, 16), uint16(t.Width), uint16(t.Height), 0x480000, 0x480000, 0,
		uint16(1), make([]byte, 32), uint16(24), uint16(0xffff), t.Config, t.Boxes)
	table := Box("stbl", Box("stsd", 0, 1, entry), Box("stts", times), Box("stsc", 0, 1, 1, len(t.Frames), 1), Box("stsz", sizes),
		Box("stco", 0, 1, position))
	information := Box("minf", Box("vmhd", 1, make([]byte, 8)), Box("dinf", Box("dref", 0, 1, Box("url ", 1))), table)
	media := Box("mdia", Box("mdhd", 0, 0, 0, t.Scale, total, 0x55c40000), Box("hdlr", 0, 0, t.Handler, make([]byte, 13)), information)
	header := Box("tkhd", 3, 0, 0, id, 0, total, make([]byte, 52), t.Width<<16, t.Height<<16)
	var link []byte
	if t.Master != 0 {
		link = Box("tref", Box("auxl", t.Master))
	}
	return Box("trak", header, link, media)
}
