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

// Reduce returns a smaller picture. It replaces blocks of pixels with their average color.
//
// Parameters:
//   - columns, rows: the size of a block. The last blocks of the picture can be smaller.
func (p *Picture) Reduce(columns, rows int) *Picture {
	small := &Picture{Width: (p.Width + columns - 1) / columns, Height: (p.Height + rows - 1) / rows, Components: p.Components}
	small.Pix = make([]byte, 0, small.Width*small.Height*p.Components)
	sums := make([]int, small.Width*p.Components)
	for y := range p.Height {
		row := p.Pix[y*p.Width*p.Components:][:p.Width*p.Components]
		for x := range p.Width {
			sum := sums[x/columns*p.Components:][:p.Components]
			for c, v := range row[x*p.Components:][:p.Components] {
				sum[c] += int(v)
			}
		}
		if y%rows < rows-1 && y < p.Height-1 {
			continue
		}
		for k, sum := range sums {
			count := min(columns, p.Width-k/p.Components*columns) * (y%rows + 1)
			small.Pix = append(small.Pix, byte((sum+count/2)/count))
		}
		clear(sums)
	}
	return small
}

// ReduceVisible is the same as [Picture.Reduce] for a picture with alpha values. A transparent pixel has no effect on the average color.
//
// Parameters:
//   - shades: the alpha values. The picture has the same size.
//   - columns, rows: the size of a block.
func (p *Picture) ReduceVisible(shades *Picture, columns, rows int) (colors, alpha *Picture) {
	alpha = shades.Reduce(columns, rows)
	colors = &Picture{alpha.Width, alpha.Height, p.Components, make([]byte, alpha.Width*alpha.Height*p.Components)}
	sums := make([]int, p.Components)
	for y := range alpha.Height {
		for x := range alpha.Width {
			clear(sums)
			total := 0
			for v := y * rows; v < min((y+1)*rows, p.Height); v++ {
				for u := x * columns; u < min((x+1)*columns, p.Width); u++ {
					weight := int(shades.Pix[v*p.Width+u])
					total += weight
					for c := range sums {
						sums[c] += weight * int(p.Pix[(v*p.Width+u)*p.Components+c])
					}
				}
			}
			for c, sum := range sums {
				if total > 0 {
					colors.Pix[(y*alpha.Width+x)*p.Components+c] = byte((sum + total/2) / total)
				}
			}
		}
	}
	return colors, alpha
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
