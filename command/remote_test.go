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

package command

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/policy"
)

// TestRemote reads files from a local server and by their address.
func TestRemote(t *testing.T) {
	const image = "P2 2 1 9 3 6 "
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.pgm":
			_, _ = io.WriteString(w, image)
		case "/other":
			http.Redirect(w, r, "/a.pgm", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Chdir(t.TempDir())
	if err := os.WriteFile("b.pgm", []byte(image), 0o600); err != nil {
		t.Fatal(err)
	}
	absolute, err := filepath.Abs("b.pgm")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		server.URL + "/a.pgm":                          "a.pgm PGM 2x1 13B",
		server.URL + "/a.pgm[0]":                       "a.pgm PGM 2x1 13B",
		server.URL + "/other?x=%20d":                   "other?x=%20d PGM 2x1 13B",
		"file:b.pgm":                                   "b.pgm PGM 2x1 13B",
		"file://" + filepath.ToSlash(absolute):         "b.pgm PGM 2x1 13B",
		server.URL + "/nothing.pgm":                    "",
		"http://127.0.0.1:0/a.pgm":                     "",
		"ftp" + strings.TrimPrefix(server.URL, "http"): "",
	} {
		out, _, err := do(t, name, "-format", "%f %m %wx%h %b", "info:-")
		if out != want || (err == nil) != (want != "") {
			t.Errorf("%s: the result is %q and %v", name, out, err)
		}
	}

	s := NewSession(nil, io.Discard, io.Discard)
	if _, err := s.open(server.URL + "/a.pgm"); !errors.Is(err, errNested) {
		t.Errorf("a file with an address gives %v", err)
	}
	s.Resources.Set(policy.Memory, 12)
	if _, err := s.Read(server.URL + "/a.pgm"); !errors.Is(err, policy.ErrLimit) {
		t.Errorf("a file that is too large gives %v", err)
	}
	rules := `<policymap><policy domain="coder" rights="none" pattern="HTTP"/></policymap>`
	if err := os.WriteFile(policy.File, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Policy, err = policy.LoadFrom([]string{"."}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(server.URL + "/a.pgm"); !errors.Is(err, policy.ErrDenied) {
		t.Errorf("a forbidden address gives %v", err)
	}
}
