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

// Changed: ported to Go from coders/pdf.c in ImageMagick 7.1.2-39.

package pdf

import (
	_ "embed" // For the variable description.
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/avsuite-go/picturemagic/format/internal/page"
	"github.com/avsuite-go/picturemagic/internal/filetime"
)

const (
	website     = "https://imagemagick.org" // The usual author and creator of a document.
	longestText = 4095                      // The largest number of bytes of the description.
)

// description is the pattern for the description of a document. The names in braces are the places for the values.
//
//go:embed description.xml
var description string

// metadata adds the description of the document in the language XMP. PDF/A needs it.
func (d *writer) metadata() {
	created, modified := d.times()
	text := strings.NewReplacer(
		"{created}", stamp(created), "{modified}", stamp(modified), "{now}", stamp(filetime.Now()),
		"{creator}", xmlText(d.define("creator", website)), "{title}", xmlText(d.title()),
		"{producer}", xmlText(d.define("producer", website)), "{keywords}", xmlText(d.define("keywords", "")),
	).Replace(description)
	text = text[:min(len(text), longestText)]
	d.begin()
	d.print("<<\n/Subtype /XML\n/Length %d\n/Type /Metadata\n>>\nstream\n%s\nendstream\nendobj\n", len(text), text)
}

// information adds the object with the title, the author and the dates of the document, and returns its number.
func (d *writer) information() int {
	number := d.begin()
	d.WriteString("<<\n")
	for _, v := range []struct{ key, value string }{
		{"Title", d.title()}, {"Author", d.define("author", website)}, {"Creator", d.define("creator", website)},
		{"Producer", d.define("producer", website)}, {"Subject", d.define("subject", "")}, {"Keywords", d.define("keywords", "")},
	} {
		switch {
		case v.value == "":
		case d.archive:
			d.print("/%s (%s)\n", v.key, page.Escape(v.value, 0))
		default:
			d.print("/%s <FEFF%s>\n", v.key, utf16Hex(v.value))
		}
	}
	created, modified := d.times()
	const layout = "20060102150405"
	d.print("/CreationDate (D:%s)\n/ModDate (D:%s)\n>>\nendobj\n", created.Format(layout), modified.Format(layout))
	return number
}

// title returns the title of the document. The usual title is the name of the file.
func (d *writer) title() string {
	name := filepath.Base(d.options.Path)
	if d.options.Path == "" {
		name = ""
	}
	return d.define("title", strings.TrimSuffix(name, filepath.Ext(name)))
}

// times returns the time when the document was made and the time of its last change, from the settings or from the clock.
func (d *writer) times() (created, modified time.Time) {
	get := func(name string) time.Time {
		if seconds, err := strconv.ParseFloat(d.define(name, ""), 64); err == nil && seconds > 0 {
			return time.Unix(int64(seconds), 0).UTC()
		}
		return filetime.Now()
	}
	return get("create-epoch"), get("modify-epoch")
}

// stamp returns a time as text for the description.
func stamp(t time.Time) string { return t.Format("2006-01-02T15:04:05") + "+00:00" }

// xmlText replaces the characters with a special function in XML.
var xmlText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace

// utf16Hex returns the characters of a text as numbers with 16 bits, in hexadecimal digits. If the text has a character that does not
// fit in 16 bits or that is not correct, each byte is a character. ImageMagick then loses the last byte.
//
// Parameters:
//   - text: the text.
func utf16Hex(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r == utf8.RuneError || r > 0xffff {
			b.Reset()
			for i := range len(text) - 1 {
				fmt.Fprintf(&b, "%04X", text[i])
			}
			break
		}
		fmt.Fprintf(&b, "%04X", r)
	}
	return b.String()
}
