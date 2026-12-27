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

// Changed: ported to Go from coders/vicar.c in ImageMagick 7.1.2-39.

// Package vicar reads and writes the images of space probes of the program VICAR. A file has a label with names and values, and then
// the samples of a gray image. The reader also accepts some files of the Planetary Data System.
package vicar

import (
	"fmt"
	"io"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{
		Name: "VICAR", Description: "Video Image Communication And Retrieval", Single: true,
		Detect: isVICAR, Decode: decode, Encode: encode,
	})
}

// labelSize is the number of bytes of the label that the writer makes.
const labelSize = 4096

// isVICAR tells if a file has this format.
func isVICAR(start []byte) bool {
	const longest = 14
	if len(start) < longest {
		return false
	}
	for _, mark := range []string{"LBLSIZE", "NJPL1I", "PDS_VERSION_ID"} {
		if strings.EqualFold(string(start[:len(mark)]), mark) {
			return true
		}
	}
	return false
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// label has the information before the samples.
type label struct {
	width, height int64
	size          int64  // The number of bytes of the label.
	format        string // The type of the samples in lower case.
	integers      string // The order of the bytes of an integer.
	reals         string // The order of the bytes of a floating-point number.
	properties    [][2]string
}

// layout is a type of samples.
type layout struct {
	depth int
	float bool
	fixed bool // The samples have the type of the label, and not the type that the user selects.
}

// layouts has the type of the samples for each value of [label.format].
var layouts = map[string]layout{
	"byte": {depth: 8},
	"half": {depth: 16, fixed: true},
	"full": {depth: 32, fixed: true},
	"real": {depth: 32, float: true, fixed: true},
	"doub": {depth: 64, float: true, fixed: true},
}

// readValue reads the value of a name. It can be a text between quotes, a list between parentheses, or a word.
func readValue(text *ctext.Header) string {
	last := map[int]byte{'\'': '\'', '"': '"', '(': ')'}[text.C]
	if last == 0 {
		return text.Text(ctext.MaxText, ctext.IsLetter)
	}
	text.Next()
	return text.Text(ctext.MaxText, func(c byte) bool { return c != last })
}

// readLabel reads the names and the values until the size of the image is known.
func readLabel(s *format.Source) *label {
	l := &label{format: "byte", integers: "high", reals: "ieee"}
	text := ctext.NewHeader(s)
	for text.IsVisible() && (l.width == 0 || l.height == 0) {
		if !text.IsLetter() {
			text.Next()
		} else {
			offset := int64(s.Position()) - 1
			name, assigned := text.Name()
			if !assigned || text.C == ctext.End {
				continue
			}
			value := readValue(text)
			name = strings.ToLower(name)
			l.properties = append(l.properties, [2]string{"vicar:" + name, value})
			if name == "end" {
				break
			}
			l.set(name, value, offset)
		}
		for text.IsSpace() {
			text.Next()
		}
	}
	return l
}

// set uses a value of the label.
//
// Parameters:
//   - name: the name in lower case.
//   - value: the text of the value.
//   - offset: the position of the name in the file.
func (l *label) set(name, value string, offset int64) {
	switch name {
	case "format":
		l.format = strings.ToLower(value)
	case "intfmt":
		l.integers = strings.ToLower(value)
	case "realfmt":
		l.reals = strings.ToLower(value)
	case "label_records":
		l.size *= int64(int32(ctext.Integer(value)))
	case "lblsize":
		l.size = int64(int32(ctext.Integer(value))) + offset
	case "lines", "nl":
		l.height = max(ctext.Integer(value), 0)
	case "ns":
		l.width = max(ctext.Integer(value), 0)
	}
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	l := readLabel(s)
	if l.width == 0 || l.height == 0 {
		return nil, invalid("size")
	}
	kind, found := layouts[l.format]
	if !found {
		return nil, fmt.Errorf("samples with the type %q: %w", l.format, format.ErrCorrupt)
	}
	if position := int64(s.Position()); l.size > position {
		s.Seek(int(min(l.size, int64(s.Size()))))
	}
	e := samples.NewEncoding(&o.Defines, kind.depth, false)
	if kind.fixed {
		e.Depth, e.Float = kind.depth, kind.float
		if e.LittleEndian = l.integers == "low"; e.Float {
			e.LittleEndian = l.reals == "rieee"
		}
	}
	left := int64(s.Left())
	if l.width > left || l.height > left/int64(e.RowSize(int(l.width))) {
		return nil, invalid("samples")
	}
	m, err := o.NewImage(int(l.width), int(l.height), raster.GRAY)
	if err != nil {
		return nil, err
	}
	m.Type, m.Depth = raster.Grayscale, kind.depth
	for _, p := range l.properties {
		m.SetProperty(p[0], p[1])
	}
	e.ReadRows(m, s.Next(e.RowSize(m.Width())*m.Height()), samples.Gray)
	return []*raster.Image{m}, nil
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	text := fmt.Sprintf("LBLSIZE=%d FORMAT='BYTE' TYPE='IMAGE' BUFSIZE=20000 DIM=2 EOL=0 RECSIZE=%d ORG='BSQ' NL=%d NS=%d "+
		"NB=1 N1=0 N2=0 N3=0 N4=0 NBB=0 NLB=0 TASK='ImageMagick'", labelSize, m.Width(), m.Height(), m.Width())
	if _, err := fmt.Fprintf(w, "%-*s", labelSize, text); err != nil {
		return err
	}
	e := samples.NewEncoding(&o.Defines, 8, false)
	_, err = w.Write(e.WriteRows(m, samples.Gray))
	return err
}
