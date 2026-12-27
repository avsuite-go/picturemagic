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

// Changed: ported to Go from MagickWand/magick-cli.c and MagickWand/operation.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
)

// FatalError is an error in the command line itself. The program uses a different exit code for it.
type FatalError struct{ error }

// fatal returns a [FatalError] about an argument.
//
// Parameters:
//   - message: the problem.
//   - argument: the argument.
func fatal(message, argument string) error {
	return FatalError{fmt.Errorf("%s '%s'", message, argument)}
}

// isOption tells if an argument has the form of an option. The name of a file that exists is not an option.
func isOption(text string) bool {
	if len(text) < 2 || text[0] != '-' && text[0] != '+' {
		return false
	}
	c := text[1] | 0x20
	if c < 'a' || c > 'z' {
		return false
	}
	_, err := os.Stat(text)
	return err != nil
}

// Do does one option.
//
// Parameters:
//   - name: the name of the option with its sign.
//   - args: the arguments. Their number must agree with the option.
func (s *Session) Do(name string, args ...string) error {
	o := FindOption(name)
	switch {
	case o == nil || o.Flags&Other != 0 && o.Flags&(Setting|Global|Each|List) == 0:
		return fatal("unrecognized option", name)
	case o.Flags&Removed != 0:
		return fmt.Errorf("option deprecated, unable to execute '%s'", name)
	case o.Flags&Special != 0:
		return fmt.Errorf("invalid use of option '%s'", name)
	case len(args) < o.Args:
		return fatal("missing required argument", name)
	}
	if err := s.Resources.CheckTime(); err != nil {
		return err
	}
	s.sync()
	h := o.handler()
	if err := s.steps(o, h, args[:o.Args]); err != nil {
		if s.failure != nil {
			s.show(s.failure)
		}
		s.failure = nil
		return err
	}
	err := s.failure
	s.failure = nil
	return err
}

// steps calls the functions of an option: first the setting, then the operation without images, then the operations for images.
//
// Parameters:
//   - o: the option.
//   - h: its functions.
//   - args: the arguments of the user.
func (s *Session) steps(o *Option, h Handler, args []string) error {
	missing := fmt.Errorf("the option %s: %w", o.Name, format.ErrUnsupported)
	call := func(p *Picture) (*Call, error) {
		expanded, err := s.expandArgs(o, p, args)
		return &Call{Session: s, Option: o, Args: expanded}, err
	}
	for _, step := range []struct {
		flag Flags
		run  func(*Call) error
	}{{Setting, h.Set}, {Global, h.Run}} {
		if o.Flags&step.flag == 0 {
			continue
		}
		if step.run == nil {
			return missing
		}
		c, err := call(s.first())
		if err != nil {
			return err
		}
		if err := step.run(c); err != nil {
			return err
		}
	}
	if o.Flags&(Each|List) == 0 {
		return nil
	}
	if len(s.Images) == 0 {
		if o.Flags&(Setting|Global) != 0 {
			return nil
		}
		return fmt.Errorf("no images found for operation '%s'", o.Name)
	}
	if o.Flags&Each != 0 {
		if h.Image == nil {
			return missing
		}
		if err := s.each(call, h.Image); err != nil {
			return err
		}
	}
	if o.Flags&List != 0 {
		if h.List == nil {
			return missing
		}
		c, err := call(s.first())
		if err != nil {
			return err
		}
		images, err := h.List(c, s.Images)
		if err != nil {
			return err
		}
		s.Images = images
	}
	return nil
}

// each replaces each image with the result of an operation.
//
// Parameters:
//   - call: makes the arguments for one image.
//   - operation: the operation.
func (s *Session) each(call func(*Picture) (*Call, error), operation func(*Call, *Picture) ([]*Picture, error)) error {
	var result []*Picture
	s.Images = slices.Clone(s.Images)
	for i, p := range s.Images {
		c, err := call(p)
		if err != nil {
			return err
		}
		images, err := operation(c, p)
		if err != nil {
			return err
		}
		result = append(result, images...)
		if len(images) == 1 {
			s.Images[i] = images[0] // An expression for the next image can use the new image.
		}
	}
	s.Images = result
	return nil
}

// expandArgs replaces the percent escapes in the arguments of an option.
//
// Parameters:
//   - o: the option. Its flags tell if escapes are permitted.
//   - p: the image for the escapes, or nil.
//   - args: the arguments of the user.
func (s *Session) expandArgs(o *Option, p *Picture, args []string) ([]string, error) {
	if o.Flags&NoEscapes != 0 || !s.escapes && o.Flags&AlwaysEscapes == 0 {
		return args, nil
	}
	expanded := slices.Clone(args)
	for i, text := range args {
		var err error
		if expanded[i], err = s.Expand(p, text); err != nil {
			return nil, err
		}
	}
	return expanded, nil
}

// Run does the options of a full command line. An argument that is not an option is a file to read. The last argument is the file
// to write.
//
// Parameters:
//   - args: the arguments after the name of the program.
func (s *Session) Run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing output filename")
	}
	last := len(args) - 1
	exit, err := s.options(args)
	if err != nil || exit {
		return err
	}
	output := args[last]
	if err := s.balanced("end of cli"); err != nil {
		return err
	}
	switch {
	case strings.EqualFold(output, "-exit"):
		return nil
	case isOption(output) || output == " ":
		return fmt.Errorf("missing output filename '%s'", output)
	}
	return s.Do("-write", output)
}

// options does options and reads files. The first result tells if there was an option that ends the command line: -exit or -script.
//
// Parameters:
//   - args: the arguments. The last one is the output file. The function uses it only as the name of a script.
func (s *Session) options(args []string) (exit bool, err error) {
	for len(args) > 1 {
		name := args[0]
		args = args[1:]
		o := FindOption(name)
		switch {
		case o == nil || o.Flags&Other != 0:
			if isOption(name) {
				return false, fatal("unrecognized option", name)
			}
			if err := s.Do("-read", name); err != nil {
				return false, err
			}
			continue
		case strings.EqualFold(name, "-script"):
			return true, s.Script(args[0])
		case len(args)-1 < o.Args:
			return false, fatal("missing required argument", name)
		case strings.EqualFold(name, "-exit"):
			return true, nil
		case o.Flags&Special == 0:
			if err := s.Do(name, args[:o.Args]...); err != nil {
				return false, err
			}
		}
		args = args[o.Args:]
	}
	return false, nil
}
