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

// Changed: ported to Go from coders/inline.c in ImageMagick 7.1.2-39.

// Package inline reads and writes images as a data address, such as "data:image/png;base64,iVBORw0…". The names are INLINE and DATA.
//
// The setting "inline:format" in [format.EncodeOptions.Defines] gives the format of the image in the address. The usual format is PNG.
package inline

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrAddress tells that a text is not a correct data address.
var ErrAddress = errors.New("the data address of the image is not correct")

// Prefix is the start of each data address.
const Prefix = "data:"

// init registers the names.
func init() {
	for _, name := range []string{"INLINE", "DATA"} {
		format.Register(&format.Format{
			Name: name, Module: "INLINE", Description: "Base64-encoded inline images", PrefixOnly: true, Single: true,
			Generate: generate, Decode: decode, Encode: encode,
		})
	}
}

// Is tells if a text is a data address.
func Is(text string) bool {
	return len(text) >= len(Prefix) && strings.EqualFold(text[:len(Prefix)], Prefix)
}

// Read returns the images in a data address.
//
// Parameters:
//   - address: the address, such as "data:image/gif;base64,R0lGOD…".
//   - o: the options for the format of the image.
func Read(address string, o *format.DecodeOptions) ([]*raster.Image, error) {
	head, text, found := strings.Cut(address, ",")
	if !found || !Is(head) {
		return nil, ErrAddress
	}
	kind, _, _ := strings.Cut(head[len(Prefix):], ";")
	_, name, _ := strings.Cut(kind, "/")
	name, _, _ = strings.Cut(name, "+") // The name for "image/svg+xml" is SVG.
	name = strings.TrimPrefix(strings.ToLower(name), "x-")
	if f := format.Find(name); f == nil || f.Decode == nil || f.PrefixOnly {
		return nil, fmt.Errorf("%q: %w", kind, format.ErrUnknown)
	}
	data, err := decode64(text)
	if err != nil {
		return nil, err
	}
	f, err := format.Detect(data, name)
	if err != nil {
		return nil, err
	}
	return f.Read(data, o)
}

// decode64 returns the bytes of a text with 64 different characters. The text can have spaces, and it ends at the character "=".
func decode64(text string) ([]byte, error) {
	text, _, _ = strings.Cut(text, "=")
	text = strings.Join(strings.Fields(text), "")
	data, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil || len(data) == 0 {
		return nil, ErrAddress
	}
	return data, nil
}

// generate returns the images in an address on the command line. The address can be without its prefix, as in "data:image/png;base64,…".
//
// Parameters:
//   - text: the address.
//   - o: the options.
func generate(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
	if !Is(text) {
		text = Prefix + text
	}
	return Read(text, o)
}

// decode reads a file that contains an address.
//
// Parameters:
//   - s: the file.
//   - o: the options.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	return Read(strings.TrimLeft(string(s.Next(s.Left())), " \t\r\n"), o)
}

// encode writes the address of an image.
//
// Parameters:
//   - w: the destination.
//   - images: one image.
//   - o: the options.
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	f := format.Find("PNG")
	if name, found := o.Defines.Get("inline:format"); found {
		f = format.Find(name)
	}
	if f == nil || f.Encode == nil || f.MIME == "" {
		return format.ErrUnsupported
	}
	if _, err := fmt.Fprintf(w, "%s%s;base64,", Prefix, f.MIME); err != nil {
		return err
	}
	text := base64.NewEncoder(base64.StdEncoding, w)
	return errors.Join(format.Encode(text, images, f.Name, o), text.Close())
}
