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

package morphology

import (
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// calculation is one call of the package, and the arguments of the C program for it.
type calculation struct {
	args string
	work func(m *raster.Image, o Options) (*raster.Image, error)
}

// calculations returns the calls for [TestMethods]. They include all methods and effects.
func calculations(t testing.TB) []calculation {
	const pattern = "3x3:1,1,-,1,0.5,0,-,0,0" // A bright corner, a dark corner, and pixels with each brightness between them.
	var list []calculation
	for _, text := range []string{
		"Convolve 3x2+1+0:0.1,0.2,0.3,-0.1,nan,0.25", "Convolve Gaussian:2x1.2", "Convolve:3 1x3:0.2,0.3,0.4", "Convolve Laplacian:0", "Convolve Sobel:>",
		"Correlate 3x2+1+0:0.1,0.2,0.3,-0.1,nan,0.25", "Correlate Blur:0x1.5+90", "Convolve 5x1+0+0:-,-,-,-,-0.0",
		"Dilate Disk:2.4", "Erode Disk:2.4", "Dilate:3 Diamond:1", "Erode:2 5x4+0+3:1,,0.5,,1,-,1,1,1,1,0,0,0,1,0,1,1,1,1,0.4", "Dilate 5x4+0+3:1,,0.5,,1,-,1,1,1,1,0,0,0,1,0,1,1,1,1,0.4",
		"Dilate 2x1:0,0", "Erode 2x1:0,0", "Close Octagon:2", "Open 3x1+2+0:1,1,1", "Close:2 3x1+2+0:1,1,1", "Smooth 2x2+0+0:1,1,1,0", "Dilate Rectangle:19x1", "Erode Rectangle:3x17",
		"DilateIntensity Disk:1.5", "ErodeIntensity:2 3x1+2+0:1,1,0.5", "DilateI 3x1+2+0:1,1,0.4", "CloseIntensity 3x1+2+0:1,1,1", "OpenIntensity Square:1",
		"EdgeOut Disk:1", "EdgeIn Disk:1", "Edge Disk:1.5", "TopHat 3x1+2+0:1,1,1", "BottomHat:2 3x1+2+0:1,1,1",
		"HitAndMiss " + pattern, "HitAndMiss Corners", "Hmt:-1 " + pattern, "Thinning " + pattern, "Thinning:-1 Skeleton", "Thinning:2 LineEnds", "Thicken:-1 ConvexHull", "Thicken Corners",
		"Dilate Diamond;Square:1;3x1+0+0:1,1,1", "Edge:-1 Diamond;Square",
		"Distance Euclidean:2,9000", "Distance 5x4+3+1:1e3,2e3,-,4e3,5e3,6e3,7e3,8e3,9e3,1e4,2e4,3e4,1e2,2e2,3e2,4e2,5e2,6e2,7e2,8e2", "Distance:3 Chebyshev", "Distance 1x3:9,0,20",
		"IterativeDistance Euclidean:2,9000", "IterativeDistance:-1 Chebyshev:1,5000", "Voronoi Chebyshev:1,5000",
	} {
		method, kernel, _ := strings.Cut(text, " ")
		name, count, found := strings.Cut(method, ":")
		iterations := 1
		if found {
			iterations = int(count[len(count)-1] - '0')
			if count[0] == '-' {
				iterations = Unlimited
			}
		}
		m, known := ParseMethod(name)
		kernels, err := ParseKernels(kernel)
		if !known || err != nil {
			t.Fatal(text, err)
		}
		list = append(list, calculation{"-morphology " + text, func(image *raster.Image, o Options) (*raster.Image, error) {
			return Apply(image, m, iterations, kernels, o)
		}})
	}
	type effect = func(*raster.Image, float64, float64, Options) (*raster.Image, error)
	for name, work := range map[string]effect{"-blur": Blur, "-gaussian-blur": GaussianBlur, "-sharpen": Sharpen, "-emboss": Emboss} {
		list = append(list, calculation{name + " 0x1.3", func(m *raster.Image, o Options) (*raster.Image, error) { return work(m, 0, 1.3, o) }},
			calculation{name + " 2x0.7", func(m *raster.Image, o Options) (*raster.Image, error) { return work(m, 2, 0.7, o) }})
	}
	return append(list,
		calculation{"-edge 0", func(m *raster.Image, o Options) (*raster.Image, error) { return Edge(m, 0, o) }},
		calculation{"-edge 2", func(m *raster.Image, o Options) (*raster.Image, error) { return Edge(m, 2, o) }},
		calculation{"-unsharp 0x1.5+1.2+0.1", func(m *raster.Image, o Options) (*raster.Image, error) { return Unsharp(m, 0, 1.5, 1.2, 0.1, o) }},
	)
}

// apply does a calculation, and compares the result with the C program.
//
// Parameters:
//   - c: the calculation.
//   - m: the image.
//   - args: the settings of the C program.
//   - o: the same settings.
//   - tolerance: the permitted difference.
func (c calculation) apply(t *testing.T, reference reftest.Program, m *raster.Image, args string, o Options, tolerance float64) {
	t.Helper()
	got, err := c.work(m, o)
	if err != nil {
		t.Fatal(err)
	}
	reftest.Same(t, []*raster.Image{got}, reference.Apply(t, m, strings.Fields(args+" "+c.args)...), tolerance)
}

// TestMethods compares all methods and effects with the C program.
func TestMethods(t *testing.T) {
	reference := reftest.Find(t)
	settings := map[string]Options{
		"":                    {},
		"-channel R":          {Channels: raster.Select(raster.Red)},
		"-channel RGB":        {Channels: raster.Select(raster.Red, raster.Green, raster.Blue)},
		"-virtual-pixel Tile": {Virtual: transform.VirtualTile},
	}
	for kind, m := range reftest.Kinds(t, 23, 37) {
		for _, c := range calculations(t) {
			for args, o := range settings {
				t.Run(kind+"/"+args+"/"+c.args, func(t *testing.T) {
					t.Parallel()
					c.apply(t, reference, m, args, o, 0)
				})
			}
		}
	}
}

// TestSettings compares the settings that only some methods use.
func TestSettings(t *testing.T) {
	reference := reftest.Find(t)
	for args, o := range map[string]Options{
		"-virtual-pixel Transparent -morphology Convolve Gaussian:0x1":    {Virtual: transform.VirtualTransparent},
		"-virtual-pixel Mirror -morphology Distance Chebyshev":            {Virtual: transform.VirtualMirror},
		"-virtual-pixel Black -morphology Edge Disk:3":                    {Virtual: transform.VirtualBlack},
		"-intensity Brightness -morphology ErodeIntensity Disk:2":         {},
		"-intensity Rec601Luma -morphology DilateIntensity Disk:2":        {},
		"-define convolve:bias=1000 -morphology Correlate Sobel":          {Bias: 1000},
		"-define convolve:scale=0.7,2! -morphology Convolve Gaussian:0x1": {Scale: &Scale{0.7, NormalizeSum, 2}},
		"-define convolve:scale=3^ -morphology Convolve Sobel":            {Scale: &Scale{3, NormalizeEach, 0}},
	} {
		words := strings.Fields(args)
		method, _ := ParseMethod(words[3])
		kernels, err := ParseKernels(words[4])
		if err != nil {
			t.Fatal(err)
		}
		c := calculation{args, func(m *raster.Image, o Options) (*raster.Image, error) { return Apply(m, method, 1, kernels, o) }}
		for kind, m := range reftest.Kinds(t, 23, 17) {
			if words[0] == "-intensity" {
				m.Intensity, _ = raster.ParseIntensity(words[1])
			}
			t.Run(kind+"/"+args, func(t *testing.T) { c.apply(t, reference, m, "", o, 0) })
		}
	}
}

// TestErrors examines calls that are not correct.
func TestErrors(t *testing.T) {
	m := reftest.Noise(t, 3, 2, raster.SRGB)
	kernels, err := ParseKernels("Square")
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func() (*raster.Image, error){
		"no kernel":      func() (*raster.Image, error) { return Apply(m, Dilate, 1, nil, Options{}) },
		"no method":      func() (*raster.Image, error) { return Apply(m, MethodUnknown, 1, kernels, Options{}) },
		"unknown method": func() (*raster.Image, error) { return Apply(m, 200, 1, kernels, Options{}) },
	} {
		if got, err := f(); err == nil {
			t.Errorf("%s: the result is %v", name, got)
		}
	}
	if got, err := Apply(m, Dilate, 0, kernels, Options{}); err != nil || got != m {
		t.Errorf("no iterations: the result is %v, %v", got, err)
	}
}

// FuzzKernels reads kernels with errors, and uses the correct ones.
func FuzzKernels(f *testing.F) {
	for text := range strings.SplitSeq(kernelTexts, "|") {
		f.Add(text, uint8(Convolve))
	}
	m := reftest.Noise(f, 5, 4, raster.SRGB, raster.Alpha)
	f.Fuzz(func(t *testing.T, text string, method uint8) {
		kernels, err := ParseKernels(text)
		if err != nil {
			return
		}
		size := 0
		for _, k := range kernels {
			size += len(k.Values)
		}
		if size > 10000 {
			return // The calculation is correct, but it takes a long time.
		}
		if _, err = Apply(m, 1+Method(method)%Voronoi, 2, kernels, Options{}); err != nil {
			t.Error(err)
		}
	})
}

// BenchmarkMethods measures the time for a large image.
func BenchmarkMethods(b *testing.B) {
	for _, kind := range []string{"color", "color alpha"} {
		m := reftest.Kinds(b, 1920, 1080)[kind]
		for _, c := range []struct {
			method Method
			kernel string
		}{
			{Convolve, "Blur:0x2"}, {Convolve, "Gaussian:0x2"}, {Convolve, "Laplacian:0"}, {Dilate, "Square:1"}, {Erode, "Disk:7"}, {Erode, "Disk:30"},
			{DilateIntensity, "Disk:3"}, {HitAndMiss, "Edges"}, {Distance, "Euclidean"}, {IterativeDistance, "Euclidean"},
		} {
			kernels, err := ParseKernels(c.kernel)
			if err != nil {
				b.Fatal(err)
			}
			b.Run(kind+"/"+c.method.String()+" "+c.kernel, func(b *testing.B) {
				for b.Loop() {
					if _, err := Apply(m, c.method, 1, kernels, Options{}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
