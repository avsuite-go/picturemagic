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

package policy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// write makes a policy file in a new directory, and returns the directory.
//
// Parameters:
//   - rules: the elements of the file.
func write(t *testing.T, rules string) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, File), []byte("<policymap>"+rules+"</policymap>"), 0o644); err != nil {
		t.Fatal(err)
	}
	return directory
}

// load reads rules of the computer and of the user.
func load(t *testing.T, system, user string) *Policy {
	t.Helper()
	p, err := LoadFrom([]string{write(t, system)}, []string{write(t, user)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestUser makes sure that the rules of the user can only be stricter.
func TestUser(t *testing.T) {
	p := load(t, `<policy domain="resource" name="width" value="8KP"/><policy domain="resource" name="height" value="8KP"/>
		<policy domain="resource" name="throttle" value="5"/><policy domain="resource" name="disk" value="1GiB"/>
		<policy domain="system" name="max-profile-size" value="1MiB"/><policy domain="system" name="font" value="a"/>
		<policy domain="system" name="shred" value="2"/><policy domain="cache" name="memory-map" value="anonymous"/>
		<policy domain="filter" rights="none" pattern="ana*"/><policy domain="coder" rights="none" pattern="PS"/><policy domain="coder" rights="read" pattern="PNG"/>`,
		`<policy domain="resource" name="width" value="1KP"/><policy domain="resource" name="height" value="9KP"/>
		<policy domain="resource" name="throttle" value="3"/><policy domain="resource" name="disk"/>
		<policy domain="system" name="max-profile-size" value="2MiB"/><policy domain="system" name="font" value="b"/>
		<policy domain="system" name="shred" value="3"/><policy domain="cache" name="memory-map" value="x"/>
		<policy domain="system" name="new" value="c"/>
		<policy domain="coder" rights="all" pattern="*"/><policy domain="coder" rights="none" pattern="GIF"/>`)
	for _, test := range []struct {
		domain     Domain
		name, want string
	}{
		{Resource, "width", "1KP"}, {Resource, "Height", "8KP"}, {Resource, "throttle", "5"}, {Resource, "disk", "1GiB"},
		{System, "max-profile-size", "1MiB"}, {System, "font", "a"}, {System, "shred", "3"}, {System, "new", "c"},
		{Cache, "memory-map", "anonymous"}, {System, "width", ""},
	} {
		if got, found := p.Value(test.domain, test.name); got != test.want || found != (test.want != "") {
			t.Errorf("%v %s is %q", test.domain, test.name, got)
		}
	}
	for name, want := range map[string]Rights{"PS": 0, "PNG": Read, "GIF": 0, "BMP": Read | Write} {
		for _, right := range []Rights{Read, Write} {
			if err := p.CheckFormat(right, name, name); (err == nil) != (want&right != 0) {
				t.Errorf("%s with %vgives %v", name, right, err)
			}
		}
	}
	for name, want := range map[string]bool{"analyze": false, "other": true} {
		if err := p.CheckFilter(name); (err == nil) != want {
			t.Errorf("the operation %s gives %v", name, err)
		}
	}
	var none *Policy
	if err := errors.Join(none.CheckFormat(Read, "A", "A"), none.CheckPath(Write, "a")); err != nil {
		t.Error(err)
	}
}

// TestFiles examines files that include other files, and files with errors.
func TestFiles(t *testing.T) {
	other := write(t, `<policy domain="module" rights="!read,execute" pattern="A"/>`)
	p := load(t, `<include file="`+filepath.Join(other, File)+`"/>`, "")
	if r := p.Rules(); len(r) != 2 || r[0].Rights != Execute || r[0].Domain != Module || r[0].Source != filepath.Join(other, File) {
		t.Errorf("the rules are %+v", r)
	}
	for _, text := range []string{`<policy domain="x"/>`, `<policy rights="x"/>`, `<policy rights=""/>`, `<include file="nofile"/>`,
		`<include file="policy.xml"/>`, `<policy`, `<!-- <policy/>`} {
		if p, err := LoadFrom([]string{write(t, text)}, nil); err == nil {
			t.Errorf("%s gives the rules %+v", text, p.Rules())
		}
	}
	if p, err := LoadFrom([]string{t.TempDir(), ""}, nil); err != nil || len(p.Rules()) != 1 {
		t.Errorf("no file gives %+v, %v", p, err)
	}
}

// TestLinks makes sure that a symbolic link cannot get around a rule.
func TestLinks(t *testing.T) {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(d)
	if err := errors.Join(os.Mkdir("a", 0o755), os.Mkdir("b", 0o755), os.WriteFile("b/x", nil, 0o644)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Symlink("../b/x", "a/file"), os.Symlink("../b", "a/directory"), os.Symlink("../b/none", "a/loose")); err != nil {
		t.Skip(err)
	}
	p := load(t, `<policy domain="path" rights="none" pattern="*/b/*"/>`, "")
	for path, want := range map[string]bool{"a/y": true, "a": true, "b/x": false, "b/new": false, "a/file": false, "a/directory/x": false,
		"a/directory/new": false, "a/loose": false, "a/../b/x": false, "-": true, "a/directory": true} {
		if err := p.CheckPath(Write, path); (err == nil) != want {
			t.Errorf("%s gives %v", path, err)
		}
	}
}

// TestValues examines the texts for times.
func TestValues(t *testing.T) {
	for text, want := range map[string]int64{"90": 90, "2 hours": 7200, "3DAYS": 259200, "-1": 0, "unlimited": Unlimited, "1e30": Unlimited, "1.5 min": 1,
		"1.5 minutes": 90} {
		if got := Time.parse(text); got != want {
			t.Errorf("%s is %v", text, got)
		}
	}
	for v, want := range map[int64]string{0: "0 seconds", 90: "90 seconds", 120: "2 minutes", 604800: "1 weeks"} {
		if got := FormatTime(v); got != want {
			t.Errorf("%d is %s", v, got)
		}
	}
}

// TestResources examines the limits, their environment variables, and the time.
func TestResources(t *testing.T) {
	t.Setenv("MAGICK_LIST_LENGTH_LIMIT", "4")
	t.Setenv("MAGICK_WIDTH_LIMIT", "9KP")
	r := NewResources(load(t, `<policy domain="resource" name="width" value="8KP"/>`, ""))
	if r.Get(ListLength) != 4 || r.Get(Width) != 8000 {
		t.Errorf("the limits are %v", r.limits)
	}
	if errors.Is(r.CheckLength(3), ErrLimit) || !errors.Is(r.CheckLength(4), ErrLimit) {
		t.Error("the length of the list is not correct")
	}
	if err := r.CheckImage(1000, 1000, 12e6); err != nil {
		t.Error(err)
	}
	if err := r.CheckImage(1, 1, r.physical); !errors.Is(err, ErrLimit) {
		t.Errorf("an image as large as the memory gives %v", err)
	}
	if err := r.Parse(Time, "1 minute"); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckTime(); err != nil {
		t.Error(err)
	}
	r.start = time.Now().Add(-2 * time.Minute)
	if err := r.CheckImage(1, 1, 12); !errors.Is(err, ErrLimit) {
		t.Errorf("after the time limit, the error is %v", err)
	}
}

// TestReferences makes sure that a rule can prevent that a drawing reads other files.
func TestReferences(t *testing.T) {
	for pattern, want := range map[string]bool{"external-references": false, "external-*": false, "other": true} {
		text := `<policy domain="system" name="svg" rights="none" pattern="` + pattern + `"/>`
		if got := load(t, text, "").PermitsReferences(); got != want {
			t.Errorf("%s: the result is %v", text, got)
		}
	}
	var none *Policy
	if !none.PermitsReferences() {
		t.Error("no policy prevents references")
	}
}
