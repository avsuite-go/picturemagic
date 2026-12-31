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

// Changed: ported to Go from coders/url.c in ImageMagick 7.1.2-39. This port reads the internet itself, and does not start curl.

package command

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/policy"
)

// urlGroup is the name of the group of the formats that read a file from an address, such as "https://host/a.png".
const urlGroup = "URL"

// errNested tells that a file has the address of a different file. Such a file could read data from the network of the user.
var errNested = errors.New("a file cannot read a file from the internet")

func init() {
	for _, name := range []string{"HTTP", "HTTPS", "FILE", "FTP"} {
		// The session does the work, because it has the limits. Thus the formats have no functions.
		f := &format.Format{Name: name, Module: urlGroup, Description: "Uniform Resource Locator (" + strings.ToLower(name) + "://)",
			PrefixOnly: true, Hidden: true, Outside: "r"}
		if name == "FTP" { // This is also so in ImageMagick, but not on Windows.
			f.Outside = ""
		}
		format.Register(f)
	}
}

// client gets files from the internet. There is no limit for the full time, because a large file can be slow.
var client = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = time.Minute
	return &http.Client{Transport: t}
}()

// isRemote tells if a file argument is an address of the internet.
func isRemote(name string) bool {
	prefix, rest, _ := strings.Cut(name, ":")
	return (strings.EqualFold(prefix, "http") || strings.EqualFold(prefix, "https")) && strings.HasPrefix(rest, "//")
}

// remoteName returns the name of the file at an address, without the parameters of the address.
//
// Parameters:
//   - address: the address.
func remoteName(address string) string {
	if u, err := url.Parse(address); err == nil {
		return path.Base(u.Path)
	}
	return ""
}

// address returns the function that reads the file at an address, and the name of the file.
//
// Parameters:
//   - scheme: the start of the address, such as "HTTP". It is the name of a format.
//   - name: the remaining part of the address without the colon.
func (s *Session) address(scheme, name string) (load func(name string) ([]byte, fileInfo, error), file string, err error) {
	switch scheme {
	case "FILE":
		return s.load, strings.TrimPrefix(name, "//"), nil
	case "FTP":
		return nil, "", fmt.Errorf("no decode delegate for this image format '%s'", scheme)
	}
	return func(name string) ([]byte, fileInfo, error) { return s.download(strings.ToLower(scheme) + ":" + name) }, name, nil
}

// download returns the file at an address. The limit "memory" is also for the size of the file.
//
// Parameters:
//   - address: the address.
func (s *Session) download(address string) (data []byte, info fileInfo, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("unable to open image '%s': %w", address, err)
		}
	}()
	if s.depth > 0 {
		return nil, info, errNested
	}
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, info, err
	}
	request.Header.Set("User-Agent", "PictureMagic")
	response, err := client.Do(request)
	if err != nil {
		return nil, info, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, info, errors.New(response.Status)
	}
	limit := min(s.Resources.Get(policy.Memory), policy.Unlimited-1)
	if data, err = io.ReadAll(io.LimitReader(response.Body, limit+1)); err != nil {
		return nil, info, err
	}
	if int64(len(data)) > limit {
		return nil, info, policy.ErrLimit
	}
	info = fileInfo{size: int64(len(data)), modified: time.Now()}
	if t, err := http.ParseTime(response.Header.Get("Last-Modified")); err == nil {
		info.modified = t
	}
	return data, info, nil
}
