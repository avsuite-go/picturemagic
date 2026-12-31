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

package cube_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/cube" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// table makes the lines of a table with three dimensions.
//
// Parameters:
//   - size: the number of colors in one direction.
//   - color: returns a color for the numbers of red, green and blue.
func table(size int, color func(r, g, b float64) [3]float64) string {
	var text strings.Builder
	scale := 1 / float64(size-1)
	for i := range size * size * size {
		c := color(float64(i%size)*scale, float64(i/size%size)*scale, float64(i/size/size)*scale)
		fmt.Fprintf(&text, "%.6f %.6f %.6f\n", c[0], c[1], c[2])
	}
	return text.String()
}

// film is a table with a contrast, and with values that are not from 0 to 1.
var film = "# A comment\nTITLE \"Old film\"\n\nLUT_3D_SIZE 5\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n" +
	table(5, func(r, g, b float64) [3]float64 { return [3]float64{r * r, 1.2*g - 0.1, math.Sqrt(b) * (1 - r/2)} })

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "film", Format: "CUBE", Data: []byte(film)},
		{Name: "more lines", Format: "CUBE", Data: []byte("lut_3d_size 2\n" + table(2, func(r, g, b float64) [3]float64 { return [3]float64{b, g, r} }) + "1 1 1\n")},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "CUBE"},
		{Name: "no size", Format: "CUBE", Data: []byte("0 0 0\n1 1 1\n")},
		{Name: "small size", Format: "CUBE", Data: []byte("LUT_3D_SIZE 1\n0 0 0\n")},
		{Name: "large size", Format: "CUBE", Data: []byte("LUT_3D_SIZE 257\n0 0 0\n")},
	},
	Tolerated: []formattest.File{
		{Name: "short", Format: "CUBE", Data: []byte(film[:len(film)-40])},
		{Name: "very short", Format: "CUBE", Data: []byte("LUT_3D_SIZE 200\n0 0 0\n")},
	},
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// TestLevel compares pictures with a different level.
func TestLevel(t *testing.T) {
	var o format.DecodeOptions
	o.Defines.Set("scene", "3")
	images, err := format.Decode([]byte(film), "CUBE", &o)
	if err != nil {
		t.Fatal(err)
	}
	reftest.Same(t, images, reftest.Find(t).Read(t, []byte(film), "CUBE", "-scene", "3")[:1], 0)
}

// TestCurves reads a table with one curve for each component. ImageMagick uses such a table incorrectly.
func TestCurves(t *testing.T) {
	images, err := format.Decode([]byte("LUT_1D_SIZE 3\n0 1 0\n0.25 0.5 0\n1 0 0.5\n"), "CUBE", nil)
	if err != nil {
		t.Fatal(err)
	}
	const steps = 64 // The number of values of a component in the picture.
	pixel := func(r, g, b int) []float32 { i := 3 * (r + steps*(g+steps*b)); return images[0].Pix[i : i+3] }
	for _, test := range []struct {
		r, g, b int
		want    [3]float64
	}{{0, 0, 0, [3]float64{0, 1, 0}}, {63, 63, 63, [3]float64{1, 0, 0.5}}, {21, 21, 42, [3]float64{1.0 / 6, 2.0 / 3, 1.0 / 6}}} {
		for i, got := range pixel(test.r, test.g, test.b) {
			if math.Abs(float64(got)-test.want[i]*raster.Max) > 0.01 {
				t.Errorf("component %d of %v is %v", i, test, got)
			}
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }
