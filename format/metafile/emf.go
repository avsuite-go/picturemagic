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

// Changed: ported to Go from coders/emf.c in ImageMagick 7.1.2-39. The C program uses functions of Windows, which are new code here.

package metafile

import (
	"bytes"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// isEMF tells if a file is a drawing with the format EMF.
func isEMF(start []byte) bool {
	const mark = 40
	return len(start) >= mark+4 && bytes.Equal(start[:4], []byte{1, 0, 0, 0}) && string(start[mark:mark+4]) == " EMF"
}

// decodeEMF reads a file with the format EMF. It is the function [format.Format.Decode].
func decodeEMF(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data, err := open(s)
	if err != nil {
		return nil, err
	}
	if !isEMF(data) {
		return nil, fmt.Errorf("header: %w", format.ErrCorrupt)
	}
	const centimeter, inch = 1000, 2.54 // The frame has the unit 0.01 mm.
	frame, pixels, millimeters := data.box(24), data.point(72), data.point(80)
	d := density(o)
	pixelsOf := func(length, density float64) float64 {
		return math.Floor(float64(length/centimeter/inch*density) + 0.5)
	}
	size := draw.Point{X: pixelsOf(frame.right-frame.left, d.X), Y: pixelsOf(frame.bottom-frame.top, d.Y)}
	if text, found := o.Defines.Get("size"); found {
		var r geometry.Rect
		if geometry.Absolute(text, &r); r.Width > 0 && r.Height > 0 {
			size = draw.Point{X: float64(r.Width), Y: float64(r.Height)}
		}
	}
	if !(size.X > 0) || !(size.Y > 0) || !(pixels.X > 0) || !(pixels.Y > 0) || !(millimeters.X > 0) || !(millimeters.Y > 0) {
		return nil, fmt.Errorf("size of the drawing: %w", format.ErrCorrupt)
	}
	// The records have the positions on the device where the file is from. The frame selects a part of the device.
	device := draw.Point{X: pixels.X / millimeters.X, Y: pixels.Y / millimeters.Y}
	page := draw.Affine{SX: size.X / (frame.right - frame.left) * 100 / device.X, SY: size.Y / (frame.bottom - frame.top) * 100 / device.Y}
	page.TX, page.TY = -frame.left*size.X/(frame.right-frame.left), -frame.top*size.Y/(frame.bottom-frame.top)
	p := newPlayer(o, page, size)
	p.density, p.windowSize, p.viewSize = device, draw.Point{X: 1, Y: 1}, draw.Point{X: 1, Y: 1}
	e := &enhanced{player: p}
	if err := e.records(data); err != nil {
		return nil, err
	}
	return p.render()
}

// enhanced does the records of a file with the format EMF.
type enhanced struct {
	*player
	clockwise bool // The direction of arcs.
	isPlus    bool // The file only has the records of the newer format EMF+.
}

// records does all records of a file.
func (e *enhanced) records(data fields) error {
	const smallest, last = 8, 14
	for len(data) >= smallest {
		number, size := data.long(0), int(data.long(4))
		if size < smallest || size > len(data) {
			return fmt.Errorf("record %d: %w", number, format.ErrCorrupt)
		}
		if number == last {
			return nil
		}
		record := data[:size]
		if do := enhancedFunctions[number]; do != nil {
			do(e, record)
		} else if do := enhancedBitmaps[number]; do != nil {
			if err := tolerate(do(e, record)); err != nil {
				return err
			}
		}
		if e.isPlus {
			return fmt.Errorf("records of the format EMF+: %w", format.ErrUnsupported)
		}
		data = data[size:]
	}
	return nil
}

// enhancedFunctions has the function for each record that cannot have an error.
var enhancedFunctions map[uint32]func(e *enhanced, f fields)

// enhancedBitmaps has the function for each record with a bitmap or a text.
var enhancedBitmaps map[uint32]func(e *enhanced, f fields) error

// The first position in the parameters of a record. Most records for shapes have the box around the shape first.
const (
	afterHeader = 8
	afterBox    = 24
)

func init() {
	enhancedFunctions = map[uint32]func(e *enhanced, f fields){
		9:  func(e *enhanced, f fields) { e.windowSize = f.point(8) },                      // SetWindowExtEx
		10: func(e *enhanced, f fields) { e.window = f.point(8) },                          // SetWindowOrgEx
		11: func(e *enhanced, f fields) { e.viewSize = f.point(8) },                        // SetViewportExtEx
		12: func(e *enhanced, f fields) { e.view = f.point(8) },                            // SetViewportOrgEx
		15: func(e *enhanced, f fields) { e.dot(f.point(8), color(f.long(16))) },           // SetPixelV
		17: func(e *enhanced, f fields) { e.mode = mode(f.long(8)) },                       // SetMapMode
		18: func(e *enhanced, f fields) { e.isTransparent = f.long(8) == transparentMode }, // SetBkMode
		19: func(e *enhanced, f fields) { e.winding = f.long(8) == windingMode },           // SetPolyFillMode
		20: func(e *enhanced, f fields) { e.operation = f.long(8) },                        // SetROP2
		22: func(e *enhanced, f fields) { e.align = f.long(8) },                            // SetTextAlign
		24: func(e *enhanced, f fields) { e.textColor = color(f.long(8)) },                 // SetTextColor
		25: func(e *enhanced, f fields) { e.backColor = color(f.long(8)) },                 // SetBkColor
		27: func(e *enhanced, f fields) { e.moveTo(f.point(8)) },                           // MoveToEx
		29: func(e *enhanced, f fields) { e.limit(e.device(f.box(8)).without()) },          // ExcludeClipRect
		30: func(e *enhanced, f fields) { e.limit([]rectangle{e.device(f.box(8))}) },       // IntersectClipRect
		31: func(e *enhanced, f fields) { scaleBy(&e.viewSize, f) },                        // ScaleViewportExtEx
		32: func(e *enhanced, f fields) { scaleBy(&e.windowSize, f) },                      // ScaleWindowExtEx
		33: func(e *enhanced, _ fields) { e.save() },                                       // SaveDC
		34: func(e *enhanced, f fields) { e.restore(f.integer(8)) },                        // RestoreDC
		35: func(e *enhanced, f fields) { e.setWorld(f.affine(8)) },                        // SetWorldTransform
		36: modifyWorld,
		37: func(e *enhanced, f fields) { // SelectObject
			if o := e.object(f.long(8)); o != nil {
				o.use(&e.context)
			}
		},
		48: func(e *enhanced, f fields) { // SelectPalette
			if o, found := e.object(f.long(8)).(palette); found {
				o.use(&e.context)
			}
		},
		38: func(e *enhanced, f fields) { // CreatePen
			e.keep(f.integer(8), newPen(f.long(12), math.Abs(float64(f.integer(16))), color(f.long(24))))
		},
		39: func(e *enhanced, f fields) { // CreateBrushIndirect
			e.keep(f.integer(8), &brush{style: min(f.long(12), hatchBrush), color: color(f.long(16)), hatch: f.long(20)})
		},
		40: func(e *enhanced, f fields) { // DeleteObject
			if n := f.integer(8); n >= 0 && n < len(e.objects) {
				e.objects[n] = nil
			}
		},
		49: func(e *enhanced, f fields) { e.keep(f.integer(8), readPalette(f.from(14))) }, // CreatePalette
		82: func(e *enhanced, f fields) { e.keep(f.integer(8), emfFont(f.from(12))) },     // ExtCreateFontIndirectW
		95: extendedPen,

		2:  func(e *enhanced, f fields) { e.bezier(f, false, false) },
		3:  func(e *enhanced, f fields) { e.polygon(f, false, true) },
		4:  func(e *enhanced, f fields) { e.polygon(f, false, false) },
		5:  func(e *enhanced, f fields) { e.bezier(f, false, true) },
		6:  func(e *enhanced, f fields) { e.lineTo(lines(e.points(f, false))...) },
		7:  func(e *enhanced, f fields) { e.polygons(f, false, false) },
		8:  func(e *enhanced, f fields) { e.polygons(f, false, true) },
		56: func(e *enhanced, f fields) { e.polyDraw(f, false) },
		85: func(e *enhanced, f fields) { e.bezier(f, true, false) },
		86: func(e *enhanced, f fields) { e.polygon(f, true, true) },
		87: func(e *enhanced, f fields) { e.polygon(f, true, false) },
		88: func(e *enhanced, f fields) { e.bezier(f, true, true) },
		89: func(e *enhanced, f fields) { e.lineTo(lines(e.points(f, true))...) },
		90: func(e *enhanced, f fields) { e.polygons(f, true, false) },
		91: func(e *enhanced, f fields) { e.polygons(f, true, true) },
		92: func(e *enhanced, f fields) { e.polyDraw(f, true) },

		41: angleArc,
		42: func(e *enhanced, f fields) { e.shape(ellipse(f.box(8)), true, true) },                 // Ellipse
		43: func(e *enhanced, f fields) { e.shape(polygon(f.box(8).corners(), true), true, true) }, // Rectangle
		44: func(e *enhanced, f fields) {
			c := f.point(24)
			e.shape(roundRectangle(f.box(8), c.X/2, c.Y/2), true, true)
		}, // RoundRect
		45: func(e *enhanced, f fields) { e.shape(e.curve(f, openArc), false, true) }, // Arc
		46: func(e *enhanced, f fields) { e.shape(e.curve(f, chordArc), true, true) }, // Chord
		47: func(e *enhanced, f fields) { e.shape(e.curve(f, pieArc), true, true) },   // Pie
		54: func(e *enhanced, f fields) { e.lineTo(part{f.point(8)}) },                // LineTo
		55: func(e *enhanced, f fields) { // ArcTo
			c := e.curve(f, openArc)[0]
			e.lineTo(append([]part{{c.start}}, c.parts...)...)
		},
		57: func(e *enhanced, f fields) { e.clockwise = f.long(8) == 2 }, // SetArcDirection

		59: func(e *enhanced, _ fields) { e.path, e.isPath = nil, true }, // BeginPath
		60: func(e *enhanced, _ fields) { e.isPath = false },             // EndPath
		61: func(e *enhanced, _ fields) { // CloseFigure
			if n := len(e.path); n > 0 {
				e.path[n-1].closed = true
			}
		},
		62: func(e *enhanced, _ fields) { e.usePath(true, false) },        // FillPath
		63: func(e *enhanced, _ fields) { e.usePath(true, true) },         // StrokeAndFillPath
		64: func(e *enhanced, _ fields) { e.usePath(false, true) },        // StrokePath
		68: func(e *enhanced, _ fields) { e.path, e.isPath = nil, false }, // AbortPath
		67: func(e *enhanced, f fields) { // SelectClipPath
			e.combine(clip{polygons: e.path.flat(), winding: e.winding}, f.long(8))
			e.path, e.isPath = nil, false
		},
		75: func(e *enhanced, f fields) { // ExtSelectClipRgn
			other := clip{}
			if f.long(8) != 0 {
				other = other.intersect(readRegion(f.from(16)).apply(e.page))
			}
			e.combine(other, f.long(12))
		},
		71: func(e *enhanced, f fields) { // FillRgn
			if ink, found := e.object(f.long(28)).(*brush); found {
				e.fillRegion(readRegion(f.from(32)), ink)
			}
		},
		74: func(e *enhanced, f fields) { e.fillRegion(readRegion(f.from(28)), e.brush) }, // PaintRgn

		70: func(e *enhanced, f fields) { // GdiComment
			const header, dual = 0x4001, 1
			if string(f.part(12, 4)) == "EMF+" && f.word(16) == header {
				e.isPlus = f.word(18)&dual == 0
			}
		},
	}
	enhancedBitmaps = map[uint32]func(e *enhanced, f fields) error{
		76: func(e *enhanced, f fields) error { // BitBlt
			t := f.transfer()
			t.sourceSize = t.size
			return e.put(t)
		},
		78: func(e *enhanced, f fields) error { // MaskBlt. The mask has no effect.
			t := f.transfer()
			t.sourceSize, t.operation = t.size, copySource
			return e.put(t)
		},
		77: func(e *enhanced, f fields) error { return e.put(f.transfer()) }, // StretchBlt
		114: func(e *enhanced, f fields) error { // AlphaBlend
			const hasAlpha = 1
			t := f.transfer()
			t.blend = &blend{opacity: float32(t.operation>>16&0xff) / 0xff, hasAlpha: t.operation>>24&hasAlpha != 0}
			t.operation = copySource
			return e.put(t)
		},
		116: func(e *enhanced, f fields) error { // TransparentBlt
			t := f.transfer()
			t.blend = &blend{opacity: 1, key: color(t.operation) & white, hasKey: true}
			t.operation = copySource
			return e.put(t)
		},
		80: func(e *enhanced, f fields) error { // SetDIBitsToDevice
			t := transfer{at: f.point(24), size: f.point(40), source: f.point(32), sourceSize: f.point(40), operation: copySource, fromBottom: true, usage: f.long(64)}
			t.header, t.pixels = f.bitmap(48)
			return e.put(t)
		},
		81: func(e *enhanced, f fields) error { // StretchDIBits
			t := transfer{at: f.point(24), size: f.point(72), source: f.point(32), sourceSize: f.point(40), operation: f.long(68), fromBottom: true, usage: f.long(64)}
			t.header, t.pixels = f.bitmap(48)
			return e.put(t)
		},
		93:  patternBrush,                                                          // CreateMonoBrush
		94:  patternBrush,                                                          // CreateDIBPatternBrushPt
		83:  func(e *enhanced, f fields) error { return e.extendedText(f, false) }, // ExtTextOutA
		84:  func(e *enhanced, f fields) error { return e.extendedText(f, true) },  // ExtTextOutW
		108: smallTextOut,
		118: gradientFill,
	}
}

// scaleBy multiplies a size with the fractions in a record.
func scaleBy(size *draw.Point, f fields) {
	scale(size, f.integer(8), f.integer(12), f.integer(16), f.integer(20))
}

// affine returns the matrix with six numbers.
func (f fields) affine(at int) draw.Affine {
	return draw.Affine{SX: f.float(at), RX: f.float(at + 4), RY: f.float(at + 8), SY: f.float(at + 12), TX: f.float(at + 16), TY: f.float(at + 20)}
}

// setWorld changes the matrix before the window. A matrix without a result has no effect.
func (e *enhanced) setWorld(a draw.Affine) {
	for _, v := range [...]float64{a.SX, a.RX, a.RY, a.SY, a.TX, a.TY} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return
		}
	}
	e.world = a
}

