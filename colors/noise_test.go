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

package colors

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// decision is a file for [ParseCorrection].
const decision = `<?xml version="1.0"?>
<ColorCorrectionCollection xmlns="urn:ASC:CDL:v1.2">
  <ColorCorrection id="one">
    <SOPNode><Slope> 0.9 1.2,0.5 </Slope><Offset>0.4 -0.5 0.6</Offset><Power>1.0 0.8 1.5</Power></SOPNode>
    <SATNode><Saturation>0.85</Saturation></SATNode>
  </ColorCorrection>
</ColorCorrectionCollection>`

// TestSelected compares noise, gray images, automatic limits and color corrections with the C program.
func TestSelected(t *testing.T) {
	magick := reftest.Find(t)
	file := filepath.Join(t.TempDir(), "correction.cdl")
	if err := os.WriteFile(file, []byte(decision), 0o600); err != nil {
		t.Fatal(err)
	}
	correction, err := ParseCorrection([]byte(decision))
	if err != nil {
		t.Fatal(err)
	}
	seed := uint64(42)
	work := map[string]operation{
		"cdl": {[]string{"-cdl", file}, func(m *raster.Image, _ raster.Selection) (*raster.Image, error) { return Correct(m, correction), nil }},
	}
	for kind := NoiseUnknown; kind <= UniformNoise; kind++ {
		for _, strength := range []float64{1, 0.3} {
			work[fmt.Sprint("noise ", kind, strength)] = operation{
				// With more threads, the C program uses the same numbers several times.
				[]string{"-limit", "thread", "1", "-seed", "42", "-attenuate", fmt.Sprint(strength), "+noise", kind.String()},
				func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
					return AddNoise(m, kind, strength, NoiseOptions{Channels: s, Seed: &seed})
				},
			}
		}
	}
	for operator := OpGaussianNoise; operator <= OpUniformNoise; operator++ {
		work[operator.String()] = operation{
			[]string{"-limit", "thread", "1", "-seed", "42", "-define", "evaluate:clamp=true", "-evaluate", operator.String(), "2"},
			func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
				return Evaluate(m, operator, 2, EvaluateOptions{Channels: s, Seed: &seed, Clamp: true})
			},
		}
	}
	for method := raster.IntensityUnknown; method <= raster.RootMeanSquare; method++ {
		work["gray "+method.String()] = operation{[]string{"-grayscale", method.String()},
			func(m *raster.Image, _ raster.Selection) (*raster.Image, error) { return Grayscale(m, method) }}
	}
	for method := raster.IntensityUnknown; method <= raster.RootMeanSquare; method++ {
		work["intensity "+method.String()] = operation{[]string{"-intensity", method.String(), "-threshold", "30%"},
			func(m *raster.Image, s raster.Selection) (*raster.Image, error) {
				m = m.Clone()
				m.Intensity = method
				return Threshold(m, 0.3*raster.Max, s)
			}}
	}
	for method := ThresholdUnknown; method <= Triangle; method++ {
		work["threshold "+method.String()] = operation{[]string{"-auto-threshold", method.String()},
			func(m *raster.Image, s raster.Selection) (*raster.Image, error) { return AutoThreshold(m, method, s) }}
	}
	for name, m := range levelImages(t) {
		for text, channels := range map[string]raster.Selection{"default": 0, "GA": raster.Select(raster.Green, raster.Alpha)} {
			for title, o := range work {
				t.Run(fmt.Sprintf("%s/%s/%s", title, name, text), func(t *testing.T) {
					t.Parallel()
					got, err := o.work(m, channels)
					if err != nil {
						t.Fatal(err)
					}
					compare(t, got, magick.Convert(t, m, append(append([]string{"-channel", text}, o.args...), "+channel")...), 1e-7)
				})
			}
		}
	}
}

// TestDecisionErrors reads damaged files for [ParseCorrection].
func TestDecisionErrors(t *testing.T) {
	for _, text := range []string{"", "no XML", "<a></a>", "<a><ColorCorrection>"} {
		if _, err := ParseCorrection([]byte(text)); err == nil {
			t.Errorf("%q gives no error", text)
		}
	}
}

// BenchmarkSelected measures the operations of this file with a color image.
func BenchmarkSelected(b *testing.B) {
	m := reftest.Noise(b, 1920, 1080, raster.SRGB)
	seed := uint64(1)
	for name, work := range map[string]func() error{
		"gaussian":       func() error { _, err := AddNoise(m, GaussianNoise, 1, NoiseOptions{}); return err },
		"gaussian seed":  func() error { _, err := AddNoise(m, GaussianNoise, 1, NoiseOptions{Seed: &seed}); return err },
		"poisson":        func() error { _, err := AddNoise(m, PoissonNoise, 1, NoiseOptions{}); return err },
		"gray":           func() error { _, err := Grayscale(m, raster.Rec709Luminance); return err },
		"auto threshold": func() error { _, err := AutoThreshold(m, Otsu, 0); return err },
		"correction":     func() error { Correct(m, Correction{Saturation: 1}); return nil },
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if err := work(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
