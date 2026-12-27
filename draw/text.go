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

// Changed: ported to Go from MagickCore/annotate.c in ImageMagick 7.1.2-39.

package draw

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/letters"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Typesetter changes texts to letters. The package draw has no typesetter, so that it does not depend on a package for fonts.
type Typesetter interface {
	// Measure returns the size of one line of text.
	Measure(line string, s *Settings) (Metrics, error)
	// Render calls a function for each letter of a line, from the start to the end. The matrix [Settings.Affine] turns the letters, but it
	// does not move them. If the function returns an error, Render stops and returns it.
	Render(line string, s *Settings, put func(*Letter) error) error
}

// Metrics has the size of a text in pixels. The y axis goes up from the line that the letters stand on.
type Metrics struct {
	Ascent, Descent   float64 // The highest and the lowest position of the letters of the font. The descent is usually negative.
	Width, Height     float64 // The height is the distance between two lines.
	MaxAdvance        float64 // The width of the widest letter of the font.
	Left, Bottom      float64 // The box around the letters.
	Right, Top        float64
	End               Point // The position after the last letter.
	UnderlinePosition float64
	UnderlineWidth    float64
	Em                Point // The size of the font.
}

// lineHeight returns the distance between two lines as a full number of pixels.
func (m *Metrics) lineHeight() int { return max(0, floor(m.Ascent-m.Descent+0.5)) }

// Letter is the picture of a letter.
type Letter struct {
	X, Y          float64 // The position of the top left corner, relative to the start of the text. The y axis goes down.
	Width, Height int
	Levels        int    // The number of gray levels. The value Levels-1 is fully in the letter.
	Pix           []byte // The gray level of each pixel.
	Outline       string // The lines around the letter for the command "path". The matrix is not applied.
}

// SplitLines returns the lines of a text. A line ends with a line feed, a carriage return, or the two characters together.
func SplitLines(text string) []string {
	return strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
}

// maxLetters is the usual limit for the number of letters of a text.
const maxLetters = 1 << 15

// check returns an error if a text has too many letters.
func (t *TextSettings) check(text string) error {
	limit := t.MaxLetters
	if limit == 0 {
		limit = maxLetters
	}
	if len(text) > limit && letters.Count(text) > limit {
		return fmt.Errorf("%w: the limit is %d (raise it with -define text:max-glyphs)", ErrLetters, limit)
	}
	return nil
}

// Annotate writes a text on an image. An empty text changes nothing.
//
// If a line is not possible, the function returns an error together with the image that has the lines before it.
//
// Parameters:
//   - m: the image. It does not change.
//   - text: the text. It can have several lines.
//   - at: the position of the text, relative to the side of the gravity.
//   - s: the settings. The matrix turns the text.
func Annotate(m *raster.Image, text string, at Point, s Settings) (*raster.Image, error) {
	if text, _, _ = strings.Cut(text, "\x00"); text == "" {
		return m, nil
	}
	c := &canvas{definitions: map[string]definition{}}
	if err := c.load(m, false); err != nil {
		return nil, err
	}
	err := c.annotate(text, at, s)
	return c.Image, err
}

// annotate writes a text on the canvas. Refer to [Annotate] for the parameters.
func (c *canvas) annotate(text string, at Point, s Settings) error {
	if s.Typesetter == nil {
		return ErrText
	}
	if err := s.Text.check(text); err != nil {
		return err
	}
	if err := c.colored(); err != nil {
		return err
	}
	at.X, at.Y = fixed(at.X), fixed(at.Y)
	lines := SplitLines(text)
	for i, line := range lines {
		if line == "" {
			continue
		}
		size, err := s.Typesetter.Measure(line, &s)
		if err != nil {
			return err
		}
		height := size.lineHeight()
		if height == 0 {
			height = max(0, floor(s.Text.Size))
		}
		height = max(0, floor(float64(height)+s.Text.LineSpace+0.5))
		start := s.place(c.Image, at, &size, i, len(lines), float64(height))
		if err := c.writeLine(line, start, &size, float64(height), s); err != nil {
			return err
		}
	}
	return nil
}

// fixed rounds a number to six digits after the decimal point.
func fixed(v float64) float64 {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 6, 64), 64)
	return rounded
}

