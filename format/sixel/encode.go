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

// Changed: ported to Go from coders/sixel.c in ImageMagick 7.1.2-39.

package sixel

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// shortestGap is the number of empty characters that divides a run into two runs. The writer goes past the empty characters only then.
const shortestGap = 10

// writer writes a picture.
type writer struct {
	*bufio.Writer
	color int // The selected color.
}

// run has adjacent characters with one color.
type run struct {
	color, left int
	characters  []byte
}

// right returns the position after the run.
func (r *run) right() int { return r.left + len(r.characters) }

// usePalette changes the image to one with a palette. The second result is the number of the transparent color, or -1.
func usePalette(m *raster.Image) (*raster.Image, int, error) {
	m, err := rows.Color(m)
	if err != nil {
		return nil, 0, err
	}
	kind := raster.Paletted
	if m.Has(raster.Alpha) {
		kind = raster.PalettedBilevelAlpha
	}
	if !m.Has(raster.Index) || len(m.Palette) == 0 || len(m.Palette) > maxColors {
		if m, err = colors.SetType(m, kind, colors.Riemersma); err != nil {
			return nil, 0, err
		}
	}
	if len(m.Palette) == 0 || len(m.Palette) > maxColors {
		return nil, 0, fmt.Errorf("a palette of %d colors: %w", len(m.Palette), format.ErrUnsupported)
	}
	transparent := -1
	if kind == raster.PalettedBilevelAlpha {
		for i, c := range m.Palette {
			if c.Alpha != raster.Max && (transparent < 0 || c.Alpha < m.Palette[transparent].Alpha) {
				transparent = i
			}
		}
	}
	return m, transparent, nil
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(out io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, transparent, err := usePalette(images[0])
	if err != nil {
		return err
	}
	w := writer{Writer: bufio.NewWriter(out), color: -1}
	background := 0
	if transparent >= 0 {
		background = 1 // Pixels without a color are transparent.
	}
	fmt.Fprintf(w, "\x1bP0;%d;0q\"1;1;%d;%d", background, m.Width(), m.Height())
	for i, c := range m.Palette {
		part := func(v float32) int { return (int(raster.To8(v))*100 + 127) / 255 }
		fmt.Fprintf(w, "#%d;2;%d;%d;%d", i, part(c.Red), part(c.Green), part(c.Blue))
	}
	characters := make([]byte, len(m.Palette)*m.Width()) // The characters of each color, one color after the other.
	for y := 0; y < m.Height(); y += band {
		clear(characters)
		for i := range min(band, m.Height()-y) {
			gather(characters, m, y+i, 1<<i, transparent)
		}
		w.band(findRuns(characters, m.Width()))
	}
	w.WriteString("\x1b\\")
	return w.Flush()
}

// gather adds a row of pixels to the characters.
//
// Parameters:
//   - characters: the characters of each color.
//   - m: the image.
//   - y: the number of the row.
//   - bit: the bit of the row.
//   - transparent: the number of the color that the file does not have, or -1.
func gather(characters []byte, m *raster.Image, y int, bit byte, transparent int) {
	row, n, index, alpha := m.Row(y), len(m.Channels()), m.Offset(raster.Index), m.Offset(raster.Alpha)
	for x := range m.Width() {
		number := int(row[x*n+index])
		if transparent >= 0 && row[x*n+alpha] < raster.Max/2.0 {
			number = transparent
		}
		if number < 0 || number >= len(m.Palette) {
			number = 0
		}
		if number != transparent {
			characters[number*m.Width()+x] |= bit
		}
	}
}

// findRuns returns the runs of all colors, in the order of their positions.
//
// Parameters:
//   - characters: the characters of each color.
//   - width: the number of characters of a color.
func findRuns(characters []byte, width int) []run {
	var runs []run
	for color := range len(characters) / width {
		line := characters[color*width:][:width]
		for left := 0; left < width; left++ {
			if line[left] == 0 {
				continue
			}
			end := left + 1 // The position after the last character that is not empty.
			for x := end; x < width && x < end+shortestGap; x++ {
				if line[x] != 0 {
					end = x + 1
				}
			}
			runs = append(runs, run{color, left, line[left:end]})
			left = end - 1
		}
	}
	slices.SortStableFunc(runs, func(a, b run) int { // A long run comes before a short run.
		return cmp.Or(cmp.Compare(a.left, b.left), cmp.Compare(b.right(), a.right()))
	})
	return runs
}

// band writes the characters for six rows of pixels. The writer goes from left to right as often as necessary, because runs of different
// colors can be at the same position.
//
// Parameters:
//   - runs: the runs in the order of their positions. The function changes the list.
func (w *writer) band(runs []run) {
	for again := false; len(runs) > 0; again = true {
		if again {
			w.WriteByte('$')
		}
		x, rest := 0, runs[:0]
		for _, r := range runs {
			if r.left < x {
				rest = append(rest, r)
				continue
			}
			w.run(x, r)
			x = r.right()
		}
		runs = rest
	}
	w.WriteByte('-')
}

// run writes one run.
//
// Parameters:
//   - x: the current position. The function adds empty characters up to the start of the run.
//   - r: the run.
func (w *writer) run(x int, r run) {
	if w.color != r.color {
		w.color = r.color
		fmt.Fprintf(w, "#%d", r.color)
	}
	last, count := byte(0), r.left-x
	for _, c := range r.characters {
		if c != last {
			w.repeat(last, count)
			last, count = c, 0
		}
		count++
	}
	w.repeat(last, count)
}

// repeat writes equal characters.
//
// Parameters:
//   - bits: the pixels of the character.
//   - count: the number of characters.
func (w *writer) repeat(bits byte, count int) {
	if count > 3 {
		fmt.Fprintf(w, "!%d%c", count, bits+'?')
		return
	}
	for range count {
		w.WriteByte(bits + '?')
	}
}
