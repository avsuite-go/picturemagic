// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// Changed: ported to Go from coders/pwp.c in ImageMagick 7.1.2-39.

package sfw

import (
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the start of a file with many pictures, the start of each picture in it, and the distance from the number of bytes of a
// picture to its start.
const (
	albumStart   = "SFW95"
	pictureStart = "SFW94A"
	sizeDistance = 12
)

// init registers the format for files with many pictures.
func init() {
	format.Register(&format.Format{
		Name: "PWP", Description: "Seattle Film Works", Decode: decodeAlbum,
		Detect: func(start []byte) bool { return hasPrefix(start, albumStart) },
	})
}

// decodeAlbum reads the pictures of a PWP file. Each of them is an SFW file. It is the function [format.Format.Decode].
func decodeAlbum(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	if !hasPrefix(data, albumStart) {
		return nil, corrupt("the header")
	}
	var images []*raster.Image
	for i := sizeDistance; i < len(data); i++ {
		if !hasPrefix(data[i:], pictureStart) {
			continue
		}
		number := data[i-sizeDistance:]
		size := len(pictureStart) + int(number[0]) + int(number[1])<<8 + int(number[2])<<16
		if size > len(data)-i {
			return nil, corrupt("the size of a picture")
		}
		pictures, err := decode(format.NewSource(data[i:i+size]), o)
		if err != nil {
			return nil, err
		}
		images = append(images, pictures...)
		i += size - 1
	}
	if images == nil {
		return nil, corrupt("the pictures")
	}
	return images, nil
}
