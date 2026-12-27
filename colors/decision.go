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

// Changed: ported to Go from ColorDecisionListImage in MagickCore/enhance.c in ImageMagick 7.1.2-39.

package colors

import (
	"encoding/xml"
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Correction is a color correction of the American Society of Cinematographers (ASC CDL). The arrays have the values for red, green
// and blue.
type Correction struct {
	Slope, Offset, Power [3]float64
	Saturation           float64
}

// ParseCorrection reads the first color correction of a file with a color correction collection. If a value is missing, the function
// uses 0 for the offset and the saturation, and 1 for the others.
func ParseCorrection(data []byte) (Correction, error) {
	result := Correction{Slope: [3]float64{1, 1, 1}, Power: [3]float64{1, 1, 1}}
	var file struct {
		Corrections []struct {
			Slope      string `xml:"SOPNode>Slope"`
			Offset     string `xml:"SOPNode>Offset"`
			Power      string `xml:"SOPNode>Power"`
			Saturation string `xml:"SATNode>Saturation"`
		} `xml:"ColorCorrection"`
	}
	if err := xml.Unmarshal(data, &file); err != nil {
		return result, fmt.Errorf("color correction: %w", err)
	}
	if len(file.Corrections) == 0 {
		return result, fmt.Errorf("color correction: the file has no element 'ColorCorrection'")
	}
	c := file.Corrections[0]
	// read changes the values that the text contains.
	read := func(text string, values []float64) {
		words := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(", \t\r\n", r) })
		for i := range min(len(words), len(values)) {
			values[i], _ = number.Parse(words[i])
		}
	}
	read(c.Slope, result.Slope[:])
	read(c.Offset, result.Offset[:])
	read(c.Power, result.Power[:])
	saturation := []float64{0}
	read(c.Saturation, saturation)
	result.Saturation = saturation[0]
	return result, nil
}

// Correct changes the colors with a [Correction].
//
// Parameters:
//   - m: the image. It does not change.
//   - c: the correction.
func Correct(m *raster.Image, c Correction) *raster.Image {
	var tables [3][raster.Max + 1]float64
	for channel := range tables {
		for i := range tables[channel] {
			v := float64(c.Slope[channel]*float64(i)/raster.Max) + c.Offset[channel]
			tables[channel][i] = float64(float32(clamp(raster.Max * math.Pow(v, c.Power[channel]))))
		}
	}
	light := func(red, green, blue float32) float64 {
		return float64(0.21267*float64(red)) + float64(0.71526*float64(green)) + float64(0.07217*float64(blue))
	}
	result := m.Clone()
	result.Type = raster.TypeUnknown
	if m.Has(raster.Index) {
		for i := range result.Palette {
			p := &result.Palette[i]
			gray := light(p.Red, p.Green, p.Blue)
			for channel, v := range []*float32{&p.Red, &p.Green, &p.Blue} {
				*v = float32(gray + float64(c.Saturation*tables[channel][int(step(float64(*v)))]) - gray)
			}
		}
		r, g, b := result.ColorOffsets()
		index := result.Offset(raster.Index)
		eachPixel(result, func(p []float32) {
			color := result.Palette[int(p[index])]
			p[r], p[g], p[b] = color.Red, color.Green, color.Blue
		})
		return result
	}
	r, g, b := result.ColorOffsets()
	eachPixel(result, func(p []float32) {
		gray := light(p[r], p[g], p[b])
		for channel, i := range [...]int{r, g, b} { // In a gray image, the three calculations change the same sample.
			p[i] = float32(store(gray + float64(c.Saturation*(tables[channel][int(step(float64(p[i])))]-gray))))
		}
	})
	return result
}
