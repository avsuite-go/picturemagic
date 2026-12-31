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

// Package format has the list of the file formats, and the functions that read and write images.
//
// A package for a format registers it in its init function. Thus a program has only the formats whose packages it imports. The
// package format/all imports all of them.
package format

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
)

// These errors tell why a function cannot read or write an image. The functions add details to them.
var (
	ErrCorrupt     = errors.New("the file is damaged")
	ErrUnknown     = errors.New("the format is not known")
	ErrUnsupported = errors.New("the port does not support this yet")
	ErrLimit       = errors.New("the image is larger than the limit")
)

// Format describes one format name. Several names can have the same functions.
type Format struct {
	Name        string // The name in capital letters, which is also the usual extension of the files.
	Description string
	MIME        string
	// Module is the name of the group of the format, such as PNM for PPM. A security policy can use it. It is empty if the group has
	// the name of the format.
	Module string

	// Detect tells if a file has this format. The parameter is the start of the file. It is nil if only the name of the file
	// can tell this.
	Detect func(start []byte) bool
	// ByName tells that a file with this format can have the same start as a file with the format whose name is [Format.Module]. If
	// the caller gives the name of this format, it then has priority.
	ByName bool
	// Explicit tells that the extension of a file selects the format, whatever the start of the file is. It is for formats whose files
	// have the start of a different format, such as the raw files of cameras, which are usually TIFF files.
	Explicit bool
	// Locate returns the file for a name that is not a file, such as the name of a font. The result is empty if there is none. The value
	// nil tells that the format has no such names.
	Locate func(name string) string
	// PrefixOnly tells that the extension of a file does not select the format. Only the text before a colon does this, as in "xc:red".
	PrefixOnly bool
	// Single tells that a file can have only one image. The command line then writes each image to its own file.
	Single bool
	// SizeInFirst tells that the first image of a file knows the size of the file. In the other formats, it is the last image.
	SizeInFirst bool
	// HostOrder tells that the images have the byte order of the processor, because the format does not select one. The port always
	// uses little endian, and then the results do not depend on the computer.
	HostOrder bool
	// Hidden tells that the list of the formats does not show the format, because it has no pixels.
	Hidden bool
	// Outside has the letter "r" or "w", or the two, if the command line reads or writes the format, because the work needs other images or
	// settings. The functions below are then nil.
	Outside string
	// Generate makes images from the text after the name, such as "red" for "xc:red". It is nil if the format has files.
	Generate func(text string, o *DecodeOptions) ([]*raster.Image, error)
	// Decode reads all images of a file. It is nil if the port cannot read the format.
	Decode func(s *Source, o *DecodeOptions) ([]*raster.Image, error)
	// Encode writes images. It is nil if the port cannot write the format. It does not change the images.
	Encode func(w io.Writer, images []*raster.Image, o *EncodeOptions) error
}

// Group returns the name of the group of the format.
func (f *Format) Group() string {
	if f.Module == "" {
		return f.Name
	}
	return f.Module
}

// CanRead tells if the port can get images from the format.
func (f *Format) CanRead() bool {
	return f.Decode != nil || f.Generate != nil || strings.Contains(f.Outside, "r")
}

// CanWrite tells if the port can write images in the format.
func (f *Format) CanWrite() bool { return f.Encode != nil || strings.Contains(f.Outside, "w") }

// DecodeOptions has the options for all readers. The value nil is not permitted for a [Format], but [Decode] accepts it.
type DecodeOptions struct {
	// Limits stops files that need too much memory. The value nil selects [DefaultLimits].
	Limits *Limits
	// Defines has the special settings of the formats, such as "png:swap-bytes". The names are the same as in ImageMagick.
	Defines raster.Properties
	// Open reads the images of a different file, for formats such as "tile:a.png". Its parameter is a file argument. The value nil tells
	// that the caller does not permit this.
	Open func(name string) ([]*raster.Image, error)
	// Scenes is the list of images that the user selected, such as "0,2-4", or an empty text. The caller selects the images, thus only
	// formats that have the same image in several sizes use it.
	Scenes string
	// Beside reads a file that has the name of the image file, but a different extension such as ".pal", or no extension. It is for
	// formats whose palette is in its own file. The result is nil if there is no such file. The value nil tells that the caller does
	// not permit this.
	Beside func(extension string) ([]byte, error)
	// Typesetter draws the texts for formats such as LABEL. The value nil tells that texts are not possible.
	Typesetter draw.Typesetter
	// Expand replaces the percent escapes in the text of a format such as LABEL. The value nil keeps the text.
	Expand func(text string) (string, error)
	// IPTC is the IPTC profile that the format APP1JPEG puts in the file.
	IPTC []byte

	used int64 // The number of bytes that the images of the file use.
}

// EncodeOptions has the options for all writers. The value nil is not permitted for a [Format], but [Encode] accepts it.
type EncodeOptions struct {
	// Name is the name of the format. [Encode] sets it, because the names of a family select different variants.
	Name string
	// Compression selects the method for the file. The value zero selects the usual method of the format. In formats with a text
	// variant, [raster.CompressionNone] selects this variant.
	Compression raster.Compression
	// Quality is from 1 to 100. The value zero selects the quality of the image, or the usual quality of the format.
	Quality int
	// Interlace selects the order of the rows. The value zero selects the usual order of the format, and not that of the image.
	Interlace raster.Interlace
	// Selection has the channels that the user selected. ImageMagick writes all channels in most formats.
	Selection raster.Selection
	// Defines has the special settings of the formats, such as "png:compression-level". The names are the same as in ImageMagick.
	Defines raster.Properties
	// Path is the name of the file, or empty. The formats that are C source code use it for the names of the variables.
	Path string
	// BaseWidth and BaseHeight are the size that the first image had in the file from which it comes, or 0. If the image has a different
	// size now, DPX does not write the position that the image had in a larger image.
	BaseWidth, BaseHeight int
	// Beside writes a second file that has the name of the image file, but a different extension such as ".cache". It is for the formats
	// that need two files. It is nil if there is no file name.
	Beside func(extension string, data []byte) error
}

