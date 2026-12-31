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

package xps

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/media/internal/pdffile"
	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxTiles is the largest number of copies of a brush in an area.
const maxTiles = 1 << 14

// tone is a color with its opacity. The values are from 0 to 1.
type tone struct{ red, green, blue, alpha float64 }

// readColor reads a color such as "#FF8000", "#80FF8000" or "sc#1,1,0.5,0". The result is transparent if the text is not correct.
func readColor(text string) tone {
	text = strings.TrimSpace(text)
	if hex, ok := strings.CutPrefix(text, "#"); ok {
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil || len(hex) != 6 && len(hex) != 8 {
			return tone{}
		}
		if len(hex) == 6 {
			v |= 0xff000000
		}
		part := func(shift int) float64 { return float64(v>>shift&0xff) / 0xff }
		return tone{part(16), part(8), part(0), part(24)}
	}
	if linear, ok := strings.CutPrefix(text, "sc#"); ok {
		v := numbers(linear)
		if len(v) == 3 {
			v = slices.Insert(v, 0, 1)
		}
		if len(v) != 4 {
			return tone{}
		}
		return tone{encode(v[1]), encode(v[2]), encode(v[3]), limit(v[0])}
	}
	if context, ok := strings.CutPrefix(text, "ContextColor "); ok { // The name of an ICC profile is before the numbers.
		_, values, _ := strings.Cut(strings.TrimSpace(context), " ")
		v := numbers(values)
		switch len(v) {
		case 2:
			return tone{limit(v[1]), limit(v[1]), limit(v[1]), limit(v[0])}
		case 4:
			return tone{limit(v[1]), limit(v[2]), limit(v[3]), limit(v[0])}
		case 5:
			ink := func(c float64) float64 { return (1 - limit(c)) * (1 - limit(v[4])) }
			return tone{ink(v[1]), ink(v[2]), ink(v[3]), limit(v[0])}
		}
	}
	return tone{}
}

// limit returns a value from 0 to 1.
func limit(v float64) float64 { return min(max(v, 0), 1) }