// modifyWorld changes the matrix before the window. It is the function ModifyWorldTransform.
func modifyWorld(e *enhanced, f fields) {
	const reset, before, after, replace = 1, 2, 3, 4
	a := f.affine(8)
	switch f.long(32) {
	case reset:
		e.world = draw.Identity
	case before:
		e.setWorld(e.world.Times(a))
	case after:
		e.setWorld(a.Times(e.world))
	case replace:
		e.setWorld(a)
	}
}

// object returns an object from the table, or one that is always there.
func (e *enhanced) object(number uint32) object {
	const isStock = 1 << 31
	if number&isStock != 0 {
		return stock(number &^ isStock)
	}
	return e.player.object(int(number))
}

// emfFont reads a font of a file with the format EMF.
func emfFont(f fields) *font {
	const tenths, nameAt, nameSize = 10, 28, 64
	result := &font{height: float64(f.integer(0)), width: float64(f.integer(4)), angle: float64(f.integer(8)) / tenths, weight: f.integer(16)}
	if flags := f.part(20, 8); flags != nil {
		result.kind = kindOf(flags[7])
		result.italic, result.underline, result.strike, result.charset = flags[0] != 0, flags[1] != 0, flags[2] != 0, flags[3]
	}
	name := f.from(nameAt)
	result.name = string(name[:min(len(name), nameSize)].text())
	return result
}

