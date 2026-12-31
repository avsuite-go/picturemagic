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

// Changed: ported to Go from MagickCore/montage.c in ImageMagick 7.1.2-39.

// Package montage makes an overview of many images. It puts small versions of them side by side on one or more pages. Each small image
// can have a border or a frame, a shadow and a label.
package montage

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/effects"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Tile is an image for the overview, with its own settings.
type Tile struct {
	*raster.Image

	Name    string // The name of the file.
	Scene   int    // The tiles have the order of these numbers, if no number is 0.
	Empty   bool   // The tile has no image, but it uses space.
	Gravity geometry.Gravity
	Method  composite.Method // The method that puts the image on the page.

	BorderColor, FrameColor raster.Color

	Filter  transform.FilterOptions // The filter that makes the small image.
	Compose composite.Options
	Effects effects.Options
}

// label returns the text below the tile. The property "label" of the image has it.
func (t *Tile) label() (string, bool) { return t.Properties.Get("label") }

// Options has the settings for all tiles.
type Options struct {
	Geometry string           // The size of the small images and the distance between them. Without a size, there is no space between them.
	Tile     string           // The number of columns and rows, such as "5x4", and the position of the first tile.
	Frame    string           // The size of the frame and of its two edges, such as "15x15+3+3", or an empty text.
	Border   int              // The width of a border. A frame replaces it.
	Shadow   bool             // Each tile has a shadow.
	Gravity  geometry.Gravity // The side of the area where the image is.

	Background raster.Color
	Texture    *raster.Image // An image that covers the page again and again, or nil.
	Title      string        // The text above the tiles.
	Text       draw.Settings // The settings for the title and the labels.

	// Warn gets the errors that do not stop the work, such as a font that is not there. It can be nil.
	Warn func(error)
}

// DefaultGeometry is the usual value for the option Geometry.
const DefaultGeometry = "120x120+4+3>"

// largestPage is the limit for the number of tiles on a page. The number can be much larger than the number of images.
const largestPage = 1 << 20

// shadowSize is the space for the shadow of a tile.
const shadowSize = 4

// layout has the sizes for all pages.
type layout struct {
	*Options

	columns, rows int           // The number of tiles on a page.
	start         geometry.Rect // The position of the first tile.
	cell          geometry.Rect // The size of the largest tile, and the space at each side of a tile.
	compact       bool          // Each tile uses only the space of its image.
	border        int           // The width of the border or of the frame.
	frame         layers.Frame
	line          float64 // The height of a line of a label.
	lines         int     // The number of lines of the largest label.
	top           int     // The height of the title.
}

