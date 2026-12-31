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

// Changed: ported to Go from coders/dot.c in ImageMagick 7.1.2-39.

// Package dot reads diagrams in the language DOT of Graphviz.
package dot

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/svg" // It draws the diagram.
	"github.com/avsuite-go/picturemagic/media/internal/graphviz"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	for _, name := range []string{"DOT", "GV"} {
		format.Register(&format.Format{Name: name, Module: "DOT", Description: "Graphviz", Single: true, Decode: decode})
	}
}

// fonts adds fonts with similar letters to the usual fonts of Graphviz. Many computers have no font with the original name.
var fonts = strings.NewReplacer(
	`font-family="Times,serif"`, `font-family="Times,Times New Roman,Liberation Serif,Nimbus Roman,DejaVu Serif,serif"`,
	`font-family="Helvetica,sans-Serif"`, `font-family="Helvetica,Arial,Liberation Sans,Nimbus Sans,DejaVu Sans,sans-serif"`,
	`font-family="Courier,monospace"`, `font-family="Courier,Courier New,Liberation Mono,Nimbus Mono PS,DejaVu Sans Mono,monospace"`)

// classes finds the attributes for style sheets. Graphviz writes no style sheet, thus they have no effect, and the SVG reader has a limit
// for their number.
var classes = regexp.MustCompile(` class="[^"]*"`)

// decode reads a diagram. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	engine, found := o.Defines.Get("dot:layout-engine")
	if !found {
		engine = "dot"
	}
	picture, err := graphviz.SVG(s.Next(s.Left()), engine, nil)
	if errors.Is(err, graphviz.ErrGraph) {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	if err != nil {
		return nil, err
	}
	return format.Find("SVG").Read([]byte(fonts.Replace(classes.ReplaceAllString(string(picture), ""))), o)
}
