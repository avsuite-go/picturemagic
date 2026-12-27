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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.
package png

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jpeg" // The colors of a JNG image are a JPEG file.
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	jngGray, jngColor = 8, 10 // The types of the colors in the chunk JHDR.
	jngAlpha          = 4     // The type with alpha is larger by this number.

	alphaPNG, alphaJPEG = 0, 8 // The compression of the alpha channel.

	smallestJNG = 147   // The size of the smallest file that ImageMagick accepts.
	largestJNG  = 65535 // The largest width and height.
)

// jngHeader has the contents of the chunk JHDR that the reader uses.
type jngHeader struct {
	width, height    int
	colorType        uint8
	interlaced       bool
	alphaDepth       int
	alphaCompression uint8
}

// parseJNGHeader reads the chunk JHDR.
func parseJNGHeader(data []byte) (h jngHeader, err error) {
	if len(data) != 16 {
		return h, fmt.Errorf("a header with %d bytes: %w", len(data), format.ErrCorrupt)
	}
	width, height := binary.BigEndian.Uint32(data), binary.BigEndian.Uint32(data[4:])
	h = jngHeader{int(width), int(height), data[8], data[11] != 0, int(data[12]), data[13]}
	switch {
	case width > largestJNG || height > largestJNG:
		return h, fmt.Errorf("%d×%d pixels: %w", width, height, format.ErrLimit)
	case width == 0 || height == 0:
		return h, fmt.Errorf("the image has no size: %w", format.ErrCorrupt)
	case h.hasAlpha() && h.alphaCompression != alphaPNG && h.alphaCompression != alphaJPEG:
		return h, fmt.Errorf("the compression %d of the alpha channel: %w", h.alphaCompression, format.ErrCorrupt)
	}
	return h, nil
}

// hasAlpha tells if the file has an alpha channel.
func (h *jngHeader) hasAlpha() bool { return h.colorType >= jngGray+jngAlpha }

