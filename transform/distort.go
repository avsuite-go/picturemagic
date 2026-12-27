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

// Changed: ported to Go from MagickCore/distort.c in ImageMagick 7.1.2-39.

package transform

import (
	"errors"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrArguments is the error for a distortion with arguments that are not possible.
var ErrArguments = errors.New("the arguments of the distortion are not correct")

// Distortion is a method to move the pixels of an image to different positions.
//
// A point is a group of four arguments: the position (u,v) in the input and the position (x,y) in the result. Arguments in brackets
// are optional. The angles are in degrees.
type Distortion uint8

// These are the methods and their arguments.
const (
	DistortUnknown Distortion = iota

	// DistortAffine moves the image with a linear function. The arguments are one or more points.
	DistortAffine
	// DistortRigidAffine only scales, turns and moves the image. The arguments are two or more points.
	DistortRigidAffine
	// DistortAffineProjection has the six arguments sx, rx, ry, sy, tx, ty of a linear function.
	DistortAffineProjection
	// DistortScaleRotateTranslate has the arguments [X Y] [ScaleX [ScaleY]] Angle [NewX NewY]. It turns the image around (X,Y).
	DistortScaleRotateTranslate
	// DistortPerspective shows the image from a different direction. The arguments are four or more points.
	DistortPerspective
	// DistortPerspectiveProjection has the eight coefficients of the function for a perspective.
	DistortPerspectiveProjection
	// DistortBilinearForward changes a rectangle to a shape with four corners. The arguments are four or more points.
	DistortBilinearForward
	// DistortBilinearReverse changes a shape with four corners to a rectangle. The arguments are four or more points.
	DistortBilinearReverse
	// DistortPolynomial moves the image with a polynomial. The arguments are the order of the polynomial and then the points. The
	// order is 1, 1.5, 2, 3, 4 or 5.
	DistortPolynomial
	// DistortArc bends the image. The arguments are Angle [Turn [TopRadius [BottomRadius]]].
	DistortArc
	// DistortPolar bends the image to a full circle. The arguments are RadiusMax [RadiusMin [X Y [From To]]].
	DistortPolar
	// DistortDePolar is the opposite of [DistortPolar], with the same arguments.
	DistortDePolar
	// DistortBarrel corrects the errors of a lens. The arguments are A B C [D] [X Y], or Ax Bx Cx Dx Ay By Cy Dy [X Y].
	DistortBarrel
	// DistortCylinder2Plane changes an image from the inner side of a cylinder to a plane. The argument is the angle of view.
	DistortCylinder2Plane
	// DistortPlane2Cylinder is the opposite of [DistortCylinder2Plane], with the same argument.
	DistortPlane2Cylinder
	// DistortBarrelInverse divides by the function of [DistortBarrel]. It has the same arguments.
	DistortBarrelInverse
	// DistortShepards moves the parts of the image near some points. The arguments are one or more points.
	DistortShepards
	// DistortResize changes the size. The arguments are the width and the height.
	DistortResize
)

// distortions has the properties of each method.
var distortions = [...]struct {
	name    string
	mapping func(f *frame, args []float64) (mapping, error)
	local   bool // The method always ignores the position of the image on its page.
}{
	DistortUnknown:               {"Undefined", nil, false},
	DistortAffine:                {"Affine", newAffine, false},
	DistortRigidAffine:           {"RigidAffine", newRigidAffine, false},
	DistortAffineProjection:      {"AffineProjection", newAffineProjection, false},
	DistortScaleRotateTranslate:  {"ScaleRotateTranslate", newScaleRotateTranslate, false},
	DistortPerspective:           {"Perspective", newPerspective, false},
	DistortPerspectiveProjection: {"PerspectiveProjection", newPerspectiveProjection, false},
	DistortBilinearForward:       {"BilinearForward", newBilinearForward, false},
	DistortBilinearReverse:       {"BilinearReverse", newBilinearReverse, false},
	DistortPolynomial:            {"Polynomial", newPolynomial, false},
	DistortArc:                   {"Arc", newArc, true},
	DistortPolar:                 {"Polar", newPolar, false},
	DistortDePolar:               {"DePolar", newDePolar, false},
	DistortBarrel:                {"Barrel", newBarrel, true},
	DistortCylinder2Plane:        {"Cylinder2Plane", newCylinder2Plane, false},
	DistortPlane2Cylinder:        {"Plane2Cylinder", newPlane2Cylinder, false},
	DistortBarrelInverse:         {"BarrelInverse", newBarrelInverse, true},
	DistortShepards:              {"Shepards", newShepards, false},
	DistortResize:                {"Resize", nil, false},
}

// String returns the name that ImageMagick uses.
func (d Distortion) String() string { return distortions[d].name }

// ParseDistortion returns the method with a name. The second result tells if the name is known. The function ignores the case of
// the letters, and the characters "-" and "_".
func ParseDistortion(text string) (Distortion, bool) {
	switch text = simplify(text); text {
	case "srt":
		return DistortScaleRotateTranslate, true
	case "bilinear":
		return DistortBilinearForward, true
	}
	names := make([]string, len(distortions))
	for i, d := range distortions {
		names[i] = d.name
	}
	i, known := find(names, text)
	return Distortion(i), known
}

// matte is the usual color for positions that have no equivalent in the input.
var matte = raster.Color{Red: 0xbdbd, Green: 0xbdbd, Blue: 0xbdbd, Alpha: raster.Max}

// DistortOptions has the settings of a distortion. The value zero selects the usual settings.
type DistortOptions struct {
	// Fit makes the result so large that it contains the full image. If false, the result has the size of the input. Some methods
	// ignore this setting.
	Fit bool
	// Viewport changes the area of the result. The argument is the usual area. If nil, the function uses the usual area.
	Viewport func(area geometry.Rect) geometry.Rect
	// Scale is a factor for the size of the result. The value 0 is the same as 1. The minimum is 0.1.
	Scale float64
	// Power is the exponent of the distance for [DistortShepards]. The value 0 is the same as 2.
	Power float64

	Virtual       VirtualPixel  // The method for the pixels outside of the image.
	Interpolation Interpolation // The method for the filter [FilterPoint].
	Filter        FilterOptions // The filter. For [FilterUnknown] the function uses [FilterRobidoux].
	Matte         *raster.Color // The color for positions that have no equivalent in the input. If nil, it is gray.
}

// frame is the rectangle of the input, and the settings that have an effect on a [mapping].
type frame struct {
	width, height    float64
	pageX, pageY     float64 // The position on the page.
	offsetX, offsetY float64 // The position of the image in the coordinates of the arguments.
	power            float64 // Refer to [DistortOptions].
}

// place is a position in the result.
type place struct {
	x, y        float64 // The position on the page.
	column, row float64 // The distance from the first pixel.
}

// mapping finds the pixels of the input for the pixels of the result.
type mapping interface {
	// at returns the position in the input for a position in the result. If the size of the area in the input is known, the
	// function sets it with [ellipse.scale].
	//
	// The last result is 1 for a position with a color, and 0 or less for a position without a color. At an edge it is between
	// these values.
	at(p place, e *ellipse) (u, v, valid float64)
}

// fitter is a [mapping] that can calculate the area of the result.
type fitter interface {
	mapping
	// fit returns the area of the result that contains the full input. It adapts the mapping to this area.
	fit(f *frame) geometry.Rect
}

// Distort moves the pixels of an image to different positions. The background is the color in the metadata of the image.
//
// Parameters:
//   - method: the method.
//   - args: the arguments of the method.
//   - options: the settings.
func Distort(m *raster.Image, method Distortion, args []float64, options DistortOptions) (*raster.Image, error) {
	for _, v := range args {
		if !(math.Abs(v) <= math.MaxFloat64) {
			return nil, fmt.Errorf("%v: %v is not a possible number: %w", method, v, ErrArguments)
		}
	}
	if method == DistortResize {
		if len(args) != 2 {
			return nil, fmt.Errorf("%v: the number of arguments is %d: %w", method, len(args), ErrArguments)
		}
		return distortResize(m, max(toInt(args[0]), 0), max(toInt(args[1]), 0), options)
	}
	switch method {
	case DistortPerspective, DistortBilinearForward, DistortBilinearReverse:
		if len(args) < 4*4 { // There are not enough points for this method.
			method = DistortAffine
		}
	}
	properties := &distortions[method]
	if properties.mapping == nil {
		return nil, fmt.Errorf("%v: the method is not known: %w", method, ErrArguments)
	}
	step, power := 1.0, 1.0
	if options.Scale != 0 {
		if step = math.Abs(options.Scale); !(step >= 0.1 && step <= math.MaxFloat64) {
			return nil, fmt.Errorf("the scale %v: %w", options.Scale, ErrArguments)
		}
	}
	if options.Power != 0 {
		if power = options.Power / 2; !(power >= epsilon) {
			return nil, fmt.Errorf("the power %v: %w", options.Power, ErrArguments)
		}
	}

	// Find the function for the positions and the area of the result.
	f := &frame{
		width: float64(m.Width()), height: float64(m.Height()), pageX: float64(m.Page.X), pageY: float64(m.Page.Y), power: power,
	}
	if options.Fit && !properties.local {
		f.offsetX, f.offsetY = f.pageX, f.pageY
	}
	positions, err := properties.mapping(f, args)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", method, err)
	}
	area := geometry.Rect{Width: m.Width(), Height: m.Height()}
	if fits, ok := positions.(fitter); !ok {
		f.offsetX, f.offsetY = 0, 0
	} else if options.Fit || method == DistortArc {
		area = fits.fit(f)
	}
	if options.Viewport != nil {
		area = options.Viewport(area)
	}
	if options.Scale != 0 {
		area = geometry.Rect{
			Width: toInt(float64(step*float64(area.Width)) + 0.5), Height: toInt(float64(step*float64(area.Height)) + 0.5),
			X: toInt(float64(step*float64(area.X)) + 0.5), Y: toInt(float64(step*float64(area.Y)) + 0.5),
		}
		step = 1 / step
	}
	return render(m, positions, f, area, step, options)
}

