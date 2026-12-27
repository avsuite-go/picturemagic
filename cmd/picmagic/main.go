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

// Command picmagic changes images from one format to another. It will get the options of the program magick of ImageMagick.
//
//	picmagic [-compress TYPE] INPUT OUTPUT
//	picmagic -list format
//	picmagic -version
//
// INPUT and OUTPUT are file names. The extension selects the format. A name before a colon, such as "pgm:", also selects it. The
// name "-" is the standard input or the standard output.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/all"
	"github.com/avsuite-go/picturemagic/raster"
)

// main runs the program and gives the exit code 1 if there is an error.
func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "picmagic:", err)
		os.Exit(1)
	}
}

// errUsage is the error for arguments that are not correct.
var errUsage = errors.New("usage: picmagic [-compress TYPE] INPUT OUTPUT")

// run does the work of the program.
//
// Parameters:
//   - args: the arguments.
//   - stdin, stdout: the streams for the name "-". The lists also go to stdout.
func run(args []string, stdin io.Reader, stdout io.Writer) error {
	var options format.EncodeOptions
	var names []string
	for len(args) > 0 {
		option, value := args[0], ""
		args = args[1:]
		if option == "-" || !strings.HasPrefix(option, "-") {
			names = append(names, option)
			continue
		}
		if option == "-version" {
			_, err := fmt.Fprintln(stdout, "PictureMagic (follows ImageMagick 7.1.2-39 Q16-HDRI)")
			return err
		}
		if len(args) > 0 {
			value, args = strings.ToLower(args[0]), args[1:]
		}
		compression, known := raster.ParseCompression(value)
		switch {
		case option == "-list" && value == "format":
			return list(stdout)
		case option == "-compress" && known:
			options.Compression = compression
		default:
			return fmt.Errorf("the option %q with the value %q: %w", option, value, format.ErrUnsupported)
		}
	}
	if len(names) != 2 {
		return errUsage
	}
	return convert(names[0], names[1], &options, stdin, stdout)
}

// list prints the formats, and if the program can read (r) and write (w) them.
func list(w io.Writer) error {
	for _, f := range format.All() {
		mode := []byte("--")
		if f.Decode != nil || f.Generate != nil {
			mode[0] = 'r'
		}
		if f.Encode != nil {
			mode[1] = 'w'
		}
		if _, err := fmt.Fprintf(w, "%9s  %s  %s\n", f.Name, mode, f.Description); err != nil {
			return err
		}
	}
	return nil
}

// split separates an argument into the name of the format and the name of the file.
func split(argument string) (name, file string) {
	// A name with one letter is a drive of Windows, such as "C:".
	if before, after, found := strings.Cut(argument, ":"); found && len(before) > 1 {
		return before, after
	}
	return strings.TrimPrefix(filepath.Ext(argument), "."), argument
}

// convert reads an image file and writes it in another format.
//
// Parameters:
//   - input, output: the arguments with the names of the files.
//   - options: the options for the writer.
//   - stdin, stdout: the streams for the name "-".
func convert(input, output string, options *format.EncodeOptions, stdin io.Reader, stdout io.Writer) (err error) {
	name, file := split(input)
	var data []byte
	if file == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return err
	}
	images, err := format.Decode(data, name, nil)
	if err != nil {
		return err
	}
	if name, file = split(output); format.Find(name) == nil {
		return fmt.Errorf("%q: %w", output, format.ErrUnknown)
	}
	if file == "-" {
		return format.Encode(stdout, images, name, options)
	}
	w, err := os.Create(file)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	return format.Encode(w, images, name, options)
}
