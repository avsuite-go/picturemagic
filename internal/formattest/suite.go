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

// Package formattest has the tests that are the same for all simple file formats.
//
// A package for a format makes a [Suite] with its files. Then the suite compares the reader and the writer with the C program,
// examines damaged files and measures the speed.
package formattest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// File is a test file.
type File struct {
	Name   string
	Format string // The name of the format.
	Data   []byte
}

// Suite has the files and the settings for the tests.
type Suite struct {
	Files   []File // Correct files.
	Damaged []File // Files that the reader and the C program must refuse.
	// Tolerated has damaged files that only the reader refuses. The C program gives a warning and a part of the image.
	Tolerated []File
	Writers   []string               // The names of the formats that the writer has.
	Options   []format.EncodeOptions // The settings for the writers. An empty list selects the usual settings.
	Largest   int                    // The writers refuse images with a larger width or height. The value 0 tells that there is no limit.
	Multiple  bool                   // A file can have several images.
	// Records is the name of the file with the results of the C program. It is empty if the usual C program has the format.
	Records string
	// Environment has more variables for the C program, such as "NAME=VALUE".
	Environment []string
}

// Settings returns encoder options.
//
// Parameters:
//   - compression: the compression.
//   - pairs: the names and values of the other settings.
func Settings(compression raster.Compression, pairs ...string) format.EncodeOptions {
	o := format.EncodeOptions{Compression: compression}
	for i := 0; i < len(pairs); i += 2 {
		o.Defines.Set(pairs[i], pairs[i+1])
	}
	return o
}

// options returns the settings for the writers.
func (s *Suite) options() []format.EncodeOptions {
	if len(s.Options) == 0 {
		return []format.EncodeOptions{{}}
	}
	return s.Options
}

// program returns the C program, or the results that it gave earlier.
func (s *Suite) program(t *testing.T) reftest.Program {
	if s.Records != "" {
		return reftest.Recorded(t, s.Records).WithFiles().With(s.Environment...)
	}
	return reftest.Find(t).WithFiles().With(s.Environment...)
}

// Decode compares the samples and the metadata of all files with the C program.
func (s *Suite) Decode(t *testing.T) {
	magick := s.program(t)
	for _, f := range s.Files {
		t.Run(f.Format+" "+f.Name, func(t *testing.T) {
			t.Parallel()
			got, err := format.Find(f.Format).Read(f.Data, nil)
			if err != nil {
				t.Fatal(err)
			}
			reftest.Same(t, got, magick.Read(t, f.Data, f.Format), 0)
			magick.SameMetadata(t, got[0], f.Data, f.Format)
		})
	}
}

// fits tells if the image is not too large for the writers.
func (s *Suite) fits(m *raster.Image) bool {
	return s.Largest == 0 || max(m.Width(), m.Height()) <= s.Largest
}

// Encode compares the bytes of the writers with the C program, for the files of the suite and for all types of images.
func (s *Suite) Encode(t *testing.T) {
	magick := s.program(t)
	for _, f := range append(Images(), s.Files...) {
		t.Run(f.Format+" "+f.Name, func(t *testing.T) {
			t.Parallel()
			images, err := format.Find(f.Format).Read(f.Data, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, to := range s.Writers {
				if len(images) > 1 && format.Find(to).Single {
					continue // The command line writes such images to different files.
				}
				if !s.fits(images[0]) {
					continue
				}
				for _, o := range s.options() {
					filetest.SameWriter(t, magick, f.Data, f.Format, to, o)
				}
			}
		})
	}
}

// Refuse makes sure that the reader gives an error for damaged files, and that the C program does the same.
func (s *Suite) Refuse(t *testing.T) {
	for _, f := range append(s.Damaged, s.Tolerated...) {
		if _, err := format.Find(f.Format).Read(f.Data, nil); !errors.Is(err, format.ErrCorrupt) {
			t.Errorf("%s %s: the error is %v", f.Format, f.Name, err)
		}
	}
	magick := s.program(t)
	for _, f := range s.Damaged {
		if output, err := magick.Try(f.Data, f.Format+":-", "PAM:-"); err == nil {
			t.Errorf("%s %s: the C program gives no error and %.60q", f.Format, f.Name, output)
		}
	}
}

// Fuzz makes sure that no file stops the program, and that the reader accepts all files of the writers.
func (s *Suite) Fuzz(f *testing.F) {
	for _, file := range append(append(s.Files, s.Damaged...), s.Tolerated...) {
		if len(file.Data) < 1<<12 {
			f.Add(file.Data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		names := map[string]bool{}
		for _, file := range s.Files {
			names[file.Format] = true
		}
		for name := range names {
			images, err := format.Find(name).Read(data, &format.DecodeOptions{Limits: &format.Limits{Memory: 1 << 20}})
			if err != nil {
				continue
			}
			if !s.Multiple {
				images = images[:1]
			}
			if !s.fits(images[0]) {
				continue
			}
			for _, to := range s.Writers {
				for _, o := range s.options() {
					s.again(t, images, to, o)
				}
			}
		}
	})
}

// again writes images and reads the file.
//
// Parameters:
//   - images: the images.
//   - to: the format.
//   - o: the settings of the writer.
func (s *Suite) again(t *testing.T, images []*raster.Image, to string, o format.EncodeOptions) {
	if format.Find(to).Single {
		images = images[:1]
	}
	var b bytes.Buffer
	if err := format.Encode(&b, images, to, &o); err != nil {
		t.Fatal(err)
	}
	if results, err := format.Find(to).Read(b.Bytes(), nil); err != nil || len(results) != len(images) {
		t.Fatalf("%s: %d images, not %d, and the error %v", to, len(results), len(images), err)
	}
}

// BenchmarkDecode measures the reader. The files are those of the writer for an image with two million pixels.
func (s *Suite) BenchmarkDecode(b *testing.B) {
	s.each(b, func(b *testing.B, m *raster.Image, to string, o format.EncodeOptions) {
		var file bytes.Buffer
		if err := format.Encode(&file, []*raster.Image{m}, to, &o); err != nil {
			b.Fatal(err)
		}
		b.SetBytes(int64(m.Width() * m.Height()))
		for b.Loop() {
			if _, err := format.Find(to).Read(file.Bytes(), nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkEncode measures the writer for an image with two million pixels.
func (s *Suite) BenchmarkEncode(b *testing.B) {
	s.each(b, func(b *testing.B, m *raster.Image, to string, o format.EncodeOptions) {
		b.SetBytes(int64(m.Width() * m.Height()))
		for b.Loop() {
			if err := format.Encode(io.Discard, []*raster.Image{m}, to, &o); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// isSet tells if there are special settings.
func isSet(o *format.EncodeOptions) bool {
	for range o.Defines.All {
		return true
	}
	return false
}

// each does a measurement for a color image and an image with a palette. The number of bytes in the results is that of the pixels.
// Thus 1 MB/s is one million pixels in one second.
func (s *Suite) each(b *testing.B, measure func(b *testing.B, m *raster.Image, to string, o format.EncodeOptions)) {
	color, palette := photo(b, 1920, 1080)
	for _, to := range s.Writers {
		for _, o := range s.options() {
			if isSet(&o) {
				continue
			}
			b.Run(fmt.Sprintf("%s/%v/color", to, o.Compression), func(b *testing.B) { measure(b, color, to, o) })
			b.Run(fmt.Sprintf("%s/%v/palette", to, o.Compression), func(b *testing.B) { measure(b, palette, to, o) })
		}
	}
}
