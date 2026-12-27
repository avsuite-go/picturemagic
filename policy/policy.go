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

// Changed: ported to Go from MagickCore/policy.c in ImageMagick 7.1.2-39.

// Package policy has the security rules and the resource limits of an administrator.
//
// The files have the format of ImageMagick. A rule can deny a format or a file, or it can set the highest value of a limit. See
// [Load] for the files, [Policy] for the rules, and [Resources] for the limits.
package policy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/glob"
)

// ErrDenied is the error for an operation that the rules do not permit.
var ErrDenied = errors.New("the security policy does not permit this operation")

// Rights has the operations that a rule permits.
type Rights uint8

// These are the operations. The value 0 permits nothing.
const (
	Read Rights = 1 << iota
	Write
	Execute
	All = Read | Write | Execute
)

// String returns the names of the operations, with a space after each name.
func (r Rights) String() string {
	var b strings.Builder
	for _, v := range []struct {
		right Rights
		name  string
	}{{Read, "Read "}, {Write, "Write "}, {Execute, "Execute "}} {
		if r&v.right != 0 {
			b.WriteString(v.name)
		}
	}
	if b.Len() == 0 {
		return "None "
	}
	return b.String()
}

// Domain is the group of objects for a rule.
type Domain uint8

// These are the domains. The program has no external programs, thus Delegate has no effect.
const (
	Undefined Domain = iota
	Cache
	Coder // The name of a file format.
	Delegate
	Filter // The name of an operation for the option -process.
	Module // The name of a group of file formats, such as PNM for PPM and PGM.
	Path   // The name of a file.
	Resource
	System
)

// domains has the names of the domains.
var domains = [...]string{"Undefined", "Cache", "Coder", "Delegate", "Filter", "Module", "Path", "Resource", "System"}

// String returns the name of the domain.
func (d Domain) String() string { return domains[d] }

// HasValue tells if the rules of the domain have a name and a value, and not rights.
func (d Domain) HasValue() bool { return d == Cache || d == Resource || d == System }

// Rule is one rule of a policy file.
type Rule struct {
	Domain  Domain
	Name    string // The name of a value, such as "width".
	Value   string
	Pattern string // The objects for the rights, such as "{PNG,GIF}".
	Rights  Rights
	Hidden  bool   // A list of the rules does not show this rule.
	Source  string // The name of the file.

	user bool // The rule is from a file of the user. It can only make the rules stricter.
}

// Policy has the rules in their order. The last rule that agrees has priority. A nil policy permits everything.
type Policy struct{ rules []Rule }

// Rules returns all rules.
func (p *Policy) Rules() []Rule {
	if p == nil {
		return nil
	}
	return p.rules
}

// Value returns the value with a name.
//
// Parameters:
//   - domain: the domain.
//   - name: the name, such as "width".
func (p *Policy) Value(domain Domain, name string) (string, bool) {
	return value(p.Rules(), domain, name)
}

// value returns the last value with a name in some rules. An empty value is no value.
func value(rules []Rule, domain Domain, name string) (string, bool) {
	text := ""
	for _, r := range rules {
		if r.Domain == domain && strings.EqualFold(r.Name, name) {
			text = r.Value
		}
	}
	return text, text != ""
}

// allows tells if the rules permit an operation. The rules of the user and the other rules must both permit it.
//
// Parameters:
//   - domain: the domain.
//   - name: the name of the rules, or an empty text for all rules.
//   - rights: the operations.
//   - agrees: tells if a pattern agrees with the object.
func (p *Policy) allows(domain Domain, name string, rights Rights, agrees func(pattern string) bool) bool {
	granted := [2]Rights{All, All}
	for _, r := range p.Rules() {
		if r.Domain != domain || r.Pattern == "" || name != "" && !strings.EqualFold(name, r.Name) || !agrees(r.Pattern) {
			continue
		}
		if r.user {
			granted[1] = r.Rights
		} else {
			granted[0] = r.Rights
		}
	}
	return rights&granted[0]&granted[1] == rights
}

// CheckFormat returns [ErrDenied] if the rules do not permit a file format.
//
// Parameters:
//   - rights: the operations, [Read] or [Write].
//   - name: the name of the format, such as "PPM".
//   - module: the name of its group, such as "PNM".
func (p *Policy) CheckFormat(rights Rights, name, module string) error {
	is := func(name string) func(string) bool {
		return func(pattern string) bool { return glob.Match(name, pattern) }
	}
	// In ImageMagick, a module must have both rights, because the program loads its reader and its writer together.
	if !p.allows(Coder, "", rights, is(name)) || !p.allows(Coder, "", rights, is(module)) ||
		!p.allows(Module, "", Read|Write, is(module)) {
		return fmt.Errorf("'%s': %w", name, ErrDenied)
	}
	return nil
}

// PermitsReferences tells if the rules permit that a drawing in the formats MVG and SVG reads other files.
func (p *Policy) PermitsReferences() bool {
	return p.allows(System, "svg", Read, func(pattern string) bool { return glob.Match("external-references", pattern) })
}

// CheckFilter returns [ErrDenied] if the rules do not permit an operation of the option -process.
//
// Parameters:
//   - name: the name of the operation, such as "analyze".
func (p *Policy) CheckFilter(name string) error {
	if !p.allows(Filter, "", Read, func(pattern string) bool { return glob.Match(name, pattern) }) {
		return fmt.Errorf("'%s': %w", name, ErrDenied)
	}
	return nil
}

// CheckPath returns [ErrDenied] if the rules do not permit a file. The function examines the name of the user and also the real
// name, which has no symbolic links.
//
// Parameters:
//   - rights: the operations, [Read] or [Write].
//   - path: the name. The name "-" is for the standard streams.
func (p *Policy) CheckPath(rights Rights, path string) error {
	if len(p.Rules()) == 0 {
		return nil
	}
	denied := fmt.Errorf("'%s': %w", path, ErrDenied)
	names, real := []string{path}, ""
	if path != "-" {
		directory, file := filepath.Split(path)
		if resolved, err := resolve(directory); err == nil {
			real = filepath.Join(resolved, file)
			names = append(names, resolved, real)
		}
		if resolved, err := resolve(path); err == nil {
			real = resolved
		} else if isLink(path) {
			return denied // It is not known where the program would write the file.
		}
	}
	is := func(names ...string) func(string) bool {
		return func(pattern string) bool {
			for _, name := range names {
				if name != "" && glob.Match(filepath.ToSlash(name), filepath.ToSlash(pattern)) {
					return true
				}
			}
			return false
		}
	}
	if !p.allows(Path, "", rights, is(names...)) || !p.allows(Path, "", rights, is(real)) {
		return denied
	}
	if hasLink(path) && !p.allows(System, "symlink", rights, func(pattern string) bool { return glob.Match("follow", pattern) }) {
		return denied
	}
	return nil
}

// resolve returns the full name of a file without symbolic links. An empty name is the current directory.
func resolve(path string) (string, error) {
	path, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

// isLink tells if a file is a symbolic link.
func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// hasLink tells if a file or one of the directories in its name is a symbolic link.
func hasLink(path string) bool {
	for i, c := range path {
		if i > 0 && os.IsPathSeparator(byte(c)) && isLink(path[:i]) {
			return true
		}
	}
	return isLink(path)
}
