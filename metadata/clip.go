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

// Changed: ported to Go from MagickCore/property.c and MagickCore/profile.c in ImageMagick 7.1.2-39.

package metadata

import (
	"bytes"
	"encoding/binary"
	"iter"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// ClippingPath is the start of the name of each property with a path of Photoshop. The name of the path, or "#" and its number, comes
// after it.
const ClippingPath = "8BIM:1999,2998:"

// These are the numbers of the first and the last resource with a path.
const (
	firstPath = 2000
	lastPath  = 2998
)

// These are the values for the records of a path. Refer to "Adobe Photoshop File Formats Specification".
const (
	recordSize = 26
	unit       = 1 << 24 // The coordinate at the right edge and at the bottom of the image.
)

// resourceProperty returns a resource of a Photoshop profile as a text. A path becomes an SVG image or a PostScript procedure.
//
// Parameters:
//   - m: the image.
//   - key: the first and the last number of the resource, then a name or a position. An example is "1999,2998:#1". After the end
//     of a line, "PS" selects PostScript.
func resourceProperty(m *raster.Image, key string) (string, bool) {
	numbers, name, _ := strings.Cut(key, ":")
	first, last, _ := strings.Cut(numbers, ",")
	from, err := strconv.Atoi(first)
	to, err2 := strconv.Atoi(last)
	if err != nil || err2 != nil {
		return "", false
	}
	name, syntax, _ := strings.Cut(name, "\n")
	profile, _ := m.Profiles.Get("8bim")
	r, found := findResource(profile, from, to, name)
	switch syntax = strings.TrimSpace(syntax); {
	case !found:
		return "", false
	case r.id < firstPath || r.id > lastPath:
		text, _, _ := bytes.Cut(r.contents, []byte{0})
		return string(text), true
	case syntax == "" || strings.EqualFold(syntax, "SVG"):
		return trace(r.contents, svg(m.Width(), m.Height())), true
	}
	return trace(r.contents, &postScript), true
}

// resource is a part of a Photoshop profile.
type resource struct {
	id             int
	name, contents []byte
}

// resources returns the resources of a Photoshop profile. It examines each byte, thus it also finds the resources after a damaged one.
// A change of the contents changes the profile.
//
// Parameters:
//   - profile: the profile.
//   - from, to: the smallest and the largest number of the resources.
func resources(profile []byte, from, to int) iter.Seq[resource] {
	const mark = "8BIM"
	return func(yield func(resource) bool) {
		for {
			start := bytes.Index(profile, []byte(mark))
			if start < 0 || len(profile)-start < len(mark)+3 {
				return
			}
			profile = profile[start+len(mark):]
			r := resource{id: int(int16(binary.BigEndian.Uint16(profile)))}
			profile = profile[2:]
			if r.id < from || r.id > to {
				continue
			}
			length := int(profile[0])
			header := 1 + (length | 1) // The name and its length use an even number of bytes.
			if header+4 > len(profile) {
				return
			}
			r.name = profile[1 : 1+length]
			profile = profile[header:]
			size := int(int32(binary.BigEndian.Uint32(profile)))
			if profile = profile[4:]; size < 0 || size > len(profile) {
				return
			}
			r.contents, profile = profile[:size:size], profile[size:]
			if !yield(r) {
				return
			}
		}
	}
}

// findResource finds a resource of a Photoshop profile. The second result is false if there is none.
//
// Parameters:
//   - profile: the profile.
//   - from, to: the smallest and the largest number.
//   - name: the name, or a position such as "#2". An empty text selects the first resource.
func findResource(profile []byte, from, to int, name string) (resource, bool) {
	position := 1
	number, byPosition := strings.CutPrefix(name, "#")
	if byPosition {
		position, _ = strconv.Atoi(number)
	}
	for r := range resources(profile, from, to) {
		switch {
		case name != "" && !byPosition && (len(r.name) == 0 || !sameName(r.name, name)):
		case byPosition && position > 1:
			position--
		default:
			return r, true
		}
	}
	return resource{}, false
}

// sameName compares the name of a resource with the text of the user. The name can use UTF-8 or the character set of old Apple
// computers.
//
// Parameters:
//   - title: the name of the resource.
//   - name: the text of the user.
func sameName(title []byte, name string) bool {
	title, _, _ = bytes.Cut(title, []byte{0})
	var text strings.Builder
	for _, c := range title {
		if c < 128 {
			text.WriteByte(c)
		} else {
			text.WriteRune(macRoman[c-128])
		}
	}
	return strings.EqualFold(string(title), name) || strings.EqualFold(text.String(), name)
}

// macRoman has the characters 128 to 255 of the character set Mac OS Roman.
var macRoman = []rune("ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø" +
	"¿¡¬√ƒ≈∆«»…\u00a0ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔ\uf8ffÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ")

// knot is a point of a path together with the control points of the curves before and after it.
type knot struct{ before, point, after raster.Point }

// knots visits the knots of a path. The visitor gets the bytes of a knot, and can change them: the coordinates of three points with
// 4 bytes each, and with the vertical coordinate first.
//
// Parameters:
//   - path: the contents of the resource.
//   - visit: the visitor. The value remaining is the number of the knots that follow in the same line.
func knots(path []byte, visit func(data []byte, remaining int)) {
	remaining := 0
	for record := range slices.Chunk(path, recordSize) {
		if len(record) < recordSize {
			return
		}
		switch kind := binary.BigEndian.Uint16(record); kind {
		case 0, 3: // The start of a closed line or of an open line.
			if remaining == 0 {
				remaining = max(int(int16(binary.BigEndian.Uint16(record[2:]))), 0)
			}
		case 1, 2, 4, 5:
			if remaining > 0 {
				remaining--
				visit(record[2:], remaining)
			}
		}
	}
}

// syntax writes a path in one language.
type syntax struct {
	start, end string
	place      func(x, y float64) raster.Point        // Changes coordinates from 0 to 1 to those of the language.
	move       func(p raster.Point) string            // Starts a line.
	curve      func(from, to *knot, last bool) string // Continues a line. The last curve closes the line.
}

// trace writes a path as a text.
//
// Parameters:
//   - path: the contents of the resource.
//   - s: the language.
func trace(path []byte, s *syntax) string {
	var b strings.Builder
	b.WriteString(s.start)
	var first, previous *knot
	knots(path, func(data []byte, remaining int) {
		var points [3]raster.Point
		for i := range points {
			y, x := int32(binary.BigEndian.Uint32(data[8*i:])), int32(binary.BigEndian.Uint32(data[8*i+4:]))
			points[i] = s.place(float64(x)/unit, float64(y)/unit)
		}
		k := &knot{points[0], points[1], points[2]}
		if first == nil {
			first = k
			b.WriteString(s.move(k.point))
		} else {
			b.WriteString(s.curve(previous, k, false))
		}
		previous = k
		if remaining == 0 {
			b.WriteString(s.curve(k, first, true))
			first = nil
		}
	})
	b.WriteString(s.end)
	return b.String()
}

// coordinates returns the coordinates of points with a space after each number.
func coordinates(points ...raster.Point) string {
	var b strings.Builder
	for _, p := range points {
		b.WriteString(number.Format(p.X, 6) + " " + number.Format(p.Y, 6) + " ")
	}
	return b.String()
}

// svg returns the language SVG for an image.
//
// Parameters:
//   - width, height: the size of the image.
func svg(width, height int) *syntax {
	command := func(name string, points ...raster.Point) string {
		return strings.TrimSuffix(name+" "+coordinates(points...), " ") + "\n"
	}
	return &syntax{
		start: `<?xml version="1.0" encoding="iso-8859-1"?>` + "\n" + `<svg xmlns="http://www.w3.org/2000/svg" width="` +
			strconv.Itoa(width) + `" height="` + strconv.Itoa(height) + `">` + "\n<g>\n" +
			`<path fill-rule="evenodd" style="fill:#000000;stroke:#000000;stroke-width:0;shape-rendering:crispEdges" d="` + "\n",
		end:   "\"/>\n</g>\n</svg>\n",
		place: func(x, y float64) raster.Point { return raster.Point{X: x * float64(width), Y: y * float64(height)} },
		move:  func(p raster.Point) string { return command("M", p) },
		curve: func(from, to *knot, _ bool) string {
			if from.after == from.point && to.before == to.point {
				return command("L", to.point)
			}
			return command("C", from.after, to.before, to.point)
		},
	}
}

// postScript is the language PostScript. The coordinates go from 0 to 1, with 0 at the bottom.
var postScript = syntax{
	start: `/ClipImage
{
  /c {curveto} bind def
  /l {lineto} bind def
  /m {moveto} bind def
  /v {currentpoint 6 2 roll curveto} bind def
  /y {2 copy curveto} bind def
  /z {closepath} bind def
  newpath
`,
	end:   "  eoclip\n} bind def",
	place: func(x, y float64) raster.Point { return raster.Point{X: x, Y: 1 - y} },
	move:  func(p raster.Point) string { return "  " + coordinates(p) + "m\n" },
	curve: func(from, to *knot, last bool) string {
		var text string
		switch startsStraight, endsStraight := from.after == from.point, to.before == to.point; {
		case startsStraight && endsStraight:
			text = coordinates(to.point) + "l"
		case startsStraight:
			text = coordinates(to.before, to.point) + "v"
		case endsStraight:
			text = coordinates(from.after, to.point) + "y"
		default:
			text = coordinates(from.after, to.before, to.point) + "c"
		}
		if last {
			text += " z"
		}
		return "  " + text + "\n"
	},
}

// MovePaths changes the paths in a Photoshop profile after a change of the area of the image. Thus the paths stay at the same objects.
//
// Parameters:
//   - m: the metadata of the new image.
//   - width, height: the size of the image before the change.
//   - area: the new area, with its position in the image before the change.
func MovePaths(m *raster.Metadata, width, height int, area geometry.Rect) {
	profile, found := m.Profiles.Get("8bim")
	if !found || area.Width == 0 || area.Height == 0 {
		return
	}
	profile = bytes.Clone(profile)
	// move changes one coordinate.
	move := func(data []byte, size, offset, newSize int) {
		v := float64(int32(binary.BigEndian.Uint32(data))) * float64(size) / unit
		v = (v - float64(offset)) * unit / float64(newSize)
		binary.BigEndian.PutUint32(data, uint32(int32(max(min(v, math.MaxInt32), math.MinInt32))))
	}
	for r := range resources(profile, firstPath, lastPath) {
		knots(r.contents, func(data []byte, _ int) {
			for ; len(data) > 0; data = data[8:] {
				move(data, height, area.Y, area.Height)
				move(data[4:], width, area.X, area.Width)
			}
		})
	}
	m.Profiles = m.Profiles.Clone() // A different image can use the same table.
	m.Profiles.Set("8bim", profile)
}
