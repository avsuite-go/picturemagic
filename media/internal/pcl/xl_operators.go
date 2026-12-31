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
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// clipState has the clipping area of PCL XL.
type clipState struct{ area *pdffile.Clip }

// limitPath makes a path the clipping area.
//
// Parameters:
//   - path: the path on the PDF page.
//   - a: the attributes. They can select the area outside of the path.
//   - replace: the area replaces the last one. If it is false, only the common part remains.
func (x *stream) limitPath(path shape.Path, a attributes, replace bool) error {
	evenOdd := x.clipEvenOdd
	if a.integer(attrClipRegion, 0) == 1 {
		var all shape.Path
		all.Rectangle(shape.Identity, -x.width, -x.height, 3*x.width, 3*x.height)
		all.Add(&path, shape.Identity)
		path, evenOdd = all, true
	}
	if x.area = x.clip.area; replace {
		x.area = nil
	}
	err := x.limitTo(path, evenOdd)
	x.clip.area = x.area
	return err
}

// clips returns an operator that makes the current path the clipping area. Refer to [stream.limitPath] for the parameter.
func clips(replace bool) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, _ *decoder) error { return x.limitPath(x.path, a, replace) }
}

// change returns an operator that only changes the settings.
func change(set func(x *stream, a attributes)) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, _ *decoder) error {
		set(x, a)
		return nil
	}
}

// reads returns an operator that has data.
func reads(use func(x *stream, a attributes, data []byte) error) func(x *stream, a attributes, d *decoder) error {
	return func(x *stream, a attributes, d *decoder) error {
		data, err := d.embedded()
		if err != nil {
			return err
		}
		return use(x, a, data)
	}
}

// pair returns the two numbers of an attribute.
func (a attributes) pair(name int) (shape.Point, bool) {
	v := a[name].numbers
	if len(v) < 2 {
		return shape.Point{}, false
	}
	return shape.Pt(v[0], v[1]), true
}

// execute is the operator "ExecStream".
func (x *stream) execute(name string, d *decoder) error {
	data := x.streams[name]
	if data == nil || x.calls >= largestStreamsInOther {
		return nil
	}
	if err := x.spend(len(data) + 1); err != nil {
		return err
	}
	x.calls++
	order := x.order
	inner := openStream(data, d.order)
	x.order = inner.order
	err := x.run(inner)
	x.calls, x.order = x.calls-1, order
	return err
}

// streamOperators has the operators of PCL XL.
var streamOperators map[int]func(x *stream, a attributes, d *decoder) error