// extendedPen makes a pen with more settings. It is the function ExtCreatePen.
func extendedPen(e *enhanced, f fields) {
	const geometric, largest = 0x10000, 16
	style := f.long(28)
	p := newPen(style, float64(f.long(32)), color(f.long(40)))
	if p.isWide = style&geometric != 0; !p.isWide {
		p.width = 0
	}
	if f.long(36) == noBrush {
		p.style = noPen
	}
	if p.style == userPen {
		for i := range min(f.long(48), largest) {
			p.lengths = append(p.lengths, float64(f.long(52+4*int(i))))
		}
	}
	e.keep(f.integer(8), p)
}

// patternBrush makes a brush with a bitmap.
func patternBrush(e *enhanced, f fields) error {
	return e.keepTile(f.integer(8), func() (*raster.Image, error) {
		header, pixels := f.bitmap(16)
		return e.bitmap(header, pixels, f.long(12), nil)
	})
}

// points returns the positions of a shape with one list.
func (e *enhanced) points(f fields, short bool) []draw.Point {
	return f.points(afterBox+4, f.integer(afterBox), short)
}

// polygon draws a shape with straight lines.
//
// Parameters:
//   - f: the record.
//   - short: the numbers have 16 bits.
//   - closed: the shape is an area.
func (e *enhanced) polygon(f fields, short, closed bool) {
	e.shape(polygon(e.points(f, short), closed), closed, true)
}

