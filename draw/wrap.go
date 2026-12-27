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

// Changed: ported to Go from FormatMagickCaption in MagickCore/annotate.c in ImageMagick 7.1.2-39.

package draw

import (
	"strings"

	"github.com/avsuite-go/picturemagic/internal/letters"
)

// Wrapper puts line ends into a text, so that the lines are not wider than an area.
type Wrapper struct {
	Width int  // The width of the area in pixels.
	Split bool // Divide words that are too long for a line. Without it, the function divides only words with letters of three or more bytes.

	// Size is the size of the last part of a line that the wrapper measured. In the C program, it has an effect on the position of the
	// text.
	Size Metrics
}

// Wrap returns the text with the new line ends. A line can end at a space, or between two letters if the word is too long.
//
// Parameters:
//   - text: the text.
//   - s: the settings.
func (w *Wrapper) Wrap(text string, s *Settings) (string, error) {
	if s.Typesetter == nil {
		return text, ErrText
	}
	if err := s.Text.check(text); err != nil {
		return text, err
	}
	const none = -1
	var (
		line     []byte // The current line, up to the current letter.
		start    int    // The position of the line in the text.
		space    = none // The position of the last space in the line.
		dividing bool   // Look for a position in a word.
		width    int    // The width of the line at the last measurement.
	)
	anywhere := s.Text.WordBreak == "breakword"
	octets := func(at int) int { _, n := letters.First(text[at:]); return n }
	add := func(at int) { line = append(line, text[at:at+octets(at)]...) }
	fits := func() (bool, error) {
		var err error
		w.Size, err = s.Typesetter.Measure(string(line), s)
		width = max(0, floor(w.Size.Width+s.StrokeWidth+0.5))
		return width <= w.Width, err
	}
	for p := 0; p < len(text); p += octets(p) {
		c, n := letters.First(text[p:])
		if c == '\n' {
			line, space, dividing, width = line[:0], none, false, 0
			continue
		}
		if !anywhere && letters.IsBreak(c) {
			if width > w.Width {
				text, n = text[:p]+"\n"+text[p+n:], 1
			}
			space, dividing = p, false
		}
		if len(line) == 0 {
			start = p
		}
		add(p)
		// The width is necessary only at the end of a word, except for scripts that have no spaces.
		next, _ := letters.First(text[p+n:])
		if !dividing && s.Text.Kerning >= 0 && !anywhere && next > ' ' && next < 0x590 && !letters.IsSpace(next) {
			continue
		}
		if ok, err := fits(); ok || err != nil {
			if err != nil {
				return text, err
			}
			continue
		}
		if space == none && !dividing && !anywhere {
			dividing, p, line = true, start, line[:0]
			add(p)
			if ok, err := fits(); ok || err != nil {
				if err != nil {
					return text, err
				}
				continue
			}
		}
		switch {
		case space != none:
			p = space
			text = text[:p] + "\n" + text[p+octets(p):]
		case (w.Split || octets(p) > 2) && p > 0 && text[p-1] != '\n':
			text = text[:p] + "\n" + text[p:]
		}
		line, space = line[:0], none
	}
	return text, nil
}

// CountLines returns the number of lines of a text that [Wrapper.Wrap] returned.
func CountLines(text string) int { return strings.Count(text, "\n") + 1 }