// Make makes the pages of an overview. The metadata of a page has the names of the images on it.
//
// Parameters:
//   - tiles: the images. They do not change. There must be one or more.
//   - o: the settings.
func Make(tiles []Tile, o Options) ([]*raster.Image, error) {
	tiles = slices.Clone(tiles)
	for i := range tiles {
		if err := tiles[i].shrink(o.Geometry); err != nil {
			return nil, err
		}
	}
	if !slices.ContainsFunc(tiles, func(t Tile) bool { return t.Scene == 0 }) {
		slices.SortStableFunc(tiles, func(a, b Tile) int { return cmp.Compare(a.Scene, b.Scene) })
	}
	l := layout{Options: &o}
	if err := l.measure(tiles); err != nil {
		return nil, err
	}
	var pages []*raster.Image
	for list := range slices.Chunk(tiles, l.columns*l.rows) {
		page, err := l.page(list)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return pages, nil
}

// shrink changes the size of a tile.
//
// Parameters:
//   - text: the geometry.
func (t *Tile) shrink(text string) error {
	m := *t.Image
	m.Page = raster.Page{}
	r := geometry.Rect{Width: m.Width(), Height: m.Height()}
	var err error
	if text != "" {
		if r, _, err = geometry.Region(text, r.Width, r.Height); err != nil {
			return err
		}
	}
	t.Image, err = transform.Thumbnail(&m, r.Width, r.Height, t.Filter)
	return err
}

// measure calculates the sizes.
//
// Parameters:
//   - tiles: the small images.
func (l *layout) measure(tiles []Tile) error {
	if l.Warn == nil {
		l.Warn = func(error) {}
	}
	if err := l.arrange(len(tiles)); err != nil {
		return err
	}
	l.border = l.Border
	l.cell = geometry.Rect{Width: tiles[0].Width(), Height: tiles[0].Height(), X: l.border, Y: l.border}
	if l.Geometry != "" {
		flags := geometry.Absolute(l.Geometry, &l.cell)
		l.compact = !flags.Has(geometry.HasWidth) && !flags.Has(geometry.HasHeight)
	}
	if l.Frame != "" {
		if err := l.readFrame(); err != nil {
			return err
		}
	}
	for i := range tiles {
		l.cell.Width, l.cell.Height = max(l.cell.Width, tiles[i].Width()), max(l.cell.Height, tiles[i].Height())
		if label, found := tiles[i].label(); found {
			l.lines = max(l.lines, countLines(label))
		}
	}
	l.Text.Gravity = geometry.Center
	height := 0.0
	if l.Title != "" || l.lines != 0 {
		height = l.lineHeight(l.Text)
	}
	l.line = height + 4
	if l.Title != "" {
		l.top = int(float64(2*height*float64(countLines(l.Title))) + float64(2*l.cell.Y))
	}
	return nil
}

// arrange calculates the number of columns and rows.
//
// Parameters:
//   - n: the number of images.
func (l *layout) arrange(n int) error {
	divide := func(by int) int { return (n + by - 1) / by }
	r := geometry.Rect{}
	geometry.Absolute(l.Tile, &r)
	if r.Width == 0 && r.Height == 0 {
		r.Height = max(int(math.Sqrt(float64(n))), 1)
	}
	if r.Height == 0 {
		r.Height = divide(r.Width)
	}
	if r.Width == 0 {
		r.Width = divide(r.Height)
	}
	if r.Width < 0 || r.Height < 0 || r.Width > largestPage || r.Height > largestPage/r.Width {
		return raster.ErrSize
	}
	l.columns, l.rows, l.start = r.Width, r.Height, r
	return nil
}

// readFrame calculates the size of the frame.
func (l *layout) readFrame() error {
	r, flags, err := geometry.Region(l.Frame+"!", l.cell.Width, l.cell.Height)
	if err != nil {
		return err
	}
	if !flags.Has(geometry.HasHeight) {
		r.Height = r.Width
	}
	if !flags.Has(geometry.HasX) {
		r.X = r.Width/2 - 1
	}
	if !flags.Has(geometry.HasY) {
		r.Y = r.X
	}
	l.frame = layers.Frame{Width: r.Width, Height: r.Height, Outer: r.X, Inner: r.Y}
	l.border = max(r.Width, r.Height)
	return nil
}

// framed tells if the tiles have a frame with edges.
func (l *layout) framed() bool { return max(l.frame.Outer, l.frame.Inner) > 0 }

// lineHeight returns the height of a line of text.
//
// Parameters:
//   - s: the settings of the text.
func (l *layout) lineHeight(s draw.Settings) float64 {
	size, err := draw.MeasureLines(" ", &s)
	if err != nil {
		l.Warn(err)
		return 0
	}
	return size.Ascent - size.Descent
}

// countLines returns the number of lines of a text.
func countLines(text string) int { return strings.Count(text, "\n") + 1 }

// shadow returns the space for the shadow, or 0.
func (l *layout) shadow() int {
	if l.Shadow {
		return shadowSize
	}
	return 0
}

// stepX returns the distance between two columns.
//
// Parameters:
//   - width: the width of the tile.
func (l *layout) stepX(width int) int { return width + 2*(l.cell.X+l.border) }

// stepY returns the distance between two rows.
//
// Parameters:
//   - height: the height of the tiles in the row.
func (l *layout) stepY(height int) float64 {
	return float64(height+2*(l.cell.Y+l.border)) + float64(l.line*float64(l.lines)) + float64(l.shadow())
}

// each calls a function for each tile of a page. It returns the position after the last row and after the widest row.
//
// Parameters:
//   - tiles: the images of the page.
//   - work: gets a tile with the area of its image and of its border. The position does not include the space around the tile.
func (l *layout) each(tiles []Tile, work func(t *Tile, area geometry.Rect) error) (width, height int, err error) {
	y := l.start.Y + l.top
	last := 0 // The areas without an image have the width of the last image.
	for row := range l.rows {
		x, tallest := l.start.X, 0
		for column := range l.columns {
			if i := row*l.columns + column; i < len(tiles) {
				t := &tiles[i]
				tallest, last = max(tallest, t.Height()), l.cell.Width
				area := geometry.Rect{Width: last, Height: l.cell.Height, X: x + l.cell.X, Y: y + l.cell.Y}
				if row > 0 { // As in ImageMagick, only the first row moves to the right with the position of the option Tile.
					area.X -= l.start.X
				}
				if l.compact {
					last = t.Width()
					area.Width, area.Height = last, tallest
				}
				if work != nil {
					if err := work(t, area); err != nil {
						return 0, 0, err
					}
				}
			}
			x += l.stepX(last)
			width = max(width, x)
		}
		if !l.compact {
			tallest = l.cell.Height
		}
		y += int(l.stepY(tallest))
		height = max(height, y)
		if width > math.MaxInt32 || height > math.MaxInt32 {
			return 0, 0, raster.ErrSize
		}
	}
	return width + l.shadow(), height, nil
}

// page makes a page.
//
// Parameters:
//   - tiles: the images of the page.
func (l *layout) page(tiles []Tile) (*raster.Image, error) {
	width, height, err := l.each(tiles, nil)
	if err != nil {
		return nil, err
	}
	m, err := newPage(max(width, 1), max(height, 1), l.Background)
	if err != nil {
		return nil, err
	}
	if l.Texture != nil {
		if m, err = composite.Texture(m, l.Texture, composite.Over, composite.Options{}); err != nil {
			return nil, err
		}
	}
	if l.Title != "" {
		s := l.Text
		s.Text.Size *= 2
		area := geometry.Rect{Width: m.Width(), Height: int(l.lineHeight(s) + 0.5), Y: l.cell.Y + 4}
		m = l.write(m, l.Title, area, s)
	}
	if _, _, err = l.each(tiles, func(t *Tile, area geometry.Rect) error {
		m, err = l.put(m, t, area)
		return err
	}); err != nil {
		return nil, err
	}
	m.Montage = l.describe(tiles)
	return m, nil
}

// newPage makes an empty page.
//
// Parameters:
//   - width, height: the size in pixels.
//   - background: the color.
func newPage(width, height int, background raster.Color) (*raster.Image, error) {
	pixel, err := raster.New(1, 1, raster.SRGB)
	if err != nil {
		return nil, err
	}
	pixel.Depth, pixel.Background = 16, background
	return pixel.NewFilled(width, height, background)
}

// describe returns the information about a page.
//
// Parameters:
//   - tiles: the images of the page.
func (l *layout) describe(tiles []Tile) *raster.Montage {
	tall := strconv.FormatFloat(l.stepY(l.cell.Height), 'g', 17, 64)
	result := &raster.Montage{}
	result.Geometry = strconv.Itoa(l.stepX(l.cell.Width)) + "x" + tall + signed(l.start.X) + signed(l.start.Y+l.top)
	for i := range tiles {
		result.Names = append(result.Names, tiles[i].Name)
	}
	return result
}

// signed returns a number with its sign.
func signed(n int) string {
	if n < 0 {
		return strconv.Itoa(n)
	}
	return "+" + strconv.Itoa(n)
}

// put puts a tile on a page.
//
// Parameters:
//   - page: the page. The function can change it.
//   - t: the tile.
//   - area: the area for the image. It does not include the border.
func (l *layout) put(page *raster.Image, t *Tile, area geometry.Rect) (*raster.Image, error) {
	if t.Empty {
		return page, nil
	}
	m, err := l.surround(t, area)
	if err != nil {
		return nil, err
	}
	gravity := l.Gravity
	if t.Gravity != geometry.GravityUnknown {
		gravity = t.Gravity
	}
	x, y := area.X, area.Y
	label, labeled := t.label()
	if l.framed() {
		f := l.frame
		f.Color, f.Inside = t.FrameColor, t.BorderColor
		f.Right, f.Bottom = area.Width-m.Width(), area.Height-m.Height()
		if labeled {
			f.Bottom += int(l.line * float64(countLines(label)))
		}
		framed, err := layers.AddFrame(m, f, t.Method, t.Compose)
		if err != nil {
			l.Warn(err)
		} else {
			m = framed
		}
	} else {
		r := gravity.Place(area.Width, area.Height, geometry.Rect{Width: m.Width(), Height: m.Height()})
		x, y = x+r.X+l.border, y+r.Y+l.border
	}
	if l.Shadow {
		if m, err = withShadow(m, t); err != nil {
			return nil, err
		}
	}
	o := t.Compose
	o.X, o.Y, o.Area = x, y, composite.SourceArea
	if page, err = composite.Draw(page, m, t.Method, o); err != nil || !labeled {
		return page, err
	}
	below := geometry.Rect{Width: area.Width - 2*l.border, Height: int(l.line*float64(countLines(label)) + 0.5),
		X: area.X + l.border, Y: area.Y + area.Height + l.border + max(l.frame.Outer, l.frame.Inner)}
	if l.Frame != "" {
		below.Width = m.Width() - 2*l.border
		below.Y += 4
	} else {
		below.Y += l.shadow()
	}
	return l.write(page, label, below, l.Text), nil
}

// surround puts a border around a tile. A tile with a frame gets only the border that fills the area in the frame.
//
// Parameters:
//   - t: the tile.
//   - area: the area for the image.
func (l *layout) surround(t *Tile, area geometry.Rect) (*raster.Image, error) {
	if l.border == 0 {
		return t.Image, nil
	}
	width, height := l.border, l.border
	if l.Frame != "" {
		width, height = (area.Width-t.Width()+1)/2, (area.Height-t.Height()+1)/2
	}
	m, err := layers.AddBorder(t.Image, width, height, t.BorderColor, t.Method, t.Compose)
	if err != nil || l.Frame == "" || t.Method != composite.DstOut || !m.Has(raster.Alpha) {
		return m, err
	}
	// The method removes the page below the picture. The frame needs the opposite.
	n, alpha := len(m.Channels()), m.Offset(raster.Alpha)
	for y := range m.Height() {
		row := m.Row(y)
		for i := alpha; i < len(row); i += n {
			row[i] = raster.Max - row[i]
		}
	}
	return m, nil
}

// withShadow returns an image together with its shadow.
//
// Parameters:
//   - m: the image.
//   - t: the settings.
func withShadow(m *raster.Image, t *Tile) (*raster.Image, error) {
	dark := *m
	dark.Background = raster.Color{}
	shadow, err := effects.Shadow(&dark, 30, 5, 5, 5, t.Effects)
	if err != nil {
		return nil, err
	}
	o := t.Compose
	o.X, o.Y, o.Area = 0, 0, composite.SourceArea
	return composite.Draw(shadow, m, composite.Over, o)
}

// write writes a text in the middle of an area. An error does not stop the work.
//
// Parameters:
//   - m: the page.
//   - text: the text.
//   - area: the area.
//   - s: the settings of the text.
func (l *layout) write(m *raster.Image, text string, area geometry.Rect, s draw.Settings) *raster.Image {
	page := *m
	page.Page = raster.Page{Width: area.Width, Height: area.Height} // The center of the text is the center of the page.
	result, err := draw.Annotate(&page, text, draw.Point{X: float64(area.X), Y: float64(area.Y)}, s)
	l.Warn(err)
	if result == nil {
		return m
	}
	result.Page = m.Page
	return result
}
