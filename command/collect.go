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

// Changed: ported to Go from MagickWand/mogrify-private.h and MogrifyImages in MagickWand/mogrify.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"strings"
)

// ExitError is an error for which the program has a different exit code. If the error in it is nil, the program shows no message.
type ExitError struct {
	Err  error
	Code int
}

// Error returns the message.
func (e ExitError) Error() string { return fmt.Sprint(e.Err) }

// Unwrap returns the error without the exit code.
func (e ExitError) Unwrap() error { return e.Err }

// collector reads the images for a tool that needs all images before its work, such as "compare". The options that change images wait in
// a list. The next file, parenthesis or option with the flag [Fire] starts them.
type collector struct {
	*Session
	waiting []instruction
	changes bool // There is an option after the last image.
}

// Collect does the command line of a tool that needs all images before its work. The images are then in the session. If the first result is
// true, an option such as -list showed information, and there is no other work.
//
// Parameters:
//   - args: the arguments without the name of the output file.
//   - permitted: tells if the tool has an option.
//   - own: does the options that only this tool has. It tells if it knows the option.
func (s *Session) Collect(args []string, permitted func(name string) bool, own func(o *Option, args []string) (bool, error)) (bool, error) {
	s.escapes = false
	c := collector{Session: s}
	for len(args) > 0 {
		name := args[0]
		args = args[1:]
		var err error
		switch {
		case name == "(":
			if c.changes {
				err = c.finish()
			}
			if err == nil {
				err = s.Do(name)
			}
			c.changes = false
		case name == ")":
			if err = c.finish(); err == nil {
				err = s.Do(name)
			}
		case !isOption(name):
			if name == "--" && len(args) > 0 {
				name, args = args[0], args[1:]
			}
			err = c.add(name)
		case !permitted(name):
			err = fmt.Errorf("unrecognized option '%s'", name)
		default:
			o := FindOption(name)
			if len(args) < o.Args {
				return false, fmt.Errorf("missing required argument '%s'", name)
			}
			if strings.EqualFold(name, "-list") || strings.EqualFold(name, "-version") {
				return true, s.Do(name, args[:o.Args]...)
			}
			err = c.option(o, args[:o.Args], own)
			args = args[o.Args:]
		}
		if err != nil {
			return false, err
		}
	}
	if len(s.lists) > 0 {
		return false, fmt.Errorf("unbalanced parenthesis '(end of cli)'")
	}
	err := c.finish()
	s.sync()
	return false, err
}

// option puts an option in the list.
//
// Parameters:
//   - o: the option.
//   - args: its arguments.
//   - own: refer to [Session.Collect].
func (c *collector) option(o *Option, args []string, own func(o *Option, args []string) (bool, error)) error {
	c.changes = len(c.Images) > 0
	if known, err := own(o, args); err != nil {
		return err
	} else if !known {
		c.waiting = append(c.waiting, instruction{o, args})
	}
	if o.Flags&Fire != 0 {
		return c.finish()
	}
	return nil
}

// add reads a file. The options before it change the images that are there, but they stay in the list. As in ImageMagick, they thus change
// these images again later, together with the new images.
//
// Parameters:
//   - name: the argument for the file.
func (c *collector) add(name string) error {
	if len(c.Images) == 0 {
		if err := c.repeat(c.waiting, Setting); err != nil {
			return err
		}
	} else if c.changes {
		if err := c.repeat(c.waiting, Setting|Global|List); err != nil {
			return err
		}
		if err := c.repeat(c.waiting, Setting|Each); err != nil {
			return err
		}
	}
	c.changes = false
	return c.Do("-read", name)
}

// finish does all options in the list and removes them. Without images, it does only the settings and keeps the list.
func (c *collector) finish() error {
	c.changes = false
	if len(c.Images) == 0 {
		return c.repeat(c.waiting, Setting)
	}
	options := c.waiting
	c.waiting = nil
	if err := c.repeat(options, Setting|Each); err != nil {
		return err
	}
	return c.repeat(options, Global|List)
}