// place returns the position where a line starts.
//
// Parameters:
//   - m: the image.
//   - at: the position of the text, relative to the side of the gravity.
//   - size: the size of the line.
//   - i, n: the number of the line, and the number of all lines.
//   - height: the distance between two lines.
func (s *Settings) place(m *raster.Image, at Point, size *Metrics, i, n int, height float64) Point {
	at.X, at.Y = at.X-float64(m.Page.X), at.Y-float64(m.Page.Y)
	a := &s.Affine
	line := float64(i)
	// These are the positions of the line for a text without a gravity. The calculations have the same order as in the C program,
	// because a different order can give a different last digit.
	x, y := float64(line*a.RY*height), float64(line*a.SY*height)
	switch s.Text.Align {
	case "left", "start":
		return Point{at.X + x, at.Y + y}
	case "center", "middle":
		return Point{at.X + x - float64(a.SX*size.Width)/2, at.Y + y - float64(a.RX*size.Width)/2}
	case "right", "end":
		return Point{at.X + x - float64(a.SX*size.Width), at.Y + y - float64(a.RX*size.Width)}
	}
	width, tall := float64(m.Width()), float64(m.Height())
	if m.Page.Width != 0 {
		width = float64(m.Page.Width)
	}
	if m.Page.Height != 0 {
		tall = float64(m.Page.Height)
	}
	sum, others := size.Ascent+size.Descent, float64(n)-1
	var p Point
	switch s.Gravity {
	case geometry.NorthWest, geometry.West, geometry.SouthWest:
		p.X = at.X + x
	case geometry.North, geometry.Center, geometry.South:
		p.X = at.X + width/2 + x - float64(a.SX*size.Width)/2
	case geometry.NorthEast, geometry.East, geometry.SouthEast:
		p.X = -at.X + width + x - float64(a.SX*size.Width)
	default:
		return Point{at.X + x, at.Y + y}
	}
	switch s.Gravity {
	case geometry.NorthWest, geometry.North, geometry.NorthEast:
		p.X += float64(a.RY * sum)
		p.Y = at.Y + (size.Top - size.Ascent) + y + float64(a.SY*size.Ascent)
	case geometry.West, geometry.Center, geometry.East:
		p.X += float64(a.RY*(sum-float64(others*height))) / 2
		p.Y = at.Y + tall/2 + y
	default:
		shift := float64(a.RY * others * height)
		if s.Gravity == geometry.South {
			shift /= 2
		}
		p.X -= shift
		p.Y = -at.Y + tall + y
	}
	switch s.Gravity {
	case geometry.North, geometry.Center, geometry.South:
		p.Y -= float64(a.RX*size.Width) / 2
	case geometry.NorthEast, geometry.East, geometry.SouthEast:
		p.X--
		p.Y -= float64(a.RX * size.Width)
	}
	switch s.Gravity {
	case geometry.West, geometry.Center, geometry.East:
		p.Y += float64(a.SY*(sum-float64(others*height))) / 2
	case geometry.SouthWest, geometry.South, geometry.SouthEast:
		p.Y = p.Y - float64(a.SY*others*height) + size.Descent
	}
	return p
}

// writeLine writes one line of a text with its decorations.
//
// Parameters:
//   - line: the line.
//   - at: the start of the line.
//   - size: the size of the line.
//   - height: the distance between two lines.
//   - s: the settings.
func (c *canvas) writeLine(line string, at Point, size *Metrics, height float64, s Settings) error {
	if s.Text.Undercolor.Alpha != 0 {
		under := NewSettings()
		under.Fill, under.Affine = s.Text.Undercolor, s.Affine
		under.Affine.TX = at.X - float64(s.Affine.RY*size.Ascent)
		under.Affine.TY = at.Y - float64(s.Affine.SY*size.Ascent)
		if err := c.sub(under, "rectangle 0.0,0.0 "+short(size.End.X)+","+short(height)); err != nil {
			return err
		}
	}
	decorate := func(distance float64) error {
		color, rule := s.Fill, s
		if s.Stroke.Alpha != 0 {
			color = s.Stroke
		}
		rule.Affine.TX, rule.Affine.TY = at.X, at.Y-float64(s.Affine.SY*distance)
		return c.sub(rule, "stroke "+colorText(color)+" stroke-width "+short(size.UnderlineWidth)+" line 0,0 "+short(size.Width)+",0")
	}
	var err error
	switch s.Text.Decoration {
	case "overline":
		err = decorate(size.Ascent + size.Descent - size.UnderlinePosition)
	case "underline":
		err = decorate(size.UnderlinePosition)
	}
	if err != nil {
		return err
	}
	if !s.Text.Hidden {
		if err := c.writeLetters(line, at, s); err != nil {
			return err
		}
	}
	if s.Text.Decoration == "linethrough" {
		return decorate((height + size.UnderlinePosition + float64(size.Descent*2)) / 2)
	}
	return nil
}

// short returns a number with six digits.
func short(v float64) string { return number.Format(v, 6) }

// colorText returns a color as a text for the command "stroke". The C program also changes the color to a text here, and thus a color with
// fractions has less precision. Only a color from a text such as "gray(30%)" keeps 16 bits, and that from "rgb(10.5,3,9)" has 8 bits.
func colorText(c raster.Color) string {
	spec := colors.Spec{Color: c, Space: raster.SRGB, Depth: 16, HasAlpha: true}
	gray := c.Red == c.Green && c.Green == c.Blue
	for _, v := range []float32{c.Red, c.Green, c.Blue} {
		if !gray && v != float32(math.Trunc(float64(v))) {
			spec.Depth = 8
		}
	}
	return spec.Hex()
}

