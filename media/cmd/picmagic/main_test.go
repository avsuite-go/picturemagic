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
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/ledger"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	. "github.com/avsuite-go/picturemagic/media/internal/heiftest"
)

// timing agrees with the times at the end of an information line.
var timing = regexp.MustCompile(`[0-9.]+u [0-9]+:[0-9.]+`)

// run does the work of a command line in the current directory. It returns the exit code, the output and the contents of the file
// out.pam, if the command makes it.
//
// Parameters:
//   - main: runs the command line, and returns its exit code and its output.
//   - args: the command line.
func run(main func(args []string) (int, []byte), args []string) (code int, output, file string) {
	code, text := main(args)
	data, _ := os.ReadFile("out.pam")
	os.Remove("out.pam")
	return code, timing.ReplaceAllString(string(text), ""), string(data)
}

// port runs the program of this package.
//
// Parameters:
//   - args: the command line.
func port(args []string) (int, []byte) {
	var output, messages bytes.Buffer
	return command.Main(args, nil, &output, &messages), output.Bytes()
}

// TestReference compares command lines with the C program.
func TestReference(t *testing.T) {
	magick := reftest.Find(t)
	t.Chdir(t.TempDir())
	picture := Picture("av1-420", Rotate(1), Colors(1, 13, 6, true))
	for name, file := range map[string]File{
		"a.avif": {Items: []Item{picture, Picture("av1-444-10")}},
		"b.heic": {Items: []Item{Picture("hevc-420"), Metadata("mime", []byte("<x:xmpmeta/>"), 1)}},
	} {
		// The other extensions show how the program selects the format.
		for _, extension := range []string{"", ".avci", ".avif", ".heic", ".heif", ".png"} {
			if err := os.WriteFile(name+extension, file.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, args := range [][]string{
		{"a.avif*", "-format", "%m %f\n", "info:"}, {"b.heic*", "-format", "%m %f\n", "info:"},
		{"a.avif", "info:"}, {"b.heic", "info:"}, {"identify", "a.avif[1]"}, {"a.avif", "-format", "%m %z %[heic:cicp] %[orientation]\n", "info:"},
		{"a.avif", "out.pam"}, {"b.heic", "-resize", "50%", "out.pam"}, {"-define", "heic:preserve-orientation=true", "a.avif[0]", "out.pam"},
		{"-define", "heic:primary-image=true", "a.avif", "info:"}, {"avif:b.heic", "info:"}, {"b.heic", "-rotate", "90", "out.pam"},
	} {
		c := func(args []string) (int, []byte) {
			output, err := magick.Try(nil, args...)
			if e, failed := err.(*exec.ExitError); failed {
				return e.ExitCode(), output
			}
			return 0, output
		}
		code, output, file := run(port, args)
		wantCode, wantOutput, wantFile := run(c, args)
		if code != wantCode || output != wantOutput {
			t.Errorf("%q: the exit code is %d and the output is %q, but the C program has %d and %q", args, code, output, wantCode, wantOutput)
		}
		if file != wantFile {
			t.Errorf("%q: the files are different", args)
		}
	}
}

// TestConvert changes a picture without the C program.
func TestConvert(t *testing.T) {
	name := filepath.Join(t.TempDir(), "a.avif")
	if err := os.WriteFile(name, File{Items: []Item{Picture("av1-420", Rotate(1))}}.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, output := port([]string{name, "-format", "%m %w %h %z", "info:"}); code != 0 || string(output) != "AVIF 21 33 8" {
		t.Errorf("the exit code is %d and the output is %q", code, output)
	}
}

// TestLedger makes sure that the program has the formats for which the ledger names this module.
func TestLedger(t *testing.T) {
	entries, err := ledger.Read()
	if err != nil {
		t.Fatal(err)
	}
	entries = slices.DeleteFunc(entries, func(e ledger.Entry) bool { return e.Kind != ledger.FormatKind || !e.InMedia() })
	if len(entries) == 0 {
		t.Error("the ledger has no formats of this module")
	}
	for _, e := range entries {
		f := format.Find(e.Name)
		if f == nil || !f.CanRead() {
			t.Errorf("there is no reader for the format %s", e.Name)
		} else if complete := f.Encode != nil || !strings.Contains(e.Modes, "w"); complete != (e.State == ledger.Done) {
			t.Errorf("%s: the state is %q, but the port has all of %q: %v", e.Name, e.State, e.Modes, complete)
		}
	}
}

// TestDocument changes a picture to a document, and then its page to a picture.
func TestDocument(t *testing.T) {
	// ImageMagick makes the pages of PostScript files a little smaller.
	for extension, want := range map[string]string{"pdf": "PDF 40 20", "ps": "PS 39 19"} {
		testDocument(t, filepath.Join(t.TempDir(), "a."+extension), want)
	}
}

// testDocument examines one type of document.
//
// Parameters:
//   - name: the name of the new file.
//   - want: the format and the size of a page with 144 dots in an inch.
func testDocument(t *testing.T, name, want string) {
	t.Helper()
	if code, output := port([]string{"-size", "20x10", "xc:red", "xc:blue", name}); code != 0 {
		t.Fatalf("the exit code is %d and the output is %q", code, output)
	}
	args := []string{"-density", "144", name + "[1]", "-format", "%m %w %h %x %n %[pixel:p{5,5}]", "info:"}
	if code, output := port(args); code != 0 || string(output) != want+" 144 1 srgba(0,0,255,1)" {
		t.Errorf("the exit code is %d and the output is %q", code, output)
	}
}
