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

// Changed: ported to Go from MagickCore/constitute.c, MagickCore/identify.c and coders/info.c in ImageMagick 7.1.2-39.

package command

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/histogram"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/policy"
	"github.com/avsuite-go/picturemagic/raster"
)

// infoName is the format that writes the information of the images as text.
const infoName = "INFO"

// init registers the option -write and the format INFO.
func init() {
	Register("write", Handler{Run: func(c *Call) error {
		if len(c.Images) == 0 {
			if strings.EqualFold(c.Arg(), "null:") {
				return nil
			}
			return fmt.Errorf("no images for write '%s' '%s'", c.Option.Name, c.Arg())
		}
		return c.Write(c.Images, c.Arg())
	}})
	// The session writes this format itself, because it needs the settings. This function is for other programs.
	format.Register(&format.Format{Name: infoName, Description: "The image format and characteristics",
		Encode: func(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
			s := &Session{start: time.Now()}
			for i, m := range images {
				p := &Picture{Image: m, Scene: i}
				if _, err := fmt.Fprintln(w, s.describe(p, i, len(images))); err != nil {
					return err
				}
			}
			return nil
		}})
}

// Write writes images to a file. The images do not change.
//
// If the format can have only one image, each image gets its own file. The part "%d" in the name is the place for the number of the
// image. Without this part, the number is before the extension.
//
// Parameters:
//   - images: the images. There must be one or more.
//   - name: the file argument, such as "a.png" or "png:-".
func (s *Session) Write(images []*Picture, name string) error {
	f, path, _ := splitWritten(name).find(name)
	if f == nil {
		// A different extension does not change the format.
		if f = format.Find(images[0].Format); f == nil {
			return fmt.Errorf("no encode delegate for this image format '%s'", images[0].Format)
		}
	}
	images = numbered(images)
	for _, p := range images {
		p.File = path
	}
	if f.Name == histogram.Name {
		// As in ImageMagick, all pictures get the same name, and the last one stays.
		for _, p := range images {
			if err := s.writeHistogram(p, s.fillName(p, path, p.Scene)); err != nil {
				return err
			}
		}
		return nil
	}
	separate := f.Single || s.Settings.Text("adjoin") == "false" || s.fillName(images[0], path, images[0].Scene) != path
	if f.Name == "NULL" || len(images) == 1 || !separate {
		return s.writeFile(images, f, s.fillName(images[0], path, images[0].Scene), len(images), len(images) == 1)
	}
	for i, p := range images {
		file := s.fillName(p, path, p.Scene)
		if file == path && path != "-" && path != "" {
			root, end := path, extension(path)
			if end != "" {
				end = "." + end
				root = strings.TrimSuffix(path, end)
			}
			file = fmt.Sprintf("%s-%d%s", root, p.Scene, end)
		}
		if err := s.writeFile(images[i:i+1], f, file, len(images), i == len(images)-1); err != nil {
			return err
		}
	}
	return nil
}

// splitWritten separates the format from the name of a file to write. Brackets are a part of the name of the file, unless the name
// has a format.
//
// Parameters:
//   - text: the argument.
func splitWritten(text string) fileName {
	n := splitName(text)
	if n.prefix == "" {
		n.path = text
	}
	return n
}

// numbered returns copies of the images. The copies get new numbers if the numbers do not increase from image to image.
func numbered(images []*Picture) []*Picture {
	result := make([]*Picture, len(images))
	increase := true
	for i, p := range images {
		result[i] = p.Clone()
		result[i].Image = metadata.Store(p.Image) // Then the escapes also have the correct values.
		increase = increase && (i == 0 || p.Scene > images[i-1].Scene)
	}
	if !increase {
		for i, p := range result {
			p.Scene = images[0].Scene + i
		}
	}
	return result
}

// counter is a destination that counts the bytes.
type counter struct {
	io.Writer
	size int64
}

// Write writes some bytes.
func (c *counter) Write(p []byte) (int, error) {
	n, err := c.Writer.Write(p)
	c.size += int64(n)
	return n, err
}