// sub does the commands of a text that is a part of another drawing.
//
// Parameters:
//   - s: the settings.
//   - commands: the text.
func (c *canvas) sub(s Settings, commands string) error {
	if err := c.blend(); err != nil {
		return err
	}
	return newState(s).run(c, commands, new(int), 0)
}

// blend adds an alpha channel to the canvas, if it has none.
func (c *canvas) blend() error {
	if c.Has(raster.Alpha) {
		return nil
	}
	m, err := c.Blended()
	if err != nil {
		return err
	}
	c.set(m.SetMasks(c.ReadMask, c.WriteMask))
	return nil
}

// writeLetters puts the letters of a line on the canvas.
//
// Parameters:
//   - line: the line.
//   - at: the start of the line.
//   - s: the settings.
func (c *canvas) writeLetters(line string, at Point, s Settings) error {
	if err := c.blend(); err != nil {
		return err
	}
	fill := newInk(s.Fill, s.FillPattern)
	stroked := s.Stroke.Alpha != 0 || s.StrokePattern != nil
	line = strings.TrimRight(line, "\x00")
	outlined := s
	outlined.Join, outlined.Dashes = RoundJoin, nil
	outlined.Affine.TX, outlined.Affine.TY = at.X, at.Y
	return s.Typesetter.Render(line, &s, func(l *Letter) error {
		c.stamp(l, at, &fill, s.Text.Jagged, fill.isClear() && !stroked)
		if !stroked || l.Outline == "" {
			return nil
		}
		return c.sub(outlined, "path '"+l.Outline+"'")
	})
}

// stamp puts the picture of a letter on the canvas.
//
// Parameters:
//   - l: the letter.
//   - at: the start of the text.
//   - fill: the color.
//   - jagged: the edges have no mixture of colors.
//   - erase: make the pixels of the letter transparent. The fill has no effect.
func (c *canvas) stamp(l *Letter, at Point, fill *ink, jagged, erase bool) {
	left, top := at.X+l.X, at.Y+l.Y
	first, last := max(0, -ceil(left-0.5)), l.Width
	for last > first && ceil(left+float64(last-1)-0.5) >= c.Width() {
		last--
	}
	if last <= first {
		return
	}
	rows := func(from, to int) {
		for row := from; row < to; row++ {
			y := ceil(top + float64(row) - 0.5)
			if y < 0 || y >= c.Height() {
				continue
			}
			x := ceil(left + float64(first) - 0.5)
			c.change(y, x, x+last-first, func(p []float32) {
				for i, level := range l.Pix[row*l.Width+first : row*l.Width+last] {
					part := float64(level) / float64(l.Levels-1)
					if jagged {
						part = math.Floor(part + 0.5)
					}
					pixel := p[i*c.n:][:c.n]
					if erase {
						c.erase(pixel, part)
					} else {
						c.lay(pixel, fill, x+i, y, part)
					}
				}
			})
		}
	}
	if l.Height*l.Width < 1<<16 { // The start of goroutines takes more time than a small letter.
		rows(0, l.Height)
		return
	}
	parallel.Rows(l.Height, rows)
}

// erase makes a pixel more transparent.
//
// Parameters:
//   - p: the samples of the pixel.
//   - part: the part of the pixel that becomes transparent, from 0 to 1.
func (c *canvas) erase(p []float32, part float64) {
	alpha := &p[c.layout[raster.Alpha]]
	clear := 1 - float64(unit*float64(*alpha))
	sum := part + clear - float64(part*clear)
	*alpha = sample((1 - max(0, min(sum, 1))) * raster.Max)
}

// MeasureLines returns the size of a text with several lines. The width is that of the widest line, and the height is that of all lines.
//
// Parameters:
//   - text: the text. It must not be empty.
//   - s: the settings.
func MeasureLines(text string, s *Settings) (Metrics, error) {
	if s.Typesetter == nil {
		return Metrics{}, ErrText
	}
	if text == "" {
		return Metrics{}, errors.New("label expected")
	}
	if err := s.Text.check(text); err != nil {
		return Metrics{}, err
	}
	lines := SplitLines(text)
	size, err := s.Typesetter.Measure(lines[0], s)
	if err != nil {
		return size, err
	}
	height := float64(float64(len(lines))*float64(size.lineHeight())) + float64(float64(len(lines)-1)*s.Text.LineSpace)
	for _, line := range lines[1:] {
		other, err := s.Typesetter.Measure(line, s)
		if err != nil {
			return size, err
		}
		if other.Width > size.Width {
			size = other
		}
	}
	size.Height = height
	return size, nil
}
