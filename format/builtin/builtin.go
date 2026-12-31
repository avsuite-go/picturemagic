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

// Changed: ported to Go from coders/magick.c in ImageMagick 7.1.2-39.

// Package builtin has the pictures that are a part of ImageMagick: "logo:", "rose:", "wizard:", "granite:" and "netscape:". Examples and
// tests use them.
//
// It also writes a picture as C source code, with the formats H and MAGICK.
package builtin

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/gif" // The type of four pictures.
	_ "github.com/avsuite-go/picturemagic/format/pnm" // The type of the rose.
	"github.com/avsuite-go/picturemagic/raster"
)

// group is the name of the group of the formats, and of the format that has the name of the picture after the colon.
const group = "MAGICK"

// errName tells that there is no picture with a name.
var errName = errors.New("there is no picture with this name")

// files has the pictures. The name of each file is the name of the picture and its format.
//
//go:embed images
var files embed.FS

// picture is a file in the directory images.
type picture struct{ name, format, description string }

// pictures are all pictures.
var pictures = []picture{
	{"GRANITE", "GIF", "Granite texture"},
	{"LOGO", "GIF", "ImageMagick Logo"},
	{"NETSCAPE", "GIF", "Netscape 216 color cube"},
	{"ROSE", "PNM", "70x46 Truecolor rose"},
	{"WIZARD", "GIF", "ImageMagick Wizard"},
}

func init() {
	for _, p := range pictures {
		f := &format.Format{Name: p.name, Description: p.description, Module: group, Single: true, Hidden: true,
			Generate: func(_ string, o *format.DecodeOptions) ([]*raster.Image, error) { return p.read(o) }}
		if p.name == "LOGO" {
			f.Encode = encode
		}
		format.Register(f)
	}
	format.Register(
		&format.Format{Name: "H", Description: "Image expressed as a 'C/C++' char array", Module: group, Single: true, Hidden: true, Encode: encode},
		&format.Format{Name: group, Description: "Predefined Magick Image (LOGO, ROSE, etc.); output same as 'H'", Single: true, Hidden: true,
			Generate: byName, Encode: encode},
	)
}

// read decodes the picture.
func (p picture) read(o *format.DecodeOptions) ([]*raster.Image, error) {
	data, err := files.ReadFile("images/" + strings.ToLower(p.name+"."+p.format))
	if err != nil {
		return nil, err
	}
	return format.Find(p.format).Read(data, o)
}

// byName returns a picture for the format MAGICK, such as "magick:rose".
//
// Parameters:
//   - name: the name of the picture. The function ignores the case of the letters.
//   - o: the options.
func byName(name string, o *format.DecodeOptions) ([]*raster.Image, error) {
	for _, p := range pictures {
		if strings.EqualFold(p.name, name) {
			return p.read(o)
		}
	}
	return nil, fmt.Errorf("%w: %q", errName, name)
}

// comment returns the name of a file for a comment. It must not start or end a comment, and it has only ASCII characters.
//
// Parameters:
//   - path: the name.
func comment(path string) string {
	text := []byte(path)
	for i, c := range text {
		pair := i > 0 && (c == '/' && text[i-1] == '*' || c == '*' && text[i-1] == '/')
		if c < ' ' || c > '~' || pair {
			text[i] = '_'
		}
	}
	return string(text)
}

// encode writes C source code with the bytes of a file. The setting "h:format" or "magick:format" selects the format of this file.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	name, found := o.Defines.Get("h:format")
	if !found {
		name, _ = o.Defines.Get("magick:format")
	}
	if inner := format.Find(name); name == "" || inner != nil && inner.Group() == group {
		name = "PNM"
		if len(images[0].Palette) > 0 {
			name = "GIF"
		}
	}
	var file bytes.Buffer
	options := *o
	if err := format.Encode(&file, images, name, &options); err != nil {
		return err
	}
	const perLine = 12
	var b bytes.Buffer
	fmt.Fprintf(&b, "/*\n  %s (%s).\n*/\nstatic const unsigned char\n  MagickImage[] =\n  {\n", comment(o.Path), name)
	for data := file.Bytes(); len(data) > 0; {
		n := min(perLine, len(data))
		line := strings.ReplaceAll(fmt.Sprintf("% #X", data[:n]), "X", "x")
		b.WriteString("    " + strings.ReplaceAll(line, " ", ", "))
		if data = data[n:]; len(data) > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("  };\n")
	_, err := w.Write(b.Bytes())
	return err
}
