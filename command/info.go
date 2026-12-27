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

// Changed: ported to Go from the functions List… of MagickCore in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
)

// Usage is the short help of the program.
const Usage = `Usage: picmagic [ {option} | {image} ... ] {output_image}
       picmagic -version | -list {list}

The program does the options in their order. Read the images before you change them.
`

// init registers the options that show information about the program.
func init() {
	Register("noop", Handler{Run: func(*Call) error { return nil }})
	Register("version", Handler{Run: func(c *Call) error {
		_, err := fmt.Fprintln(c.Stdout, "Version:", Version)
		return err
	}})
	Register("list", Handler{Run: func(c *Call) error {
		name, known := MatchName("list", c.Arg())
		if !known {
			return fmt.Errorf("unrecognized list type '%s' '%s'", c.Option.Name, c.Arg())
		}
		return c.writeList(name)
	}})
}

// lists has the lists that have more than names.
var lists = map[string]func(*Session){
	"format": output(listFormats), "color": output(listColors), "pagesize": output(listPapers), "command": output(listOptions),
	"font": output(listFonts), "policy": listPolicy, "resource": listResources, "threshold": output(listPatterns),
}

// output changes a function that writes a list to a function for a session.
func output(list func(io.Writer)) func(*Session) { return func(s *Session) { list(s.Stdout) } }

// rule is the line below the titles of a list.
var rule = strings.Repeat("-", 79)

// writeList writes one of the lists of the option -list.
//
// Parameters:
//   - name: the name of the list.
func (s *Session) writeList(name string) error {
	name = strings.ToLower(name)
	if list := lists[name]; list != nil {
		list(s)
		return nil
	}
	names := Names(name)
	if names == nil {
		return fmt.Errorf("the list '%s': %w", name, format.ErrUnsupported)
	}
	_, err := fmt.Fprintln(s.Stdout, strings.Join(names, "\n"))
	return err
}

// listFormats writes the formats, and tells if the program can read and write them.
func listFormats(w io.Writer) {
	mark := func(yes bool, c string) string {
		if yes {
			return c
		}
		return "-"
	}
	fmt.Fprintf(w, "   Format  Mode  Description\n%s\n", rule)
	for _, f := range format.All() {
		if f.Hidden {
			continue
		}
		mode := mark(f.CanRead(), "r") + mark(f.Encode != nil, "w") + mark(!f.Single, "+")
		fmt.Fprintf(w, "%9s  %s   %s\n", f.Name, mode, f.Description)
	}
	fmt.Fprint(w, "\nr read support\nw write support\n+ support for multiple images\n")
}

// listPatterns writes the names of the patterns for the option -ordered-dither.
func listPatterns(w io.Writer) {
	fmt.Fprintf(w, "\n   Threshold Maps for Ordered Dither Operations\n\nPath: [built-in]\n\n%-16s %-12s %s\n%s\n",
		"Map", "Alias", "Description", rule[:52])
	for _, p := range colors.Patterns() {
		fmt.Fprintf(w, "%-16s %-12s %s\n", p.Name, p.Alias, p.Description)
	}
}

// listColors writes the names and the values of the colors.
func listColors(w io.Writer) {
	fmt.Fprintf(w, "\nPath: [built-in]\n\nName                  Color                                         Compliance\n%s\n", rule)
	for c := range colors.All() {
		fmt.Fprintf(w, "%-21s %-45s ", c.Name, c.Function(6))
		for _, s := range []struct {
			standard colors.Standard
			name     string
		}{{colors.SVG, "SVG"}, {colors.X11, "X11"}, {colors.XPM, "XPM"}} {
			if c.Standards&s.standard != 0 {
				fmt.Fprint(w, s.name, " ")
			}
		}
		fmt.Fprintln(w)
	}
}

// listPapers writes the names and the sizes of papers.
func listPapers(w io.Writer) {
	fmt.Fprint(w, "\nPagesize    Geometry \n---------------------\n")
	for name, size := range geometry.Papers() {
		fmt.Fprintf(w, "%-11s %s\n", name, size)
	}
}

// listOptions writes the names of the options.
func listOptions(w io.Writer) {
	for _, o := range options() {
		if o.Flags&Hidden == 0 {
			fmt.Fprintln(w, o.Name)
		}
	}
}
