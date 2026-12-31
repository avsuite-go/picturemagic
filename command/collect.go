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

// Collection tells how [Session.Collect] does the command line of a tool.
type Collection struct {
	Permitted func(name string) bool // Tells if the tool has an option.
	// Own does the options that only this tool has. It tells if it knows the option. If not, the option has its usual function.
	Own        func(o *Option, args []string) (bool, error)
	Arguments  map[string]int          // The number of arguments for the options for which this number is not usual. The names have a sign.
	Switches   map[string]bool         // The options that have no arguments if they are not between parentheses. The names have a sign.
	Read       func(name string) error // Reads a file in place of the option -read. It can be nil.
	ListsFirst bool                    // Do the operations for the full list before the operations for single images.
}

// find returns the option with a name, or nil.
func (c *Collection) find(name string) *Option {
	o := FindOption(name)
	if n, special := c.Arguments[strings.ToLower(name)]; special {
		changed := Option{Name: strings.ToLower(name)}
		if o != nil {
			changed = *o
		}
		changed.Args = n
		return &changed
	}
	return o
}

// Nested tells if the session is between parentheses.
func (s *Session) Nested() bool { return len(s.lists) > 0 }

// collector reads the images for a tool that needs all images before its work, such as "compare". The options that change images wait in
// a list. The next file, parenthesis or option with the flag [Fire] starts them.
type collector struct {
	*Session
	Collection
	waiting []instruction
	changes bool // There is an option after the last image.
}

// Collect does the command line of a tool that needs all images before its work. The images are then in the session. If the first result is
// true, an option such as -list showed information, and there is no other work.
//
// Parameters:
//   - args: the arguments without the name of the output file.
//   - tool: the options of the tool.
func (s *Session) Collect(args []string, tool Collection) (bool, error) {
	s.escapes = false
	c := collector{Session: s, Collection: tool}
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
		case !tool.Permitted(name):
			err = fmt.Errorf("unrecognized option '%s'", name)
		default:
			o := tool.find(name)
			if o == nil {
				return false, fmt.Errorf("unrecognized option '%s'", name)
			}
			if tool.Switches[strings.ToLower(name)] && !s.Nested() {
				o = &Option{Name: o.Name, Flags: o.Flags}
			}
			if len(args) < o.Args {
				return false, fmt.Errorf("missing required argument '%s'", name)
			}
			if strings.EqualFold(name, "-list") || strings.EqualFold(name, "-version") {
				return true, s.Do(name, args[:o.Args]...)
			}
			if strings.EqualFold(name[1:], "clone") { // It adds images, as a file does, so it cannot wait.
				if err = c.finish(); err == nil {
					err = s.Do(name, args[:o.Args]...)
				}
			} else {
				err = c.option(o, args[:o.Args])
			}
			args = args[o.Args:]
		}
		if err != nil {
			return false, err
		}
	}
	if len(s.lists) > 0 {
		return false, fmt.Errorf("unbalanced parenthesis '(end of cli)'")
	}
	c.ListsFirst = false // The end of the line has the usual order.
	err := c.finish()
	s.sync()
	return false, err
}

// option puts an option in the list.
//
// Parameters:
//   - o: the option.
//   - args: its arguments.
func (c *collector) option(o *Option, args []string) error {
	c.changes = len(c.Images) > 0
	if known, err := c.Own(o, args); err != nil {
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
		if err := c.change(c.waiting, true); err != nil {
			return err
		}
	}
	c.changes = false
	if c.Collection.Read != nil {
		return c.Collection.Read(name)
	}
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
	return c.change(options, c.ListsFirst)
}

// change does options for the images that are there.
//
// Parameters:
//   - options: the options.
//   - listsFirst: do the operations for the full list before the operations for single images.
func (c *collector) change(options []instruction, listsFirst bool) error {
	order := [2]Flags{Setting | Each, Global | List}
	if listsFirst {
		order = [2]Flags{Setting | Global | List, Setting | Each}
	}
	for _, parts := range order {
		if err := c.repeat(options, parts); err != nil {
			return err
		}
	}
	return nil
}
