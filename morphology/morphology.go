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

// Changed: ported to Go from MagickCore/morphology.c and MagickCore/option.c in ImageMagick 7.1.2-39.

package morphology

import (
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Method is a calculation that uses the pixels around each pixel.
type Method uint8

// These are the methods. In the descriptions, the area is the group of pixels that the kernel selects.
const (
	MethodUnknown     Method = iota
	Correlate                // The sum of the pixels multiplied by the values of the kernel.
	Convolve                 // The same as Correlate, with the kernel turned by 180 degrees.
	Dilate                   // The largest sample in the area. Bright shapes grow.
	Erode                    // The smallest sample in the area. Bright shapes become smaller.
	Close                    // Dilate, then Erode. It fills small dark holes.
	Open                     // Erode, then Dilate. It removes small bright objects.
	DilateIntensity          // The brightest pixel in the area.
	ErodeIntensity           // The darkest pixel in the area.
	CloseIntensity           // DilateIntensity, then ErodeIntensity.
	OpenIntensity            // ErodeIntensity, then DilateIntensity.
	Smooth                   // Open, then Close.
	EdgeOut                  // The difference between Dilate and the image.
	EdgeIn                   // The difference between Erode and the image.
	EdgeBoth                 // The difference between Dilate and Erode.
	TopHat                   // The difference between Open and the image.
	BottomHat                // The difference between Close and the image.
	HitAndMiss               // The pixels whose area has the pattern of the kernel.
	Thinning                 // The image without the pixels of HitAndMiss.
	Thicken                  // The image with the pixels of HitAndMiss.
	Distance                 // The distance to the nearest black pixel, from two passes over the image.
	IterativeDistance        // The same, in steps. Each iteration adds one step.
	Voronoi                  // The same as Distance, but the result has no alpha channel.
)

// methods has the names that ImageMagick uses.
var methods = [...]string{
	"Undefined", "Correlate", "Convolve", "Dilate", "Erode", "Close", "Open", "DilateIntensity", "ErodeIntensity", "CloseIntensity",
	"OpenIntensity", "Smooth", "EdgeOut", "EdgeIn", "Edge", "TopHat", "BottomHat", "HitAndMiss", "Thinning", "Thicken", "Distance",
	"IterativeDistance", "Voronoi",
}

// otherNames has the second names of some methods.
var otherNames = map[string]Method{
	"dilatei": DilateIntensity, "erodei": ErodeIntensity, "closei": CloseIntensity, "openi": OpenIntensity, "hmt": HitAndMiss,
	"hitnmiss": HitAndMiss,
}

// String returns the name that ImageMagick uses.
func (m Method) String() string { return methods[min(int(m), len(methods)-1)] }

// ParseMethod returns the method with a name. The second result tells if the name is known. The function ignores the case of the
// letters.
func ParseMethod(text string) (Method, bool) {
	for i, name := range methods {
		if i > 0 && strings.EqualFold(name, text) {
			return Method(i), true
		}
	}
	m, known := otherNames[strings.ToLower(text)]
	return m, known
}

// Options has the settings for [Apply] and for the effects. The zero value is usual.
type Options struct {
	Channels  raster.Selection       // The channels that change.
	Virtual   transform.VirtualPixel // The pixels outside of the image.
	Intensity colors.Intensity       // The brightness for DilateIntensity and the methods that are similar.

	Bias  float64 // Correlate and Convolve add this number to each sample.
	Scale *Scale  // The change of the kernels for Correlate and Convolve.

	// Compose puts the results of several kernels together. If it is composite.None, each kernel uses the result of the kernel before it.
	// This is also the usual procedure, but the usual one for HitAndMiss is composite.Lighten.
	Compose composite.Method

	Inspect func([]*Kernel) // If it is not nil, it gets the kernels after the change of the scale.
}

// Unlimited is the number of iterations that repeats a method until the image does not change.
const Unlimited = -1

// stage is one part of a method.
type stage struct {
	run    primitive
	turned bool // The stage uses the kernel turned by 180 degrees.
	fresh  bool // The stage starts from the original image, and the method combines its result with the one before.
}

// recipe tells how to do a method.
type recipe struct {
	stages     []stage
	difference bool // The result is the difference from the original image.
	whole      bool // An iteration repeats all kernels, and not only one kernel.
}

// recipes has the methods that [engine.apply] can do.
var recipes = [...]recipe{
	Correlate:         {stages: []stage{{run: convolve, turned: true}}},
	Convolve:          {stages: []stage{{run: convolve}}},
	Dilate:            {stages: []stage{{run: dilate}}},
	Erode:             {stages: []stage{{run: erode}}},
	Close:             {stages: []stage{{run: dilate, turned: true}, {run: erode, turned: true}}},
	Open:              {stages: []stage{{run: erode}, {run: dilate}}},
	DilateIntensity:   {stages: []stage{{run: brightest}}},
	ErodeIntensity:    {stages: []stage{{run: darkest}}},
	CloseIntensity:    {stages: []stage{{run: brightest, turned: true}, {run: darkest, turned: true}}},
	OpenIntensity:     {stages: []stage{{run: darkest}, {run: brightest}}},
	Smooth:            {stages: []stage{{run: erode}, {run: dilate}, {run: dilate, turned: true}, {run: erode, turned: true}}},
	EdgeOut:           {stages: []stage{{run: dilate}}, difference: true},
	EdgeIn:            {stages: []stage{{run: erode}}, difference: true},
	EdgeBoth:          {stages: []stage{{run: dilate}, {run: erode, fresh: true}}},
	TopHat:            {stages: []stage{{run: erode}, {run: dilate}}, difference: true},
	BottomHat:         {stages: []stage{{run: dilate, turned: true}, {run: erode, turned: true}}, difference: true},
	HitAndMiss:        {stages: []stage{{run: hitAndMiss}}, whole: true},
	Thinning:          {stages: []stage{{run: thin}}, whole: true},
	Thicken:           {stages: []stage{{run: thicken}}, whole: true},
	IterativeDistance: {stages: []stage{{run: distanceStep}}},
}

// Apply does a method with one or more kernels.
//
// Parameters:
//   - m: the image. It does not change, and it is the result if there is nothing to do.
//   - method: the calculation.
//   - iterations: the number of times that the function repeats the method. A negative number, such as [Unlimited], repeats it until the
//     image does not change.
//   - kernels: the kernels. They do not change.
//   - o: the settings.
func Apply(m *raster.Image, method Method, iterations int, kernels []*Kernel, o Options) (*raster.Image, error) {
	if len(kernels) == 0 || method == MethodUnknown || int(method) >= len(methods) {
		return nil, ErrKernel
	}
	if method != Correlate && method != Convolve {
		o.Bias = 0
	} else if o.Scale != nil {
		kernels = clone(kernels)
		o.Scale.apply(kernels)
	}
	if o.Inspect != nil {
		o.Inspect(kernels)
	}
	if iterations == 0 {
		return m, nil
	}
	if method == Distance || method == Voronoi {
		return measureDistance(m, kernels[0], method == Voronoi, &o)
	}
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	if iterations < 0 {
		iterations = max(m.Width(), m.Height())
	}
	if o.Compose == 0 && method == HitAndMiss {
		o.Compose = composite.Lighten
	}
	e := &engine{original: m, recipe: recipes[method], repeat: iterations, o: &o}
	return e.apply(kernels)
}

// engine does all stages of a method.
type engine struct {
	original *raster.Image
	recipe   recipe
	repeat   int // The largest number of iterations for each kernel.
	o        *Options
	spare    *raster.Image // An image whose memory is free for the next result.
}

// apply does the method for all kernels, and returns the result.
func (e *engine) apply(kernels []*Kernel) (*raster.Image, error) {
	turned := clone(kernels)
	rotate(turned, 180)
	rounds := 1
	if e.recipe.whole {
		rounds, e.repeat = e.repeat, 1
	}
	separate := len(kernels) > 1 && e.o.Compose != 0 && e.o.Compose != composite.None
	current := e.original
	var result *raster.Image // The combination of the results, if they are separate.
	for changed := true; changed && rounds > 0; rounds-- {
		changed = false
		for i := range kernels {
			next, different, err := e.kernel(current, kernels[i], turned[i])
			if err != nil {
				return nil, err
			}
			changed = changed || different
			switch {
			case !separate:
				current = next
			case result == nil:
				result = next
			default:
				if result, err = e.combine(result, next, e.o.Compose); err != nil {
					return nil, err
				}
				e.release(next)
			}
		}
	}
	if separate {
		return result, nil
	}
	return current, nil
}

// kernel does all stages with one kernel. The second result tells if a stage changed the image.
//
// Parameters:
//   - m: the image. The function can use its memory again.
//   - k, turned: the kernel, and the kernel turned by 180 degrees.
func (e *engine) kernel(m *raster.Image, k, turned *Kernel) (*raster.Image, bool, error) {
	var saved *raster.Image
	changed := false
	for _, s := range e.recipe.stages {
		if s.fresh {
			saved, m = m, e.original
		}
		used := k
		if s.turned {
			used = turned
		}
		for i, different := 0, true; different && i < e.repeat; i++ {
			next, err := (*raster.Image)(nil), error(nil)
			if next, different, err = e.step(m, s.run, used); err != nil {
				return nil, false, err
			}
			e.release(m)
			m, changed = next, changed || different
		}
	}
	if e.recipe.difference {
		saved = e.original
	}
	if saved != nil {
		result, err := e.combine(m, saved, composite.Difference)
		if err != nil {
			return nil, false, err
		}
		e.release(saved)
		m = result
	}
	return m, changed, nil
}

// release keeps an image for a later result, if it is not the original.
func (e *engine) release(m *raster.Image) {
	if m != e.original {
		e.spare = m
	}
}

// combine puts two images together, but only the selected channels.
//
// Parameters:
//   - canvas: the first image. The function can use its memory.
//   - m: the second image.
//   - method: the calculation.
func (e *engine) combine(canvas, m *raster.Image, method composite.Method) (*raster.Image, error) {
	return composite.Draw(canvas, m, method, composite.Options{Area: composite.SourceArea, Channels: e.o.Channels})
}
