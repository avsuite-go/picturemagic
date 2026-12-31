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

// Changed: ported to Go from coders/lottie.c in ImageMagick 7.1.2-39.

package lottie

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	maxDepth = 256     // The largest number of objects and lists in each other.
	maxText  = 1 << 28 // The largest number of bytes of an animation with its pictures.
)

// archive is a file with one or more animations, pictures and fonts.
type archive struct {
	*zip.Reader
	limits format.Limits
}

// manifest is the list of the animations in an archive.
type manifest struct {
	Initial    struct{ Animation string }
	Animations []struct{ ID string }
}

// entry reads a file of the archive. The result is nil if the file is not there.
//
// Parameters:
//   - name: the name of the file.
func (a *archive) entry(name string) []byte {
	for _, f := range a.File {
		if f.Name != name || f.UncompressedSize64 > maxText {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil
		}
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, maxText))
		if err != nil {
			return nil
		}
		return data
	}
	return nil
}

// first reads the first file that is in the archive.
//
// Parameters:
//   - names: the possible names.
func (a *archive) first(names ...string) []byte {
	for _, name := range names {
		if data := a.entry(name); data != nil {
			return data
		}
	}
	return nil
}

// animation returns the text of an animation. It contains its pictures and fonts, and no addresses of other files.
//
// Parameters:
//   - id: the name of the animation. An empty text selects the first one.
//   - scripts: keeps the scripts.
func (a *archive) animation(id string, scripts bool) ([]byte, error) {
	if id == "" {
		var list manifest
		if err := json.Unmarshal(a.entry("manifest.json"), &list); err != nil {
			return nil, fmt.Errorf("%w: the list of the animations: %w", format.ErrCorrupt, err)
		}
		if id = list.Initial.Animation; id == "" && len(list.Animations) > 0 {
			id = list.Animations[0].ID
		}
	}
	text := a.first("a/"+id+".json", "animations/"+id+".json")
	if text == nil {
		return nil, fmt.Errorf("%w: there is no animation %q", format.ErrCorrupt, id)
	}
	c := cleaner{archive: a, Decoder: json.NewDecoder(bytes.NewReader(text)), scripts: scripts}
	c.UseNumber()
	err := c.value(0)
	if err == nil && c.result.Bytes()[0] != '{' {
		err = fmt.Errorf("the text is not an object")
	}
	if err == nil {
		if _, more := c.Token(); more != io.EOF {
			err = fmt.Errorf("there is a text after the end")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: the animation %q: %w", format.ErrCorrupt, id, err)
	}
	return c.result.Bytes(), nil
}

// asset returns the contents of a picture or of a font.
//
// Parameters:
//   - address: the name of a file, or the contents as a text that starts with "data:".
//   - kind: the first part of the type, such as "image/".
//   - directories: the directories of the archive that can have the file.
func (a *archive) asset(address, kind string, directories ...string) []byte {
	if inside, found := strings.CutPrefix(address, "data:"); found {
		start, data, found := strings.Cut(inside, ";base64,")
		if !found || !strings.HasPrefix(start, kind) {
			return nil
		}
		contents, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
		return contents
	}
	var names []string
	for _, d := range directories {
		names = append(names, d+path.Base(address))
	}
	return a.first(names...)
}

// picture changes a picture to a PNG file, because the readers of PictureMagic have limits for damaged files. The result is nil if this is
// not possible.
//
// Parameters:
//   - data: a PNG, JPEG, WEBP or GIF file.
func (a *archive) picture(data []byte) []byte {
	name := ""
	for _, kind := range []struct {
		name, start string
		at          int
	}{{"PNG", "\x89PNG\r\n\x1a\n", 0}, {"JPEG", "\xff\xd8\xff", 0}, {"WEBP", "WEBP", 8}, {"GIF", "GIF8", 0}} {
		if len(data) > kind.at && bytes.HasPrefix(data[kind.at:], []byte(kind.start)) {
			name = kind.name
		}
	}
	if name == "" {
		return nil
	}
	images, err := format.Decode(data, name, &format.DecodeOptions{Limits: &a.limits})
	if err != nil {
		return nil
	}
	m, err := colors.Convert(images[0], raster.SRGB, colors.Options{})
	if err != nil {
		return nil
	}
	m.Depth, m.Metadata = 8, raster.Metadata{}
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{m}, "PNG32", nil); err != nil {
		return nil
	}
	return file.Bytes()
}

// cleaner copies the text of an animation, but without all addresses of other files.
type cleaner struct {
	*archive
	*json.Decoder
	result  bytes.Buffer
	scripts bool
}

// value copies a value.
//
// Parameters:
//   - depth: the number of objects and lists around the value.
func (c *cleaner) value(depth int) error {
	token, err := c.Token()
	if err != nil {
		return err
	}
	return c.copy(token, depth)
}

// copy copies a value whose first token is known.
//
// Parameters:
//   - token: the first token.
//   - depth: the number of objects and lists around the value.
func (c *cleaner) copy(token json.Token, depth int) error {
	if depth > maxDepth || c.result.Len() > maxText {
		return format.ErrLimit
	}
	delimiter, isPart := token.(json.Delim)
	if !isPart {
		return c.write(token)
	}
	c.result.WriteByte(byte(delimiter))
	count := 0
	comma := func() {
		if count++; count > 1 {
			c.result.WriteByte(',')
		}
	}
	embedded := false
	for c.More() {
		if delimiter == '[' {
			comma()
			if err := c.value(depth + 1); err != nil {
				return err
			}
			continue
		}
		name, err := c.Token()
		if err != nil {
			return err
		}
		content, err := c.Token()
		if err != nil {
			return err
		}
		if text, isText := content.(string); isText {
			// A text with one of these names is always the address of a file or a script.
			switch name {
			case "p", "fPath":
				if content = c.embed(name.(string), text); content == nil {
					continue
				}
				embedded = embedded || name == "p"
			case "u":
				continue
			case "x":
				if !c.scripts {
					continue
				}
			}
		}
		comma()
		if err := c.write(name); err != nil {
			return err
		}
		c.result.WriteByte(':')
		if err := c.copy(content, depth+1); err != nil {
			return err
		}
	}
	if embedded { // The picture is a part of the text.
		comma()
		c.result.WriteString(`"e":1`)
	}
	end, err := c.Token()
	if err != nil {
		return err
	}
	c.result.WriteByte(byte(end.(json.Delim)))
	return nil
}

// write writes a number, a text or another simple value.
func (c *cleaner) write(value any) error {
	text, err := json.Marshal(value)
	c.result.Write(text)
	return err
}

// embed returns a picture or a font as a text that starts with "data:", or nil.
//
// Parameters:
//   - name: the name of the value. It is "p" for a picture.
//   - address: the address of the file.
func (c *cleaner) embed(name, address string) any {
	var data []byte
	kind := "image/png"
	if name == "p" {
		data = c.picture(c.asset(address, "image/", "i/", "images/"))
	} else {
		data = c.asset(address, "font/", "f/", "fonts/")
		switch {
		case bytes.HasPrefix(data, []byte("\x00\x01\x00\x00")):
			kind = "font/ttf"
		case bytes.HasPrefix(data, []byte("OTTO")):
			kind = "font/otf"
		default:
			data = nil
		}
	}
	if data == nil {
		return nil
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
}
