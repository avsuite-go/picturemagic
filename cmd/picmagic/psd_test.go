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

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// photoshopFile returns a file with a full picture of 8×6 pixels and two layers.
func photoshopFile() string {
	var images []*raster.Image
	for i, page := range []raster.Page{{Width: 8, Height: 6}, {Width: 8, Height: 6}, {Width: 4, Height: 5, X: 3, Y: -1}} {
		m, err := raster.New(page.Width, page.Height, raster.SRGB, raster.Alpha)
		if err != nil {
			panic(err)
		}
		for j := range m.Pix {
			m.Pix[j] = raster.From8(uint8(j * (31*i + 7)))
			if j%4 == 3 && i < 2 {
				m.Pix[j] = raster.Max
			}
		}
		m.Page, m.Compression = page, raster.CompressionRLE
		m.Resolution = raster.Resolution{X: 72, Y: 72, Unit: raster.PixelsPerInch}
		images = append(images, m)
	}
	images[1].Properties.Set("label", "Background")
	images[2].Properties.Set("label", "Glass")
	images[2].Layer = &raster.Layer{Compose: "Multiply"}
	images[2].Layer.Settings.Set("psd:layer.opacity", "30069")
	var b bytes.Buffer
	if err := format.Encode(&b, images, "PSD", nil); err != nil {
		panic(err)
	}
	return b.String()
}

// init adds the command lines for the layers of Photoshop files.
func init() {
	sources["layers.psd"] = photoshopFile()
	lines = append(lines, [][]string{
		{"layers.psd", "info:"}, {"layers.psd[2]", "info:"}, {"layers.psd[2,0]", "-format", "%s %b\n", "info:"}, {"psb:layers.psd", "info:"},
		{"layers.psd", "-format", "%[compose] %[psd:layer.opacity] %[psd:layer.x] %[psd:layer.y] %[psd:layer.visible] %[label] %g %m\n", "info:"},
		{"layers.psd", "out.pam"}, {"layers.psd[0]", "-flatten", "out.ppm"}, {"layers.psd", "-flatten", "out.pam"},
		{"layers.psd", "-delete", "0", "-flatten", "out.pam"}, {"layers.psd", "-delete", "0", "-compose", "Screen", "-flatten", "out.pam"},
		{"layers.psd", "-delete", "0", "-layers", "merge", "out.pam"}, {"layers.psd", "-delete", "0", "-mosaic", "out.pam"},
		{"layers.psd", "out.psd"}, {"layers.psd", "out.psb"}, {"layers.psd", "-flip", "out.psd"}, {"layers.psd", "-compress", "none", "out.psd"},
		{"layers.psd", "-define", "psd:write-layers=false", "out.psd"}, {"layers.psd", "-compose", "Screen", "out.psd"},
		{"layers.psd", "-set", "option:psd:layer.opacity", "9000", "out.psd"}, {"layers.psd", "-set", "label", "x", "out.psd"},
		{"layers.psd", "-delete", "0", "out.psd"}, {"noise.ppm", "out.psd"}, {"noise.ppm", "red.ppm", "-page", "+3+1", "noise.ppm", "out.psd"},
		{"noise.ppm", "-page", "+3+1", "red.ppm", "noise.ppm", "+page", "noise.ppm", "-format", "%g\n", "info:"}, {"-page", "9x9+2+2", "noise.ppm", "(", "red.ppm", ")", "-format", "%g\n", "info:"},
		{"noise.ppm", "-page", "+3+1", "layers.psd", "-format", "%g\n", "info:"}, {"gray.pgm", "out.psd"}, {"noise.ppm", "-colors", "5", "out.psd"},
		{"noise.ppm", "-colors", "5", "-type", "TrueColor", "out.psd"}, {"noise.ppm", "-colorspace", "CMYK", "out.psd"}, {"noise.ppm", "-depth", "16", "-compress", "RLE", "out.psb"},
		{"noise.ppm", "-density", "30x40", "-units", "PixelsPerCentimeter", "out.psd"}, {"noise.ppm", "-colorspace", "Lab", "out.psd"}, {"pair.pam", "out.psd"}, {"noise.ppm", "noise.ppm", "-alpha", "set", "-define", "psd:layer.opacity=9000", "out.psd"},
	}...)
}
