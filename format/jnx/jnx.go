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

// Changed: ported to Go from coders/jnx.c in ImageMagick 7.1.2-39.

// Package jnx reads the maps of Garmin devices. Each tile of the map is one image.
package jnx

import (
	"fmt"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // For the tiles.
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{Name: "JNX", Description: "Garmin tile format", Decode: decode})
}

const (
	mostLevels = 20
	mostTiles  = 50000 // The highest number of tiles in a level.
	digits     = 17    // The number of digits of a position on the map.
)

// level has the list of the tiles for one scale of the map.
type level struct{ tiles, position int }

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads all tiles. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	levels, err := header(format.NewSource(data))
	if err != nil {
		return nil, err
	}
	var images []*raster.Image
	for _, l := range levels {
		if l.position > len(data) {
			l.position = len(data)
		}
		list := format.NewSource(data[l.position:])
		for range l.tiles {
			tile, err := readTile(list, data, o)
			if err != nil {
				return nil, err
			}
			images = append(images, tile...)
		}
	}
	if len(images) == 0 {
		return nil, corrupt("there is no image")
	}
	return images, nil
}

// header reads the start of the file, and returns the levels.
func header(s *format.Source) ([]level, error) {
	version := s.Little32()
	if version != 3 && version != 4 {
		return nil, corrupt("the version")
	}
	s.Next(5 * 4) // The number of the device, and the area of the map.
	count := int32(s.Little32())
	if count <= 0 || count > mostLevels {
		return nil, corrupt("the number of levels")
	}
	s.Next(5 * 4)
	if version > 3 {
		s.Next(4) // The order.
	}
	levels := make([]level, count)
	for i := range levels {
		tiles, position := int32(s.Little32()), int32(s.Little32())
		if tiles < 0 || tiles > mostTiles || position < 0 {
			return nil, corrupt("a level")
		}
		levels[i] = level{int(tiles), int(position)}
		s.Next(4) // The scale.
		if version > 3 {
			s.Next(4)
			for s.Little16() != 0 { // The text about the copyright. At the end of the file, the result is 0.
			}
		}
		if s.Short() {
			return nil, corrupt("the end of the file is missing")
		}
	}
	return levels, nil
}

// degrees reads a position on the map: the longitude and the latitude.
func degrees(s *format.Source) string {
	next := func() string { return number.Format(180*float64(int32(s.Little32()))/0x7fffffff, digits) }
	x := next()
	return x + "," + next()
}

// readTile reads one tile. The result is empty if there is no tile at the position.
//
// Parameters:
//   - list: the list of the tiles.
//   - data: the file.
//   - o: the options.
func readTile(list *format.Source, data []byte, o *format.DecodeOptions) ([]*raster.Image, error) {
	northeast := degrees(list)
	southwest := degrees(list)
	list.Next(4) // The size.
	length, position := int(list.Little32()), int(int32(list.Little32()))
	if list.Short() {
		return nil, corrupt("the end of the file is missing")
	}
	if position < 0 || length == 0 {
		return nil, nil
	}
	if position > len(data) || length > len(data)-position {
		return nil, corrupt("the position of a tile")
	}
	file := slices.Concat([]byte{0xff, 0xd8}, data[position:][:length]) // The tile does not have the first marker of a JPEG file.
	images, err := format.Find("JPEG").Decode(format.NewSource(file), o)
	if err != nil {
		return nil, err
	}
	images[0].Depth = 8
	images[0].Properties.Set("jnx:northeast", northeast)
	images[0].Properties.Set("jnx:southwest", southwest)
	return images, nil
}
