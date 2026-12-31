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

// Changed: ported to Go from MagickWand/conjure.c in ImageMagick 7.1.2-39.

package msl

import (
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/policy"
)

// ignored has the options that have no effect, and the number of their arguments.
var ignored = map[string]int{"concurrent": 0, "debug": 1, "duration": 1, "log": 1, "monitor": 0, "regard-warnings": 0}

// init registers the tool.
func init() {
	command.RegisterTool("conjure", &command.Tool{
		Usage: "Usage: picmagic conjure [ {option} ... ] msl:{script} ...\n\nThe program does the work of scripts in the Magick Scripting " +
			"Language. All other options\ngive values to the scripts. For example, a script can use %[width] after the option " +
			"-width 100.\n",
		Run:       conjure,
		ErrorCode: 1,
	})
	command.RegisterReader("MSL", "Magick Scripting Language", readScript)
}

// conjure does the scripts of a command line. A problem in one script does not stop the work on the subsequent scripts.
//
// Parameters:
//   - s: the session.
//   - args: the arguments after the name of the tool.
func conjure(s *command.Session, args []string) error {
	s.KeepEscapes()
	var result error
	files := 0
	for len(args) > 0 {
		argument := args[0]
		args = args[1:]
		if !isOption(argument) {
			files++
			if err := file(s, argument); err != nil {
				result = failure(s, result, err)
			}
			continue
		}
		n, err := option(s, argument, args)
		if err != nil {
			return err
		}
		args = args[n:]
	}
	if files == 0 {
		return fmt.Errorf("missing an image filename")
	}
	return result
}

// isOption tells if an argument is an option, and not the name of a file.
func isOption(text string) bool {
	return len(text) > 1 && (text[0] == '-' || text[0] == '+') && (text[1]|0x20 >= 'a' && text[1]|0x20 <= 'z' || text[1] == '-')
}

// option does one option, and returns the number of its arguments. An option that is not known gives a value to the scripts.
//
// Parameters:
//   - s: the session.
//   - name: the option, such as "-seed".
//   - args: the arguments after the option.
func option(s *command.Session, name string, args []string) (n int, err error) {
	key, plus := strings.ToLower(name[1:]), name[0] == '+'
	n, known := ignored[key]
	switch {
	case known && plus:
		return 0, nil
	case key == "quiet":
		return 0, s.Do(name)
	case key == "verbose":
		if s.Settings.Delete("verbose"); !plus {
			s.Settings.Set("verbose", "true")
		}
		return 0, nil
	case key == "seed" && plus:
		s.Settings.Delete("seed")
		return 0, nil
	case !known:
		n = 1
	}
	if len(args) < n {
		return 0, fmt.Errorf("missing required argument '%s'", name)
	}
	if (key == "seed" || key == "duration") && !geometry.IsValid(args[0]) {
		return 0, fmt.Errorf("invalid argument for option '%s': %s", name, args[0])
	}
	if !known {
		s.Settings.Set(name[1:], args[0])
	}
	return n, nil
}

// file does the script in a file. As in ImageMagick, a script must have the prefix "msl:". For a different name, the function only reads
// the images.
//
// Parameters:
//   - s: the session.
//   - name: the argument.
func file(s *command.Session, name string) error {
	path, script := cutPrefix(name)
	if !script {
		_, err := s.Read(name)
		return err
	}
	if err := s.Policy.CheckFormat(policy.Read, "MSL", "MSL"); err != nil {
		return err
	}
	_, err := runFile(s, path)
	return err
}

// readScript does a script that is an image for the command line. As in ImageMagick, the result is an image with one pixel, because the
// script itself writes its images.
//
// Parameters:
//   - s: the session.
//   - path: the name of the file.
func readScript(s *command.Session, path string) ([]*command.Picture, error) {
	picture, err := runFile(s, path)
	if err != nil {
		return nil, err
	}
	return []*command.Picture{picture}, nil
}

// runFile does the script in a file. It returns the image that represents the script.
//
// Parameters:
//   - s: the session.
//   - path: the name of the file, or "-" for the standard input.
func runFile(s *command.Session, path string) (*command.Picture, error) {
	var data []byte
	var err error
	if path == "-" {
		if err = s.Policy.CheckPath(policy.Read, path); err == nil {
			data, err = io.ReadAll(s.Stdin)
		}
	} else {
		data, err = s.ReadData(path)
	}
	if err != nil {
		return nil, fmt.Errorf("unable to open file '%s': %w", path, err)
	}
	settings := s.Settings.Clone()
	s.Settings.Set("filename", prefix+path)
	defer func() { s.Settings = settings }()
	return run(s, path, data)
}

// cutPrefix removes the prefix "msl:" from a file argument. The second result tells if there is such a prefix.
func cutPrefix(name string) (path string, found bool) {
	if len(name) < len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) {
		return name, false
	}
	return name[len(prefix):], true
}