// decodeJNG reads a JNG file. It is the function [format.Format.Decode].
func decodeJNG(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Size() < smallestJNG || string(s.Next(len(jngSignature))) != jngSignature {
		return nil, fmt.Errorf("there is no signature, or the file is too short: %w", format.ErrCorrupt)
	}
	m, err := newDecoder(o).decodeJNG(s)
	if err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// decodeJNG reads a JNG image. The file must be at the chunk JHDR. After the call, it is after the chunk IEND. As in ImageMagick,
// wrong checksums have no effect.
func (d *decoder) decodeJNG(s *format.Source) (*raster.Image, error) {
	c, err := readChunk(s, true)
	if err != nil {
		return nil, err
	}
	if c.name != "JHDR" {
		return nil, fmt.Errorf("the chunk %s is not a header: %w", c.name, format.ErrCorrupt)
	}
	h, err := parseJNGHeader(c.data)
	if err != nil {
		return nil, err
	}
	var colors, alphas [][]byte // The JPEG file, and the file or the pixels of the alpha channel.
	var others []chunk
	for c.name != "IEND" {
		if c, err = readChunk(s, true); err != nil {
			return nil, err
		}
		switch c.name {
		case "JDAT":
			colors = append(colors, c.data)
		case "IDAT":
			if h.alphaCompression == alphaPNG {
				alphas = append(alphas, c.data)
			}
		case "JDAA", "JdAA":
			if h.alphaCompression == alphaJPEG {
				alphas = append(alphas, c.data)
			}
		default:
			others = append(others, c)
		}
	}
	m, err := d.readJPEG(colors, &h)
	if err != nil {
		return nil, fmt.Errorf("the colors: %w", err)
	}
	if m, err = d.joinAlpha(m, alphas, &h); err != nil {
		return nil, err
	}
	m.Interlace = raster.InterlaceNone
	if h.interlaced {
		m.Interlace = raster.InterlacePNG
	}
	for _, c := range others {
		setJNGMetadata(m, c)
	}
	if m.Page.Width == 0 && m.Page.Height == 0 {
		m.Page.Width, m.Page.Height = h.width, h.height
	}
	if d.shared != nil { // The position in the animation has priority.
		m.Page = d.shared.page
	}
	return m, nil
}

// readJPEG reads a JPEG file inside the JNG file.
//
// Parameters:
//   - parts: the parts of the file.
//   - h: the header. The image must have the same size.
func (d *decoder) readJPEG(parts [][]byte, h *jngHeader) (*raster.Image, error) {
	data := slices.Concat(parts...)
	if len(data) == 0 {
		return nil, fmt.Errorf("there are no pixels: %w", format.ErrCorrupt)
	}
	// A JPEG file can need many times more memory than its size, thus the reader shares the limits of this file.
	images, err := format.Find("JPEG").Decode(format.NewSource(data), d.o)
	if err != nil {
		return nil, err
	}
	if m := images[0]; m.Width() == h.width && m.Height() == h.height {
		return m, nil
	}
	return nil, fmt.Errorf("%d×%d pixels in an image with %d×%d pixels: %w",
		images[0].Width(), images[0].Height(), h.width, h.height, format.ErrCorrupt)
}

// readAlpha reads the alpha channel as a gray image.
//
// Parameters:
//   - parts: the contents of the chunks for the alpha channel.
//   - h: the header.
func (d *decoder) readAlpha(parts [][]byte, h *jngHeader) (*raster.Image, error) {
	if h.alphaCompression == alphaJPEG {
		return d.readJPEG(parts, h)
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("there are no pixels: %w", format.ErrCorrupt)
	}
	gray := newDecoder(d.o)
	data := append(put32(uint32(h.width), uint32(h.height)), byte(h.alphaDepth), typeGray, 0, 0, 0)
	var err error
	if gray.header, err = parseHeader(data, false); err != nil {
		return nil, err
	}
	gray.pixels = parts
	return gray.image()
}

// joinAlpha returns a new image with the colors of the JPEG file and with the alpha channel. It does not have the metadata of the
// JPEG file, because ImageMagick ignores them.
//
// Parameters:
//   - m: the image from the JPEG file.
//   - parts: the contents of the chunks for the alpha channel.
//   - h: the header.
func (d *decoder) joinAlpha(m *raster.Image, parts [][]byte, h *jngHeader) (*raster.Image, error) {
	var more []raster.Channel
	if h.hasAlpha() {
		more = append(more, raster.Alpha)
	}
	result, err := d.o.NewImage(h.width, h.height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	r, g, b := m.ColorOffsets()
	copySamples(result, m, r, g, b)
	if h.hasAlpha() {
		alpha, err := d.readAlpha(parts, h)
		if err != nil {
			return nil, fmt.Errorf("the alpha channel: %w", err)
		}
		r, _, _ := alpha.ColorOffsets()
		copySamples(result, alpha, -1, -1, -1, r)
	}
	return result, nil
}

// copySamples copies channels from one image to another image with the same size.
//
// Parameters:
//   - dst, src: the images.
//   - from: the position in the source for each of the first channels of dst. A negative number does not change the channel.
func copySamples(dst, src *raster.Image, from ...int) {
	step, size := len(dst.Channels()), len(src.Channels())
	for to, offset := range from {
		if offset < 0 {
			continue
		}
		for i, j := to, offset; i < len(dst.Pix); i, j = i+step, j+size {
			dst.Pix[i] = src.Pix[j]
		}
	}
}

// setJNGMetadata changes the metadata with a chunk of a JNG image. It ignores chunks with a wrong size.
func setJNGMetadata(m *raster.Image, c chunk) {
	data := c.data
	number := func(i int) uint32 { return binary.BigEndian.Uint32(data[4*i:]) }
	switch c.name {
	case "bKGD": // ImageMagick uses only the second byte of each number.
		switch b := &m.Background; len(data) {
		case 2:
			b.Red = raster.From8(data[1])
			b.Green, b.Blue = b.Red, b.Red
		case 6:
			b.Red, b.Green, b.Blue = raster.From8(data[1]), raster.From8(data[3]), raster.From8(data[5])
		}
	case "gAMA":
		if len(data) == 4 {
			m.Gamma = float64(number(0)) * 0.00001
		}
	case "cHRM":
		if len(data) == 32 {
			point := func(i int) raster.Point {
				return raster.Point{X: 0.00001 * float64(number(i)), Y: 0.00001 * float64(number(i+1))}
			}
			m.Chromaticities = &raster.Primaries{White: point(0), Red: point(2), Green: point(4), Blue: point(6)}
		}
	case "sRGB":
		if len(data) == 1 {
			m.Intent = raster.IntentUnknown
			if int(data[0]) < len(intents) {
				m.Intent = intents[data[0]]
			}
			m.Gamma = float64(float32(0.45455))
			standard := raster.SRGBPrimaries
			m.Chromaticities = &standard
		}
	case "oFFs":
		if len(data) > 8 {
			m.Page.X, m.Page.Y = signed(data), signed(data[4:])
			if data[8] != 0 {
				m.Page.X, m.Page.Y = m.Page.X/10000, m.Page.Y/10000
			}
		}
	case "pHYs":
		if len(data) > 8 {
			m.Resolution = raster.Resolution{X: float64(number(0)), Y: float64(number(1)), Unit: m.Resolution.Unit}
			if data[8] == 1 {
				m.Resolution = raster.Resolution{X: m.Resolution.X / 100, Y: m.Resolution.Y / 100, Unit: raster.PixelsPerCentimeter}
			}
		}
	}
}
