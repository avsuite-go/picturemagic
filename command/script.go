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

// Changed: ported to Go from MagickWand/script-token.c and from ProcessScriptOptions of MagickWand/magick-cli.c in ImageMagick
// 7.1.2-39.

package command

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
)

// These are the errors in the text of a script.
var (
	errQuotes = FatalError{errors.New("the script has a quote without an end")}
	errBinary = FatalError{errors.New("the script is not a text file")}
)

// scanner divides a script into arguments, almost as a shell does.
//
// Spaces and new lines are between the arguments. Quotes keep the spaces in an argument, and "\" keeps the next character. A comment
// starts with "#", or with ":" or "@" in the first column.
type scanner struct {
	input        *bufio.Reader
	line, column int // The position of the last character.
	start        int // The line where the last argument starts.
}

// newScanner starts at the first character.
func newScanner(input io.Reader) *scanner { return &scanner{input: bufio.NewReader(input), line: 1} }

// next returns the next character. The character "\r" alone becomes "\n".
func (s *scanner) next() (byte, error) {
	c, err := s.input.ReadByte()
	if err != nil {
		return 0, err
	}
	s.column++
	if c == '\r' {
		if after, err := s.input.Peek(1); err != nil || after[0] != '\n' {
			c = '\n'
		}
	}
	switch {
	case c == '\n':
		s.line++
		s.column = 0
	case c < '\a' || c > '\r' && c < ' ' && c != '\033':
		return 0, errBinary
	}
	return c, nil
}

// token returns the next argument. At the end of the script, the error is [io.EOF].
func (s *scanner) token() (string, error) {
	var text []byte
	started, comment := false, false
	begin := func() {
		if !started {
			started, s.start = true, s.line
		}
	}
	quote := byte(0) // The character that ends the quotation, or 0.
	for {
		c, err := s.next()
		if err == io.EOF && quote != 0 {
			return "", errQuotes
		}
		if err == io.EOF && started {
			return string(text), nil
		}
		if err != nil {
			return "", err
		}
		switch {
		case comment:
			comment = c != '\n'
		case !started && (c == '#' || s.column == 1 && (c == ':' || c == '@')):
			comment = true
		case quote != 0 && c == quote:
			quote = 0
		case quote == '\'':
			text = append(text, c)
		case c == '\\':
			if c, err = s.next(); c == '\r' && err == nil {
				c, err = s.next()
			}
			if err != nil && err != io.EOF {
				return "", err
			}
			if err == io.EOF || c == '\n' { // The argument continues on the next line. The next call gives the end again.
				continue
			}
			if quote != 0 && c != quote && c != '\\' {
				text = append(text, '\\')
			}
			begin()
			text = append(text, c)
		case quote != 0:
			text = append(text, c)
		case c == '"' || c == '\'':
			begin()
			quote = c
		case bytes.IndexByte([]byte(" \t\r\n"), c) >= 0:
			if started {
				return string(text), nil
			}
		default:
			begin()
			text = append(text, c)
		}
	}
}

// Script does the options in a script. Each argument that is not an option is a file to read. To write a file, a script uses the option
// "-write". The option "-exit" ends it.
//
// Parameters:
//   - name: the name of the file. The name "-" is the standard input.
func (s *Session) Script(name string) error {
	input := s.Stdin
	if name != "-" {
		data, err := s.ReadData(name)
		if err != nil {
			return FatalError{fmt.Errorf("unable to open script '%s': %w", name, reason(err))}
		}
		input = bytes.NewReader(data)
	}
	scan := newScanner(input)
	for {
		option, err := scan.token()
		if err == io.EOF {
			return s.balanced("eof")
		}
		line := scan.start
		if err == nil {
			if strings.EqualFold(option, "-exit") {
				return s.balanced("eof")
			}
			err = s.scriptOption(option, scan)
		}
		if err != nil {
			return fmt.Errorf("%w in \"%s\" at line %d", err, name, line)
		}
	}
}

// scriptOption does one option of a script.
//
// Parameters:
//   - name: the option, or the name of a file.
//   - scan: gives the arguments of the option.
func (s *Session) scriptOption(name string, scan *scanner) error {
	o := FindOption(name)
	if o == nil || o.Flags&Other != 0 {
		if isOption(name) {
			return fatal("unrecognized option", name)
		}
		return s.Do("-read", name)
	}
	args := make([]string, o.Args)
	for i := range args {
		var err error
		if args[i], err = scan.token(); err == io.EOF {
			return fatal("missing required argument", name)
		} else if err != nil {
			return err
		}
	}
	if o.Flags&Special != 0 {
		return fmt.Errorf("invalid use of option '%s'", name)
	}
	return s.Do(name, args...)
}

// balanced returns an error if there is a parenthesis or a brace without its end.
//
// Parameters:
//   - place: the text for the error that tells where the options end.
func (s *Session) balanced(place string) error {
	switch {
	case len(s.lists) > 0:
		return fmt.Errorf("unbalanced parenthesis '(%s)'", place)
	case len(s.settings) > 0:
		return fmt.Errorf("unbalanced braces '(%s)'", place)
	}
	return nil
}