// polygons draws a shape with a number of contours. Refer to [enhanced.polygon] for the parameters.
func (e *enhanced) polygons(f fields, short, closed bool) {
	counts := make([]int, min(f.long(afterBox), uint32(len(f)/4)))
	for i := range counts {
		counts[i] = f.integer(afterBox + 8 + 4*i)
	}
	points := f.points(afterBox+8+4*len(counts), f.integer(afterBox+4), short)
	e.shape(split(points, counts, closed), closed, true)
}

// bezier draws curves.
//
// Parameters:
//   - f: the record.
//   - short: the numbers have 16 bits.
//   - connected: the curves start at the current position.
func (e *enhanced) bezier(f fields, short, connected bool) {
	points := e.points(f, short)
	if connected {
		e.lineTo(curves(points)...)
	} else if len(points) > 0 {
		e.shape(outline{{start: points[0], parts: curves(points[1:])}}, false, true)
	}
}

// polyDraw draws lines and curves with a type for each point. It is the function PolyDraw.
//
// Parameters:
//   - f: the record.
//   - short: the numbers have 16 bits.
func (e *enhanced) polyDraw(f fields, short bool) {
	const closeFigure, lineType, curveType, moveType = 1, 2, 4, 6
	points, size := e.points(f, short), 8
	if short {
		size = 4
	}
	types := f.part(afterBox+4+size*f.integer(afterBox), f.integer(afterBox))
	if len(types) < len(points) {
		return
	}
	wasPath := e.isPath
	if !wasPath { // Collect the shape before the pen draws it.
		e.path, e.isPath = nil, true
		e.moveTo(e.place)
	}
	for i := 0; i < len(points); i++ {
		switch types[i] &^ closeFigure {
		case moveType:
			e.moveTo(points[i])
		case lineType:
			e.lineTo(part{points[i]})
		case curveType:
			if i+2 < len(points) {
				e.lineTo(part(points[i : i+3 : i+3]))
				i += 2
			}
		}
		if n := len(e.path); types[i]&closeFigure != 0 && n > 0 {
			e.path[n-1].closed = true
		}
	}
	if !wasPath {
		e.usePath(false, true)
	}
}

