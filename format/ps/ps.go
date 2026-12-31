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

// Changed: ported to Go from coders/ps.c, coders/ps2.c, coders/ps3.c and coders/ept.c in ImageMagick 7.1.2-39.

// Package ps writes PostScript documents. There are three levels of the language. A higher level has better methods of compression, but
// old printers cannot read it.
package ps

import (
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const mime = "application/postscript"

// init registers the formats.
func init() {
	const encapsulated, interchange = "Encapsulated PostScript", "Encapsulated PostScript Interchange format"
	for _, f := range []*format.Format{
		{Name: "PS", Description: "PostScript"},
		{Name: "EPS", Description: encapsulated, Single: true},
		{Name: "EPSF", Description: encapsulated, Single: true},
		{Name: "EPI", Description: interchange, Single: true},
		{Name: "EPSI", Description: interchange, Single: true},
		{Name: "PS2", Description: "Level II PostScript", Module: "PS2"},
		{Name: "EPS2", Description: "Level II Encapsulated PostScript", Module: "PS2", Single: true},
		{Name: "PS3", Description: "Level III PostScript", Module: "PS3"},
		{Name: "EPS3", Description: "Level III Encapsulated PostScript", Module: "PS3"},
	} {
		if f.Module == "" {
			f.Module = "PS"
		}
		f.MIME, f.Encode = mime, encode
		format.Register(f)
	}
	for name, description := range map[string]string{
		"EPT":  "Encapsulated PostScript with TIFF preview",
		"EPT2": "Encapsulated PostScript Level II with TIFF preview",
		"EPT3": "Encapsulated PostScript Level III with TIFF preview",
	} {
		format.Register(&format.Format{Name: name, Description: description, Module: "EPT", Single: true, Encode: encodePreview})
	}
}

// encode writes one page for each image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	d := &document{options: o, count: len(images)}
	var l level
	switch format.Find(o.Name).Module {
	case "PS2":
		l = &level2{document: d}
	case "PS3":
		l = &level3{document: d}
	default:
		l = &level1{document: d}
	}
	d.standard = o.Name == format.Find(o.Name).Module
	if err := d.write(l, images); err != nil {
		return err
	}
	_, err := d.WriteTo(w)
	return err
}
