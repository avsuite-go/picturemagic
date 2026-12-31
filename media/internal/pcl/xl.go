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

package pcl

import (
	"encoding/binary"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// streamState is the graphics state of PCL XL. The operator "PushGS" keeps a copy of it.
type streamState struct {
	matrix        shape.Matrix // Changes the units of the user to positions on the PDF page.
	path          shape.Path   // The positions are on the PDF page.
	cursor        shape.Point  // The position in the units of the user.
	pen, brush    paintSource
	nib           shape.Pen
	evenOdd       bool // For the areas.
	clipEvenOdd   bool
	operation     int
	sourceOpaque  bool
	patternOpaque bool
	space         int // The color space: gray or RGB.
	palette       [][3]byte
	text          textState
	clip          clipState
}

// These are the color spaces of the language.
const (
	streamGray = 1
	streamRGB  = 2
)

// stream executes the operators of PCL XL.
type stream struct {
	*sheet
	streamState
	states     []streamState
	unit       shape.Point  // The size of a unit in points.
	first      shape.Matrix // The matrix at the start of the page.
	inPage     bool
	image      *streamImage
	fonts      map[string]*softFont
	header     []byte // The header of a font that is not complete.
	name       string // The name of the font for new letters.
	library    fontLibrary
	tiles      map[int]*tile
	streams    map[string][]byte
	calls      int
	order      binary.ByteOrder
	streamName string // The name of the stream that the document defines now.
}

// newStream makes an interpreter that draws on a sheet.
func newStream(s *sheet) *stream {
	return &stream{sheet: s, unit: shape.Pt(points/600.0, points/600.0), fonts: map[string]*softFont{}, library: newFontLibrary(),
		tiles: map[int]*tile{}, streams: map[string][]byte{}}
}

// job executes a document.
func (x *stream) job(data []byte) error {
	d := openStream(data, binary.LittleEndian)
	x.order = d.order
	err := x.run(d)
	if x.inPage && x.Marked { // The document is not complete.
		if e := x.eject(); err == nil {
			err = e
		}
	}
	return err
}

// run executes the operators of a stream.
func (x *stream) run(d *decoder) error {
	for {
		operator, a, err := d.next()
		if err != nil || operator == 0 {
			return err
		}
		if run, found := streamOperators[operator]; found {
			if err := run(x, a, d); err != nil {
				return err
			}
		}
		if err := x.use(0); err != nil {
			return err
		}
	}
}

// setUnits reads the size of the units.
func (x *stream) setUnits(a attributes) {
	measure := measureOf(a.integer(attrMeasure, 0))
	if v := a[attrUnitsPerMeasure].numbers; len(v) >= 2 && v[0] > 0 && v[1] > 0 {
		x.unit = shape.Pt(measure/v[0], measure/v[1])
	}
}

// measureOf returns the size of a measure in points.
//
// Parameters:
//   - number: the number of the measure: inch, millimeter or a tenth of a millimeter.
func measureOf(number int) float64 {
	switch number {
	case 1:
		return millimeter
	case 2:
		return millimeter / 10
	}
	return points
}

// media has the sizes of paper for PCL 5 with the same size, for each number of PCL XL.
var media = []int{letterPaper, 3, 26, 1, 6, 27, 81, 80, 91, 90, 46, 45, 100, 100, 71, 72, 25, 24, 44}

// mediaNames has the numbers for the names of the sizes.
var mediaNames = map[string]int{"LETTER": 0, "LEGAL": 1, "A4": 2, "EXEC": 3, "EXECUTIVE": 3, "LEDGER": 4, "A3": 5, "COM10": 6, "MONARCH": 7,
	"C5": 8, "DL": 9, "JB4": 10, "JB5": 11, "B5": 12, "A5": 16, "A6": 17, "JB6": 18}

// beginPage starts a page.
func (x *stream) beginPage(a attributes) {
	x.setUnits(a)
	x.width, x.height = papers[letterPaper].width, papers[letterPaper].height
	if v, found := a[attrMediaSize]; found {
		number := a.integer(attrMediaSize, 0)
		if len(v.bytes) > 1 {
			number = len(media)
			if n, known := mediaNames[string(v.bytes)]; known {
				number = n
			}
		}
		if number < len(media) {
			x.width, x.height = papers[media[number]].width, papers[media[number]].height
		}
	}
	if v := a[attrCustomMedia].numbers; len(v) >= 2 {
		const longest = 200 * points
		measure := measureOf(a.integer(attrCustomMediaUnits, 0))
		if width, height := v[0]*measure, v[1]*measure; width > 0 && height > 0 && width <= longest && height <= longest {
			x.width, x.height = width, height
		}
	}
	page := [4]shape.Matrix{{1, 0, 0, -1, 0, x.height}, {0, 1, 1, 0, 0, 0}, {-1, 0, 0, 1, x.width, 0},
		{0, -1, -1, 0, x.width, x.height}}[a.integer(attrOrientation, 0)&3]
	x.first = shape.Matrix{x.unit.X, 0, 0, x.unit.Y, 0, 0}.Then(page)
	x.streamState = streamState{matrix: x.first, nib: shape.Pen{Width: 1, Miter: 10}, operation: usualOperation, space: streamGray,
		sourceOpaque: true, patternOpaque: true, text: newTextState()}
	x.states, x.area, x.inPage = nil, nil, true
}

// scale returns the average size of a unit in points.
func (x *stream) scale() float64 { return math.Sqrt(math.Abs(x.matrix.Determinant())) }

// moveTo moves the cursor.
func (x *stream) moveTo(to shape.Point) {
	x.cursor = to
	x.path.Move(x.matrix.Apply(to))
}

// begin adds the position of the cursor to the path, if this is necessary.
func (x *stream) begin() {
	if at := x.matrix.Apply(x.cursor); !x.path.Open || math.Hypot(x.path.Current.X-at.X, x.path.Current.Y-at.Y) > 1e-6 {
		x.path.Move(at)
	}
}

// positions returns the positions of an operator: from its attribute, or from the data after it.
//
// Parameters:
//   - a: the attributes.
//   - d: the stream.
//   - names: the attributes with the positions of one part of a path.
func (x *stream) positions(a attributes, d *decoder, names ...int) ([]shape.Point, error) {
	if !a.has(attrNumberOfPoints, 1) {
		list := make([]shape.Point, 0, len(names))
		for _, name := range names {
			if !a.has(name, 2) {
				return nil, nil
			}
			v := a[name].numbers
			list = append(list, shape.Pt(v[0], v[1]))
		}
		return list, nil
	}
	data, err := d.embedded()
	if err != nil {
		return nil, err
	}
	kind := a.integer(attrPointType, 0)
	count := min(a.integer(attrNumberOfPoints, 0), len(data)/2)
	signed := kind == 1
	kind = [4]int{0, 0, 1, 3}[kind&3]
	count = min(count, len(data)/(2*types[kind].size))
	v, err := (&decoder{data, d.order}).numbers(kind, 2*count)
	if err != nil {
		return nil, err
	}
	list := make([]shape.Point, count)
	for i := range list {
		p := shape.Pt(v.numbers[2*i], v.numbers[2*i+1])
		if signed {
			p = shape.Pt(float64(int8(p.X)), float64(int8(p.Y)))
		}
		list[i] = p
	}
	return list, nil
}

// lines adds straight lines to the path.
//
// Parameters:
//   - relative: the positions are relative to the last one.
func lines(relative bool) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, d *decoder) error {
		list, err := x.positions(a, d, attrEndPoint)
		if len(list) > 0 {
			x.begin()
		}
		for _, p := range list {
			if relative {
				p = shape.Pt(p.X+x.cursor.X, p.Y+x.cursor.Y)
			}
			x.path.Line(x.matrix.Apply(p))
			x.cursor = p
		}
		return err
	}
}

