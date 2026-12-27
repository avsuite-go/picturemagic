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

// Changed: ported to Go from coders/pcd.c in ImageMagick 7.1.2-39.

package pcd

import (
	"bytes"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// The largest size that the program writes. Smaller images get a border.
const (
	pageWidth  = 768
	pageHeight = 512
	page       = "768x512>"
)

// usualBorder is the usual color of the setting "bordercolor".
var usualBorder = raster.Color{Red: 0xdfdf, Green: 0xdfdf, Blue: 0xdfdf, Alpha: raster.Max}

// encode writes the three small sizes of one image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	header := make([]byte, (headerSectors+1)*sector)
	copy(header, bytes.Repeat([]byte{0xff}, 32))
	for at, v := range map[int]byte{32: 0x0e, 44: 0x01, 48: 0x05, 60: 0x0a, 100: 0x01} {
		copy(header[at:], []byte{v, v, v, v})
	}
	copy(header[sector:], "PCD_IPI\x06")
	var err error
	if m.Width() < m.Height() {
		if m, err = transform.Rotate(m, 90, transform.DistortOptions{}); err != nil {
			return err
		}
		header[turnPosition] = 1
	}
	if !m.Space.IsSRGBCompatible() {
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return err
		}
	}
	if m, err = fit(m, o); err != nil {
		return err
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	for scene := range usualScene {
		if err := writeSize(w, m, smallWidth<<scene, smallHeight<<scene); err != nil {
			return err
		}
	}
	return nil
}

// fit makes an image smaller if it is larger than the page, and puts a border around it.
//
// Parameters:
//   - m: the image.
//   - o: the options. The settings "bordercolor" and "compose" have an effect.
func fit(m *raster.Image, o *format.EncodeOptions) (*raster.Image, error) {
	size, _, err := geometry.Region(page, m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	even := func(n int) int { return max(n-n%2, 1) }
	m, err = transform.Resize(m, even(size.Width), even(size.Height), transform.FilterOptions{Filter: transform.FilterTriangle})
	if err != nil || m.Width() == pageWidth && m.Height() == pageHeight {
		return m, err
	}
	border, method := usualBorder, composite.Over
	if text, found := o.Defines.Get("bordercolor"); found {
		if c, err := colors.Parse(text); err == nil {
			border = c.Color
		}
	}
	if text, found := o.Defines.Get("compose"); found {
		if chosen, found := composite.ParseMethod(text); found && chosen != composite.Undefined {
			method = chosen
		}
	}
	return layers.AddBorder(m, (pageWidth-m.Width()+1)/2, (pageHeight-m.Height()+1)/2, border, method, composite.Options{})
}

// writeSize writes an image with one size, and an empty sector after it.
//
// Parameters:
//   - w: the destination.
//   - m: the image with its border.
//   - width, height: the size in the file.
func writeSize(w io.Writer, m *raster.Image, width, height int) error {
	var err error
	if m.Width() != width || m.Height() != height {
		if m, err = transform.Resize(m, width, height, transform.FilterOptions{}); err != nil {
			return err
		}
	}
	if m, err = colors.Convert(m, raster.YCC, colors.Options{}); err != nil {
		return err
	}
	small, err := transform.Resize(m, width/2, height/2, transform.FilterOptions{Filter: transform.FilterTriangle})
	if err != nil {
		return err
	}
	step, smallStep := len(m.Channels()), len(small.Channels())
	_, green, blue := m.ColorOffsets()
	var data []byte
	for y := 0; y < height; y += 2 {
		for _, row := range [][]float32{m.Row(y), m.Row(y + 1)} {
			for ; len(row) > 0; row = row[step:] {
				data = append(data, raster.To8(row[0]))
			}
		}
		for _, offset := range []int{green, blue} {
			for row := small.Row(y / 2); len(row) > 0; row = row[smallStep:] {
				data = append(data, raster.To8(row[offset]))
			}
		}
	}
	_, err = w.Write(append(data, make([]byte, sector)...))
	return err
}