// encode changes a linear value to a value of sRGB.
func encode(v float64) float64 {
	if v = limit(v); v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// brush returns the brush of an element, or nil. A color is a brush of the type "SolidColorBrush".
//
// Parameters:
//   - n: the element.
//   - name: the property, such as "Fill".
func (d *drawing) brush(n *node, name string) *node {
	text, e := d.property(n, name)
	if e == nil && text != "" {
		return &node{name: "SolidColorBrush", values: map[string]string{"Color": text}}
	}
	return e
}

// paint fills an area.
//
// Parameters:
//   - area: the area on the PDF page.
//   - nonZero: the rule for its inner part.
//   - brush: the brush.
//   - m: the matrix of the element.
//   - opacity: the opacity of the element.
func (d *drawing) paint(area *shape.Path, nonZero bool, brush *node, m shape.Matrix, opacity float64) {
	if len(area.Segments) == 0 {
		return
	}
	opacity *= limit(brush.number("Opacity", 1))
	if brush.name == "SolidColorBrush" {
		c := readColor(brush.values["Color"])
		if opacity *= c.alpha; opacity == 0 {
			return
		}
		d.out = append(d.out, "q "...)
		if opacity < 1 {
			d.add("%s gs ", d.opacity(opacity))
		}
		d.add("%s rg\n", pdffile.Numbers(c.red, c.green, c.blue))
		d.out = pdffile.AppendPath(d.out, area)
		if nonZero {
			d.out = append(d.out, "f Q\n"...)
		} else {
			d.out = append(d.out, "f* Q\n"...)
		}
		return
	}
	if d.levels >= maxLevels || opacity == 0 {
		return
	}
	d.levels++
	defer func() { d.levels-- }()
	low, high := area.Box(shape.Identity)
	d.out = append(d.out, "q\n"...)
	defer func() { d.out = append(d.out, "Q\n"...) }()
	d.clip(area, nonZero)
	m = d.matrix(brush, "Transform").Then(m)
	switch brush.name {
	case "LinearGradientBrush", "RadialGradientBrush":
		d.gradient(brush, m, opacity, low, high)
	case "ImageBrush":
		p := d.picture(brush.values["ImageSource"])
		if p == nil {
			return
		}
		if opacity < 1 {
			d.add("%s gs ", d.opacity(opacity))
		}
		place, ok := placement(brush)
		if !ok {
			return
		}
		// In the PDF file, a picture is a square with the size 1, and its first row is at the top.
		inner := shape.Matrix{p.width, 0, 0, -p.height, 0, p.height}
		d.tiles(brush, m, low, high, d.object(p, inner.Then(place).Then(m)), inner)
	case "VisualBrush":
		_, visual := d.property(brush, "Visual")
		if visual == nil {
			return
		}
		name := d.group(func() { d.contents(&node{children: []*node{visual}}, shape.Identity) }, opacity < 1)
		if opacity < 1 {
			d.add("%s gs ", d.opacity(opacity))
		}
		d.tiles(brush, m, low, high, name, shape.Identity)
	}
}

// placement returns the matrix that changes the coordinates of the viewbox to those of the viewport. The result is false if one of them has
// no size.
func placement(brush *node) (shape.Matrix, bool) {
	box, port := numbers(brush.values["Viewbox"]), numbers(brush.values["Viewport"])
	if len(box) != 4 || len(port) != 4 || box[2] <= 0 || box[3] <= 0 || port[2] <= 0 || port[3] <= 0 {
		return shape.Identity, false
	}
	x, y := port[2]/box[2], port[3]/box[3]
	return shape.Matrix{x, 0, 0, y, port[0] - box[0]*x, port[1] - box[1]*y}, true
}

// tiles draws the copies of a picture or of a visual that are in an area.
//
// Parameters:
//   - brush: the brush, which has the size of the copies.
//   - m: the matrix of the brush.
//   - low, high: the corners of the area on the PDF page.
//   - name: the name of the object in the PDF file.
//   - inner: changes the coordinates of the object to those of the viewbox.
func (d *drawing) tiles(brush *node, m shape.Matrix, low, high shape.Point, name string, inner shape.Matrix) {
	box, port := numbers(brush.values["Viewbox"]), numbers(brush.values["Viewport"])
	place, ok := placement(brush)
	back, ok2 := m.Invert()
	if !ok || !ok2 {
		return
	}
	mode := brush.values["TileMode"]
	left, top, right, bottom := 0.0, 0.0, 0.0, 0.0 // The numbers of the first and the last copy.
	if mode != "" && mode != "None" {
		var area shape.Path
		area.Rectangle(shape.Identity, low.X, low.Y, high.X-low.X, high.Y-low.Y)
		from, to := area.Box(back)
		left, right = math.Floor((from.X-port[0])/port[2]), math.Ceil((to.X-port[0])/port[2])-1
		top, bottom = math.Floor((from.Y-port[1])/port[3]), math.Ceil((to.Y-port[1])/port[3])-1
		if count := (right - left + 1) * (bottom - top + 1); !(count <= maxTiles) {
			return
		}
	}
	for y := top; y <= bottom; y++ {
		for x := left; x <= right; x++ {
			t := place
			if (mode == "FlipX" || mode == "FlipXY") && math.Mod(x, 2) != 0 {
				t = t.Then(shape.Matrix{-1, 0, 0, 1, 2*port[0] + port[2], 0})
			}
			if (mode == "FlipY" || mode == "FlipXY") && math.Mod(y, 2) != 0 {
				t = t.Then(shape.Matrix{1, 0, 0, -1, 0, 2*port[1] + port[3]})
			}
			t = t.Then(shape.Matrix{1, 0, 0, 1, x * port[2], y * port[3]}).Then(m)
			d.out = append(d.out, "q\n"...)
			var cell shape.Path
			cell.Rectangle(t, box[0], box[1], box[2], box[3])
			d.clip(&cell, true)
			all := inner.Then(t)
			d.add("%s cm %s Do Q\n", pdffile.Numbers(all[:]...), name)
		}
	}
}

// stop is a color of a gradient.
type stop struct {
	at float64
	tone
}

// readStops returns the colors of a gradient in their order.
func readStops(brush *node) []stop {
	list := brush.child(brush.name + ".GradientStops")
	if list == nil {
		return nil
	}
	var stops []stop
	for _, n := range list.find("GradientStop") {
		stops = append(stops, stop{n.number("Offset", 0), readColor(n.values["Color"])})
	}
	slices.SortStableFunc(stops, func(a, b stop) int {
		switch {
		case a.at < b.at:
			return -1
		case a.at > b.at:
			return 1
		}
		return 0
	})
	return stops
}

// gradient fills the clipping area with a gradient.
//
// Parameters:
//   - brush: the brush.
//   - m: its matrix.
//   - opacity: its opacity.
//   - low, high: the corners of the area on the PDF page.
func (d *drawing) gradient(brush *node, m shape.Matrix, opacity float64, low, high shape.Point) {
	stops := readStops(brush)
	if len(stops) == 0 {
		return
	}
	var ends string
	kind, from, to := 2, 0.0, 1.0 // The first and the last value of the gradient. They are different if it repeats.
	spread := brush.values["SpreadMethod"]
	back, ok := m.Invert()
	if !ok {
		return
	}
	var area shape.Path
	area.Rectangle(back, low.X, low.Y, high.X-low.X, high.Y-low.Y)
	if brush.name == "LinearGradientBrush" {
		a, b := numbers(brush.values["StartPoint"]), numbers(brush.values["EndPoint"])
		if len(a) != 2 || len(b) != 2 {
			return
		}
		x, y := b[0]-a[0], b[1]-a[1]
		size := x*x + y*y
		if size == 0 {
			return
		}
		if spread == "Repeat" || spread == "Reflect" {
			for _, s := range area.Segments {
				for _, q := range s.Ends() {
					v := ((q.X-a[0])*x + (q.Y-a[1])*y) / size
					from, to = min(from, math.Floor(v)), max(to, math.Ceil(v))
				}
			}
		}
		ends = pdffile.Numbers(a[0]+x*from, a[1]+y*from, a[0]+x*to, a[1]+y*to)
	} else {
		kind = 3
		center, origin := numbers(brush.values["Center"]), numbers(brush.values["GradientOrigin"])
		rx, ry := brush.number("RadiusX", 0), brush.number("RadiusY", 0)
		if len(center) != 2 || rx <= 0 || ry <= 0 {
			return
		}
		if len(origin) != 2 {
			origin = center
		}
		m = shape.Matrix{rx, 0, 0, ry, center[0], center[1]}.Then(m) // The outer circle has the radius 1 and the center 0.
		x, y := (origin[0]-center[0])/rx, (origin[1]-center[1])/ry
		if away := math.Hypot(x, y); away > 0.999 { // The origin must be in the circle.
			x, y = x/away*0.999, y/away*0.999
		}
		if spread == "Repeat" || spread == "Reflect" {
			reach := 0.0
			for _, s := range area.Segments {
				for _, q := range s.Ends() {
					reach = max(reach, math.Hypot((q.X-center[0])/rx, (q.Y-center[1])/ry))
				}
			}
			// The circles become larger around the origin of the gradient.
			to = max(math.Ceil((reach+math.Hypot(x, y))/(1-math.Hypot(x, y))), 1)
		}
		ends = pdffile.Numbers(x, y, 0, x*(1-to), y*(1-to), to)
	}
	if to-from > 1000 {
		return
	}
	// shading returns the name of a pattern.
	shading := func(space string, values func(stop) []float64) string {
		function := gradientFunction(stops, from, to, spread == "Reflect", values)
		return d.Resource("Pattern", fmt.Appendf(nil,
			"<</Type/Pattern/PatternType 2/Matrix[%s]/Shading<</ShadingType %d/ColorSpace/%s/Coords[%s]/Domain[%s]/Extend[true true]/Function %s>>>>",
			pdffile.Numbers(m[:]...), kind, space, ends, pdffile.Numbers(from, to), function))
	}
	fill := pdffile.Numbers(low.X, low.Y, high.X-low.X, high.Y-low.Y) + " re f\n"
	transparent := slices.ContainsFunc(stops, func(s stop) bool { return s.alpha < 1 })
	if transparent {
		name := shading("DeviceGray", func(s stop) []float64 { return []float64{s.alpha} })
		mask := d.group(func() { d.add("/Pattern cs %s scn %s", name, fill) }, true)
		d.softMask(mask, "Luminosity", opacity)
	} else if opacity < 1 {
		d.add("%s gs ", d.opacity(opacity))
	}
	d.add("/Pattern cs %s scn %s", shading("DeviceRGB", func(s stop) []float64 { return []float64{s.red, s.green, s.blue} }), fill)
}

// gradientFunction returns the function of a shading.
//
// Parameters:
//   - stops: the colors.
//   - from, to: the range of the function.
//   - reflect: each second copy of the gradient has the opposite direction.
//   - values: returns the components of a color.
func gradientFunction(stops []stop, from, to float64, reflect bool, values func(stop) []float64) string {
	var functions, bounds, encode []string
	last := from
	// part adds the function between two colors.
	part := func(end float64, a, b stop) {
		if end <= last {
			return
		}
		functions = append(functions, fmt.Sprintf("<</FunctionType 2/Domain[0 1]/N 1/C0[%s]/C1[%s]>>",
			pdffile.Numbers(values(a)...), pdffile.Numbers(values(b)...)))
		bounds, encode = append(bounds, pdffile.Number(end)), append(encode, "0 1")
		last = end
	}
	for i := from; i < to; i++ {
		list := stops
		if reflect && math.Mod(i, 2) != 0 {
			list = make([]stop, len(stops))
			for k, s := range stops {
				s.at = 1 - s.at
				list[len(stops)-1-k] = s
			}
		}
		before := list[0]
		for _, s := range list {
			part(i+limit(s.at), before, s)
			before = s
		}
		part(i+1, before, before)
	}
	return fmt.Sprintf("<</FunctionType 3/Domain[%s]/Functions[%s]/Bounds[%s]/Encode[%s]>>", pdffile.Numbers(from, to),
		strings.Join(functions, " "), strings.Join(bounds[:len(bounds)-1], " "), strings.Join(encode, " "))
}

// softMask selects a form as the mask for the next commands.
//
// Parameters:
//   - form: the name of the form.
//   - kind: its property that gives the opacity: "Luminosity" or "Alpha".
//   - opacity: one more opacity.
func (d *drawing) softMask(form, kind string, opacity float64) {
	number, _ := strconv.Atoi(strings.TrimPrefix(form, "/R"))
	d.add("%s gs ", d.Resource("ExtGState", fmt.Appendf(nil, "<</ca %s/SMask<</S/%s/G %d 0 R>>>>", pdffile.Number(opacity), kind, number)))
}

// opacityMask selects the opacity of a brush as the mask for the next commands.
//
// Parameters:
//   - brush: the brush.
//   - m: the matrix of the element.
func (d *drawing) opacityMask(brush *node, m shape.Matrix) {
	const far = 1e5
	var all shape.Path
	all.Rectangle(shape.Identity, -far, -far, 2*far, 2*far)
	if mode := brush.values["TileMode"]; mode != "" && mode != "None" {
		all = shape.Path{}
		all.Rectangle(shape.Identity, 0, 0, d.width, d.height)
	}
	d.softMask(d.group(func() { d.paint(&all, true, brush, m, 1) }, true), "Alpha", 1)
}

// picture is a picture of the document.
type picture struct {
	colors, shades *samples.Picture // The alpha channel is a picture of its own, or nil.
	width, height  float64          // The size in units of 1/96 inch.
}

// pictureFormat returns the name of the format of a picture. A document can contain only some formats.
func pictureFormat(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG")):
		return "PNG"
	case bytes.HasPrefix(data, []byte("\xff\xd8")):
		return "JPEG"
	case bytes.HasPrefix(data, []byte("II\xbc")):
		return "JXR"
	}
	return "TIFF"
}

