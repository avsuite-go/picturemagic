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

// Changed: ported to Go from coders/clip.c, coders/histogram.c, coders/mask.c and coders/thumbnail.c in ImageMagick 7.1.2-39.

package command

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/histogram"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
)

// These errors tell that an image does not have the picture that the user wants.
var (
	errNoClipMask  = errors.New("the image does not have a clip mask")
	errNoMask      = errors.New("the image does not have a mask channel")
	errNoAlpha     = errors.New("the image does not have an alpha channel")
	errNoThumbnail = errors.New("the image does not have an EXIF thumbnail")
)

// derivation is a format that writes a picture which comes from the image, such as its mask. The remaining part of the file name selects
// the true format of the file, such as PNG in "mask:a.png". Without such a name, the format is MIFF.
type derivation struct {
	*Overview
	all   bool                                                  // Do the work for all images, and not only for the first one.
	write func(s *Session, p *Picture) ([]*raster.Image, error) // Makes the pictures.
	read  func(s *Session, name string) ([]*Picture, error)     // Reads a MIFF file and changes it. It is nil if the format has no reader.
}

// derivations are all such formats, by name.
var derivations = map[string]*derivation{
	histogram.Name: {all: true, write: (*Session).histogram},
}

func init() {
	for _, d := range []struct {
		name, description string
		derivation
	}{
		{"CLIP", "Image Clip Mask", derivation{write: clipPicture, read: readClip}},
		{"MASK", "Image Clip Mask", derivation{write: maskPictures, read: readMask}},
		{"MATTE", "MATTE format", derivation{write: mattePicture}},
		{"THUMBNAIL", "EXIF Profile Thumbnail", derivation{write: thumbnail}},
	} {
		derivations[d.name] = &d.derivation
		// The session does the work, because it has the settings. Thus the formats have no functions.
		modes := "w"
		if d.read != nil {
			modes = "rw"
		}
		format.Register(&format.Format{Name: d.name, Description: d.description, Outside: modes})
	}
}

// Overview is a format that puts many images on one or more pages. The remaining part of the file name selects the true format of the
// file, as for "vid:a.png".
type Overview struct {
	Name, Module, Description string

	Format string                                                  // The format of all files, or an empty text if the user can select it.
	Write  func(s *Session, images []*Picture) ([]*Picture, error) // Makes the pages. The images do not change.
	Read   func(s *Session, files []string) ([]*Picture, error)    // Makes the pages from files. It can be nil.
}

// RegisterOverview adds a format. Call it from an init function.
func RegisterOverview(o *Overview) {
	d := &derivation{Overview: o}
	modes := "w"
	if o.Read != nil {
		modes = "rw"
		d.read = func(s *Session, name string) ([]*Picture, error) {
			files, err := s.expandFiles(name)
			if err != nil {
				return nil, err
			}
			return o.Read(s, files)
		}
	}
	derivations[o.Name] = d
	format.Register(&format.Format{Name: o.Name, Module: o.Module, Description: o.Description, Outside: modes})
}

// RegisterReader adds a format whose reader uses the session, such as a script. The user must give the name of the format before a colon,
// and a file cannot contain the name of such a file. Call the function from an init function.
//
// Parameters:
//   - name, description: the text for the list of formats.
//   - read: reads the images. Its second parameter is the file argument without the name of the format.
func RegisterReader(name, description string, read func(s *Session, path string) ([]*Picture, error)) {
	derivations[name] = &derivation{read: func(s *Session, path string) ([]*Picture, error) {
		if s.depth > 0 {
			return nil, fmt.Errorf("a file cannot contain '%s:%s': %w", strings.ToLower(name), path, format.ErrUnsupported)
		}
		return read(s, path)
	}}
	format.Register(&format.Format{Name: name, Description: description, Outside: "r"})
}

// trueName returns the name of the file for a derivation, with the format MIFF if the name does not have a different one.
//
// Parameters:
//   - name: the name of the file without the name of the derivation.
func (d *derivation) trueName(name string) string {
	if f, _, _ := splitWritten(name).find(name); f == nil || derivations[f.Name] == d {
		return "miff:" + name
	}
	return name
}

// writeOverview writes the pages of an overview.
//
// Parameters:
//   - d: the format.
//   - images: the images.
//   - path: the name of the file.
func (s *Session) writeOverview(d *derivation, images []*Picture, path string) error {
	pages, err := d.Write(s, images)
	if err != nil {
		return fmt.Errorf("'%s': %w", path, err)
	}
	if d.Format != "" {
		return s.Write(pages, strings.ToLower(d.Format)+":"+path)
	}
	return s.Write(pages, d.trueName(path))
}

// writeDerived writes the pictures that come from images.
//
// Parameters:
//   - d: the format.
//   - images: the images.
//   - path: the name of the file. If it has no format, the file is a MIFF file.
func (s *Session) writeDerived(d *derivation, images []*Picture, path string) error {
	if d.Overview != nil {
		return s.writeOverview(d, images, path)
	}
	if !d.all && s.fillName(images[0], path, images[0].Scene) == path {
		images = images[:1]
	}
	for _, p := range images { // If all names are the same, the last file stays. This is also so in ImageMagick.
		name := s.fillName(p, path, p.Scene)
		p.File = name
		pictures, err := d.write(s, p)
		if err != nil {
			return fmt.Errorf("'%s': %w", name, err)
		}
		name = d.trueName(name)
		results := make([]*Picture, len(pictures))
		for i, m := range pictures {
			results[i] = p.Clone()
			results[i].Image, results[i].Scene = m, p.Scene+i
		}
		if err := s.Write(results, name); err != nil {
			return err
		}
		if s.Verbose() {
			fmt.Fprintln(s.Stdout, s.describe(p, 0, 1))
		}
	}
	return nil
}