// writeFile writes images to one file, or to the standard output if the name is "-".
//
// Parameters:
//   - images: the images.
//   - f: the format.
//   - path: the name of the file.
//   - scenes: the number of images in the list. It can be more than in this file.
//   - last: tells that the first image is the last one of the list. As in ImageMagick, only the information line of this image has the
//     size of the new file. The other lines have the size of the file that the program read.
func (s *Session) writeFile(images []*Picture, f *format.Format, path string, scenes int, last bool) (err error) {
	if err := s.checkWrite(f, path); err != nil {
		return err
	}
	for _, p := range images {
		p.File = path
	}
	counter := &counter{}
	encode := func(w io.Writer) error {
		counter.Writer = w
		return s.encode(counter, images, scenes, f)
	}
	switch {
	case f.Name == "NULL":
		err = encode(io.Discard)
	case path == "-" || path == "":
		w := bufio.NewWriter(s.Stdout)
		err = errors.Join(encode(w), w.Flush())
	default:
		if err = createFile(path, encode); err != nil {
			err = fmt.Errorf("'%s': %w", path, err)
		}
	}
	if err != nil {
		return err
	}
	if s.Verbose() && f.Name != infoName {
		length := max(len(images), 2)
		if last {
			length = 1
			images[0].Bytes = cmp.Or(counter.size, images[0].Bytes)
		}
		fmt.Fprintln(s.Stdout, s.describe(images[0], 0, length))
	}
	return nil
}

// writeHistogram writes a picture with the number of the samples for each intensity. The name of the file selects its format.
//
// Parameters:
//   - p: the image.
//   - path: the name of the file. If it has no format, the file is a MIFF file.
func (s *Session) writeHistogram(p *Picture, path string) error {
	size := geometry.Rect{Width: histogram.Width, Height: histogram.Height}
	if text := s.Settings.Text("density"); text != "" {
		size = geometry.Rect{Width: p.Width(), Height: p.Height()} // A number that is missing comes from the image.
		geometry.Absolute(text, &size)
	}
	m, err := histogram.New(p.Image, size.Width, size.Height, p.Selection)
	if err != nil {
		return err
	}
	unique, _ := s.Setting(p, "histogram:unique-colors")
	_, text := s.Settings.Get("format")
	if text || isTrue(unique) || histogram.Few(p.Image) {
		m.Properties.Set("comment", histogram.Comment(p.Image, s.Precision()))
	}
	p.File = path
	result := p.Clone()
	result.Image = m
	if f, _, _ := splitWritten(path).find(path); f == nil || f.Name == histogram.Name {
		path = "miff:" + path
	}
	if err := s.Write([]*Picture{result}, path); err != nil {
		return err
	}
	if s.Verbose() {
		fmt.Fprintln(s.Stdout, s.describe(p, 0, 1))
	}
	return nil
}

// checkWrite returns an error if the security rules do not permit to write a file.
//
// Parameters:
//   - f: the format.
//   - path: the name of the file.
func (s *Session) checkWrite(f *format.Format, path string) error {
	err := s.Policy.CheckFormat(policy.Write, f.Name, f.Group())
	if err != nil || f.Name == "NULL" {
		return err
	}
	if path == "" {
		path = "-"
	}
	return s.Policy.CheckPath(policy.Write, path)
}

// WriteData writes a file that is not an image. The security rules must permit it.
//
// Parameters:
//   - path: the name of the file, or "-" for stdout.
//   - data: the contents.
func (s *Session) WriteData(path string, data []byte) error {
	if err := s.Policy.CheckPath(policy.Write, path); err != nil {
		return err
	}
	write := func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}
	if path == "-" {
		return write(s.Stdout)
	}
	return createFile(path, write)
}

// createFile writes a file. It removes the file if there is an error.
//
// Parameters:
//   - path: the name of the file.
//   - write: writes the contents.
func createFile(path string, write func(io.Writer) error) (err error) {
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("unable to open image '%s': %w", path, reason(err))
	}
	w := bufio.NewWriterSize(file, 1<<16)
	err = errors.Join(write(w), w.Flush(), file.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}

