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

// Changed: ported to Go from utilities/magick.c, MagickWand/identify.c and MagickWand/mogrify.c in ImageMagick 7.1.2-39.

package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/format"
)

// Tool is a program with its own rules for the command line, such as "mogrify". The user gives its name as the first argument.
type Tool struct {
	Usage string // The help, without the information that is the same for all tools.
	// Run does the arguments after the name of the tool.
	Run func(s *Session, args []string) error
	// ErrorCode is the exit code for all errors. The value 0 selects the usual codes.
	ErrorCode int
}

// tools has the tools by their names.
var tools = map[string]*Tool{}

// RegisterTool adds a tool.
//
// Parameters:
//   - name: the name in small letters.
//   - t: the tool.
func RegisterTool(name string, t *Tool) { tools[name] = t }

// FindTool returns the tool with a name, or nil. The function ignores the case of the letters.
func FindTool(name string) *Tool { return tools[strings.ToLower(name)] }

// init registers the tools of this package, and the names of the tools that the port does not have yet.
func init() {
	for _, name := range []string{"animate", "composite", "conjure", "display", "import", "montage", "stream"} {
		if tools[name] == nil {
			RegisterTool(name, &Tool{Run: func(*Session, []string) error { return fmt.Errorf("the tool %s: %w", name, format.ErrUnsupported) }})
		}
	}
	RegisterTool("convert", &Tool{
		Usage: "Usage: picmagic convert [ {option} | {image} ... ] {output_image}\n",
		Run: func(s *Session, args []string) error {
			s.escapes = false
			return s.Run(args)
		},
	})
	RegisterTool("identify", &Tool{
		Usage: "Usage: picmagic identify [ {option} | {image} ... ]\n\nThe program shows information about the images. " +
			"An option changes the files after it.\n",
		Run: func(s *Session, args []string) error {
			s.silent = true
			return s.files(args, isIdentifyOption, func(string) error {
				for i, p := range s.Images {
					if err := s.identify(s.Stdout, p, i, len(s.Images)); err != nil {
						return err
					}
				}
				return nil
			})
		},
	})
	RegisterTool("mogrify", &Tool{
		Usage: "Usage: picmagic mogrify [ {option} | {image} ... ]\n\nThe program changes the images and writes them to the same files. " +
			"An option changes\nthe files after it. The option -path selects a different directory, and -format selects a different format.\n",
		Run: func(s *Session, args []string) error {
			return s.files(args, func(string) bool { return true }, s.rewrite)
		},
	})
}

// identifyOptions has the names of the options that the tool identify permits.
const identifyOptions = ` alpha antialias authenticate auto-orient cache channel clip clip-mask clip-path colorspace concurrent crop debug
 define density depth duration endian features format fuzz gamma grayscale green-primary help interlace interpolate limit list log
 mask matte moments monitor negate ping precision quiet regard-warnings respect-parentheses sampling-factor seed set size strip
 support unique units verbose version virtual-pixel `

// isIdentifyOption tells if the tool identify permits an option.
func isIdentifyOption(name string) bool {
	return slices.Contains(strings.Fields(identifyOptions), strings.ToLower(strings.TrimLeft(name, "+-")))
}

// instruction is one option with its arguments.
type instruction struct {
	*Option
	args []string
}

// files does the command line of a tool that works on one file after the other. All options before the name of a file change its
// images. A problem with one file does not stop the work on the subsequent files.
//
// Parameters:
//   - args: the arguments after the name of the tool.
//   - permitted: tells if the tool has an option.
//   - work: does the work on the images of one file. Its parameter is the argument for the file.
func (s *Session) files(args []string, permitted func(name string) bool, work func(file string) error) error {
	s.escapes = false
	var before []instruction
	var result error
	for len(args) > 0 {
		name := args[0]
		args = args[1:]
		if literal := name == "--" && len(args) > 0; literal || !isOption(name) {
			names := []string{name}
			if literal {
				names, args = args[:1], args[1:]
			} else if name == "(" || name == ")" {
				return fmt.Errorf("parentheses: %w", format.ErrUnsupported)
			} else {
				var err error
				if names, err = s.expandFiles(name); err != nil {
					return err
				}
			}
			for _, file := range names {
				if err := s.file(file, before, work); err != nil {
					s.show(err)
					result = ErrFailed
				}
			}
			continue
		}
		o := FindOption(name)
		switch {
		case o == nil || !permitted(name) || o.Flags&(Other|Special) != 0 && !strings.EqualFold(name, "-path"):
			return fmt.Errorf("unrecognized option '%s'", name)
		case len(args) < o.Args:
			return fmt.Errorf("missing required argument '%s'", name)
		case strings.EqualFold(name, "-list") || strings.EqualFold(name, "-version"):
			return s.Do(name, args[:o.Args]...)
		}
		before = append(before, instruction{o, args[:o.Args]})
		args = args[o.Args:]
	}
	return result
}

