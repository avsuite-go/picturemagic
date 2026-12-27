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

// Changed: ported to Go from MagickCore/policy.c and configure.c in ImageMagick 7.1.2-39.

package policy

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// File is the name of a policy file.
const File = "policy.xml"

// maxDepth is the maximum number of files that include each other.
const maxDepth = 100

// Load reads the policy files of the computer and of the user.
//
// The first files are in the directories of the environment variable MAGICK_CONFIGURE_PATH, and in the directories for
// ImageMagick 7 below /etc and /usr/local/etc. The files of the user are in the directory ImageMagick below $XDG_CONFIG_HOME and
// $HOME/.config. The files of the user can only make the rules stricter.
//
// An error in a file is an error of the function, because the file can have rules that deny an operation.
func Load() (*Policy, error) { return LoadFrom(Directories()) }

// Directories returns the directories for the configuration of the computer and of the user. Refer to [Load].
func Directories() (system, user []string) {
	system = filepath.SplitList(os.Getenv("MAGICK_CONFIGURE_PATH"))
	system = append(system, "/etc/ImageMagick-7", "/usr/local/etc/ImageMagick-7")
	for _, place := range []string{os.Getenv("XDG_CONFIG_HOME"), join(os.Getenv("HOME"), ".config")} {
		if place != "" {
			user = append(user, filepath.Join(place, "ImageMagick"))
		}
	}
	return system, user
}

// join adds a name to a directory. An empty directory stays empty.
func join(directory, name string) string {
	if directory == "" {
		return ""
	}
	return filepath.Join(directory, name)
}

// LoadFrom reads the policy files in some directories. A directory without a policy file is not an error.
//
// Parameters:
//   - system: the directories for the rules of the computer.
//   - user: the directories for the rules of the user.
func LoadFrom(system, user []string) (*Policy, error) {
	p := &Policy{}
	for i, directory := range slices.Concat(system, user) {
		path := join(directory, File)
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var rules []Rule
		if err == nil {
			rules, err = parse(data, path, 0)
		}
		if err != nil {
			return nil, fmt.Errorf("the policy file '%s': %w", path, err)
		}
		if i >= len(system) {
			rules = p.restrict(rules)
		}
		p.rules = append(p.rules, rules...)
	}
	p.rules = append(p.rules, Rule{Source: "[built-in]"})
	return p, nil
}

// parse reads the rules of a file.
//
// Parameters:
//   - data: the contents of the file.
//   - path: the name of the file.
//   - depth: the number of files that include this file.
func parse(data []byte, path string, depth int) ([]Rule, error) {
	if depth > maxDepth {
		return nil, errors.New("too many files include each other")
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var rules []Rule
	for {
		token, err := d.Token()
		if err == io.EOF {
			return rules, nil
		}
		if err != nil {
			return nil, err
		}
		element, found := token.(xml.StartElement)
		if !found {
			continue
		}
		switch strings.ToLower(element.Name.Local) {
		case "policy":
			r, err := newRule(element.Attr)
			if err != nil {
				return nil, err
			}
			r.Source = path
			rules = append(rules, r)
		case "include":
			more, err := include(element.Attr, path, depth)
			if err != nil {
				return nil, err
			}
			rules = append(rules, more...)
		}
	}
}

// include reads the rules of a file that a different file includes.
//
// Parameters:
//   - attributes: the attributes of the element. The attribute "file" has the name.
//   - path: the name of the file with the element. Other names are relative to it.
//   - depth: the number of files that include that file.
func include(attributes []xml.Attr, path string, depth int) ([]Rule, error) {
	var rules []Rule
	for _, a := range attributes {
		if !strings.EqualFold(a.Name.Local, "file") {
			continue
		}
		name := a.Value
		if !filepath.IsAbs(name) {
			name = filepath.Join(filepath.Dir(path), name)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		more, err := parse(data, name, depth+1)
		if err != nil {
			return nil, fmt.Errorf("'%s': %w", name, err)
		}
		rules = append(rules, more...)
	}
	return rules, nil
}

// newRule makes a rule from the attributes of an element.
func newRule(attributes []xml.Attr) (r Rule, err error) {
	for _, a := range attributes {
		switch strings.ToLower(a.Name.Local) {
		case "domain":
			i := slices.IndexFunc(domains[:], func(name string) bool { return strings.EqualFold(name, strings.TrimSpace(a.Value)) })
			if i < 0 {
				return r, fmt.Errorf("the domain '%s' is not known", a.Value)
			}
			r.Domain = Domain(i)
		case "name":
			r.Name = a.Value
		case "pattern":
			r.Pattern = a.Value
		case "value":
			r.Value = a.Value
		case "stealth":
			r.Hidden = slices.Contains([]string{"true", "on", "yes", "1"}, strings.ToLower(a.Value))
		case "rights":
			if r.Rights, err = parseRights(a.Value); err != nil {
				return r, err
			}
		}
	}
	return r, nil
}

// parseRights reads a list of rights, such as "read|write". The character "!" removes a right.
func parseRights(text string) (Rights, error) {
	names := map[string]Rights{"undefined": 0, "none": 0, "read": Read, "write": Write, "execute": Execute, "all": All}
	var rights Rights
	words := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("|, \t\r\n", r) })
	for _, word := range words {
		word, remove := strings.CutPrefix(strings.ToLower(word), "!")
		right, found := names[word]
		switch {
		case !found:
			return 0, fmt.Errorf("the right '%s' is not known", word)
		case remove:
			rights &^= right
		default:
			rights |= right
		}
	}
	if len(words) == 0 {
		return 0, errors.New("the list of the rights is empty")
	}
	return rights, nil
}

// restrict changes the rules of the user. A value that is not stricter than the value of the computer has no effect.
//
// Parameters:
//   - rules: the rules of the user.
func (p *Policy) restrict(rules []Rule) []Rule {
	for i := range rules {
		r := &rules[i]
		r.user = true
		if r.Name == "" {
			continue
		}
		if name := strings.ToLower(r.Name); name == "memory-map" || name == "pixel-cache-memory" {
			if !strings.EqualFold(r.Value, "anonymous") {
				r.Name = "" // This rule could only hide a stricter rule.
			}
			continue
		}
		current, found := p.Value(r.Domain, r.Name)
		if found && !isStricter(*r, current) {
			r.Value = current
		}
	}
	return rules
}

// isStricter tells if the value of a rule is a limit that is stricter than a different value, or equal to it.
//
// Parameters:
//   - r: the rule.
//   - current: the other value.
func isStricter(r Rule, current string) bool {
	if r.Value == "" {
		return false
	}
	name := strings.ToLower(r.Name)
	kind, known := FindLimit(name)
	switch r.Domain {
	case Resource:
		if !known {
			return false
		}
		if kind == Throttle {
			return kind.parse(r.Value) >= kind.parse(current)
		}
		return kind.parse(r.Value) <= kind.parse(current)
	case System:
		if name == "shred" {
			return number.ParseSize(r.Value) >= number.ParseSize(current)
		}
		limits := []string{"max-memory-request", "max-profile-count", "max-profile-size", "max-text-glyphs"}
		return slices.Contains(limits, name) && number.ParseSize(r.Value) <= number.ParseSize(current)
	}
	return false
}
