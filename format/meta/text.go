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

// Changed: ported to Go from parse8BIM, parse8BIMW, convertHTMLcodes and format8BIM in coders/meta.c, and from Tokenizer in
// MagickCore/token.c in ImageMagick 7.1.2-39.

package meta

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"iter"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the numbers of parts of a profile of Photoshop.
const (
	iptcResource      = 0x0404
	thumbnailResource = 0x0409
)

// signature is at the start of each part of a profile of Photoshop.
const signature = "8BIM"

// writeResources returns the profile of Photoshop as text, with one line for each part and for each IPTC record. There is no line for
// a small copy of the image.
func writeResources(m *raster.Image) ([]byte, error) {
	data, err := stored("8bim")(m)
	if err != nil {
		return nil, err
	}
	var text []byte
	for at := 0; at < len(data); {
		if data[at] != signature[0] {
			at++
			continue
		}
		if at+3 >= len(data) {
			break
		}
		if string(data[at:at+4]) != signature {
			at += 3 // The last of the four bytes can be the start of the signature.
			continue
		}
		part, next, correct := readResource(data, at+4)
		if !correct {
			break
		}
		if at = next; part.number != thumbnailResource {
			text = part.append(text)
		}
	}
	return text, nil
}

// resource is a part of a profile of Photoshop.
type resource struct {
	number   int
	name     []byte
	contents []byte
}

// readResource reads one part.
//
// Parameters:
//   - data: the profile.
//   - at: the position after the signature.
//
// The results are the part, the position after it, and false if the part is damaged.
func readResource(data []byte, at int) (r resource, next int, correct bool) {
	if at+3 > len(data) {
		return r, at, false
	}
	r.number = int(binary.BigEndian.Uint16(data[at:]))
	at += 3
	length := int(data[at-1])
	if r.number > 0x7fff || at+(length|1) > len(data) {
		return r, at, false
	}
	r.name, _, _ = bytes.Cut(data[at:at+length], []byte{0})
	at += length | 1
	if at+4 > len(data) { // ImageMagick uses the size 0 if the size is not complete.
		return r, len(data), true
	}
	size := int(binary.BigEndian.Uint32(data[at:]))
	if at += 4; size > len(data)-at {
		return r, at, false
	}
	r.contents = data[at : at+size]
	return r, at + size, true
}

// append adds the lines for the part to a text.
func (r *resource) append(text []byte) []byte {
	text = fmt.Appendf(text, "%s#%d", signature, r.number)
	if len(r.name) > 0 {
		text = append(append(text, '#'), r.name...)
	}
	text = append(text, '=')
	if r.number == iptcResource {
		return appendRecords(appendQuoted(text, []byte("IPTC")), r.contents)
	}
	return appendQuoted(text, r.contents)
}

// readText makes a profile of Photoshop from lines such as `8BIM#1061#name="value"` for a part, and `2#80#Byline="value"` for an IPTC
// record. The records belong to the part before them, which must have the number of the part for IPTC.
func readText(data []byte, _ *format.DecodeOptions) (string, []byte, error) {
	return readLines(bytes.SplitSeq(data, []byte{'\n'}))
}

// readWideText is the same as [readText] for characters of 16 bits. It uses only the low 8 bits of each character.
func readWideText(data []byte, _ *format.DecodeOptions) (string, []byte, error) {
	return readLines(func(yield func([]byte) bool) {
		var line []byte
		for ; len(data) >= 2; data = data[2:] {
			switch c := binary.LittleEndian.Uint16(data); c {
			case '\n', 0xffff: // ImageMagick uses the second character for errors, thus it is also the end of a line.
				if !yield(line) {
					return
				}
				line = nil
			default:
				line = append(line, byte(c))
			}
		}
		yield(line)
	})
}

// readLines makes a profile of Photoshop from the lines of a text.
func readLines(lines iter.Seq[[]byte]) (string, []byte, error) {
	b := builder{start: -1}
	for line := range lines {
		if len(line) == 0 { // As in ImageMagick, this is the end of the text.
			break
		}
		b.line(line)
	}
	b.finish()
	if len(b.profile) == 0 {
		return "", nil, fmt.Errorf("%w: there is no part of a profile", format.ErrCorrupt)
	}
	b.even()
	return "8bim", b.profile, nil
}

// partDataset is the dataset of a line for a part of the profile.
const partDataset = 255

// builder makes a profile of Photoshop from lines of text.
type builder struct {
	profile []byte
	start   int // The position after the size of an open part for IPTC records, or a negative number.

	// A line without these values uses those of the line before it.
	dataset byte // The dataset of an IPTC record, or [partDataset].
	number  uint32
}

