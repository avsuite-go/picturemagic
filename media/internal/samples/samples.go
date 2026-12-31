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

// Package samples decompresses the pictures in documents. The result has the values of the file, without a conversion of the colors.
package samples

import (
	"errors"
	"math"

	"github.com/avsuite-go/imagelibs/jpeg"
	"github.com/avsuite-go/imagelibs/openjpeg"
)

// maxBytes is the largest number of bytes of a picture.
const maxBytes = 1 << 30

// ErrSize is the error for a picture that is too large.
var ErrSize = errors.New("the picture in the document is too large")

// Picture is a decompressed picture. Each sample has 8 bits.
type Picture struct {
	Width, Height, Components int
	Pix                       []byte
}

// newPicture makes an empty picture.
func newPicture(width, height, components int) (*Picture, error) {
	if width <= 0 || height <= 0 || components <= 0 || width > maxBytes/components || height > maxBytes/(width*components) {
		return nil, ErrSize
	}
	return &Picture{width, height, components, make([]byte, width*height*components)}, nil
}

// JPEG decompresses a JPEG picture. If the data is not complete, the remaining part is black.
//
// Parameters:
//   - data: the picture.
//   - transform: the value of the entry ColorTransform in the document, or -1. The picture has priority.
func JPEG(data []byte, transform int) (*Picture, error) {
	d := jpeg.NewDecoder(data)
	header, err := d.ReadHeader()
	if err != nil {
		return nil, err
	}
	o := jpeg.DecodeOptions{MaxScans: 1000}
	if transform >= 0 && !header.HasAdobe {
		switch {
		case len(header.Components) == 3 && transform == 0:
			o.SourceColorSpace = jpeg.ColorRGB
		case len(header.Components) == 3:
			o.SourceColorSpace = jpeg.ColorYCbCr
		case len(header.Components) == 4 && transform == 0:
			o.SourceColorSpace = jpeg.ColorCMYK
		case len(header.Components) == 4:
			o.SourceColorSpace = jpeg.ColorYCCK
		}
	}
	f, err := d.Start(o)
	if err != nil {
		return nil, err
	}
	p, err := newPicture(f.Width, f.Height, f.Components)
	if err != nil {
		return nil, err
	}
	row := f.Width * f.Components
	for y := 0; y < f.Height; {
		n, err := d.ReadRows(p.Pix[y*row:], row, f.Height-y)
		if err != nil || n == 0 {
			break
		}
		y += n
	}
	return p, nil
}

// JPEG2000 decompresses a JPEG 2000 picture. The result does not have the alpha channel.
//
// Parameters:
//   - data: the picture.
//   - indexed: the samples are numbers of colors in the document. They keep their values. Other samples get the range from 0 to 255.
func JPEG2000(data []byte, indexed bool) (*Picture, error) {
	d, err := openjpeg.NewDecoder(data)
	if err != nil {
		return nil, err
	}
	m, err := d.Decode(&openjpeg.DecodeOptions{Lenient: true, MaxSamples: maxBytes / 4, NoPalette: indexed})
	if err != nil {
		return nil, err
	}
	planes := m.Components[:0:0]
	for _, c := range m.Components {
		if c.Kind == openjpeg.ChannelColor {
			planes = append(planes, c)
		}
	}
	if indexed && len(planes) > 1 {
		planes = planes[:1]
	}
	if len(planes) == 0 {
		return nil, errors.New("the JPEG 2000 picture has no colors")
	}
	p, err := newPicture(planes[0].Width, planes[0].Height, len(planes))
	if err != nil {
		return nil, err
	}
	for i := range planes {
		c := &planes[i]
		if c.Width <= 0 || c.Height <= 0 {
			return nil, ErrSize
		}
		low, factor := 0.0, 1.0
		if c.Signed {
			low = -math.Ldexp(1, c.Precision-1)
		}
		if !indexed {
			factor = math.MaxUint8 / (math.Ldexp(1, c.Precision) - 1)
		}
		for y := range p.Height { // A component can be smaller than the first one.
			row := c.Row(y * c.Height / p.Height)
			out := p.Pix[(y*p.Width)*p.Components+i:]
			for x := range p.Width {
				v := (float64(row[x*c.Width/p.Width]) - low) * factor
				out[x*p.Components] = byte(min(max(v+0.5, 0), math.MaxUint8))
			}
		}
	}
	return p, nil
}
