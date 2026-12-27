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
	"bytes"
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	usualQualityJNG   = 75
	largestWrittenJNG = 65500 // The largest width and height that the writer for JPEG permits.
)

// jngWriter writes a JNG image.
type jngWriter struct {
	chunkWriter
	m *raster.Image
	o *format.EncodeOptions

	inside                     bool // The image is in an animation.
	sameResolution, sameColors bool // The animation has the resolution, or the positions of the colors, of this image.
}

// encodeJNG writes a JNG file. It is the function [format.Format.Encode].
func encodeJNG(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > 1 {
		return fmt.Errorf("%d images in one file: %w", len(images), format.ErrUnsupported)
	}
	if _, err := io.WriteString(w, jngSignature); err != nil {
		return err
	}
	j := jngWriter{chunkWriter: chunkWriter{w: w}, m: images[0], o: o}
	return j.write()
}

// write writes the chunks of the image, from JHDR to IEND.
func (j *jngWriter) write() error {
	m := j.m
	if m.Width() > largestWrittenJNG || m.Height() > largestWrittenJNG {
		return fmt.Errorf("%d×%d pixels: %w", m.Width(), m.Height(), format.ErrLimit)
	}
	kind, _ := j.o.Defines.Get("type")
	wants := func(types ...raster.Type) bool {
		return slices.ContainsFunc(types, func(t raster.Type) bool { return strings.EqualFold(kind, t.String()) })
	}
	colorType, transparent := byte(jngColor), m.Has(raster.Alpha) || wants(raster.GrayscaleAlpha, raster.TrueColorAlpha)
	if !wants(raster.TrueColor, raster.TrueColorAlpha) && m.GrayType().IsGray() {
		colorType = jngGray
	}
	quality := cmp.Or(j.o.Quality, usualQualityJNG) // A number above 1000 has the quality of alpha before the last three digits.
	var alpha []byte
	compression, depth := byte(alphaPNG), 0
	if transparent {
		colorType += jngAlpha
		if j.o.Compression == raster.CompressionJPEG || m.Compression == raster.CompressionJPEG {
			compression = alphaJPEG
		}
		var err error
		if alpha, depth, err = j.alpha(compression, quality); err != nil {
			return fmt.Errorf("the alpha channel: %w", err)
		}
	}
	interlace := byte(0)
	if j.o.Interlace != raster.InterlaceUnknown && j.o.Interlace != raster.InterlaceNone {
		interlace = 8
	}
	// The two numbers 8 are the depth and the compression of the colors.
	j.chunk("JHDR", put32(uint32(m.Width()), uint32(m.Height())), []byte{colorType, 8, 8, interlace, byte(depth), compression, 0, 0})
	j.metadata(colorType, transparent)
	switch {
	case !transparent:
	case compression == alphaPNG:
		for part := range slices.Chunk(alpha, partSize) {
			j.chunk("IDAT", part)
		}
	default:
		j.chunk("JDAA", alpha)
	}
	if j.err != nil {
		return j.err
	}
	options := *j.o
	options.Quality = quality % 1000
	colors, err := encodeJPEG(m, &options)
	if err != nil {
		return fmt.Errorf("the colors: %w", err)
	}
	j.chunk("JDAT", colors)
	j.chunk("IEND")
	return j.err
}

// alpha returns the data of the alpha channel and its depth.
//
// Parameters:
//   - compression: the method.
//   - quality: the quality for the file.
func (j *jngWriter) alpha(compression byte, quality int) (data []byte, depth int, err error) {
	gray, err := alphaImage(j.m)
	if err != nil {
		return nil, 0, err
	}
	if quality >= 1000 {
		quality /= 1000
	}
	if compression == alphaJPEG {
		defines := j.o.Defines.Clone()
		defines.Set("type", raster.Grayscale.String())
		data, err = encodeJPEG(gray, &format.EncodeOptions{Compression: raster.CompressionJPEG, Quality: quality, Defines: defines})
		return data, 8, err
	}
	s := parseSettings(gray, &format.EncodeOptions{Name: "PNG", Quality: j.o.Quality, Defines: j.o.Defines})
	s.colorType, s.depth, s.variant, s.indexed = typeNotDefined, 0, false, false // Only a gray image is possible.
	p, readers, err := planImages([]*raster.Image{gray}, &s)
	if err != nil {
		return nil, 0, err
	}
	var b bytes.Buffer
	err = p.rows(readers[0], &s).compress(&b)
	return b.Bytes(), p.depth, err
}

// alphaImage returns the alpha channel as a gray image with the same metadata. If there is none, the result is white.
func alphaImage(m *raster.Image) (*raster.Image, error) {
	gray, err := raster.New(m.Width(), m.Height(), raster.GRAY)
	if err != nil {
		return nil, err
	}
	gray.Depth, gray.Type, gray.Metadata = m.Depth, raster.Grayscale, m.Metadata.Clone()
	if offset := m.Offset(raster.Alpha); offset >= 0 {
		copySamples(gray, m, offset)
		return gray, nil
	}
	for i := range gray.Pix {
		gray.Pix[i] = raster.Max
	}
	return gray, nil
}

// encodeJPEG returns an image as a JPEG file.
func encodeJPEG(m *raster.Image, o *format.EncodeOptions) ([]byte, error) {
	var b bytes.Buffer
	err := format.Encode(&b, []*raster.Image{m}, "JPEG", o)
	return b.Bytes(), err
}

// metadata writes the chunks before the pixels.
//
// Parameters:
//   - colorType: the type in the header.
//   - transparent: the file has an alpha channel.
func (j *jngWriter) metadata(colorType byte, transparent bool) {
	m := j.m
	if transparent {
		b := &m.Background
		color := []byte{0, raster.To8(b.Red), 0, raster.To8(b.Green), 0, raster.To8(b.Blue)}
		if colorType&^jngAlpha == jngGray {
			color = color[:2]
		}
		j.chunk("bKGD", color)
	}
	if m.Space == raster.SRGB || m.Intent != raster.IntentUnknown {
		j.chunk("sRGB", []byte{byte(max(0, slices.Index(intents[:], m.Intent)))})
	} else {
		if m.Gamma != 0 {
			j.chunk("gAMA", put32(fixed(m.Gamma)))
		}
		if p := chromaticities(m); p != nil && !j.sameColors {
			j.chunk("cHRM", pointsData(p))
		}
	}
	if m.Resolution.X != 0 && m.Resolution.Y != 0 && !j.sameResolution {
		j.chunk("pHYs", resolutionData(&m.Resolution))
	}
	if p := m.Page; !j.inside && (p.X != 0 || p.Y != 0) {
		j.chunk("oFFs", put32(uint32(int32(p.X)), uint32(int32(p.Y))), []byte{0})
	}
}
