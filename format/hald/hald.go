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

// Changed: ported to Go from coders/hald.c in ImageMagick 7.1.2-39.

// Package hald makes color tables that do not change a color. The name is HALD.
//
// The text is the level from 2 to 256, such as "hald:8" for 64 values of red, green and blue. This is also the usual level. The setting
// "scene" in [format.DecodeOptions.Defines] can replace the level. The result then has that number of additional copies of the image.
package hald

import (
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the limits for the level.
const (
	minLevel   = 2
	maxLevel   = 256
	usualLevel = 8
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "HALD", PrefixOnly: true, HostOrder: true, Description: "Identity Hald color lookup table image", Single: true, Generate: table})
}

// integer returns the number at the start of a text, or 0.
func integer(text string) int {
	digits := len(text) - len(strings.TrimLeft(text, "0123456789"))
	v, _ := number.Parse(text[:digits])
	return int(min(v, 1<<30))
}

// table makes the color table.
//
// Parameters:
//   - text: the level.
//   - o: the options.
func table(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
	level := integer(text)
	scene, _ := o.Defines.Get("scene")
	copies := integer(scene)
	if copies != 0 {
		level = copies
	}
	if level < minLevel || level > maxLevel {
		level = usualLevel
	}
	cube := level * level
	size := cube * level
	var more []raster.Channel
	if size*size <= colors.MaxColors {
		more = []raster.Channel{raster.Index}
	}
	if err := o.Reserve(copies, size, size, 3+len(more)); err != nil {
		return nil, err
	}
	m, err := o.NewImage(size, size, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	values := make([]float32, cube)
	for i := range values {
		values[i] = float32(raster.Max * float64(i) / float64(cube-1))
	}
	n := len(m.Channels())
	parallel.Rows(size, func(y, end int) {
		for ; y < end; y++ {
			row := m.Row(y)
			for x := range size {
				i := y*size + x
				p := row[x*n : (x+1)*n]
				p[0], p[1], p[2] = values[i%cube], values[i/cube%cube], values[i/cube/cube]
				if n > 3 {
					p[3] = float32(i)
				}
			}
		}
	})
	if more != nil {
		for i := range size * size {
			m.Palette = append(m.Palette, raster.Color{Red: values[i%cube], Green: values[i/cube%cube], Blue: values[i/cube/cube], Alpha: raster.Max})
		}
	}
	images := []*raster.Image{m}
	for range copies {
		images = append(images, m.Clone())
	}
	return images, nil
}
