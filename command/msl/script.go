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

// Changed: ported to Go from ProcessMSLScript, MSLStartElement and MSLEndElement in coders/msl.c in ImageMagick 7.1.2-39.

// Package msl does scripts in the Magick Scripting Language (MSL), and has the tool "conjure".
//
// A script is an XML file. An element such as <resize geometry="50%"/> does an operation on the image of the element <image> around it.
// Most operations use the options of the package command, thus a script and a command line give the same results.
package msl

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxDepth is the maximum number of elements that are open at the same time.
const maxDepth = 600

// prefix is the start of the name of a script.
const prefix = "msl:"

// syntaxCode is the exit code for a script that is not correct XML.
const syntaxCode = 16

// level is one element <image> that is open. The level 0 is the script.
type level struct {
	images   []*command.Picture
	settings command.Settings
	// values has the values that a script can use in its attributes. The element <get> adds values.
	values *command.Picture
	output string // The name of the last file that the script wrote.
}

// script is a script during its execution.
type script struct {
	*command.Session
	levels  []*level
	groups  []int // For each open element <group>, the number of levels before it.
	content strings.Builder
	depth   int
	result  error // The error for the end of the script.
}

// Run does a script. The function writes the messages about problems to stderr of the session, and then the result is
// [command.ErrFailed], or a [command.ExitError] without a text.
//
// After a problem, the script stops at the end of the line, as in ImageMagick.
//
// Parameters:
//   - s: the session. Its settings are the first values for the script.
//   - path: the name of the file, for the percent escapes.
//   - data: the contents of the file.
func Run(s *command.Session, path string, data []byte) error {
	_, err := run(s, path, data)
	return err
}

// run does the same as [Run]. It also returns an image with one pixel, which represents the script.
func run(s *command.Session, path string, data []byte) (*command.Picture, error) {
	base, err := raster.New(1, 1, raster.SRGB)
	if err != nil {
		return nil, err
	}
	values := &command.Picture{Image: base, Source: prefix + path, File: path, Format: "MSL", BaseWidth: 1, BaseHeight: 1}
	r := &script{Session: s, levels: []*level{{settings: s.Settings.Clone(), values: values}}}

	// A line end is a space, also in the text of an attribute.
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	d := xml.NewDecoder(bytes.NewReader(bytes.ReplaceAll(data, []byte("\n"), []byte(" "))))
	end := len(data)
	for started := false; ; {
		token, err := d.Token()
		_, start := token.(xml.StartElement)
		switch position := int(d.InputOffset()); {
		case position > end || err == io.EOF && started:
			return values, r.result
		case err == io.EOF:
			err = errors.New("the document is empty")
		case start && started && r.depth == 0:
			err = errors.New("extra content at the end of the document")
		case err == nil:
			started = started || start
			if problem := r.token(token); problem != nil {
				r.fail(problem)
				if i := bytes.IndexByte(data[position:], '\n'); i >= 0 {
					end = min(end, position+i)
				}
			}
			continue
		}
		r.fail(command.ExitError{Err: fmt.Errorf("'%s': %w", path, err), Code: syntaxCode})
		return values, r.result
	}
}

// fail shows a problem and keeps the result for the end of the script.
func (r *script) fail(err error) { r.result = failure(r.Session, r.result, err) }

// failure shows a problem, and returns the error for the end of the program. This error has no text, because the user already has
// the message.
//
// Parameters:
//   - s: the session.
//   - before: the error of the problems before this one, or nil.
//   - err: the new problem.
func failure(s *command.Session, before, err error) error {
	exit, special := errors.AsType[command.ExitError](err)
	if !errors.Is(err, command.ErrFailed) && !(special && exit.Err == nil) {
		fmt.Fprintf(s.Stderr, "%s: %v\n", command.Name, err)
	}
	switch {
	case special:
		return command.ExitError{Code: exit.Code}
	case before != nil:
		return before
	}
	return command.ErrFailed
}

// token does the work for one part of the XML file.
func (r *script) token(token xml.Token) error {
	switch t := token.(type) {
	case xml.StartElement:
		if r.depth++; r.depth > maxDepth {
			return fmt.Errorf("the elements are nested too deeply '%s'", t.Name.Local)
		}
		r.content.Reset()
		return r.start(strings.ToLower(t.Name.Local), t.Attr)
	case xml.CharData:
		r.content.Write(t)
	case xml.EndElement:
		r.depth--
		defer r.content.Reset()
		return r.end(strings.ToLower(t.Name.Local))
	}
	return nil
}

// top returns the element <image> that is open. Its number in r.levels is 0 if there is no such element.
func (r *script) top() *level { return r.levels[len(r.levels)-1] }

// push starts an element <image>. The new level has the settings of the level before it.
func (r *script) push() {
	old := r.top()
	r.levels = append(r.levels, &level{settings: old.settings.Clone(), values: old.values.Clone()})
}

// start does the operation of an element.
//
// Parameters:
//   - name: the name in small letters.
//   - attributes: the attributes of the file.
func (r *script) start(name string, attributes []xml.Attr) error {
	e, known := elements[name]
	if !known {
		return fmt.Errorf("unrecognized element '%s'", name)
	}
	if name == "image" {
		r.push()
	}
	c := &call{script: r, level: r.top(), name: name, settings: map[string]string{}}
	if len(c.images) == 0 && !e.free {
		return c.missing()
	}
	r.Settings = c.level.settings
	defer func() { r.Settings = r.levels[0].settings }()
	for _, a := range attributes {
		text := a.Value
		if !e.raw {
			var err error
			if text, err = r.Expand(c.values, text); err != nil {
				return err
			}
		}
		c.attributes = append(c.attributes, attribute{strings.ToLower(a.Name.Local), text})
	}
	return c.do(e)
}

// end does the work at the end of an element.
//
// Parameters:
//   - name: the name in small letters.
func (r *script) end(name string) error {
	l := r.top()
	switch name {
	case "comment", "label":
		if len(l.images) == 0 {
			return nil // The start of the element already gave the error.
		}
		p := l.images[0].Clone()
		p.Properties.Set(name, strings.TrimSpace(r.content.String()))
		l.images = slices.Clone(l.images)
		l.images[0] = p
	case "group":
		last := len(r.groups) - 1
		r.levels, r.groups = r.levels[:r.groups[last]], r.groups[:last]
	case "image":
		if len(r.groups) == 0 { // In a group, the images stay until the end of the group.
			r.levels = r.levels[:len(r.levels)-1]
		}
	}
	return nil
}
