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

package compare

import (
	"testing"

	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// BenchmarkMeasure measures one metric of each kind with two images of random pixels.
func BenchmarkMeasure(b *testing.B) {
	first, second := Side{Image: reftest.Noise(b, 1920, 1080, raster.SRGB)}, Side{Image: reftest.Noise(b, 1920, 1081, raster.SRGB)}
	for _, metric := range []Metric{RootMeanSquared, NormalizedCrossCorrelation, StructuralSimilarity, PhaseCorrelation, PerceptualHash} {
		b.Run(metric.String(), func(b *testing.B) {
			for b.Loop() {
				if _, err := Measure(first, second, metric, Options{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkHighlight measures the image of the differences.
func BenchmarkHighlight(b *testing.B) {
	first, second := Side{Image: reftest.Noise(b, 1920, 1080, raster.SRGB)}, Side{Image: reftest.Noise(b, 1920, 1081, raster.SRGB)}
	for b.Loop() {
		if _, err := Highlight(first, second, Style{Different: Red, Equal: White, Method: composite.Over}, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSearch measures the search for a small image with metrics of each kind.
func BenchmarkSearch(b *testing.B) {
	large, small := Side{Image: reftest.Noise(b, 160, 120, raster.SRGB)}, Side{Image: reftest.Noise(b, 32, 24, raster.SRGB)}
	for _, metric := range []Metric{RootMeanSquared, NormalizedCrossCorrelation, StructuralSimilarity, PhaseCorrelation, PerceptualHash} {
		b.Run(metric.String(), func(b *testing.B) {
			for b.Loop() {
				if _, err := Search(large, small, metric, SearchOptions{Overlap: UsualOverlap}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
