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

// Changed: ported to Go from AutoThresholdImage in MagickCore/threshold.c in ImageMagick 7.1.2-39.

package colors

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// ThresholdMethod finds the brightness that divides an image into dark and bright pixels.
type ThresholdMethod uint8

// These are the values of [ThresholdMethod].
const (
	ThresholdUnknown ThresholdMethod = iota // The same as Otsu.
	Kapur                                   // The two groups together have the maximum entropy.
	Otsu                                    // The means of the two groups have the maximum difference.
	Triangle                                // The largest distance from a line between the maximum and the end of the histogram.
)

// thresholdMethods has the names that ImageMagick uses.
var thresholdMethods = []string{"Undefined", "Kapur", "OTSU", "Triangle"}

// String returns the name that ImageMagick uses.
func (t ThresholdMethod) String() string {
	return thresholdMethods[min(int(t), len(thresholdMethods)-1)]
}

// ParseThresholdMethod returns the method with a name. The second result tells if the name is known. The function ignores the case of
// the letters.
func ParseThresholdMethod(text string) (ThresholdMethod, bool) {
	return find[ThresholdMethod](thresholdMethods, text)
}

// shades is the number of brightness values for [AutoThreshold].
const shades = 256

// AutoThreshold makes each pixel black or white, and selects the limit from the image. The property "auto-threshold:threshold" of the
// result is the limit in percent. Refer to [Threshold].
//
// Parameters:
//   - m: the image. It does not change.
//   - method: the method that selects the limit.
//   - channels: the channels that change.
func AutoThreshold(m *raster.Image, method ThresholdMethod, channels raster.Selection) (*raster.Image, error) {
	var parts [shades]float64
	light, n := Brightness(m), len(m.Channels())
	for p := m.Pix; len(p) > 0; p = p[n:] {
		parts[int(min(step(float64(float32(store(light(p)))/257)), shades-1))]++
	}
	factor := number.Reciprocal(float64(len(m.Pix) / n))
	for i := range parts {
		parts[i] *= factor
	}
	var limit int
	switch method {
	case Kapur:
		limit = kapur(&parts)
	case Triangle:
		limit = triangle(&parts)
	default:
		limit = otsu(&parts)
	}
	percent := 100 * float64(limit) / (shades - 1)
	result, err := Threshold(m, raster.Max*percent/100, channels)
	if err == nil {
		result.Properties.Set("auto-threshold:threshold", fmt.Sprintf("%.6g%%", percent))
	}
	return result, err
}

// kapur returns the limit for [Kapur].
//
// Parameters:
//   - parts: the part of the pixels for each brightness.
func kapur(parts *[shades]float64) int {
	const smallest = 0x1p-1022
	// entropy calculates the entropy of a group with a known sum.
	entropy := func(group []float64, sum float64) (result float64) {
		if !(sum > smallest) {
			return 0
		}
		for _, part := range group {
			if part > smallest {
				result -= float64(part / sum * math.Log(part/sum))
			}
		}
		return result
	}
	limit, best, sum := 0, math.Inf(-1), 0.0
	for i, part := range parts {
		sum += part
		if both := entropy(parts[:i+1], sum) + entropy(parts[i+1:], 1-sum); both > best {
			limit, best = i, both
		}
	}
	return limit
}

// otsu returns the limit for [Otsu].
//
// Parameters:
//   - parts: the part of the pixels for each brightness.
func otsu(parts *[shades]float64) int {
	mean := 0.0
	for i, part := range parts {
		mean += float64(float64(i) * part)
	}
	limit, best, sum, moment := 0, 0.0, 0.0, 0.0
	for i, part := range parts[:shades-1] {
		sum += part
		moment += float64(float64(i) * part)
		if sum == 0 || sum == 1 {
			continue
		}
		distance := float64(mean*sum) - moment
		if variance := distance * distance / (sum * (1 - sum)); variance > best {
			limit, best = i, variance
		}
	}
	return limit
}

// triangle returns the limit for [Triangle].
//
// Parameters:
//   - parts: the part of the pixels for each brightness.
func triangle(parts *[shades]float64) int {
	start, end, top := -1, 0, 0
	for i, part := range parts {
		if part > 0 {
			if end = i; start < 0 {
				start = i
			}
		}
		if part > parts[top] {
			top = i
		}
	}
	start = max(start, 0)
	// The line goes from the maximum to the end that is farther away.
	from, to, side := end, top, -1.0
	if top-start >= end-top {
		from, to, side = start, top, 1.0
	}
	a, b := parts[top], float64(from-top)
	c := -(float64(a*float64(top)) + float64(b*parts[top]))
	factor := number.Reciprocal(math.Sqrt(float64(a*a) + float64(b*b)))
	limit, best := 0, 0.0
	for i := from; i != to; i += int(side) {
		if distance := side * (factor * (float64(a*float64(i)) + float64(b*parts[i]) + c)); distance > best {
			limit, best = i, distance
		}
	}
	return limit
}
