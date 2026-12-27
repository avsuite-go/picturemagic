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

// Changed: ported to Go from coders/svg.c in ImageMagick 7.1.2-39.

// Package svg reads and writes the vector format SVG. The names are SVG, SVGZ, MSVG and RSVG.
//
// The reader is a port of the internal renderer of ImageMagick, for all names. It changes the file to a drawing in the language MVG, and
// the package mvg makes the image. Thus the settings of that package also have an effect. The setting "svg:max-text-glyphs" gives the
// largest number of characters in the texts.
package svg

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/mvg"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the errors of the formats.
var (
	ErrXML     = errors.New("the XML text is not correct")
	ErrNested  = errors.New("the elements have too many levels")
	ErrLimit   = errors.New("the texts have too many characters")
	ErrCommand = errors.New("the format SVG cannot have this drawing command")
)

// maxFile is the largest size of a file after decompression.
const maxFile = 1 << 28

// init registers the names.
func init() {
	const mime = "image/svg+xml"
	for _, f := range []format.Format{
		{Name: "SVG", Description: "Scalable Vector Graphics", MIME: mime, Detect: detect},
		{Name: "SVGZ", Description: "Compressed Scalable Vector Graphics", MIME: mime},
		{Name: "MSVG", Description: "ImageMagick's own SVG internal renderer"},
		{Name: "RSVG", Description: "Librsvg SVG renderer", MIME: mime},
	} {
		f.Module, f.Single, f.Decode, f.Encode = "SVG", true, decode, encode
		format.Register(&f)
	}
}

// detect tells if a file starts with an element "svg" or with an XML declaration.
func detect(start []byte) bool {
	is := func(name string) bool {
		return len(start) > len(name) && strings.EqualFold(string(start[1:len(name)+1]), name)
	}
	return is("svg") || is("?xml")
}

// decode reads a file.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data, err := expand(s.Next(s.Left()))
	if err != nil {
		return nil, err
	}
	read := remember(mvg.Reader(o))
	c := newConverter(o, read)
	if err := parse(data, c); err != nil {
		return nil, err
	}
	m, err := mvg.Render(c.String(), o, read)
	if err != nil {
		return nil, err
	}
	if c.title != "" {
		m.Properties.Set("svg:title", c.title)
	}
	if c.comment != "" {
		m.Properties.Set("svg:comment", c.comment)
	}
	return []*raster.Image{m}, nil
}

// expand decompresses a file with the format GZIP. It does not change other files.
func expand(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		return data, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	data, err = io.ReadAll(io.LimitReader(r, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = format.ErrLimit
	}
	return data, err
}

// remember returns a function that reads each image only one time. The converter examines an image before the drawing uses it.
//
// Parameters:
//   - read: returns the image with a name.
func remember(read func(string) (*raster.Image, error)) func(string) (*raster.Image, error) {
	known := map[string]*raster.Image{}
	return func(name string) (*raster.Image, error) {
		if m := known[name]; m != nil {
			return m, nil
		}
		m, err := read(name)
		if err == nil {
			known[name] = m
		}
		return m, err
	}
}

// encode writes the drawing of an image. For an image without a drawing, the file contains the pixels as an image in the format PNG.
//
// Parameters:
//   - w: the destination.
//   - images: one image.
//   - o: the options.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	b := &bytes.Buffer{}
	if text, found := o.Defines.Get("SVG"); found {
		b.WriteString(text)
	} else if text := mvg.Drawing(m, o); text != "" {
		if err := writeDrawing(b, text, m.Width(), m.Height()); err != nil {
			return err
		}
	} else if err := writePixels(b, m, o); err != nil {
		return err
	}
	if o.Name != "SVGZ" {
		_, err := b.WriteTo(w)
		return err
	}
	z := gzip.NewWriter(w)
	_, err := b.WriteTo(z)
	return errors.Join(err, z.Close())
}

// writePixels writes a file that contains the pixels of an image.
//
// Parameters:
//   - b: the destination.
//   - m: the image.
//   - o: the options.
func writePixels(b *bytes.Buffer, m *raster.Image, o *format.EncodeOptions) error {
	w, h := m.Width(), m.Height()
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"no\"?>\n<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.1//EN\"" +
		" \"http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd\">\n<svg version=\"1.1\" id=\"Layer_1\" xmlns=\"http://www.w3.org/2000/svg\" " +
		"xmlns:xlink=\"http://www.w3.org/1999/xlink\" x=\"0px\" y=\"0px\" ")
	fmt.Fprintf(b, "width=\"%dpx\" height=\"%dpx\" viewBox=\"0 0 %[1]d %[2]d\" enable-background=\"new 0 0 %[1]d %[2]d\"", w, h)
	b.WriteString(" xml:space=\"preserve\">")
	fmt.Fprintf(b, "  <image id=\"image0\" width=\"%d\" height=\"%d\" x=\"%d\" y=\"%d\"\n    xlink:href=\"", w, h, m.Page.X, m.Page.Y)
	options := &format.EncodeOptions{Defines: o.Defines.Clone()}
	options.Defines.Set("inline:format", "PNG")
	address := &bytes.Buffer{}
	if err := format.Encode(address, []*raster.Image{m}, "INLINE", options); err != nil {
		return err
	}
	head, data, _ := strings.Cut(address.String(), ",")
	b.WriteString(head + ",")
	const line = 76
	for ; len(data) > line; data = data[line:] {
		b.WriteString(data[:line] + "\n")
	}
	b.WriteString(data + "\" />\n</svg>\n")
	return nil
}
