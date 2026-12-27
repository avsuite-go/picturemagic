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

// Changed: ported to Go from coders/pattern.c and coders/tile.c in ImageMagick 7.1.2-39.

// Package pattern fills images with copies of a small image. The names are PATTERN and TILE.
//
// PATTERN has some small images, such as "pattern:bricks". TILE uses an image from a different source, such as "tile:a.png". The setting
// "size" in [format.DecodeOptions.Defines] gives the size of the result. Without it, PATTERN gives the small image, and TILE gives an
// error. The setting "compose" selects the method.
package pattern

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/canvas"
	_ "github.com/avsuite-go/picturemagic/format/gif" // The type of one pattern.
	_ "github.com/avsuite-go/picturemagic/format/pnm" // The type of the other patterns.
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// These errors tell that an argument is not correct.
var (
	ErrUnknown = errors.New("the pattern is not known")
	ErrSize    = errors.New("must specify image size")
	ErrName    = errors.New("must specify an image name")
	ErrNested  = errors.New("nested tile images are not permitted")
)

// patterns has one line for each pattern: the name, the format, and the file as a base64 text.
//
//go:embed patterns.txt
var patterns string

// init registers the names.
func init() {
	format.Register(
		&format.Format{Name: "PATTERN", Description: "Predefined pattern", Single: true, Generate: pattern},
		&format.Format{Name: "TILE", PrefixOnly: true, HostOrder: true, Description: "Tile image with a texture", Generate: tile},
	)
}

// find returns the image of a pattern.
//
// Parameters:
//   - name: the name. The function ignores the case of the letters.
//   - o: the options.
func find(name string, o *format.DecodeOptions) (*raster.Image, error) {
	for line := range strings.Lines(patterns) {
		fields := strings.Fields(line)
		if !strings.EqualFold(fields[0], name) {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(fields[2])
		if err != nil {
			return nil, err
		}
		images, err := format.Find(fields[1]).Read(data, &format.DecodeOptions{Limits: o.Limits})
		if err != nil {
			return nil, err
		}
		return images[0], nil
	}
	return nil, fmt.Errorf("%w: %q", ErrUnknown, name)
}

// pattern makes an image with a pattern.
//
// Parameters:
//   - name: the name of the pattern.
//   - o: the options.
func pattern(name string, o *format.DecodeOptions) ([]*raster.Image, error) {
	texture, err := find(name, o)
	if err != nil {
		return nil, err
	}
	if _, found := o.Defines.Get("size"); !found {
		return []*raster.Image{texture}, nil
	}
	text, _ := o.Defines.Get("background")
	background, err := colors.Parse(text)
	if err != nil {
		background = colors.Spec{Color: raster.White}
	}
	if background.Space == raster.CMYK {
		background.Color = colors.ConvertColor(background.Color, raster.CMYK, raster.SRGB, colors.Options{})
	}
	background.Space = raster.SRGB
	m, err := canvas.New(background, o)
	if err != nil {
		return nil, err
	}
	if texture, err = texture.Direct(true, true); err != nil {
		return nil, err
	}
	return fill(m, texture, o)
}

// tile makes an image with copies of a different image.
//
// Parameters:
//   - name: the argument that gives the other image, such as "a.png" or "xc:red".
//   - o: the options.
func tile(name string, o *format.DecodeOptions) ([]*raster.Image, error) {
	size := geometry.Rect{}
	text, _ := o.Defines.Get("size")
	geometry.Absolute(text, &size)
	switch {
	case size.Width <= 0 || size.Height <= 0:
		return nil, ErrSize
	case name == "":
		return nil, ErrName
	case len(name) >= 5 && strings.EqualFold(name[:5], "tile:"):
		return nil, ErrNested
	case o.Open == nil:
		return nil, fmt.Errorf("a file in a tile: %w", format.ErrUnsupported)
	}
	images, err := o.Open(name)
	if err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return nil, ErrName
	}
	texture := images[0]
	m, err := canvas.New(colors.Spec{Space: texture.Space, HasAlpha: texture.Has(raster.Alpha)}, o)
	if err != nil {
		return nil, err
	}
	if m.Space.IsGray() {
		m.Type = raster.Grayscale
	}
	return fill(m, texture, o)
}

// fill puts copies of a texture on an image.
//
// Parameters:
//   - m: the image.
//   - texture: the texture.
//   - o: the options with the method and the position.
func fill(m, texture *raster.Image, o *format.DecodeOptions) ([]*raster.Image, error) {
	method := composite.Over
	if name, found := o.Defines.Get("compose"); found {
		if v, known := composite.ParseMethod(name); known {
			method = v
		}
	}
	settings, start := composite.Options{}, geometry.Rect{}
	settings.Args, _ = o.Defines.Get("compose:args")
	if text, found := o.Defines.Get("tile-offset"); found {
		geometry.Absolute(text, &start)
	}
	settings.X, settings.Y = start.X, start.Y
	m, err := composite.Texture(m, texture, method, settings)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}
