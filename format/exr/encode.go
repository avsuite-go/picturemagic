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

// Changed: ported to Go from coders/exr.c in ImageMagick 7.1.2-39.

package exr

import (
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/imagelibs/openexr"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// colorTypes has the values of the setting "exr:color-type".
var colorTypes = map[string]openexr.ColorChannels{
	"RGB": openexr.WriteRGB, "RGBA": openexr.WriteRGBA, "YC": openexr.WriteYC, "YCA": openexr.WriteYCA, "Y": openexr.WriteY,
	"YA": openexr.WriteYA, "R": openexr.WriteR, "G": openexr.WriteG, "B": openexr.WriteB, "A": openexr.WriteA,
}

// encode writes the first image. It is the function [format.Format.Encode]. ImageMagick does not convert the colors: the first three
// components become red, green and blue.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	compression := openexr.None
	for method, c := range compressions {
		if c == o.Compression {
			compression = method
		}
	}
	width, height := m.Width(), m.Height()
	channels := channelsOf(m, o)
	if channels&openexr.WriteC != 0 && (width%2 != 0 || height%2 != 0) {
		return fmt.Errorf("color type YC for %d×%d pixels, because the size is not even: %w", width, height, format.ErrUnsupported)
	}
	pixels := make([]openexr.RGBA, width*height)
	red, green, blue := m.ColorOffsets()
	alpha, n := m.Offset(raster.Alpha), len(m.Channels())
	if m.AlphaMode != raster.AlphaBlend {
		alpha = -1
	}
	parallel.Rows(height, func(from, to int) {
		for y := from; y < to; y++ {
			row := m.Row(y)
			for x := range width {
				p, out := row[x*n:][:n], &pixels[y*width+x]
				out.R, out.G, out.B, out.A = half(p[red]), half(p[green]), half(p[blue]), opaque
				if alpha >= 0 {
					out.A = half(p[alpha])
				}
			}
		}
	})
	return translate(openexr.EncodeRGBA(w, pixels, width, channels, compression, nil))
}

// opaque is the number 1.
const opaque openexr.Half = 0x3c00

// half changes a sample to the type of the file, where 1 is full intensity.
func half(v float32) openexr.Half {
	const scale = 1.0 / raster.Max
	return openexr.HalfOf(float32(float64(v) * scale))
}

// channelsOf selects the channels of the file.
//
// Parameters:
//   - m: the image.
//   - o: the options. ImageMagick gives a warning for a wrong setting and ignores it. The port only ignores it.
func channelsOf(m *raster.Image, o *format.EncodeOptions) openexr.ColorChannels {
	name, _ := o.Defines.Get("exr:color-type")
	if channels, found := colorTypes[strings.ToUpper(name)]; found {
		return channels
	}
	channels := openexr.WriteRGB
	if sampling, _ := o.Defines.Get("sampling-factor"); hasFewerColors(sampling) {
		channels = openexr.WriteYC
	}
	if m.Has(raster.Alpha) {
		channels |= openexr.WriteA
	}
	return channels
}

// hasFewerColors tells if a sampling factor, such as "4:2:0" or "2x2", selects fewer samples for the colors than for the brightness.
func hasFewerColors(sampling string) bool {
	var a, b, c int
	if n, _ := fmt.Sscanf(sampling, "%d:%d:%d", &a, &b, &c); n == 3 {
		equal := a == b && b == c
		return a == 2 && !equal || a == 2*b && c == 0
	}
	if n, _ := fmt.Sscanf(sampling, "%dx%d", &a, &b); n == 2 && a != b {
		return false
	}
	return a == 2
}
