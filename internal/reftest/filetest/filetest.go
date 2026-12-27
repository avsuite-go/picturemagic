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

// Package filetest compares the readers and writers of the port with the C program. It is apart from the package reftest, because that
// package must not use the package format.
package filetest

import (
	"bytes"
	"cmp"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// arguments returns the settings as arguments for the C program.
//
// Parameters:
//   - o: the settings. A name with a colon in Defines, such as "bmp:format", is an argument of -define. All others are options,
//     such as "depth" for -depth.
func arguments(o *format.EncodeOptions) []string {
	var args []string
	for name, value := range o.Defines.All {
		if strings.Contains(name, ":") {
			args = append(args, "-define", name+"="+value)
		} else {
			args = append(args, "-"+name, value)
		}
	}
	if o.Compression != raster.CompressionUnknown {
		args = append(args, "-compress", o.Compression.String())
	}
	if o.Quality != 0 {
		args = append(args, "-quality", strconv.Itoa(o.Quality))
	}
	if o.Interlace != raster.InterlaceUnknown {
		args = append(args, "-interlace", o.Interlace.String())
	}
	return args
}

// SameWriter compares the bytes of a writer with the C program. Both read the same file and write it in a different format.
//
// Parameters:
//   - p: the C program.
//   - file: the file.
//   - from, to: the names of the two formats.
//   - o: the settings for the writer.
func SameWriter(t testing.TB, p reftest.Program, file []byte, from, to string, o format.EncodeOptions) {
	t.Helper()
	images, err := format.Find(from).Read(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range images { // The C program does this when it reads a file.
		m.Page.Width, m.Page.Height = cmp.Or(m.Page.Width, m.Width()), cmp.Or(m.Page.Height, m.Height())
	}
	if p.files && o.Path == "" {
		o.Path = outputName
	}
	var got bytes.Buffer
	if err := format.Encode(&got, images, to, &o); err != nil {
		t.Fatal(err)
	}
	args := append([]string{from + ":-"}, arguments(&o)...)
	for _, name := range []string{"create", "modify", "timestamp"} { // These times are different for each start of the program.
		args = append(args, "+set", "date:"+name)
	}
	want := p.Run(t, file, append(args, to+":-")...)
	if bytes.Equal(got.Bytes(), want) {
		return
	}
	at := 0
	for at < min(got.Len(), len(want)) && got.Bytes()[at] == want[at] {
		at++
	}
	t.Errorf("%s with %q: byte %d is different (%d bytes, the C program has %d)\n%.64x\nthe C program has\n%.64x",
		to, args, at, got.Len(), len(want), got.Bytes()[at:], want[at:])
}

// SameReader compares the images, and the special properties of the format, with the C program. If the file has an error, both programs
// must find it. The result is the images, or nil if there is an error.
//
// Parameters:
//   - p: the C program.
//   - file: the file.
//   - name: the name of the format.
//   - settings: pairs of a setting and its value, for -define.
func SameReader(t testing.TB, p reftest.Program, file []byte, name string, settings ...string) []*raster.Image {
	t.Helper()
	o := &format.DecodeOptions{}
	var args []string
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
		args = append(args, "-define", settings[i]+"="+settings[i+1])
	}
	images, err := format.Find(name).Read(file, o)
	prefix := strings.ToLower(name) + ":"
	path := filepath.Join(t.TempDir(), "image") // Some readers do not get the size of the standard input.
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	path = name + ":" + path
	text, failure := p.Try(nil, append(args, path, "-format", "%C %["+prefix+"*]|", "info:")...)
	if err != nil {
		if failure == nil && len(text) > 0 {
			t.Errorf("the error is %v, but the C program has no error", err)
		}
		return nil
	}
	if failure != nil {
		var exit *exec.ExitError
		// The port uses the first color for an incorrect color number, as the C program does, but it gives no message.
		if !errors.As(failure, &exit) || !strings.Contains(string(exit.Stderr), "invalid colormap index") {
			t.Errorf("the port has no error, but the C program has %v: %s", failure, exit.Stderr)
		}
		return nil
	}
	reftest.Same(t, images, p.ReadFile(t, path, args...), 0)
	for i, want := range strings.Split(strings.TrimSuffix(string(text), "|"), "|") {
		m := images[i]
		if got := m.Compression.String() + " "; !strings.HasPrefix(want, got) {
			t.Errorf("the image %d has the compression %q, but the C program has %q", i, got, want)
		}
		count := strings.Count(want, prefix)
		for property, value := range m.Properties.All {
			if !strings.HasPrefix(property, prefix) {
				continue
			}
			if count--; !strings.Contains(want, property+"="+value+"\n") {
				t.Errorf("the image %d has the property %q=%q, but the C program has %q", i, property, value, want)
			}
		}
		if count != 0 {
			t.Errorf("the image %d has %d properties less than the C program: %q", i, count, want)
		}
	}
	return images
}