// Type returns the type of the image that the setting "type" selects, or [raster.TypeUnknown].
func (o *EncodeOptions) Type() raster.Type {
	text, _ := o.Defines.Get("type")
	kind, _ := raster.ParseType(text)
	return kind
}

// formats has the registered formats by name.
var formats = map[string]*Format{}

// Register adds formats. It panics if a name is already there, because this is an error in the program.
func Register(list ...*Format) {
	for _, f := range list {
		if formats[f.Name] != nil {
			panic("format: the name " + f.Name + " is registered two times")
		}
		formats[f.Name] = f
	}
}

// Find returns the format with a name, or nil. The function ignores the case of the letters.
func Find(name string) *Format { return formats[strings.ToUpper(name)] }

// All returns the registered formats in alphabetical order.
func All() []*Format {
	list := make([]*Format, 0, len(formats))
	for _, f := range formats {
		list = append(list, f)
	}
	slices.SortFunc(list, func(a, b *Format) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// Detect returns the format of a file. The start of the file has priority over the name, but not if [Format.Explicit] is true.
//
// Parameters:
//   - data: the file.
//   - name: the name of the format that the caller expects, or an empty string.
func Detect(data []byte, name string) (*Format, error) {
	named := Find(name)
	if named != nil && named.Explicit {
		return named, nil
	}
	for _, f := range All() {
		if f.Detect != nil && f.Detect(data) {
			if named != nil && named.ByName && named.Module == f.Name {
				return named, nil
			}
			return f, nil
		}
	}
	if named != nil {
		return named, nil
	}
	return nil, fmt.Errorf("%q: %w", name, ErrUnknown)
}

// Decode reads all images of a file.
//
// Parameters:
//   - data: the file.
//   - name: the format for files that do not start with a signature, such as the extension of the file. It can be empty.
//   - o: the options, or nil.
func Decode(data []byte, name string, o *DecodeOptions) ([]*raster.Image, error) {
	f, err := Detect(data, name)
	if err != nil {
		return nil, err
	}
	return f.Read(data, o)
}

// prepare returns a copy of the options, with the usual limits if there are none.
func prepare(o *DecodeOptions) *DecodeOptions {
	options := DecodeOptions{}
	if o != nil {
		options = *o
		options.used = 0
	}
	if options.Limits == nil {
		options.Limits = &DefaultLimits
	}
	return &options
}

// Read reads all images of a file with this format. It does not examine the start of the file.
//
// Parameters:
//   - data: the file.
//   - o: the options, or nil.
func (f *Format) Read(data []byte, o *DecodeOptions) ([]*raster.Image, error) {
	if f.Decode == nil {
		return nil, fmt.Errorf("read %s: %w", f.Name, ErrUnsupported)
	}
	images, err := f.Decode(NewSource(data), prepare(o))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Name, err)
	}
	if o == nil {
		o = &DecodeOptions{}
	}
	f.setOrder(images)
	file := &raster.File{Format: f.Name, Size: int64(len(data))}
	for _, m := range images {
		m.File = file
		metadata.Load(m, !Disabled(&o.Defines, "exif:sync-image"), !Disabled(&o.Defines, "tiff:sync-image"))
	}
	return images, nil
}

// setOrder writes the byte order into new images. For the reason, refer to [Format.HostOrder].
func (f *Format) setOrder(images []*raster.Image) {
	for _, m := range images {
		m.LittleEndian = m.LittleEndian || f.HostOrder
	}
}

// Make makes images from a text. Use it if [Format.Generate] is not nil.
//
// Parameters:
//   - text: the text after the name of the format and the colon.
//   - o: the options, or nil.
func (f *Format) Make(text string, o *DecodeOptions) ([]*raster.Image, error) {
	images, err := f.Generate(text, prepare(o))
	if err != nil {
		return nil, fmt.Errorf("make %s: %w", f.Name, err)
	}
	f.setOrder(images)
	return images, nil
}

// Encode writes images to a file.
//
// Parameters:
//   - w: the destination.
//   - images: the images. There must be one or more.
//   - name: the name of the format.
//   - o: the options, or nil.
func Encode(w io.Writer, images []*raster.Image, name string, o *EncodeOptions) error {
	f := Find(name)
	switch {
	case f == nil:
		return fmt.Errorf("%q: %w", name, ErrUnknown)
	case f.Encode == nil:
		return fmt.Errorf("write %s: %w", f.Name, ErrUnsupported)
	case len(images) == 0:
		return fmt.Errorf("write %s: there is no image", f.Name)
	}
	options := EncodeOptions{}
	if o != nil {
		options = *o
	}
	options.Name = f.Name
	stored := make([]*raster.Image, len(images))
	for i, m := range images {
		stored[i] = metadata.Store(m)
	}
	if err := f.Encode(w, stored, &options); err != nil {
		return fmt.Errorf("write %s: %w", f.Name, err)
	}
	return nil
}