// render calculates the pixels of a distortion.
//
// Parameters:
//   - m: the input.
//   - positions: the function for the positions.
//   - f: the rectangle of the input.
//   - area: the area of the result.
//   - step: the distance between the pixels of the result.
//   - options: the settings.
func render(m *raster.Image, positions mapping, f *frame, area geometry.Rect, step float64, options DistortOptions) (*raster.Image, error) {
	missing := matte
	if options.Matte != nil {
		missing = *options.Matte
	}
	needsAlpha := m.Background.Alpha != raster.Max || missing.Alpha != raster.Max
	s, err := newSource(m, options.Virtual, needsAlpha, !m.Background.IsGray())
	if err != nil {
		return nil, err
	}
	result, err := s.m.NewLike(area.Width, area.Height)
	if err != nil {
		return nil, err
	}
	result.Page = scalePage(m, area.Width, area.Height)
	result.Page.X, result.Page.Y = area.X, area.Y

	n := s.n
	if !s.m.Has(raster.Green) { // ImageMagick writes the three components to the same channel.
		missing.Red = missing.Blue
	}
	invalid := colorSamples(s.m, Conform(missing, s.m.Space))
	resampling := newResampler(s, options.Interpolation, options.Filter)
	parallel.Rows(area.Height, func(first, last int) {
		e, pixel := resampling.newEllipse(step, area.Width), make([]float64, n)
		for y := first; y < last; y++ {
			row := result.Row(y)
			p := place{y: (float64(area.Y) + float64(y) + 0.5) * step, row: (float64(y) + 0.5) * step}
			for x := range area.Width {
				q := row[x*n : x*n+n : x*n+n]
				p.x, p.column = (float64(area.X)+float64(x)+0.5)*step, (float64(x)+0.5)*step
				u, v, valid := positions.at(p, e)
				if valid <= 0 || !e.at(u-(f.offsetX+0.5), v-(f.offsetY+0.5), pixel) {
					copy(q, invalid)
					continue
				}
				if valid < 1 {
					mixColors(pixel, invalid, valid, e.near.alpha)
				}
				for c, value := range pixel {
					q[c] = sample(value)
				}
			}
		}
	})
	return result, nil
}