// curves adds Bézier curves to the path.
//
// Parameters:
//   - relative: the positions are relative to the start of the curve.
func curves(relative bool) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, d *decoder) error {
		list, err := x.positions(a, d, attrControlPoint1, attrControlPoint2, attrEndPoint)
		for ; len(list) >= 3; list = list[3:] {
			x.begin()
			var p [3]shape.Point
			for i := range p {
				p[i] = list[i]
				if relative {
					p[i] = shape.Pt(p[i].X+x.cursor.X, p[i].Y+x.cursor.Y)
				}
			}
			x.path.Curve(x.matrix.Apply(p[0]), x.matrix.Apply(p[1]), x.matrix.Apply(p[2]))
			x.cursor = p[2]
		}
		return err
	}
}

// figure is a function that adds a closed figure to a path.
type figure func(path *shape.Path, m shape.Matrix, box [4]float64, a attributes)

// rectangle is a [figure].
func rectangle(path *shape.Path, m shape.Matrix, b [4]float64, _ attributes) {
	path.Rectangle(m, b[0], b[1], b[2]-b[0], b[3]-b[1])
}

// inside returns the matrix that changes a circle with the radius 1 to the ellipse in a rectangle.
func inside(m shape.Matrix, b [4]float64) shape.Matrix {
	return shape.Matrix{(b[2] - b[0]) / 2, 0, 0, (b[3] - b[1]) / 2, (b[0] + b[2]) / 2, (b[1] + b[3]) / 2}.Then(m)
}

