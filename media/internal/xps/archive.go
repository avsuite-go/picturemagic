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

package xps

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
)

// These are the limits for the parts of a file.
const (
	maxPart  = 1 << 29 // The largest number of bytes of a part.
	maxTotal = 1 << 31 // The largest number of bytes of all parts that the reader decompresses.
)

// ErrSize is the error for a file that needs too much memory.
var ErrSize = errors.New("XPS: the file is too large")

// archive is the ZIP file with the parts of the document.
type archive struct {
	files map[string][]*zip.File // The pieces of each part. The names do not have capital letters.
	total uint64                 // The number of bytes that the reader decompressed.
}

// openArchive reads the list of the parts.
func openArchive(data []byte) (*archive, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	a := &archive{files: map[string][]*zip.File{}}
	for _, f := range z.File {
		name := partName("/", f.Name)
		// A part can have many pieces with names such as "page.xml/[0].piece" and "page.xml/[1].last.piece". They are in the correct order.
		if at := strings.LastIndex(name, "/["); at > 0 && strings.HasSuffix(name, ".piece") {
			name = name[:at]
		}
		a.files[name] = append(a.files[name], f)
	}
	return a, nil
}

// partName returns the full name of a part, in the form of the list.
//
// Parameters:
//   - base: the name of the part that refers to it.
//   - reference: its name. It can be relative.
func partName(base, reference string) string {
	if text, err := url.PathUnescape(reference); err == nil {
		reference = text
	}
	if !strings.HasPrefix(reference, "/") {
		reference = path.Dir(base) + "/" + reference
	}
	return strings.ToLower(path.Clean(reference))
}

// read returns the contents of a part.
//
// Parameters:
//   - name: the full name.
func (a *archive) read(name string) ([]byte, error) {
	pieces := a.files[name]
	if len(pieces) == 0 {
		return nil, fmt.Errorf("XPS: the part %q is missing", name)
	}
	var b bytes.Buffer
	for _, f := range pieces {
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		n, err := io.Copy(&b, io.LimitReader(r, maxPart+1-int64(b.Len())))
		r.Close()
		a.total += uint64(n)
		if err != nil {
			return nil, err
		}
		if b.Len() > maxPart || a.total > maxTotal {
			return nil, ErrSize
		}
	}
	return b.Bytes(), nil
}

// markup reads a part that contains XML.
//
// Parameters:
//   - name: the full name.
func (a *archive) markup(name string) (*node, error) {
	data, err := a.read(name)
	if err != nil {
		return nil, err
	}
	n, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("XPS: %s: %w", name, err)
	}
	return n, nil
}

// pages returns the names of the pages in their order.
func (a *archive) pages() ([]string, error) {
	relations, err := a.markup("/_rels/.rels")
	if err != nil {
		return nil, err
	}
	var list []string
	for _, r := range relations.children {
		// The formats XPS and OpenXPS have different addresses with the same end.
		if !strings.HasSuffix(strings.ToLower(r.values["Type"]), "/fixedrepresentation") {
			continue
		}
		sequence := partName("/", r.values["Target"])
		documents, err := a.markup(sequence)
		if err != nil {
			return nil, err
		}
		for _, d := range documents.find("DocumentReference") {
			name := partName(sequence, d.values["Source"])
			document, err := a.markup(name)
			if err != nil {
				return nil, err
			}
			for _, p := range document.find("PageContent") {
				list = append(list, partName(name, p.values["Source"]))
			}
		}
	}
	if len(list) == 0 {
		return nil, errors.New("XPS: the file has no pages")
	}
	return list, nil
}