// mixColors calculates the sum of two colors.
//
// Parameters:
//   - pixel: the samples of the first color. The function writes the result here.
//   - other: the samples of the second color.
//   - part: the part of the first color, from 0 to 1. The part of the second color is the rest.
//   - alpha: the position of the alpha channel, or a negative number.
func mixColors(pixel []float64, other []float32, part float64, alpha int) {
	front, back := raster.Max*part, raster.Max*(1-part)
	if alpha >= 0 {
		front, back = part*pixel[alpha], (1-part)*float64(other[alpha])
	}
	front, back = unit*front, unit*back
	sum := max(min(front+back, 1), 0)
	scale := number.Reciprocal(sum)
	for c, v := range other {
		if c == alpha {
			pixel[c] = raster.Max * sum
		} else {
			pixel[c] = scale * (float64(front*pixel[c]) + float64(back*float64(v)))
		}
	}
}

// distortResize changes the size of an image in two dimensions at the same time.
//
// Parameters:
//   - width, height: the new size in pixels.
//   - options: the settings. The function ignores Fit and Virtual.
func distortResize(m *raster.Image, width, height int, options DistortOptions) (*raster.Image, error) {
	if width == 0 || height == 0 {
		return nil, raster.ErrSize
	}
	options.Fit, options.Virtual = true, VirtualTransparent
	args := make([]float64, 12) // Three points: the corners at the top left, the top right and the bottom left.
	args[4], args[6], args[9], args[11] = float64(m.Width()), float64(width), float64(m.Height()), float64(height)
	run := func(m *raster.Image) (*raster.Image, error) {
		input := *m // This is a copy of the structure, but it uses the same samples.
		input.Page = raster.Page{}
		result, err := Distort(&input, DistortAffine, args, options)
		if err != nil {
			return nil, err
		}
		if result, err = Crop(result, width, height, 0, 0); err == nil {
			result.Page.Width, result.Page.Height = 0, 0
		}
		return result, err
	}
	result, err := run(m)
	if err != nil {
		return nil, err
	}
	alpha := m.Offset(raster.Alpha)
	if alpha < 0 {
		return result.Arrange(result.Space)
	}
	// The alpha channel of the result also contains the pixels outside of the image. Thus, calculate it again as a color.
	gray, err := raster.New(m.Width(), m.Height(), raster.GRAY)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	for i := range gray.Pix {
		gray.Pix[i] = m.Pix[i*n+alpha]
	}
	if gray, err = run(gray); err != nil {
		return nil, err
	}
	from, to := len(gray.Channels()), len(result.Channels())
	for i := range width * height {
		result.Pix[i*to+result.Offset(raster.Alpha)] = gray.Pix[i*from]
	}
	// ImageMagick also limits the samples when it combines the two images.
	for i, v := range result.Pix {
		result.Pix[i] = min(max(v, 0), raster.Max)
	}
	return result, nil
}