// encode writes images in a format.
//
// Parameters:
//   - w: the destination.
//   - images: the images.
//   - scenes: the number of images in the list. It can be more than in this file.
//   - f: the format.
func (s *Session) encode(w io.Writer, images []*Picture, scenes int, f *format.Format) error {
	if f.Name == infoName {
		return s.writeInfo(w, images, scenes)
	}
	if d := dialects[f.Name]; d != nil {
		return s.writeDocument(w, images, scenes, d)
	}
	first := images[0]
	options := &format.EncodeOptions{
		Defines: s.Settings.Properties.Clone(), Path: first.File, BaseWidth: first.BaseWidth, BaseHeight: first.BaseHeight,
	}
	if s.Settings.newPage != "" { // The size of the paper for a document.
		options.Defines.Set("page", s.Settings.newPage)
	}
	setName(&options.Compression, "compress", s.Settings.Text("compress"))
	setName(&options.Interlace, "interlace", s.Settings.Text("interlace"))
	options.Defines.Set("precision", strconv.Itoa(s.Precision()))
	options.Selection = images[0].Selection
	options.Quality = max(int(s.Settings.Number("quality", 0)), 0)
	if source := format.Find(images[0].Format); source != nil && source.MIME != "" {
		options.Defines.Set("inline:format", source.Name)
	}
	list := make([]*raster.Image, len(images))
	for i, p := range images {
		list[i] = p.withLayer(&s.Settings.Properties)
		for name, value := range p.Artifacts.All {
			options.Defines.Set(name, value)
		}
	}
	return format.Encode(w, list, f.Name, options)
}

// writeInfo writes a line of information for each image, or the text of the option -format.
//
// Parameters:
//   - w: the destination.
//   - images: the images.
//   - scenes: the number of images in the list. It can be more than in this file.
func (s *Session) writeInfo(w io.Writer, images []*Picture, scenes int) error {
	// The escapes such as "%n" are about the images in this file. The file is new, and thus it has no permissions.
	all := s.Images
	s.Images = make([]*Picture, len(images))
	defer func() { s.Images = all }()
	_, found := s.Settings.Get("format")
	for i, p := range images {
		c := p.Clone()
		c.Mode, c.LittleEndian = 0, false
		if !found {
			c.File, c.BaseWidth, c.BaseHeight = c.Source, c.Width(), c.Height()
		}
		s.Images[i] = c
	}
	for i, p := range s.Images {
		if err := s.identify(w, p, i, scenes); err != nil {
			return err
		}
	}
	return nil
}

// describe returns the line with the most important information about an image, without a line end.
//
// Parameters:
//   - p: the image.
//   - index, length: the position in the list, and the length of the list.
func (s *Session) describe(p *Picture, index, length int) string {
	var b strings.Builder
	if p.Source != "" && p.Source != p.File {
		b.WriteString(p.Source + "=>")
	}
	b.WriteString(p.File)
	if length > 1 || p.Scene != 0 {
		fmt.Fprintf(&b, "[%d]", p.Scene)
	}
	fmt.Fprintf(&b, " %s ", p.Format)
	if p.BaseWidth != 0 && (p.BaseWidth != p.Width() || p.BaseHeight != p.Height()) {
		fmt.Fprintf(&b, "%dx%d=>", p.BaseWidth, p.BaseHeight)
	}
	fmt.Fprintf(&b, "%dx%d ", p.Width(), p.Height())
	if p.Page != (raster.Page{}) {
		b.WriteString(pageText(p) + " ")
	}
	fmt.Fprintf(&b, "%d-bit ", p.Depth)
	if p.Type != raster.TypeUnknown {
		fmt.Fprintf(&b, "%v ", p.Type)
	}
	fmt.Fprintf(&b, "%v ", p.Space)
	if len(p.Palette) > 0 {
		fmt.Fprintf(&b, "%dc ", len(p.Palette))
	}
	if p.Bytes != 0 {
		b.WriteString(formatSize(p.Bytes, true, "B", 6) + " ")
	}
	// The program does not measure the time of the processor. The two numbers are the time since the start.
	d := time.Since(s.start)
	fmt.Fprintf(&b, "%.3fu %s", d.Seconds(), clock(d))
	return b.String()
}