// histogram makes a picture with the number of the samples for each intensity.
func (s *Session) histogram(p *Picture) ([]*raster.Image, error) {
	size := geometry.Rect{Width: histogram.Width, Height: histogram.Height}
	if text := s.Settings.Text("density"); text != "" {
		size = geometry.Rect{Width: p.Width(), Height: p.Height()} // A number that is missing comes from the image.
		geometry.Absolute(text, &size)
	}
	m, err := histogram.New(p.Image, size.Width, size.Height, p.Selection)
	if err != nil {
		return nil, err
	}
	unique, _ := s.Setting(p, "histogram:unique-colors")
	_, text := s.Settings.Get("format")
	if text || isTrue(unique) || histogram.Few(p.Image) {
		m.Properties.Set("comment", histogram.Comment(p.Image, s.Precision()))
	}
	return []*raster.Image{m}, nil
}

// grayPicture makes a gray image from the samples of a mask.
//
// Parameters:
//   - m: an image with the same size.
//   - mask: the samples.
func grayPicture(m *raster.Image, mask []float32) (*raster.Image, error) {
	result, err := raster.New(m.Width(), m.Height(), raster.GRAY)
	if err != nil {
		return nil, err
	}
	copy(result.Pix, mask)
	return result, nil
}

// clipPicture returns the mask that protects pixels. If the image has no such mask, the first clipping path in the file makes it.
func clipPicture(s *Session, p *Picture) ([]*raster.Image, error) {
	if p.WriteMask == nil {
		clipped, err := s.Operate(p, "-clip")
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errNoClipMask, err)
		}
		p = clipped
	}
	m, err := grayPicture(p.Image, p.WriteMask)
	if err != nil {
		return nil, err
	}
	m.Depth = 16
	return []*raster.Image{m}, nil
}

// readClip reads a MIFF file, and returns the picture from [clipPicture].
//
// Parameters:
//   - name: the name of the file.
func readClip(s *Session, name string) ([]*Picture, error) {
	pictures, err := s.Read("miff:" + name)
	if err != nil {
		return nil, err
	}
	images, err := clipPicture(s, pictures[0])
	if err != nil {
		return nil, err
	}
	pictures[0].Image = images[0]
	return pictures[:1], nil
}

// maskPictures returns the masks of an image. The property "mask" tells the type of each mask.
func maskPictures(_ *Session, p *Picture) ([]*raster.Image, error) {
	var result []*raster.Image
	for _, mask := range []struct {
		kind    string
		samples []float32
	}{{"write", p.WriteMask}, {"read", p.ReadMask}} {
		if mask.samples == nil {
			continue
		}
		m, err := grayPicture(p.Image, mask.samples)
		if err != nil {
			return nil, err
		}
		m.Metadata, m.Depth = p.Metadata.Clone(), p.Depth
		m.Properties.Set("mask", mask.kind)
		result = append(result, m)
	}
	if result == nil {
		return nil, errNoMask
	}
	return result, nil
}

// mattePicture returns the alpha channel as a picture with equal red, green and blue samples.
func mattePicture(_ *Session, p *Picture) ([]*raster.Image, error) {
	alpha := p.Plane(raster.Alpha)
	if alpha == nil {
		return nil, errNoAlpha
	}
	m, err := grayPicture(p.Image, alpha)
	if err != nil {
		return nil, err
	}
	if m, err = m.Arrange(raster.SRGB); err != nil {
		return nil, err
	}
	m.Metadata, m.Depth = p.Metadata.Clone(), p.Depth
	return []*raster.Image{m}, nil
}

// readMask reads a MIFF file, and makes its first image gray.
//
// Parameters:
//   - name: the name of the file.
func readMask(s *Session, name string) ([]*Picture, error) {
	pictures, err := s.Read("miff:" + name)
	if err != nil {
		return nil, err
	}
	pictures[0].Image, err = colors.Grayscale(pictures[0].Image, pictures[0].Intensity)
	return pictures, err
}

// thumbnail returns the small picture in the EXIF profile of a photo.
func thumbnail(_ *Session, p *Picture) ([]*raster.Image, error) {
	number := func(name string) int {
		text, _ := metadata.Property(p.Image, "exif:Thumbnail."+name)
		value, err := strconv.Atoi(text)
		if err != nil {
			return -1
		}
		return value
	}
	data, _ := p.Profiles.Get("exif")
	offset, size := number("JPEGInterchangeFormat"), number("JPEGInterchangeFormatLength")
	if offset < 0 || offset > len(data) || size <= 0 {
		return nil, errNoThumbnail
	}
	// The offset does not include the bytes before the TIFF header. Thus the start of the JPEG data is after it.
	data = data[offset:]
	start := bytes.Index(data, []byte("\xff\xd8\xff"))
	if start < 0 || size > len(data)-start {
		return nil, errNoThumbnail
	}
	images, err := format.Decode(data[start:start+size], "", nil)
	if err != nil {
		return nil, err
	}
	m, err := colors.SetType(images[0], raster.TrueColor, colors.Riemersma)
	return []*raster.Image{m}, err
}
