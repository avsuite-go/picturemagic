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

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
)

// TestConvert reads and writes files and streams.
func TestConvert(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.ppm")
	if err := run([]string{"-", file}, strings.NewReader("P2 2 1 255 1 2\n"), nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "P6\n2 1\n255\n\x01\x01\x01\x02\x02\x02" {
		t.Errorf("the file is %q, %v", data, err)
	}
	var output bytes.Buffer
	if err := run([]string{file, "-compress", "None", "pgm:-"}, nil, &output); err != nil {
		t.Fatal(err)
	}
	if output.String() != "P2\n2 1\n255\n1 2\n" {
		t.Errorf("the output is %q", output.String())
	}
}

// TestArguments examines arguments that are not correct, and the lists.
func TestArguments(t *testing.T) {
	for _, test := range []struct {
		args string
		want error
	}{
		{"a.ppm", errUsage},
		{"-resize 5 a.ppm b.ppm", format.ErrUnsupported},
		{"- a.abc", format.ErrUnknown},
		{"no/file.ppm a.ppm", os.ErrNotExist},
	} {
		if err := run(strings.Fields(test.args), strings.NewReader("P2 1 1 1 1"), nil); !errors.Is(err, test.want) {
			t.Errorf("%s: the error is %v", test.args, err)
		}
	}
	var output bytes.Buffer
	if err := run([]string{"-list", "format"}, nil, &output); err != nil || !strings.Contains(output.String(), "PPM  rw  Portable") {
		t.Errorf("the list is %q, %v", output.String(), err)
	}
}