// usePath draws the path and removes it.
//
// Parameters:
//   - fill: use the brush.
//   - stroke: use the pen.
func (e *enhanced) usePath(fill, stroke bool) {
	o := e.path
	e.path, e.isPath = nil, false
	e.paint(o, fill, stroke)
}

// curve returns the part of an ellipse in a record.
//
// Parameters:
//   - f: the record.
//   - kind: the type of the shape.
func (e *enhanced) curve(f fields, kind int) outline {
	return e.arc(f.box(8), f.point(24), f.point(32), e.clockwise, kind)
}

// angleArc draws a line and then a part of a circle. It is the function AngleArc.
func angleArc(e *enhanced, f fields) {
	center, radius := f.point(8), float64(f.long(16))
	from, sweep := f.float(20), f.float(24)
	if math.IsNaN(from+sweep) || math.IsInf(from+sweep, 0) {
		return
	}
	const degree = math.Pi / 180
	c := arc(center, draw.Point{X: radius, Y: radius}, -from*degree, -(from+min(max(sweep, -360), 360))*degree)
	e.lineTo(append([]part{{c.start}}, c.parts...)...)
}

// apply returns the areas of a region on the image.
func (r region) apply(a draw.Affine) []rectangle {
	result := make([]rectangle, len(r))
	for i, v := range r {
		result[i] = newRectangle(a.Apply(draw.Point{X: v.left, Y: v.top}), a.Apply(draw.Point{X: v.right, Y: v.bottom}))
	}
	return result
}

