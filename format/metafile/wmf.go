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

// Changed: ported to Go from coders/wmf.c in ImageMagick 7.1.2-39. The functions of the library libwmf are new code.

package metafile

import (
	"bytes"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// placeable is the mark of a file with an additional header, which gives the size of the drawing.
var placeable = []byte{0xd7, 0xcd, 0xc6, 0x9a}

// Sizes of the headers in bytes.
const (
	placeableSize = 22
	headerSize    = 18
	recordSize    = 6
)

// isWMF tells if a file is a drawing with the format WMF.
func isWMF(start []byte) bool {
	return bytes.HasPrefix(start, placeable) || bytes.HasPrefix(start, []byte{1, 0, 9, 0}) || bytes.HasPrefix(start, []byte{2, 0, 9, 0})
}

// These are the numbers of the records that the measurement uses.
const (
	setWindowOrigin = 0x020b
	setWindowSize   = 0x020c
)

// words has the parameters of a record in a file with the format WMF. Most records have them in the opposite order of the function.
type words fields

// at returns a parameter.
func (w words) at(i int) float64 { return float64(int16(fields(w).word(2 * i))) }

// integer returns a parameter without a sign.
func (w words) integer(i int) int { return int(fields(w).word(2 * i)) }

// long returns a parameter with 32 bits.
func (w words) long(i int) uint32 { return fields(w).long(2 * i) }

// from returns the bytes from a parameter.
func (w words) from(i int) fields { return fields(w).from(2 * i) }

// point returns a position, which has the y coordinate first.
func (w words) point(i int) draw.Point { return draw.Point{X: w.at(i + 1), Y: w.at(i)} }

// box returns an area. The bottom right corner is first.
func (w words) box(i int) rectangle { return newRectangle(w.point(i+2), w.point(i)) }

// decodeWMF reads a file with the format WMF. It is the function [format.Format.Decode].
func decodeWMF(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data, err := open(s)
	if err != nil {
		return nil, err
	}
	var frame rectangle
	inch := 0.0
	if bytes.HasPrefix(data, placeable) {
		frame = newRectangle(data.shortPoint(6), data.shortPoint(10))
		inch = float64(data.word(14))
		data = data.from(placeableSize)
	}
	if kind := data.word(0); kind != 1 && kind != 2 || data.word(2) != headerSize/2 {
		return nil, fmt.Errorf("header: %w", format.ErrCorrupt)
	}
	data = data.from(headerSize)
	window, err := windowOf(data, o, frame)
	if err != nil {
		return nil, err
	}
	if frame.left == frame.right || frame.top == frame.bottom {
		frame = newRectangle(window.window, draw.Point{X: window.window.X + window.windowSize.X, Y: window.window.Y + window.windowSize.Y})
	}
	width, height := frame.right-frame.left, frame.bottom-frame.top
	if inch == 0 { // The file does not tell the size of its unit.
		const twips, small = 1440, 1024
		if inch = twips; width*height < small*small {
			inch = usualDensity
		}
	}
	d := density(o)
	size := draw.Point{X: math.Ceil(width / inch * d.X), Y: math.Ceil(height / inch * d.Y)}
	if !(size.X > 0) || !(size.Y > 0) {
		return nil, fmt.Errorf("size of the drawing: %w", format.ErrCorrupt)
	}
	// The C program makes the shapes as large as the image, and does not use the window for this.
	page := draw.Affine{SX: size.X, SY: size.Y}
	p := newPlayer(o, page, size)
	p.mapping = window
	if err := p.records(data); err != nil {
		return nil, err
	}
	b := p.bounds
	if width, height = b.right-b.left, b.bottom-b.top; !(width > 0) || !(height > 0) {
		return nil, fmt.Errorf("empty drawing: %w", format.ErrCorrupt)
	}
	fit := draw.Affine{SX: size.X / width, SY: size.Y / height, TX: -b.left * size.X / width, TY: -b.top * size.Y / height}
	p = newPlayer(o, fit.Times(page), size)
	p.mapping = window
	if err := p.records(data); err != nil {
		return nil, err
	}
	return p.render()
}

// windowOf returns the mapping for the start of a drawing. The full page has the size 1.
//
// If the file has no window, the window is the area in the additional header, or the area of all shapes.
//
// Parameters:
//   - data: the records.
//   - o: the options.
//   - frame: the area in the additional header.
func windowOf(data fields, o *format.DecodeOptions, frame rectangle) (mapping, error) {
	m := mapping{mode: anisotropicMode, viewSize: draw.Point{X: 1, Y: 1}, world: draw.Identity}
	hasOrigin, hasSize := false, false
	err := eachWMF(data, func(function uint16, w words) error {
		if function == setWindowOrigin && !hasOrigin {
			m.window, hasOrigin = w.point(0), true
		}
		if function == setWindowSize && !hasSize && w.at(0) != 0 && w.at(1) != 0 {
			m.windowSize, hasSize = w.point(0), true
		}
		return nil
	})
	if err != nil || hasSize {
		return m, err
	}
	if frame.left == frame.right || frame.top == frame.bottom {
		p := newPlayer(o, draw.Identity, draw.Point{X: far, Y: far})
		p.windowSize, p.viewSize, p.mode = m.viewSize, m.viewSize, anisotropicMode
		if err := p.records(data); err != nil {
			return m, err
		}
		if frame = p.bounds; !(frame.left < frame.right) || !(frame.top < frame.bottom) {
			return m, fmt.Errorf("empty drawing: %w", format.ErrCorrupt)
		}
		if hasOrigin { // The measurement started at this position.
			frame.left, frame.right = frame.left+m.window.X, frame.right+m.window.X
			frame.top, frame.bottom = frame.top+m.window.Y, frame.bottom+m.window.Y
		}
	}
	m.window, m.windowSize = draw.Point{X: frame.left, Y: frame.top}, draw.Point{X: frame.right - frame.left, Y: frame.bottom - frame.top}
	return m, nil
}

// eachWMF calls a function for each record.
//
// Parameters:
//   - data: the records.
//   - do: gets the number of the function and the parameters.
func eachWMF(data fields, do func(function uint16, w words) error) error {
	for len(data) >= recordSize {
		size, function := uint64(data.long(0))*2, data.word(4)
		if function == 0 {
			return nil
		}
		if size < recordSize || size > uint64(len(data)) {
			return fmt.Errorf("record %#04x: %w", function, format.ErrCorrupt)
		}
		if err := do(function, words(data[recordSize:size])); err != nil {
			return err
		}
		data = data[size:]
	}
	return nil
}

// records does all records of a file.
func (p *player) records(data fields) error {
	return eachWMF(data, func(function uint16, w words) error {
		if do := functions[function]; do != nil {
			do(p, w)
			return nil
		}
		if do := bitmapFunctions[function]; do != nil {
			return tolerate(do(p, w, function))
		}
		return nil
	})
}

// functions has the function for each record that cannot have an error. The names are those of the functions of Windows.
var functions map[uint16]func(p *player, w words)

// bitmapFunctions has the function for each record with a bitmap or a text.
var bitmapFunctions map[uint16]func(p *player, w words, function uint16) error

func init() {
	functions = map[uint16]func(p *player, w words){
		0x001e:          func(p *player, _ words) { p.save() },                                          // SaveDC
		0x0127:          func(p *player, w words) { p.restore(int(w.at(0))) },                           // RestoreDC
		0x0201:          func(p *player, w words) { p.backColor = color(w.long(0)) },                    // SetBkColor
		0x0102:          func(p *player, w words) { p.isTransparent = w.integer(0) == transparentMode }, // SetBkMode
		0x0104:          func(p *player, w words) { p.operation = uint32(w.integer(0)) },                // SetROP2
		0x0106:          func(p *player, w words) { p.winding = w.integer(0) == windingMode },           // SetPolyFillMode
		0x0209:          func(p *player, w words) { p.textColor = color(w.long(0)) },                    // SetTextColor
		0x012e:          func(p *player, w words) { p.align = uint32(w.integer(0)) },                    // SetTextAlign
		setWindowOrigin: func(p *player, w words) { p.window = w.point(0) },                             // SetWindowOrg
		setWindowSize:   func(p *player, w words) { p.windowSize = w.point(0) },                         // SetWindowExt
		0x020f:          func(p *player, w words) { p.window.X += w.at(1); p.window.Y += w.at(0) },      // OffsetWindowOrg
		0x0410: func(p *player, w words) { // ScaleWindowExt
			scale(&p.windowSize, int(w.at(3)), int(w.at(2)), int(w.at(1)), int(w.at(0)))
		},
		0x0213: func(p *player, w words) { p.lineTo(part{w.point(0)}) },               // LineTo
		0x0214: func(p *player, w words) { p.moveTo(w.point(0)) },                     // MoveTo
		0x0415: func(p *player, w words) { p.limit(p.device(w.box(0)).without()) },    // ExcludeClipRect
		0x0416: func(p *player, w words) { p.limit([]rectangle{p.device(w.box(0))}) }, // IntersectClipRect
		0x0817: func(p *player, w words) {
			p.shape(p.arc(w.box(4), w.point(2), w.point(0), false, openArc), false, true)
		}, // Arc
		0x081a: func(p *player, w words) { p.shape(p.arc(w.box(4), w.point(2), w.point(0), false, pieArc), true, true) }, // Pie
		0x0830: func(p *player, w words) {
			p.shape(p.arc(w.box(4), w.point(2), w.point(0), false, chordArc), true, true)
		}, // Chord
		0x0418: func(p *player, w words) { p.shape(ellipse(w.box(0)), true, true) },                                      // Ellipse
		0x041b: func(p *player, w words) { p.shape(polygon(w.box(0).corners(), true), true, true) },                      // Rectangle
		0x061c: func(p *player, w words) { p.shape(roundRectangle(w.box(2), w.at(1)/2, w.at(0)/2), true, true) },         // RoundRect
		0x041f: func(p *player, w words) { p.dot(w.point(2), color(w.long(0))) },                                         // SetPixel
		0x0324: func(p *player, w words) { p.shape(polygon(w.from(1).points(0, w.integer(0), true), true), true, true) }, // Polygon
		0x0325: func(p *player, w words) {
			p.shape(polygon(w.from(1).points(0, w.integer(0), true), false), false, true)
		}, // Polyline
		0x0538: polyPolygon,
		0x0228: func(p *player, w words) { // FillRegion
			if ink, found := p.object(w.integer(1)).(*brush); found {
				p.fillRegion(p.object(w.integer(0)), ink)
			}
		},
		0x012b: func(p *player, w words) { p.fillRegion(p.object(w.integer(0)), p.brush) },   // PaintRegion
		0x012c: func(p *player, w words) { p.setClip(p.regionClip(p.object(w.integer(0)))) }, // SelectClipRegion
		0x012d: func(p *player, w words) { // SelectObject
			if o := p.object(w.integer(0)); o != nil {
				o.use(&p.context)
			}
		},
		0x0234: func(p *player, w words) { // SelectPalette
			if o, found := p.object(w.integer(0)).(palette); found {
				o.use(&p.context)
			}
		},
		0x01f0: func(p *player, w words) { // DeleteObject
			if n := w.integer(0); n < len(p.objects) {
				p.objects[n] = nil
			}
		},
		0x00f7: func(p *player, w words) { p.keep(-1, readPalette(w.from(1))) }, // CreatePalette
		0x02fa: func(p *player, w words) {
			p.keep(-1, newPen(uint32(w.integer(0)), math.Abs(w.at(1)), color(w.long(3))))
		}, // CreatePenIndirect
		0x02fb: func(p *player, w words) { p.keep(-1, wmfFont(fields(w))) }, // CreateFontIndirect
		0x02fc: func(p *player, w words) { // CreateBrushIndirect
			p.keep(-1, &brush{style: min(uint32(w.integer(0)), hatchBrush), color: color(w.long(1)), hatch: uint32(w.integer(3))})
		},
		0x06ff: func(p *player, w words) { p.keep(-1, wmfRegion(w)) }, // CreateRegion
	}
	bitmapFunctions = map[uint16]func(p *player, w words, function uint16) error{
		0x0521: textOut,
		0x0a32: extendedTextOut,
		0x061d: func(p *player, w words, _ uint16) error { // PatBlt
			return p.put(transfer{at: w.point(4), size: w.point(2), operation: w.long(0)})
		},
		0x0922: bitBlt,     // BitBlt
		0x0940: bitBlt,     // DIBBitBlt
		0x0b23: stretchBlt, // StretchBlt
		0x0b41: stretchBlt, // DIBStretchBlt
		0x0f43: func(p *player, w words, _ uint16) error { // StretchDIB
			return p.put(transfer{at: w.point(9), size: w.point(7), source: w.point(5), sourceSize: w.point(3), operation: w.long(0),
				fromBottom: true, header: w.from(11), usage: uint32(w.integer(2))})
		},
		0x0d33: func(p *player, w words, _ uint16) error { // SetDIBToDev
			return p.put(transfer{at: w.point(7), size: w.point(5), source: w.point(3), sourceSize: w.point(5), operation: copySource,
				fromBottom: true, header: w.from(9), usage: uint32(w.integer(0))})
		},
		0x0142: func(p *player, w words, _ uint16) error { // DIBCreatePatternBrush
			return p.keepTile(-1, func() (*raster.Image, error) { return p.bitmap(w.from(2), nil, uint32(w.integer(1)), nil) })
		},
		0x01f9: func(p *player, w words, _ uint16) error { // CreatePatternBrush
			return p.keepTile(-1, func() (*raster.Image, error) { return p.oldBitmap(w.from(0), 22) })
		},
	}
}

// These are values in the records.
const (
	transparentMode = 1
	windingMode     = 2
)

// keepTile puts a brush with a bitmap into the table. If the bitmap is not correct, the brush has no tile.
//
// Parameters:
//   - number: the position in the table, or -1.
//   - read: returns the bitmap.
func (p *player) keepTile(number int, read func() (*raster.Image, error)) error {
	m, err := read()
	p.keep(number, &brush{style: tileBrush, tile: m})
	return err
}

// dot fills one pixel.
func (p *player) dot(at draw.Point, ink color) {
	at = p.matrix().Apply(at)
	at = draw.Point{X: math.Floor(at.X), Y: math.Floor(at.Y)}
	p.area([]rectangle{{at.X, at.Y, at.X + 1, at.Y + 1}}, &brush{color: ink})
}

// polyPolygon draws polygons as one shape. It is the function PolyPolygon.
func polyPolygon(p *player, w words) {
	counts := make([]int, min(w.integer(0), len(w)/2))
	total := 0
	for i := range counts {
		counts[i] = w.integer(i + 1)
		total += counts[i]
	}
	p.shape(split(w.from(1+len(counts)).points(0, total, true), counts, true), true, true)
}

// devices returns the areas of a region on the image.
func (p *player) devices(r region) []rectangle {
	list := make([]rectangle, len(r))
	for i := range r {
		list[i] = p.device(r[i])
	}
	return list
}

// fillRegion fills an object that is a region.
func (p *player) fillRegion(o object, ink *brush) {
	if r, found := o.(region); found {
		p.area(p.devices(r), ink)
	}
}

// regionClip returns the clip for a region. Other objects have no limits.
func (p *player) regionClip(o object) clip {
	if r, found := o.(region); found {
		return clip{}.intersect(p.devices(r))
	}
	return clip{}
}

// readPalette reads a list of colors. It starts with the number of colors.
func readPalette(f fields) palette {
	result := make(palette, min(int(f.word(0)), len(f)/4))
	for i := range result {
		result[i] = color(f.long(2+4*i)) & white
	}
	return result
}

// wmfFont reads a font of a file with the format WMF.
func wmfFont(f fields) *font {
	const tenths, nameAt = 10, 18
	result := &font{height: float64(int16(f.word(0))), width: float64(int16(f.word(2))), angle: float64(int16(f.word(4))) / tenths, weight: int(f.word(8))}
	if flags := f.part(10, 8); flags != nil {
		result.kind = kindOf(flags[7])
		result.italic, result.underline, result.strike, result.charset = flags[0] != 0, flags[1] != 0, flags[2] != 0, flags[3]
	}
	name, _, _ := bytes.Cut(f.from(nameAt), []byte{0})
	result.name = string((&font{}).decode(name))
	return result
}

// wmfRegion reads a region. It is a list of lines, and each line has the left and right ends of its parts.
func wmfRegion(w words) region {
	const start = 11
	result, at := region{}, start
	for range w.integer(5) {
		count := w.integer(at)
		if len(w.from(at)) < 2*(count+4) {
			break
		}
		for i := 0; i+1 < count; i += 2 {
			result = append(result, rectangle{w.at(at + 3 + i), w.at(at + 1), w.at(at + 4 + i), w.at(at + 2)})
		}
		at += count + 4
	}
	return result
}

// textOut draws a text. It is the function TextOut.
func textOut(p *player, w words, _ uint16) error {
	count := w.integer(0)
	end := 1 + (count+1)/2
	return p.write(writing{at: w.point(end), text: p.font.decode(w.from(1).part(0, count))})
}

// extendedTextOut draws a text with a position for each letter. It is the function ExtTextOut.
func extendedTextOut(p *player, w words, _ uint16) error {
	text := writing{at: w.point(0), options: uint32(w.integer(3))}
	count, start := w.integer(2), 4
	if text.options&(opaqueText|clippedText) != 0 {
		text.box = newRectangle(w.from(4).shortPoint(0), w.from(6).shortPoint(0))
		start = 8
	}
	text.text = p.font.decode(w.from(start).part(0, count))
	start += (count + 1) / 2
	if len(w.from(start)) >= 2*count {
		text.advances = make([]float64, count)
		for i := range count {
			text.advances[i] = w.at(start + i)
		}
	}
	return p.write(text)
}

// withoutBitmap tells if a record of the functions BitBlt and StretchBlt has no bitmap. Then it has an additional parameter.
func withoutBitmap(w words, function uint16) bool { return len(w)/2+3 == int(function>>8)+3 }

// attach adds the bitmap of a record to the parameters.
//
// Parameters:
//   - t: the parameters.
//   - data: the bitmap.
//   - function: the number of the record.
func (p *player) attach(t *transfer, data fields, function uint16) (err error) {
	if function == 0x0940 || function == 0x0b41 {
		t.header = data
		return nil
	}
	t.bitmap, err = p.oldBitmap(data, 0)
	return err
}

// bitBlt copies a bitmap without a change of its size.
func bitBlt(p *player, w words, function uint16) error {
	t := transfer{operation: w.long(0), source: w.point(2)}
	if withoutBitmap(w, function) {
		t.at, t.size = w.point(7), w.point(5)
		return p.put(t)
	}
	t.at, t.size, t.sourceSize = w.point(6), w.point(4), w.point(4)
	if err := p.attach(&t, w.from(8), function); err != nil {
		return err
	}
	return p.put(t)
}

// stretchBlt copies a bitmap and changes its size.
func stretchBlt(p *player, w words, function uint16) error {
	t := transfer{operation: w.long(0), sourceSize: w.point(2), source: w.point(4)}
	if withoutBitmap(w, function) {
		t.at, t.size = w.point(9), w.point(7)
		return p.put(t)
	}
	t.at, t.size = w.point(8), w.point(6)
	if err := p.attach(&t, w.from(10), function); err != nil {
		return err
	}
	return p.put(t)
}
