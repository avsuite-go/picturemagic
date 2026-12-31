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

// Changed: ported to Go from MagickCore/utility.c, image.c and geometry.c in ImageMagick 7.1.2-39.

package command

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/glob"
	"github.com/avsuite-go/picturemagic/policy"
	"github.com/avsuite-go/picturemagic/raster"
)

// fileName has the parts of a file argument, such as "png:dir/a.png[0-3]".
type fileName struct {
	prefix string // The name of the format before the colon, in capital letters. It can be empty.
	path   string // The name of the file, or a text for the formats that make images.
	part   string // The scenes or the geometry between the brackets.
}

// exists tells if there is a file with a name.
func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// scenePattern agrees with a list of scenes, such as "0,2-4" or "-1".
var scenePattern = regexp.MustCompile(`^[ ]*-?[0-9][-0-9, ]*$`)

// isScenes tells if a text is a list of scenes.
func isScenes(text string) bool { return scenePattern.MatchString(text) }

// splitName separates the parts of a file argument.
//
// Parameters:
//   - text: the argument.
func splitName(text string) fileName {
	n := fileName{path: text}
	if open := strings.LastIndexByte(text, '['); open >= 0 && len(text) > 2 && strings.HasSuffix(text, "]") {
		if part := text[open+1 : len(text)-1]; isScenes(part) || geometry.IsValid(part) {
			n.path, n.part = text[:open], part
		}
	}
	for i := 0; i < len(n.path); i++ {
		if strings.HasPrefix(n.path[i:], "%[") {
			end := strings.IndexByte(n.path[i:], ']')
			if end < 0 {
				break
			}
			i += end
			continue
		}
		if i > 0 && n.path[i] == ':' && !exists(n.path) { // A file can have a name with a colon.
			n.prefix, n.path = strings.ToUpper(n.path[:i]), n.path[i+1:]
			break
		}
	}
	return n
}

// extension returns the text after the last point in the name of a file, without the point.
func extension(path string) string {
	name := filepath.Base(path)
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		return name[i+1:]
	}
	return ""
}

// formatName returns the name that tells the format of a file. It is the extension before a compression, such as "svg" for
// "a.svg.gz".
func formatName(path string) string {
	e := extension(path)
	if slices.Contains([]string{"bz2", "gz", "svgz", "wmz", "z"}, strings.ToLower(e)) {
		if inner := extension(strings.TrimSuffix(path, "."+e)); inner != "" {
			return inner
		}
	}
	return e
}

// find returns the format of a file argument, and the name of the file. The third result tells that the user gave the name of the
// format before a colon.
//
// Parameters:
//   - text: the argument.
func (n fileName) find(text string) (f *format.Format, path string, explicit bool) {
	path = n.path
	if n.prefix != "" {
		if f = format.Find(n.prefix); f != nil {
			return f, path, true
		}
		path = text
	}
	if f = format.Find(formatName(path)); f != nil && f.PrefixOnly {
		f = nil
	}
	return f, path, false
}

// numberPattern agrees with the places for the number of a scene, such as "%03d".
var numberPattern = regexp.MustCompile(`^%[0-9]*[dox]`)

// fillName replaces the special parts of a file name: "%d", "%o" and "%x" with a number, and "%[NAME]" with a value.
//
// Parameters:
//   - p: the image for the values, or nil.
//   - text: the name.
//   - number: the number of the scene.
func (s *Session) fillName(p *Picture, text string, number int) string {
	if v, _ := s.registry.Get("filename:literal"); isTrue(v) || isTrue(s.policyValue("filename:literal")) {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		rest := text[i:]
		if strings.HasPrefix(rest, "%%") {
			b.WriteByte('%')
			i++
			continue
		}
		if pattern := numberPattern.FindString(rest); pattern != "" {
			b.WriteString(formatNumber(pattern, number))
			i += len(pattern) - 1
			continue
		}
		if name, _, closed := strings.Cut(strings.TrimPrefix(rest, "%["), "]"); closed && strings.HasPrefix(rest, "%[") {
			if value, found := s.fileValue(p, name); found {
				b.WriteString(value)
				i += len(name) + 2
				continue
			}
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

// FillScene replaces the part "%d" in the name of a file with a number.
//
// Parameters:
//   - name: the file argument.
//   - number: the number of the scene.
func (s *Session) FillScene(name string, number int) string { return s.fillName(nil, name, number) }

// formatNumber writes a number with a pattern such as "%03d".
func formatNumber(pattern string, number int) string {
	digits := pattern[1 : len(pattern)-1]
	base := map[byte]int{'d': 10, 'o': 8, 'x': 16}[pattern[len(pattern)-1]]
	text := strconv.FormatInt(int64(number), base)
	width, _ := strconv.Atoi(digits)
	fill := " "
	if strings.HasPrefix(digits, "0") {
		fill = "0"
	}
	return strings.Repeat(fill, max(min(width, 4096)-len(text), 0)) + text
}

// fileValue returns the value for "%[NAME]" in a file name.
//
// Parameters:
//   - p: the image, or nil.
//   - name: the name of a property, of a value from -set, or of a setting.
func (s *Session) fileValue(p *Picture, name string) (string, bool) {
	tables := []*raster.Properties{&s.Settings.Properties}
	if p != nil {
		tables = []*raster.Properties{&p.Properties, &p.Artifacts, &s.Settings.Properties}
	}
	for _, t := range tables {
		if v, found := t.Get(name); found {
			return v, true
		}
	}
	return "", false
}

// expandFiles returns the files for a pattern such as "*.png", or for a list of files such as "@list.txt". If there are no such
// files, the result is the argument.
//
// Parameters:
//   - text: the argument.
func (s *Session) expandFiles(text string) ([]string, error) {
	if text == "" || exists(text) || text[0] == '"' || text[0] == '\'' {
		return []string{text}, nil
	}
	if name, found := strings.CutPrefix(text, "@"); found {
		data, err := s.ReadList(name)
		if errors.Is(err, policy.ErrDenied) {
			return nil, err
		}
		if files := splitWords(string(data)); len(files) > 0 {
			return files, nil
		}
		return []string{text}, nil
	}
	n := splitName(text)
	directory, pattern := filepath.Split(n.path)
	if slices.Contains([]string{"CAPTION", "LABEL", "PANGO", "VID"}, n.prefix) || !isGlob(pattern) {
		return []string{text}, nil
	}
	place := directory
	if place == "" {
		place = "."
	}
	entries, _ := os.ReadDir(place)
	var files []string
	for _, e := range entries {
		if !glob.Match(e.Name(), pattern) {
			continue
		}
		name := directory + e.Name()
		if info, err := os.Stat(name); err != nil || info.IsDir() {
			continue
		}
		switch {
		case n.prefix != "":
			name = n.prefix + ":" + name
		case directory == "" && strings.HasPrefix(name, "-"):
			name = "./" + name
		}
		if n.part != "" {
			name += "[" + n.part + "]"
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return []string{text}, nil
	}
	slices.SortStableFunc(files, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return files, nil
}

// splitWords separates a text at its spaces. Words between quotation marks can have spaces.
func splitWords(text string) []string {
	var words []string
	for {
		text = strings.TrimLeft(text, " \t\r\n")
		if text == "" {
			return words
		}
		if quote := text[0]; quote == '"' || quote == '\'' {
			word, rest, _ := strings.Cut(text[1:], string(quote))
			words, text = append(words, word), rest
			continue
		}
		end := strings.IndexAny(text, " \t\r\n")
		if end < 0 {
			end = len(text)
		}
		words, text = append(words, text[:end]), text[end:]
	}
}
