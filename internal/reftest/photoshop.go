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

package reftest

import "encoding/binary"

// Resource returns a part of a Photoshop profile.
//
// Parameters:
//   - id: the number of the part.
//   - name: the name.
//   - contents: the contents.
func Resource(id uint16, name string, contents []byte) []byte {
	even := func(b []byte) []byte { return append(b, make([]byte, len(b)&1)...) }
	b := append(binary.BigEndian.AppendUint16([]byte("8BIM"), id), even(append([]byte{byte(len(name))}, name...))...)
	return append(binary.BigEndian.AppendUint32(b, uint32(len(contents))), even(append([]byte{}, contents...))...)
}

// Knot is a point of a path with its control points: the horizontal and the vertical coordinate of the control point before it, of the
// point, and of the control point after it. The right edge and the bottom of the image have the coordinate 1.
type Knot [6]float64

// Path returns the contents of a Photoshop resource with a path.
//
// Parameters:
//   - lines: the closed lines of the path.
func Path(lines ...[]Knot) []byte {
	const size = 26 // Each record has the same size. The first record tells how to fill the path.
	b := append([]byte{0, 6}, make([]byte, size-2)...)
	for _, line := range lines {
		b = append(binary.BigEndian.AppendUint16(append(b, 0, 0), uint16(len(line))), make([]byte, size-4)...)
		for _, k := range line {
			b = append(b, 0, 1)
			for i := range 3 {
				for _, v := range []float64{k[2*i+1], k[2*i]} {
					b = binary.BigEndian.AppendUint32(b, uint32(int32(v*(1<<24))))
				}
			}
		}
	}
	return b
}

// Paths returns a Photoshop profile with two paths. The first one has only straight lines. The second one has all kinds of curves, a
// hole, and a name with characters that are not in ASCII.
func Paths() []byte {
	corner := func(x, y float64) Knot { return Knot{x, y, x, y, x, y} }
	square := []Knot{corner(.2, .2), corner(.8, .25), corner(.7, .8), corner(.1, .7)}
	curve := []Knot{{.5, -.1, .6, .1, .9, .1}, {1.1, .4, .9, .6, .9, .6}, {.5, .9, .3, .85, .2, .6}, {.1, .5, .1, .5, .3, .4}}
	hole := []Knot{corner(.4, .3), corner(.7, .3), corner(.6, .6)}
	var b []byte
	for _, part := range [][]byte{Resource(1036, "", []byte("small image\x00s")), Resource(2000, "First path", Path(square)),
		Resource(2001, "\x8arger", Path(curve, hole)), Resource(2999, "", []byte("\x0aFirst path"))} {
		b = append(b, part...)
	}
	return b
}