// line adds the part or the record of one line.
//
// Parameters:
//   - line: the line, which is not empty.
func (b *builder) line(line []byte) {
	line, _, _ = bytes.Cut(line, []byte{0})
	var name []byte
	at := 0
	for column := 0; column < 2; column++ {
		word, next, found := cutWord(line, at)
		if !found {
			return
		}
		if at = next; column == 0 {
			name = b.key(word)
			continue
		}
		value := decodeCodes(bytes.Clone(word))
		if b.dataset == partDataset {
			b.addPart(name, value)
		} else if len(value) <= 0x7fff {
			b.profile = binary.BigEndian.AppendUint16(append(b.profile, iptcMark, b.dataset, byte(b.number)), uint16(len(value)))
			b.profile = append(b.profile, value...)
		}
	}
}

// key reads the text before the value, such as "2#80#Byline". It returns the name.
func (b *builder) key(text []byte) (name []byte) {
	if len(text) == 0 {
		return nil
	}
	for i, field := range bytes.Split(bytes.TrimSuffix(text, []byte{'#'}), []byte{'#'}) {
		switch i {
		case 0:
			if b.dataset = byte(integer(string(field))); string(field) == signature {
				b.dataset = partDataset
			}
		case 1:
			b.number = uint32(max(integer(string(field)), 0))
		case 2:
			name = field
		}
	}
	return name
}

// addPart adds a part of a profile of Photoshop. A part for IPTC records does not use the value.
//
// Parameters:
//   - name: the name of the part.
//   - value: its contents.
func (b *builder) addPart(name, value []byte) {
	b.finish()
	b.even()
	b.profile = binary.BigEndian.AppendUint16(append(b.profile, signature...), uint16(b.number))
	length := byte(len(name)) // As in ImageMagick, a name with more than 255 bytes loses its end.
	b.profile = append(append(b.profile, length), name[:length]...)
	if length&1 == 0 {
		b.profile = append(b.profile, 0)
	}
	if b.number == iptcResource {
		b.profile = append(b.profile, 0, 0, 0, 0)
		b.start = len(b.profile)
		return
	}
	b.profile = binary.BigEndian.AppendUint32(b.profile, uint32(len(value)))
	b.profile = append(b.profile, value...)
	b.even()
}

// even makes the number of bytes even.
func (b *builder) even() {
	if len(b.profile)&1 != 0 {
		b.profile = append(b.profile, 0)
	}
}

// finish writes the size of an open part for IPTC records.
func (b *builder) finish() {
	if b.start >= 0 {
		binary.BigEndian.PutUint32(b.profile[b.start-4:], uint32(len(b.profile)-b.start))
		b.start = -1
	}
}

// cutWord returns the subsequent word of a line. A word ends before a quotation mark, after a word between quotation marks, and at the
// character "=".
//
// Parameters:
//   - line: the line.
//   - at: the position of the word.
//
// The results are the word, the position of the subsequent word, and false at the end of the line.
func cutWord(line []byte, at int) (word []byte, next int, found bool) {
	if at >= len(line) {
		return nil, at, false
	}
	if line[at] == '"' {
		value, _, closed := bytes.Cut(line[at+1:], []byte{'"'})
		if at += 1 + len(value); closed {
			at++
		}
		if at < len(line) && line[at] == '=' {
			at++
		}
		return value, at, true
	}
	size := bytes.IndexAny(line[at:], `="`)
	if size < 0 {
		return line[at:], len(line), true
	}
	word, next = line[at:at+size], at+size
	if line[next] == '=' {
		next++
	}
	return word, next, true
}

// entities has the names of the characters that [decodeCodes] knows.
var entities = map[string]byte{"&amp;": '&', "&quot;": '"', "&apos;": '\''}

// decodeCodes replaces codes such as "&amp;" and "&#10;" with their characters.
//
// Parameters:
//   - text: the text. It changes.
func decodeCodes(text []byte) []byte {
	lost := 0 // The number of bytes that ImageMagick removes from the end, because of a number with 4 digits.
	for i := 0; i < len(text); i++ {
		if text[i] != '&' {
			continue
		}
		end := bytes.IndexByte(text[i:min(i+7, len(text))], ';')
		if end < 0 {
			continue
		}
		code := string(text[i : i+end+1])
		c, found := entities[strings.ToLower(code)]
		if !found && len(code) > 3 && code[1] == '#' && hasInteger(code[2:]) {
			c, found = byte(integer(code[2:])), true
			if end == 6 {
				text[i] = c
				lost += end
				continue
			}
		}
		if found {
			text[i] = c
			text = append(text[:i+1], text[i+end+1:]...)
		}
	}
	return text[:max(len(text)-lost, 0)]
}

// digits returns the characters of the integer at the start of a text. There can be spaces before it.
func digits(text string) string {
	text = strings.TrimLeft(text, " \t\n\v\f\r")
	end := 0
	for end < len(text) && (text[end] >= '0' && text[end] <= '9' || end == 0 && (text[0] == '-' || text[0] == '+')) {
		end++
	}
	return text[:end]
}

// hasInteger tells if a text starts with an integer.
func hasInteger(text string) bool { return strings.ContainsAny(digits(text), "0123456789") }

// integer returns the integer at the start of a text, or 0.
func integer(text string) int64 {
	v, _ := strconv.ParseInt(digits(text), 10, 64)
	return v
}
