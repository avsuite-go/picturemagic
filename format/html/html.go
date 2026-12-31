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

// Changed: ported to Go from coders/html.c in ImageMagick 7.1.2-39.

// Package html writes a page that shows a picture. The writer makes three files: the page, the picture as a PNG file, and a map with the
// areas that the user can select. The name SHTML writes only the map.
package html

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/markup"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// errNoFile is the error for a page that the program does not write to a file.
var errNoFile = errors.New("a page needs a file name, because the picture is in a different file")

// These are the ends of the names of the two files that belong to a page.
const (
	pictureEnd = ".png"
	mapEnd     = "_map.shtml"
)

// page is the start of the file. The parameters are the title, the name of the page, the name of the map, and the name of the picture.
const page = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html>
<head>
<title>%s</title>
</head>
<body style="text-align: center;">
<h1>%s</h1><div>
<img usemap="#%s" src="%s" style="border: 0;" alt="Image map" />
`

// init registers the names.
func init() {
	for name, encode := range map[string]func(io.Writer, []*raster.Image, *format.EncodeOptions) error{
		"HTM": encodePage, "HTML": encodePage, "SHTML": encodeMap,
	} {
		format.Register(&format.Format{Name: name, Module: "HTML", Description: "Hypertext Markup Language and a client-side image map",
			Single: true, Encode: encode})
	}
}

// nameOf returns the name of a file without its directory, and without its extension.
func nameOf(path string) (file, base string) {
	file = filepath.Base(path)
	return file, strings.TrimSuffix(file, filepath.Ext(file))
}

// areas returns the map. It has one area with the size of the picture. For an overview of other pictures, it has an area for each of them.
//
// Parameters:
//   - m: the picture.
//   - name: the name of the map.
//   - address: the file that the area opens. In an overview, each area opens the file of its picture.
func areas(m *raster.Image, name, address string) []byte {
	r := geometry.Rect{Width: m.Width(), Height: m.Height()}
	addresses := []string{markup.Escape(address)}
	if m.Montage != nil && len(m.Montage.Names) > 0 {
		geometry.Absolute(m.Montage.Geometry, &r)
		addresses = nil
		for _, name := range m.Montage.Names {
			addresses = append(addresses, link(name))
		}
	}
	text := fmt.Appendf(nil, "<map id=\"%s\" name=\"%[1]s\">\n", markup.Escape(name))
	for _, address := range addresses {
		text = fmt.Appendf(text, "  <area href=\"%s\" shape=\"rect\" coords=\"%d,%d,%d,%d\" alt=\"\" />\n",
			address, r.X, r.Y, r.X+r.Width-1, r.Y+r.Height-1)
		r.X += r.Width
		if r.Width == 0 || r.X+4 >= m.Width() {
			r.X, r.Y = 0, r.Y+r.Height
		}
	}
	return append(text, "</map>\n"...)
}

// link returns the address for the name of a file. Only simple characters stay as they are, and the slashes also, so that the address
// opens a file in a different directory. An apostrophe is not possible in all pages, so it changes also.
func link(name string) string {
	var b strings.Builder
	for i := range len(name) {
		c := name[i]
		if c|0x20 >= 'a' && c|0x20 <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*()/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// encodeMap writes only the map. It is the function [format.Format.Encode].
func encodeMap(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	file, base := nameOf(o.Path)
	_, err := w.Write(areas(images[0], base, file))
	return err
}

// encodePage writes the three files. It is the function [format.Format.Encode].
func encodePage(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if o.Beside == nil {
		return errNoFile
	}
	m := images[0]
	var picture bytes.Buffer
	options := *o
	options.Beside = nil
	if err := format.Encode(&picture, images[:1], "PNG", &options); err != nil {
		return err
	}
	file, base := nameOf(o.Path)
	title, found := m.Properties.Get("label")
	if !found {
		title = base
	}
	text := fmt.Appendf(nil, page, markup.Escape(title), markup.Escape(file), markup.Escape(base), markup.Escape(base+pictureEnd))
	text = append(append(text, areas(m, base, file)...), "</div>\n</body>\n</html>\n"...)
	if _, err := w.Write(text); err != nil {
		return err
	}
	if err := o.Beside(pictureEnd, picture.Bytes()); err != nil {
		return err
	}
	return o.Beside(mapEnd, areas(m, base, base+mapEnd))
}