// object adds a picture to the PDF file, and returns its name. If many pixels are in one pixel of the page, it uses their average.
//
// Parameters:
//   - p: the picture.
//   - m: changes a square with the size 1 to its area on the page.
func (d *drawing) object(p *picture, m shape.Matrix) string {
	count := func(size int, x, y float64) int {
		return int(max(1, min(float64(size), float64(size)*d.options.Pixel/math.Hypot(x, y))))
	}
	columns, rows := count(p.colors.Width, m[0], m[1]), count(p.colors.Height, m[2], m[3])
	// text returns the dictionary and the samples for one of the two pictures.
	text := func(s *samples.Picture, space string) (string, []byte) {
		if columns*rows > 1 {
			s = s.Reduce(columns, rows)
		}
		return fmt.Sprintf("/Subtype/Image/BitsPerComponent 8/Width %d/Height %d/ColorSpace/%s", s.Width, s.Height, space), s.Pix
	}
	mask := ""
	if p.shades != nil {
		mask = fmt.Sprintf("/SMask %d 0 R", d.Stream(text(p.shades, "DeviceGray")))
	}
	dictionary, pixels := text(p.colors, "DeviceRGB")
	return d.Resource("XObject", pdffile.StreamObject(dictionary+mask, pixels))
}

// picture reads a picture. The result is nil if the reader does not know its format.
//
// Parameters:
//   - source: the name of the part, or the text "{ColorConvertedBitmap name profile}".
func (d *drawing) picture(source string) *picture {
	if text, ok := strings.CutPrefix(source, "{ColorConvertedBitmap "); ok {
		source, _, _ = strings.Cut(strings.TrimSpace(text), " ")
	}
	name := partName(d.base, source)
	if p, found := d.pictures[name]; found {
		return p
	}
	d.pictures[name] = nil
	data, err := d.read(name)
	if err != nil {
		return nil
	}
	images, err := format.Decode(data, pictureFormat(data), d.options.Pictures)
	if errors.Is(err, format.ErrLimit) {
		d.err = err
	}
	if err != nil || len(images) == 0 {
		return nil
	}
	m, err := colors.Convert(images[0], raster.SRGB, colors.Options{})
	if err != nil {
		return nil
	}
	red, green, blue := m.ColorOffsets()
	p := &picture{colors: bytesOf(m, red, green, blue)}
	if m.Has(raster.Alpha) {
		p.shades = bytesOf(m, m.Offset(raster.Alpha))
	}
	r := m.Resolution
	if r.Unit == raster.PixelsPerCentimeter {
		r.X, r.Y = r.X*2.54, r.Y*2.54
	}
	if r.X <= 0 || r.Y <= 0 || r.Unit == raster.UnitUnknown {
		r.X, r.Y = 96, 96
	}
	p.width, p.height = float64(m.Width())*96/r.X, float64(m.Height())*96/r.Y
	d.pictures[name] = p
	return p
}

// bytesOf returns some channels of an image with 8 bits for each sample.
//
// Parameters:
//   - m: the image.
//   - channels: the positions of the channels in a pixel.
func bytesOf(m *raster.Image, channels ...int) *samples.Picture {
	p := &samples.Picture{Width: m.Width(), Height: m.Height(), Components: len(channels)}
	p.Pix = make([]byte, 0, p.Width*p.Height*p.Components)
	step := len(m.Channels())
	for y := range p.Height {
		for row := m.Row(y); len(row) >= step; row = row[step:] {
			for _, c := range channels {
				p.Pix = append(p.Pix, raster.To8(row[c]))
			}
		}
	}
	return p
}