// file reads one file, changes its images and does the work of a tool on them.
//
// Parameters:
//   - name: the argument for the file.
//   - before: the options before the name.
//   - work: the work.
func (s *Session) file(name string, before []instruction, work func(file string) error) error {
	s.Images = nil
	if err := s.repeat(before, Setting); err != nil {
		return err
	}
	images, err := s.Read(name)
	if s.Images = images; len(images) == 0 {
		return err
	}
	if s.Verbose() {
		for _, p := range s.Images {
			p.Artifacts.Set("verbose", "true") // The long form of the information shows this value.
		}
	}
	// The operations for the full list are after all operations for single images. This is different from the usual command line.
	err = errors.Join(err, s.repeat(before, Setting|Each))
	if err == nil {
		err = s.repeat(before, Global|List)
	}
	if err != nil || len(s.Images) == 0 {
		return err
	}
	s.sync()
	return work(name)
}

// repeat does options again for the images of a new file.
//
// Parameters:
//   - options: the options.
//   - parts: the parts of the options to do.
func (s *Session) repeat(options []instruction, parts Flags) error {
	for _, i := range options {
		o := *i.Option
		if o.Flags&Other != 0 {
			s.Settings.Set(strings.ToLower(o.Name[1:]), i.args[0]) // This is -path.
			continue
		}
		if o.Flags &^= (Setting | Global | Each | List) &^ parts; o.Flags&(Setting|Global|Each|List) == 0 {
			continue
		}
		s.sync()
		if err := s.steps(&o, o.handler(), i.args); err != nil {
			return err
		}
	}
	return nil
}

// rewrite writes the images of a file to the same file. With the options -format and -path, it writes a different file.
//
// Parameters:
//   - name: the argument for the file.
func (s *Session) rewrite(name string) error {
	n := splitName(name)
	path := n.path
	if format.Find(n.prefix) == nil && n.prefix != "" && !exists(n.path) {
		n.prefix, path = "", name
	}
	if directory := s.Settings.Text("path"); directory != "" {
		path = directory + string(filepath.Separator) + filepath.Base(path)
	}
	selected := s.Settings.Text("format")
	if selected != "" && path != "-" {
		path = strings.TrimSuffix(path, "."+extension(path)) + "." + selected
	}
	prefix := n.prefix
	if prefix != "" && selected != "" {
		prefix = selected
	}
	old, err := os.Stat(path)
	if err != nil || path == "-" {
		if prefix != "" {
			path = prefix + ":" + path
		}
		return s.Write(s.Images, path)
	}
	// The file is there. The program replaces it only after the new file is complete.
	f := format.Find(prefix)
	if f == nil && prefix == "" {
		f = format.Find(selected)
	}
	if f == nil {
		f = format.Find(s.Images[0].Format)
	}
	if f == nil {
		return fmt.Errorf("no encode delegate for this image format '%s'", s.Images[0].Format)
	}
	if len(s.Images) > 1 && (f.Single || s.Settings.Text("adjoin") == "false") {
		return s.Write(s.Images, f.Name+":"+path)
	}
	return s.replace(numbered(s.Images), f, path, old)
}

// replace writes images to a temporary file, and gives it the name of a file that exists.
//
// Parameters:
//   - images: the images.
//   - f: the format.
//   - path: the name of the file.
//   - old: the information of the file.
func (s *Session) replace(images []*Picture, f *format.Format, path string, old os.FileInfo) error {
	if err := s.checkWrite(f, path); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*~")
	if err != nil {
		return fmt.Errorf("unable to open image '%s': %w", path, reason(err))
	}
	file.Close()
	temporary := file.Name()
	defer os.Remove(temporary) // If all is correct, this file is not there at the end.
	if err := createFile(temporary, func(w io.Writer) error { return s.encode(w, images, f) }); err != nil {
		return fmt.Errorf("'%s': %w", path, err)
	}
	if err := os.Chmod(temporary, old.Mode().Perm()); err != nil {
		return fmt.Errorf("unable to write file '%s': %w", path, reason(err))
	}
	if isTrue(s.Settings.Text("preserve-timestamp")) {
		if err := os.Chtimes(temporary, time.Time{}, old.ModTime()); err != nil {
			return fmt.Errorf("unable to write file '%s': %w", path, reason(err))
		}
	}
	if err := os.Rename(temporary, path); err != nil {
		return fmt.Errorf("unable to write file '%s': %w", path, reason(err))
	}
	if s.Verbose() {
		images[0].File = path
		fmt.Fprintln(s.Stdout, s.describe(images[0], 0, len(images)))
	}
	return nil
}
