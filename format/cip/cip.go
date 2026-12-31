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

// Changed: ported to Go from coders/cip.c in ImageMagick 7.1.2-39.

// Package cip writes the pictures for the telephones of Cisco. A file is XML, and it has two bits for each pixel.
package cip

import (
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/markup"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "CIP", Description: "Cisco IP phone image format", Single: true, Encode: encode})
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	title, found := m.Properties.Get("label")
	if !found {
		file := filepath.Base(o.Path)
		title = strings.TrimSuffix(file, filepath.Ext(file))
	}
	_, err = fmt.Fprintf(w, "<CiscoIPPhoneImage>\n<Title>%s</Title>\n<LocationX>%d</LocationX>\n<LocationY>%d</LocationY>\n"+
		"<Width>%d</Width>\n<Height>%d</Height>\n<Depth>2</Depth>\n<Data>%s</Data>\n</CiscoIPPhoneImage>\n",
		markup.Escape(title), m.Page.X, m.Page.Y, m.Width()+m.Width()%2, m.Height(), hex.EncodeToString(pack(m)))
	return err
}

// pack returns the pixels with four levels of gray. The first pixel is in the lowest bits of a byte.
func pack(m *raster.Image) []byte {
	const perByte = 4
	size := (m.Width() + perByte - 1) / perByte
	out, gray := make([]byte, size*m.Height()), make([]float32, m.Width())
	encoding := samples.Encoding{}
	for y := range m.Height() {
		encoding.Gather(gray, m, y, samples.Gray, 1)
		for x, v := range gray {
			level := byte(min(max(float64(3*float64(v))/raster.Max, 0), 3))
			out[y*size+x/perByte] |= level << (2 * (x % perByte))
		}
	}
	return out
}
