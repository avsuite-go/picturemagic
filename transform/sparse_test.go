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

package transform

import (
	"fmt"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// sparseTestPoints returns points with colors that agree with the channels of an image.
func sparseTestPoints(m *raster.Image, selection raster.Selection, count int) []SparsePoint {
	positions := [][2]float64{{3, 4}, {30.5, 6}, {12, 25}, {45, 40}, {-5, 38}, {20, 20}}
	points := make([]SparsePoint, count)
	for i := range points {
		points[i].X, points[i].Y = positions[i][0], positions[i][1]
		for j := range SparseChannels(m, selection) {
			points[i].Values = append(points[i].Values, float64((i*5+j*3)%11)/9.5)
		}
	}
	return points
}

// TestSparseColor compares the gradients with the C program.
func TestSparseColor(t *testing.T) {
	program := reftest.Find(t)
	images := reftest.Kinds(t, 41, 35)
	images["CMYK"] = reftest.Noise(t, 20, 20, raster.CMYK, raster.Alpha)
	for kind, m := range images {
		for method := range SparseMethod(len(sparseNames)) {
			for count := 1; count <= 6; count++ {
				for name, selection := range map[string]raster.Selection{"default": 0, "RA": raster.Select(raster.Red, raster.Alpha)} {
					for _, power := range []float64{0, 3.5} {
						if power != 0 && method != SparseShepards {
							continue
						}
						t.Run(fmt.Sprint(kind, method, count, name, power), func(t *testing.T) {
							t.Parallel()
							points := sparseTestPoints(m, selection, count)
							var text strings.Builder
							for _, p := range points {
								fmt.Fprintf(&text, "%v,%v", p.X, p.Y)
								for _, v := range append(p.Values, make([]float64, len(SparseArguments(m, selection))-len(p.Values))...) {
									fmt.Fprintf(&text, ",%v", v)
								}
								text.WriteString(" ")
							}
							got, err := SparseColor(m, method, points, SparseOptions{Channels: selection, Power: power})
							if err != nil {
								t.Fatal(err)
							}
							args := []string{"-channel", name, "-sparse-color", method.String(), text.String(), "+channel"}
							if power != 0 {
								args = append([]string{"-define", fmt.Sprint("shepards:power=", power)}, args...)
							}
							reftest.SamePixels(t, got, program.Convert(t, m, args...), 1e-6)
						})
					}
				}
			}
		}
	}
}

// TestSparseColorErrors examines arguments that are not possible.
func TestSparseColorErrors(t *testing.T) {
	m := reftest.Noise(t, 5, 5, raster.SRGB)
	same := SparsePoint{X: 1, Y: 1, Values: []float64{1, 1, 1}}
	for name, points := range map[string][]SparsePoint{
		"no points": nil, "values": {{Values: []float64{1}}}, "same points": {same, same, same},
	} {
		if _, err := SparseColor(m, SparseBarycentric, points, SparseOptions{}); err == nil {
			t.Errorf("%s: there is no error", name)
		}
	}
	if _, err := SparseColor(m, SparseShepards, []SparsePoint{same}, SparseOptions{Power: -1}); err == nil {
		t.Error("a negative power: there is no error")
	}
}

// BenchmarkSparseColor measures the methods with six points.
func BenchmarkSparseColor(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	points := sparseTestPoints(m, 0, 6)
	for method := range SparseMethod(len(sparseNames)) {
		b.Run(method.String(), func(b *testing.B) {
			for b.Loop() {
				if _, err := SparseColor(m, method, points, SparseOptions{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