func init() {
	streamOperators = map[int]func(x *stream, a attributes, d *decoder) error{
		0x41: change((*stream).setUnits), // BeginSession
		0x43: change((*stream).beginPage),
		0x44: func(x *stream, _ attributes, _ *decoder) error { // EndPage
			if !x.inPage {
				return nil
			}
			x.inPage = false
			return x.eject()
		},
		0x4f: change((*stream).startFont),
		0x50: reads(func(x *stream, _ attributes, data []byte) error { x.header = append(x.header, data...); return nil }),
		0x51: change(func(x *stream, _ attributes) { x.endFont() }),
		0x52: change(func(x *stream, a attributes) { x.name = string(a[attrFontName].bytes) }), // BeginChar
		0x53: reads(func(x *stream, a attributes, data []byte) error {
			x.addLetter(a.integer(attrCharCode, 0), data)
			return nil
		}),
		0x55: change(func(x *stream, a attributes) { delete(x.fonts, string(a[attrFontName].bytes)) }),
		0x5b: change(func(x *stream, a attributes) { // BeginStream
			x.streamName = string(a[attrStreamName].bytes)
			x.streams[x.streamName] = nil
		}),
		0x5c: reads(func(x *stream, _ attributes, data []byte) error {
			x.streams[x.streamName] = append(x.streams[x.streamName], data...)
			return nil
		}),
		0x5e: func(x *stream, a attributes, d *decoder) error { return x.execute(string(a[attrStreamName].bytes), d) },
		0x5f: change(func(x *stream, a attributes) { delete(x.streams, string(a[attrStreamName].bytes)) }),
		0x60: change(func(x *stream, _ attributes) { // PopGS
			if n := len(x.states) - 1; n >= 0 {
				x.streamState, x.states = x.states[n], x.states[:n]
			}
		}),
		0x61: func(x *stream, _ attributes, _ *decoder) error { // PushGS
			if len(x.states) > maxClips {
				return ErrSize
			}
			x.path.Segments = x.path.Segments[:len(x.path.Segments):len(x.path.Segments)] // The two paths must not share new parts.
			x.states = append(x.states, x.streamState)
			return nil
		},
		0x62: clips(true),
		0x63: change(func(x *stream, a attributes) { x.brush = x.readSource(a, attrNullBrush) }),
		0x64: change(func(x *stream, a attributes) { x.text.angle = a.number(attrCharAngle, 0) }),
		0x65: change(func(x *stream, a attributes) {
			if v, ok := a.pair(attrCharScale); ok {
				x.text.scale = v
			}
		}),
		0x66: change(func(x *stream, a attributes) { x.text.shear, _ = a.pair(attrCharShear) }),
		0x67: clips(false),
		0x68: func(x *stream, a attributes, _ *decoder) error { // SetClipRectangle
			if !a.has(attrBoundingBox, 4) {
				return nil
			}
			var path shape.Path
			rectangle(&path, x.matrix, [4]float64(a[attrBoundingBox].numbers), a)
			return x.limitPath(path, a, true)
		},
		0x69: change(func(x *stream, _ attributes) { x.clip.area = nil }),
		0x6a: change((*stream).setSpace),
		0x6b: change(func(x *stream, a attributes) { // SetCursor
			if v, ok := a.pair(attrPoint); ok {
				x.moveTo(v)
			}
		}),
		0x6c: change(func(x *stream, a attributes) { // SetCursorRel
			if v, ok := a.pair(attrPoint); ok {
				x.moveTo(shape.Pt(x.cursor.X+v.X, x.cursor.Y+v.Y))
			}
		}),
		0x6e: change(func(x *stream, a attributes) { x.evenOdd = a.integer(attrFillMode, 0) == 1 }),
		0x6f: change((*stream).setFont),
		0x70: change(func(x *stream, a attributes) { // SetLineDash
			x.nib.Dash, x.nib.DashStart = nil, a.number(attrDashOffset, 0)
			if _, found := a[attrSolidLine]; !found {
				x.nib.Dash = a[attrLineDash].numbers
			}
		}),
		0x71: change(func(x *stream, a attributes) { x.nib.Cap = [4]int{0, 1, 2, 1}[a.integer(attrLineCap, 0)&3] }),
		0x72: change(func(x *stream, a attributes) { x.nib.Join = [4]int{0, 1, 2, 2}[a.integer(attrLineJoin, 0)&3] }),
		0x73: change(func(x *stream, a attributes) { x.nib.Miter = max(a.number(attrMiterLength, 10), 1) }),
		0x74: change(func(x *stream, _ attributes) { x.first = x.matrix }), // SetPageDefaultCTM
		0x75: change(func(x *stream, a attributes) { // SetPageOrigin
			if v, ok := a.pair(attrPageOrigin); ok {
				x.transform(shape.Matrix{1, 0, 0, 1, v.X, v.Y})
			}
		}),
		0x76: change(func(x *stream, a attributes) { // SetPageRotation
			sin, cos := math.Sincos(-a.number(attrPageAngle, 0) * math.Pi / 180)
			x.transform(shape.Matrix{cos, sin, -sin, cos, 0, 0})
		}),
		0x77: change(func(x *stream, a attributes) { // SetPageScale
			v, ok := a.pair(attrPageScale)
			if !ok {
				if u, found := a.pair(attrUnitsPerMeasure); found && u.X > 0 && u.Y > 0 {
					measure := measureOf(a.integer(attrMeasure, 0))
					v, ok = shape.Pt(measure/u.X/x.unit.X, measure/u.Y/x.unit.Y), true
				}
			}
			if ok && v.X != 0 && v.Y != 0 {
				x.transform(shape.Matrix{v.X, 0, 0, v.Y, 0, 0})
			}
		}),
		0x78: change(func(x *stream, a attributes) { x.patternOpaque = a.integer(attrTxMode, 0) == 0 }),
		0x79: change(func(x *stream, a attributes) { x.pen = x.readSource(a, attrNullPen) }),
		0x7a: change(func(x *stream, a attributes) { x.nib.Width = math.Abs(a.number(attrPenWidth, 1)) }),
		0x7b: change(func(x *stream, a attributes) { x.operation = a.integer(attrROP3, usualOperation) & 0xff }),
		0x7c: change(func(x *stream, a attributes) { x.sourceOpaque = a.integer(attrTxMode, 0) == 0 }),
		0x7d: change(func(x *stream, a attributes) { x.text.bold = min(max(a.number(attrCharBold, 0), 0), 1) }),
		0x7f: change(func(x *stream, a attributes) { x.clipEvenOdd = a.integer(attrClipMode, 0) == 1 }),
		0x80: change(func(x *stream, _ attributes) { // SetPathToClip
			x.path = shape.Path{}
			if x.clip.area != nil {
				x.path.Add(x.clip.area.Path, shape.Identity)
			}
		}),
		0x84: change(func(x *stream, _ attributes) { // CloseSubPath
			x.path.CloseLine()
			if inverse, ok := x.matrix.Invert(); ok && x.path.Open {
				x.cursor = inverse.Apply(x.path.Current)
			}
		}),
		0x85: change(func(x *stream, _ attributes) { x.path = shape.Path{} }),
		0x86: func(x *stream, _ attributes, _ *decoder) error { return x.paintPath(&x.path) },
		0x91: change(func(x *stream, a attributes) { // ArcPath
			if a.has(attrBoundingBox, 4) {
				arc(&x.path, x.matrix, [4]float64(a[attrBoundingBox].numbers), a, false)
				if inverse, ok := x.matrix.Invert(); ok {
					x.cursor = inverse.Apply(x.path.Current)
				}
			}
		}),
		0x93: curves(false),
		0x95: curves(true),
		0x96: draws(chord),
		0x97: adds(chord),
		0x98: draws(ellipse),
		0x99: adds(ellipse),
		0x9b: lines(false),
		0x9d: lines(true),
		0x9e: draws(pie),
		0x9f: adds(pie),
		0xa0: draws(rectangle),
		0xa1: adds(rectangle),
		0xa2: draws(roundRectangle),
		0xa3: adds(roundRectangle),
		0xa8: func(x *stream, a attributes, _ *decoder) error { // Text
			area, err := x.letters(a)
			if err != nil {
				return err
			}
			if i, visible := x.source(x.brush); visible {
				return x.fillPath(area, false, i)
			}
			return nil
		},
		0xa9: func(x *stream, a attributes, _ *decoder) error { // TextPath
			area, err := x.letters(a)
			if err == nil {
				x.path.Add(area, shape.Identity)
			}
			return err
		},
		0xb0: func(x *stream, a attributes, _ *decoder) error { return x.startImage(a, -1) },
		0xb1: reads((*stream).readRows),
		0xb2: func(x *stream, _ attributes, _ *decoder) error { return x.endImage() },
		0xb3: func(x *stream, a attributes, _ *decoder) error {
			return x.startImage(a, a.integer(attrPatternDefine, 0))
		},
		0xb4: reads((*stream).readRows),
		0xb5: func(x *stream, _ attributes, _ *decoder) error { return x.endImage() },
	}
}

// transform adds a matrix before the current one.
func (x *stream) transform(m shape.Matrix) { x.matrix = m.Then(x.matrix) }
