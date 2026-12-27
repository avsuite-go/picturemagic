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

// Command picmagic changes, joins and examines images. It has the options of the program magick of ImageMagick.
//
//	picmagic INPUT… OPTION… OUTPUT
//	picmagic -script FILE
//	picmagic -list LIST
//	picmagic -version
//	picmagic identify FILE…
//	picmagic mogrify OPTION… FILE…
//	picmagic compare OPTION… FILE FILE OUTPUT
//	picmagic conjure OPTION… msl:SCRIPT…
//
// The program does the options in the order of the command line. The last argument is the file to write. See the package command for
// the rules.
package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	_ "github.com/avsuite-go/picturemagic/command/msl"
	_ "github.com/avsuite-go/picturemagic/command/operators"
	_ "github.com/avsuite-go/picturemagic/format/all"
)

// main runs the program.
func main() {
	args := os.Args[1:]
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	// A link to the program with a name such as "picmagic-script" does the options in a file.
	if strings.HasSuffix(name, "script") && len(args) > 0 && (args[0] == "-" || !strings.HasPrefix(args[0], "-")) {
		args = append([]string{"-script"}, args...)
	}
	os.Exit(run(args, os.Stdin, os.Stdout, os.Stderr))
}

// run does the work of the program and returns its exit code.
//
// Parameters:
//   - args: the arguments after the name of the program.
//   - stdin, stdout, stderr: the streams.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return command.Main(args, stdin, stdout, stderr)
}
