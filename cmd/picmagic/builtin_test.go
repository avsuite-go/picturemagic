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

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
)

// builtins are the command lines for the pictures in the program, and for the formats that keep pictures or that write a part of a
// picture. The character ; is between two command lines.
const builtins = `rose: out.ppm;logo: out.miff;granite: out.miff;netscape: out.miff;wizard: out.ppm;magick:rose out.ppm;magick:nope info:;
LOGO out.ppm;rose:[20x20+5+5] out.ppm;rose: -format %m|%i|%f|%b|%C|%[type] info:;logo:foo -format %m|%i|%f|%b|%C|%[type] info:;
-size 90x70 pattern:bricks -format %m|%b info:;-size 90x70 tile:rose: out.ppm;-verbose rose: null:;
red.ppm h:out.h;red.ppm out.h;granite: h:-;granite: -define h:format=ppm magick:-;rose: -define h:format=zork h:-;rose: granite: h:-;pair.pam h:-;
rose: granite: -write mpr:x -delete 0--1 mpr:x -format %m|%n|%wx%h info:;rose: granite: -write mpr:x%d -delete 0--1 mpr:x0 mpr:x1 out.miff;
rose: granite: -write mpr:x -delete 0--1 mpr:x[1] out.ppm;rose: -crop 20x20+5+5 -write mpr:abc +delete mpr:abc out.miff;
rose: -write mpr:abc +delete mpr:ABC mpri:abc mpr:abc[10x10+2+2] out.miff;rose: -write mpr: null:;mpr: null:;mpr:none null:;red.ppm mpr:x;
rose: -write mpr:t +delete -size 100x100 tile:mpr:t out.ppm;-size 100x100 tile:mpr:none null:;rose: -write mpr:a -negate mpr:a out.miff;
rose: -set option:x y -write mpr:a +delete mpr:a -format %[x] info:;rose: +write mpr:q +delete mpr:q info:;
mask:noise.ppm null:;clip:noise.ppm null:;rose: mask:out.ppm;rose: clip:out.ppm;rose: thumbnail:out.ppm;
gray.pgm -write-mask gray.pgm mask:out.pgm;gray.pgm -write-mask gray.pgm -read-mask gray.pgm mask:out%d.pam;gray.pgm -write-mask gray.pgm mask:out%d.pgm;
gray.pgm -write-mask gray.pgm clip:out.pgm;thumbnail.miff thumbnail:out.ppm;thumbnail.miff rose: thumbnail:out.ppm;
red.ppm out.mpc;noise.ppm gray.pgm out.mpc;pair.pam out.mpc;granite: out.mpc;noise.ppm -colorspace cmyk out.mpc;noise.ppm -resize 50% -depth 32 out.mpc;
noise.ppm -delay 20 -loop 3 -dispose previous -page 9x9+1+2 out.mpc;noise.ppm -compress zip -quality 30 out.mpc;red.ppm -write out.mpc -scene 4 null:;
paths.miff out.mpc;noise.ppm gray.pgm -write out.mpc -delete 0--1 out.mpc out.miff;red.ppm -write out.mpc +delete out.cache info:;
pair.pam -write out.mpc -delete 0--1 out.mpc[1] out.pam;granite: -write out.mpc +delete out.mpc out.miff;lost.mpc info:`

// withThumbnail returns a MIFF file whose EXIF data have a small picture of 16×8 pixels.
func withThumbnail() string {
	small := image.NewGray(image.Rect(0, 0, 16, 8))
	for i := range small.Pix {
		small.Pix[i] = uint8(i)
	}
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, small, nil); err != nil {
		panic(err)
	}
	// Each directory has the number of its entries, the entries (tag, type, count, value) and the position of the next directory.
	entry := func(data []byte, tag uint16, value int) []byte {
		data = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(data, tag), 4)
		return binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(data, 1), uint32(value))
	}
	const exif, second, end = 26, 32, 62
	data := entry([]byte("II*\x00\x08\x00\x00\x00\x01\x00"), 0x8769, exif)
	data = append(binary.LittleEndian.AppendUint32(data, second), 0, 0, 0, 0, 0, 0) // The directory for EXIF is empty.
	data = entry(entry(append(data, 2, 0), 0x0201, end), 0x0202, picture.Len())
	profile := fmt.Sprintf("Exif\x00\x00%s\x00\x00\x00\x00%s", data, &picture)
	return fmt.Sprintf("id=ImageMagick version=1.0\nclass=DirectClass colors=0\ncolumns=1 rows=1 depth=8\ncolorspace=sRGB\nprofile=exif\n\f\n:\x1a%s%sabc",
		binary.BigEndian.AppendUint32(nil, uint32(len(profile))), profile)
}

// init adds the command lines for [builtins] to the comparison with the C program.
func init() {
	sources["lost.mpc"] = "id=MagickPixelCache\nmagick-signature=762599890\ncolumns=2 rows=2 depth=8\n\f\n:\x1a"
	sources["thumbnail.miff"] = withThumbnail()
	for text := range strings.SplitSeq(builtins, ";") {
		lines = append(lines, strings.Fields(text))
	}
}