// readRegion reads a list of areas.
func readRegion(f fields) region {
	const start, size = 32, 16
	result := make(region, 0, min(int(f.long(8)), len(f.from(start))/size))
	for i := range cap(result) {
		result = append(result, f.box(start+i*size))
	}
	return result
}

// combine changes the clip.
//
// Parameters:
//   - other: the new area.
//   - method: how the function uses the old area.
func (e *enhanced) combine(other clip, method uint32) {
	const intersect, subtract = 1, 4
	switch method {
	case intersect:
		e.setClip(e.clip.and(other))
	case subtract:
		for _, r := range other.boxes() {
			e.limit(r.without())
		}
	default: // The function replaces the old area. The methods that add areas are unusual.
		e.setClip(other)
	}
}

// transfer returns the parameters of a record that copies a bitmap.
func (f fields) transfer() transfer {
	t := transfer{at: f.point(24), size: f.point(32), operation: f.long(40), source: f.point(44), usage: f.long(80), sourceSize: f.point(100)}
	t.header, t.pixels = f.bitmap(84)
	return t
}

// bitmap returns the header with the color table, and the pixels of a bitmap.
//
// Parameters:
//   - at: the position of the four numbers that tell where the two parts are.
func (f fields) bitmap(at int) (header, pixels []byte) {
	header = f.part(f.integer(at), f.integer(at+4))
	if pixels = f.part(f.integer(at+8), f.integer(at+12)); pixels == nil {
		pixels = []byte{}
	}
	return header, pixels
}

// extendedText draws a text with a position for each letter.
//
// Parameters:
//   - f: the record.
//   - wide: each character has two bytes.
func (e *enhanced) extendedText(f fields, wide bool) error {
	text := writing{at: f.point(36), options: f.long(52), box: f.box(56)}
	count, start := f.integer(44), f.integer(48)
	if text.text = f.characters(e.font, start, count, wide); len(text.text) != count { // There are characters with two units.
		return e.write(text)
	}
	step := 4
	if text.options&pairedText != 0 {
		step = 8
	}
	if at := f.integer(72); at != 0 && f.part(at, count*step) != nil {
		text.advances = make([]float64, count)
		for i := range count {
			text.advances[i] = float64(f.integer(at + i*step))
		}
	}
	return e.write(text)
}