// ellipse is a [figure].
func ellipse(path *shape.Path, m shape.Matrix, b [4]float64, _ attributes) {
	m = inside(m, b)
	path.Move(m.Apply(shape.Pt(1, 0)))
	path.Arc(m, shape.Point{}, 1, 0, 360)
	path.CloseLine()
}

// roundRectangle is a [figure].
func roundRectangle(path *shape.Path, m shape.Matrix, b [4]float64, a attributes) {
	v := a[attrEllipse].numbers
	if len(v) < 2 || v[0] <= 0 || v[1] <= 0 {
		rectangle(path, m, b, a)
		return
	}
	x, y := min(v[0]/2, (b[2]-b[0])/2), min(v[1]/2, (b[3]-b[1])/2)
	path.Move(m.Apply(shape.Pt(b[0]+x, b[1])))
	for i, center := range []shape.Point{{X: b[2] - x, Y: b[1] + y}, {X: b[2] - x, Y: b[3] - y}, {X: b[0] + x, Y: b[3] - y}, {X: b[0] + x, Y: b[1] + y}} {
		corner := shape.Matrix{x, 0, 0, y, center.X, center.Y}.Then(m)
		path.Arc(corner, shape.Point{}, 1, float64(i*90-90), float64(i*90))
	}
	path.CloseLine()
}

// arc adds a part of an ellipse to a path.
//
// Parameters:
//   - path: the path.
//   - m: the matrix.
//   - b: the rectangle that contains the ellipse.
//   - a: the attributes with the start and the end.
//   - center: the arc starts at the center.
func arc(path *shape.Path, m shape.Matrix, b [4]float64, a attributes, center bool) {
	if !a.has(attrStartPoint, 2) || !a.has(attrEndPoint, 2) || b[0] == b[2] || b[1] == b[3] {
		return
	}
	circle := inside(shape.Identity, b)
	inverse, _ := circle.Invert()
	// angle returns the angle of a line from the center through a position. The positions increase to the bottom.
	angle := func(name int) float64 {
		v := a[name].numbers
		p := inverse.Apply(shape.Pt(v[0], v[1]))
		return math.Atan2(p.Y, p.X) * 180 / math.Pi
	}
	from, to := angle(attrStartPoint), angle(attrEndPoint)
	if a.integer(attrArcDirection, 0) == 0 { // Clockwise.
		for to <= from {
			to += 360
		}
	} else {
		for to >= from {
			to -= 360
		}
	}
	m = circle.Then(m)
	if center {
		path.Move(m.Apply(shape.Point{}))
	} else {
		sin, cos := math.Sincos(from * math.Pi / 180)
		path.Move(m.Apply(shape.Pt(cos, sin)))
	}
	path.Arc(m, shape.Point{}, 1, from, to)
}

// chord is a [figure].
func chord(path *shape.Path, m shape.Matrix, b [4]float64, a attributes) {
	arc(path, m, b, a, false)
	path.CloseLine()
}

// pie is a [figure].
func pie(path *shape.Path, m shape.Matrix, b [4]float64, a attributes) {
	arc(path, m, b, a, true)
	path.CloseLine()
}

// draws returns an operator that paints a figure.
func draws(add figure) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, _ *decoder) error {
		if !a.has(attrBoundingBox, 4) {
			return nil
		}
		var path shape.Path
		add(&path, x.matrix, [4]float64(a[attrBoundingBox].numbers), a)
		return x.paintPath(&path)
	}
}

// adds returns an operator that adds a figure to the path.
func adds(add figure) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, _ *decoder) error {
		if a.has(attrBoundingBox, 4) {
			add(&x.path, x.matrix, [4]float64(a[attrBoundingBox].numbers), a)
		}
		return nil
	}
}

// paintPath paints the area and the edge of a path.
//
// Parameters:
//   - path: the path on the PDF page.
func (x *stream) paintPath(path *shape.Path) error {
	if len(path.Segments) == 0 {
		return nil
	}
	if i, visible := x.source(x.brush); visible {
		if err := x.fillPath(path, x.evenOdd, i); err != nil {
			return err
		}
	}
	i, visible := x.source(x.pen)
	if !visible {
		return nil
	}
	if err := x.spend(100 * len(path.Segments)); err != nil {
		return err
	}
	scale := x.scale()
	pen := x.nib
	pen.Dash = slices.Clone(pen.Dash)
	pen = pen.Visible(scale, x.options.Pixel)
	// The path has the positions of the page. Thus the matrix is only for the shape of the pen.
	return x.fillPath(path.Outline(x.matrix, &pen), false, i)
}

// fillPath paints an area that is limited by the clipping area.
func (x *stream) fillPath(path *shape.Path, evenOdd bool, with ink) error {
	x.area = x.clip.area
	return x.paint(path, evenOdd, with)
}
