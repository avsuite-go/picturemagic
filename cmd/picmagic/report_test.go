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
	"encoding/binary"
	"fmt"
	"strings"
)

// reports are the command lines for the formats and the options that write information about an image. The character ; is between two
// command lines.
const reports = `noise.ppm json:;noise.ppm yaml:;gray.pgm json:;gray.pgm yaml:;pair.pam json:;pair.pam yaml:;red.ppm out.json;red.ppm out.yaml;
pair.pam +adjoin out%d.json;noise.ppm -precision 12 json:-;noise.ppm -precision 12 yaml:-;
noise.ppm -colorspace cmyk json:;noise.ppm -colorspace cmyk yaml:;noise.ppm -colorspace lab json:;noise.ppm -colorspace lab yaml:;
gray.pgm -colorspace lineargray json:;noise.ppm -type palette json:;noise.ppm -type palette yaml:;noise.ppm -depth 16 json:;
noise.ppm -resize 5x5 +dither -colors 5 json:;noise.ppm -resize 5x5 +dither -colors 6 json:;xc:red json:;xc:none json:;xc:none yaml:;
noise.ppm -channel G json:;noise.ppm -channel RB yaml:;pair.pam -channel A json:;red.ppm -density 72x36 -units PixelsPerInch json:;
red.ppm -density 72x36 yaml:;red.ppm -page 20x30+1-2 json:;red.ppm -page 20x30+1-2 yaml:;red.ppm -mattecolor blue -bordercolor #1234 json:;
red.ppm -background rgba(1,2,3,0.5) -transparent-color red json:;red.ppm -delay 5x10 -loop 3 json:;red.ppm -delay 5x10 -loop 1 yaml:;
red.ppm -quality 5 -interlace plane -compose multiply json:;red.ppm -scene 3 json:;red.ppm -scene 3 yaml:;red.ppm -size 3x4+5+6 json:;
red.ppm -set a:b x:"y" -set comment a\nb -set empty -set é ü -set option:my:key 1,2 json:;
red.ppm -set a:b x:"y" -set comment a\nb -set -x -set y@ @y -set option:my:key 1,2 -set u #1 -set v *a -set -a[b] a]b yaml:;
red.ppm -set registry:foo -bar json:;red.ppm -set registry:foo -bar yaml:;red.ppm -define json:version=0.5 json:;red.ppm -define yaml:version=0.5 yaml:;
red.ppm -define json:version=2 json:;red.ppm -tile-offset +2+3 json:;red.ppm -format %w json:;xc:red out.pfm;-size 2x2 rgb:noise.ppm json:;-size 4x4 tile:red.ppm json:;hald:2 json:;
iptc.miff json:;iptc.miff yaml:;iptc.miff -verbose info:;iptc.miff -set a b -set comment c -verbose info:;
red.ppm gray.pgm json:;red.ppm gray.pgm yaml:;noise.ppm -write json:out.txt info:;
noise.ppm -moments json:;noise.ppm -moments yaml:;noise.ppm -moments -verbose info:;gray.pgm -moments -verbose info:;gray.pgm -moments json:;
pair.pam -moments -verbose info:;pair.pam -moments json:;noise.ppm -colorspace cmyk -moments -verbose info:;noise.ppm -colorspace cmyk -moments yaml:;
noise.ppm -colorspace lab -moments -verbose info:;noise.ppm -channel G -moments -verbose info:;noise.ppm -channel G -moments json:;
noise.ppm -type palette -moments json:;noise.ppm -type palette -moments -verbose info:;xc:black -moments json:;xc:black -moments -verbose info:;
noise.ppm -define json:moments=1 json:;noise.ppm -define yaml:moments=1 yaml:;noise.ppm -define phash:colorspaces=sRGB,HCLp,Lab -moments json:;
noise.ppm -define phash:colorspaces=foo -moments yaml:;noise.ppm -define phash:colorspaces=Luv -moments -verbose info:;noise.ppm -depth 16 -moments -verbose info:;
noise.ppm -moments +moments json:;noise.ppm -features 1 json:;noise.ppm -features 3 yaml:;noise.ppm -features 1 -verbose info:;gray.pgm -features 2 -verbose info:;gray.pgm -features 1 json:;
pair.pam -features 1 -verbose info:;pair.pam -features 1 json:;noise.ppm -colorspace cmyk -features 1 -verbose info:;noise.ppm -colorspace cmyk -features 1 yaml:;
noise.ppm -colorspace lab -features 1 -verbose info:;noise.ppm -channel G -features 1 -verbose info:;noise.ppm -channel G -features 1 json:;
noise.ppm -define json:features=0 json:;noise.ppm -define identify:features=0 -verbose info:;noise.ppm -features 1000 json:;noise.ppm -features 1000 -verbose info:;
red.ppm -features 1 json:;red.ppm -features 1 -verbose info:;noise.ppm -resize 6x5! -features 4 json:;noise.ppm -resize 6x5! -features 1 yaml:;
noise.ppm -virtual-pixel tile -features 1 -verbose info:;noise.ppm -virtual-pixel mirror -features 2 json:;noise.ppm -virtual-pixel black -features 1 yaml:;
gray.pgm -virtual-pixel white -features 1 json:;noise.ppm -features -1 -verbose info:;noise.ppm -features zz json:;
noise.ppm -define identify:locate=maximum info:;noise.ppm -define identify:locate=minimum -verbose info:;noise.ppm -define identify:locate=mean info:;
noise.ppm -define identify:locate=minimum -define identify:limit=2 info:;gray.pgm -define identify:locate=maximum info:;
pair.pam -define identify:locate=maximum info:;noise.ppm -colorspace cmyk -define identify:locate=minimum info:;
noise.ppm -colorspace lab -define identify:locate=minimum info:;noise.ppm -channel G -define identify:locate=minimum info:;
noise.ppm -define json:locate=maximum json:;noise.ppm -define yaml:locate=minimum -define yaml:limit=1 yaml:;noise.ppm -define identify:locate=foo json:;
gray.pgm -define json:locate=maximum json:;pair.pam -define json:locate=minimum json:;pair.pam -define yaml:locate=minimum yaml:;
noise.ppm -colorspace cmyk -define json:locate=minimum json:;noise.ppm -channel G -define json:locate=minimum json:;
noise.ppm -define identify:convex-hull=true -verbose info:;red.ppm -define identify:convex-hull=true -verbose info:;
red.ppm -bordercolor blue -border 3 -define identify:convex-hull=true -verbose info:;
xc:red -bordercolor blue -border 3x4 -define identify:convex-hull=true -verbose info:;
gray.pgm -bordercolor white -border 5 -rotate 30 -define identify:convex-hull=true -verbose info:;
gray.pgm -bordercolor white -border 5 -rotate 30 -fuzz 20% -define identify:convex-hull=true -verbose info:;
gray.pgm -bordercolor white -border 5 -define convex-hull:background-color=white -define identify:convex-hull=true -verbose info:;
gray.pgm -bordercolor white -border 5 -rotate 30 -define minimum-bounding-box:orientation=portrait -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate 75 -define minimum-bounding-box:orientation=portrait -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate -20 -define minimum-bounding-box:orientation=portrait -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate 30 -define minimum-bounding-box:orientation=landscape -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate 75 -define minimum-bounding-box:orientation=landscape -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate -20 -define minimum-bounding-box:orientation=landscape -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate 30 -define minimum-bounding-box:orientation=x -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate 75 -define minimum-bounding-box:orientation=x -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate -20 -define minimum-bounding-box:orientation=x -format %[convex-hull]|%[minimum-bounding-box]|%[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[minimum-bounding-box:unrotate]|%[convex-hull:extreme-points] info:;
noise.ppm -format %[minimum-bounding-box:area]|%[minimum-bounding-box:angle]|%[convex-hull:extreme-points] info:;red.ppm -format %[minimum-bounding-box]|%[convex-hull]|%[convex-hull:extreme-points] info:;
gray.pgm -bordercolor white -border 5 -rotate 40 +repage -format %[minimum-bounding-box]|%[minimum-bounding-box:angle] info:`

// init adds the command lines for [reports] to the comparison with the C program.
func init() {
	profile := "\x1c\x02\x05\x00\x04name\x1c\x02\x19\x00\x03one\x1c\x02\x19\x00\x07two,\nou\x1c\x02\xc9\x00\x00" +
		"\x1c\x02\x01\x00\x03\x01\x02a\x1c\x01\x05\x00\x02\xe9b\x1c\x02\x78\x00\x20short"
	sources["iptc.miff"] = fmt.Sprintf("id=ImageMagick version=1.0\nclass=DirectClass colors=0\ncolumns=1 rows=1 depth=8\ncolorspace=sRGB\n"+
		"profile=iptc\n\f\n:\x1a%s%s\x01\x02\x03", binary.BigEndian.AppendUint32(nil, uint32(len(profile))), profile)
	for text := range strings.SplitSeq(reports, ";") {
		lines = append(lines, strings.Fields(text))
	}
}