// characters returns a text of a record.
//
// Parameters:
//   - font: the font, which selects the character set.
//   - start: the position.
//   - count: the number of units.
//   - wide: each unit has two bytes.
func (f fields) characters(font *font, start, count int, wide bool) []rune {
	if count < 0 || count > len(f) {
		return nil
	}
	if wide {
		return f.part(start, 2*count).text()
	}
	return font.decode(f.part(start, count))
}

// smallTextOut draws a text without positions for the letters. It is the function SmallTextOut.
func smallTextOut(e *enhanced, f fields) error {
	const withoutBox = 0x100
	text := writing{at: f.point(8), options: f.long(20)}
	start := 36
	if text.options&withoutBox == 0 {
		text.box = f.box(start)
		start += 16
	}
	text.text = f.characters(e.font, start, f.integer(16), text.options&smallText == 0)
	return e.write(text)
}

// gradientFill fills areas with a change from one color to another. It is the function GradientFill.
func gradientFill(e *enhanced, f fields) error {
	const start, vertexSize, vertical, triangles = 36, 16, 1, 2
	count, areas, mode := int(f.long(24)), int(f.long(28)), f.long(32)
	numbers, size := start+count*vertexSize, 8
	if mode == triangles {
		size = 12
	}
	for i := range min(areas, len(f.from(numbers))/size) {
		var corners [3]draw.Point
		var ink [3]color
		for j := range size / 4 {
			at := start + vertexSize*int(f.long(numbers+i*size+4*j))
			corners[j] = f.point(at)
			ink[j] = color(f.word(at+8)>>8) | color(f.word(at+10)>>8)<<8 | color(f.word(at+12)>>8)<<16
		}
		if mode == triangles { // The triangle has the color of its center.
			o := polygon(corners[:], true).apply(e.matrix())
			old := e.brush
			e.brush = &brush{color: mean(ink[:])}
			e.paint(o, true, false)
			e.brush = old
			continue
		}
		m, err := gradient(ink[0], ink[1], mode == vertical, e.DecodeOptions)
		if err != nil {
			return err
		}
		t := transfer{at: corners[0], size: draw.Point{X: corners[1].X - corners[0].X, Y: corners[1].Y - corners[0].Y}, operation: copySource, bitmap: m}
		if err := e.put(t); err != nil {
			return err
		}
	}
	return nil
}

// mean returns the mean of some colors.
func mean(list []color) (result color) {
	for shift := 0; shift < 24; shift += 8 {
		sum := color(0)
		for _, c := range list {
			sum += c >> shift & 0xff
		}
		result |= sum / color(len(list)) << shift
	}
	return result
}

// gradient returns a line of pixels that change from one color to another.
//
// Parameters:
//   - from, to: the colors.
//   - vertical: the line goes down.
//   - o: the options.
func gradient(from, to color, vertical bool, o *format.DecodeOptions) (*raster.Image, error) {
	const length = 256
	width, height := length, 1
	if vertical {
		width, height = height, width
	}
	m, err := o.NewImage(width, height, raster.SRGB, raster.Alpha)
	if err != nil {
		return nil, err
	}
	m.Depth = 8
	n := 0
	m.EachPixel(func(pixel []float32) {
		for i := range 3 {
			a, b := float32(from>>(8*i)&0xff), float32(to>>(8*i)&0xff)
			pixel[i] = raster.Max / 255 * (a + float32((b-a)*(float32(n)/(length-1))))
		}
		pixel[3] = raster.Max
		n++
	})
	return m, nil
}
