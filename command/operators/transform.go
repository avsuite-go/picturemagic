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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c, and from the functions that read settings in
// MagickCore/resize.c, MagickCore/transform.c, MagickCore/distort.c and MagickCore/attribute.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// operation is a function that makes one image from one image.
type operation = func(*command.Call, *command.Picture) (*raster.Image, error)

// init registers the options that change the size, the position and the shape.
func init() {
	for name, run := range map[string]operation{
		"adaptive-resize": sized(func(_ *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
			return transform.AdaptiveResize(p.Image, width, height)
		}),
		"interpolative-resize": sized(func(c *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
			return transform.InterpolativeResize(p.Image, width, height, interpolation(c, p))
		}),
		"liquid-rescale": liquidRescale,
		"reshape": sized(func(_ *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
			return transform.Reshape(p.Image, width, height)
		}),
		"resize": sized(func(c *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
			return transform.Resize(p.Image, width, height, filter(c, p))
		}),
		"sample": sized(sample),
		"scale": sized(func(_ *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
			return transform.Scale(p.Image, width, height)
		}),
		"thumbnail": sized(thumbnail),

		"auto-orient": simple(transform.AutoOrient),
		"flip":        simple(transform.Flip),
		"flop":        simple(transform.Flop),
		"transpose":   simple(transform.Transpose),
		"transverse":  simple(transform.Transverse),

		"chop":     chop,
		"resample": resample,
		"roll":     roll,
		"rotate":   rotate,
		"shave":    shave,
		"trim":     trim,
	} {
		command.Register(name, command.Handler{Image: command.Single(keep(run))})
	}
	for name, run := range map[string]operation{"distort": distort, "extent": extent, "shear": shear, "splice": splice} {
		command.Register(name, command.Handler{Image: command.Fresh(keep(run))})
	}
	command.Register("crop", command.Handler{Image: crop})
}

// keep makes an operation that keeps the image, and shows a warning, if the area of the option has no pixels of the image.
func keep(run operation) operation {
	return func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		m, err := run(c, p)
		if m == nil && errors.Is(err, transform.ErrOutside) {
			m = p.Image
		}
		return m, err
	}
}

// simple makes an operation from a function without settings.
func simple(change func(*raster.Image) (*raster.Image, error)) operation {
	return func(_ *command.Call, p *command.Picture) (*raster.Image, error) { return change(p.Image) }
}

// liquidRescale changes the size and keeps the important parts. The offsets in the argument are the largest step of a seam and its
// rigidity.
func liquidRescale(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, flags, err := geometry.Region(c.Arg(), p.Width(), p.Height())
	if err != nil {
		return nil, c.Invalid(c.Arg())
	}
	o := transform.CarveOptions{Step: r.X, Rigidity: float64(r.Y)}
	if flags&geometry.HasX == 0 {
		o.Step = 1
	}
	if r.Width <= 2 || r.Height <= 2 {
		return transform.Resize(p.Image, r.Width, r.Height, filter(c, p))
	}
	return transform.Carve(p.Image, r.Width, r.Height, o)
}

// sized makes an operation for an option whose argument is the new size of the image.
//
// Parameters:
//   - change: the function that makes the image with the new width and height.
func sized(change func(c *command.Call, p *command.Picture, width, height int) (*raster.Image, error)) operation {
	return func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		r, _, err := geometry.Region(c.Arg(), p.Width(), p.Height())
		if err != nil {
			return nil, c.Invalid(c.Arg())
		}
		return change(c, p, r.Width, r.Height)
	}
}

// named returns the constant for a setting. For the parameters, refer to [command.Named].
func named[T ~uint8](c *command.Call, p *command.Picture, setting, list string, parse func(string) (T, bool)) T {
	return command.Named(c.Session, p, setting, list, parse)
}

// numeric returns a setting as a number, or nil if the setting is not there.
//
// Parameters:
//   - p: the image that can have its own setting.
//   - name: the name of the setting.
func numeric(c *command.Call, p *command.Picture, name string) *float64 {
	text, found := c.Setting(p, name)
	if !found {
		return nil
	}
	v, _ := number.Parse(text)
	return &v
}

// gravity returns the side where a position starts.
func gravity(c *command.Call, p *command.Picture) geometry.Gravity {
	return named(c, p, "gravity", "gravity", geometry.ParseGravity)
}

// interpolation returns the method for a position between the pixels.
func interpolation(c *command.Call, p *command.Picture) transform.Interpolation {
	return named(c, p, "interpolate", "interpolate", transform.ParseInterpolation)
}

// filter returns the filter with its settings. The user can set them with "-define", for example "-define filter:blur=0.8".
func filter(c *command.Call, p *command.Picture) transform.FilterOptions {
	o := transform.FilterOptions{
		Channels:      p.Selection,
		Filter:        named(c, p, "filter", "filter", transform.ParseFilter),
		Weight:        named(c, p, "filter:filter", "filter", transform.ParseFilter),
		Window:        named(c, p, "filter:window", "filter", transform.ParseFilter),
		Support:       numeric(c, p, "filter:support"),
		WindowSupport: numeric(c, p, "filter:win-support"),
		Blur:          numeric(c, p, "filter:blur"),
		Sigma:         numeric(c, p, "filter:sigma"),
		B:             numeric(c, p, "filter:b"),
		C:             numeric(c, p, "filter:c"),
	}
	if text, found := c.Setting(p, "filter:lobes"); found {
		lobes := command.ParseInteger(text)
		o.Lobes = &lobes
	}
	// The last possible value has the priority.
	for _, name := range []string{"filter:alpha", "filter:kaiser-beta", "filter:kaiser-alpha"} {
		v := numeric(c, p, name)
		if v != nil && name == "filter:kaiser-alpha" {
			*v *= math.Pi
		}
		if v != nil && math.Abs(*v) <= transform.MaxKaiserBeta {
			o.KaiserBeta = v
		}
	}
	grid, _ := c.Setting(p, "filter:sharp-grid")
	o.SharpOutput = strings.EqualFold(grid, "output")
	return o
}

// resample changes the size to get a different resolution.
func resample(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth | geometry.HasHeight) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	return transform.Resample(p.Image, v.Rho, v.Sigma, filter(c, p))
}

// sample changes the size without new colors. The setting "sample:offset" selects the position of the colors, in percent.
//
// Parameters:
//   - width, height: the new size.
func sample(c *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
	x, y := 0.5, 0.5
	if text, found := c.Setting(p, "sample:offset"); found {
		v, flags := geometry.Parse(text)
		if flags.Has(geometry.HasWidth) {
			x, y = v.Rho/100, v.Rho/100
			if flags.Has(geometry.HasHeight) {
				y = v.Sigma / 100
			}
		}
	}
	return transform.Sample(p.Image, width, height, x, y)
}

// thumbnail makes a small version of an image, with properties that tell about the original image.
//
// Parameters:
//   - width, height: the new size.
func thumbnail(c *command.Call, p *command.Picture, width, height int) (*raster.Image, error) {
	m, err := transform.Thumbnail(p.Image, width, height, filter(c, p))
	if err != nil {
		return nil, err
	}
	address := (&url.URL{Path: p.File}).EscapedPath()
	if filepath.IsAbs(p.File) {
		m.Properties.Set("Thumb::URI", "file://"+address)
	} else {
		m.Properties.Set("Thumb::URI", "./"+address)
	}
	size := p.Bytes
	if info, err := os.Stat(p.File); err == nil {
		size = info.Size()
		m.Properties.Set("Thumb::MTime", strconv.FormatInt(info.ModTime().Unix(), 10))
	}
	m.Properties.Set("Thumb::Size", strconv.FormatInt(size, 10))
	if kind, found := p.Properties.Get("mime:type"); found {
		m.Properties.Set("Thumb::Mimetype", kind)
	}
	m.Properties.Set("Thumb::Image::Width", strconv.Itoa(p.BaseWidth))
	m.Properties.Set("Thumb::Image::Height", strconv.Itoa(p.BaseHeight))
	m.Properties.Set("Thumb::Document::Pages", strconv.Itoa(len(c.Images)))
	return m, nil
}

// aligned reads an argument that is an area of the image. The position starts at the side of the gravity.
func aligned(c *command.Call, p *command.Picture) (geometry.Rect, geometry.Flags, error) {
	if !geometry.IsValid(c.Arg()) {
		return geometry.Rect{}, 0, c.Invalid(c.Arg())
	}
	r, flags, _ := geometry.Aligned(c.Arg(), p.Image, gravity(c, p))
	return r, flags, nil
}

// onPage reads an argument that is an area of the page.
func onPage(c *command.Call, p *command.Picture) (geometry.Rect, geometry.Flags, error) {
	if !geometry.IsValid(c.Arg()) {
		return geometry.Rect{}, 0, c.Invalid(c.Arg())
	}
	r, flags, _ := geometry.Page(c.Arg(), p.Image)
	return r, flags, nil
}

// crop cuts an area out of an image, or divides the image. There are three types of argument: an area with a position, the size of
// the tiles, and the number of tiles with the character @.
func crop(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
	r, flags, err := aligned(c, p)
	if err != nil {
		return nil, err
	}
	var images []*raster.Image
	switch {
	case flags.Has(geometry.Area):
		images, err = transform.Split(p.Image, r.Width, r.Height, r.X, r.Y, flags.Has(geometry.Exact))
	case r.Width == 0 && r.Height == 0 || flags.Has(geometry.HasX|geometry.HasY):
		m, problem := transform.Crop(p.Image, r.Width, r.Height, r.X, r.Y)
		if m == nil && !errors.Is(problem, transform.ErrOutside) {
			return nil, problem
		}
		c.Warn(problem)
		if m == nil {
			break
		}
		if images = []*raster.Image{m}; flags.Has(geometry.Exact) {
			// The area becomes the page.
			m.Page = raster.Page{Width: r.Width, Height: r.Height, X: m.Page.X - r.X, Y: m.Page.Y - r.Y}
		}
	default:
		images, err = transform.Tiles(p.Image, r.Width, r.Height)
	}
	if err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return []*command.Picture{p}, nil
	}
	pictures := make([]*command.Picture, len(images))
	for i, m := range images {
		pictures[i] = p.With(m)
	}
	return pictures, nil
}

// chop removes columns and rows.
func chop(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := aligned(c, p)
	if err != nil {
		return nil, err
	}
	return transform.Chop(p.Image, r.Width, r.Height, r.X, r.Y)
}

// extent changes the size of the area around an image.
func extent(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := aligned(c, p)
	if err != nil {
		return nil, err
	}
	if r.Width == 0 {
		r.Width = p.Width()
	}
	if r.Height == 0 {
		r.Height = p.Height()
	}
	method := composeMethod(c.Setting(p, "compose"))
	if method == composite.Over {
		return transform.Extent(p.Image, r.Width, r.Height, r.X, r.Y, p.Background)
	}
	canvas, err := transform.NewCanvas(p.Image, r.Width, r.Height, p.Background)
	if err != nil {
		return nil, err
	}
	o := composition(c, p)
	o.X, o.Y, o.Area = -max(r.X, -math.MaxInt), -max(r.Y, -math.MaxInt), composite.SourceArea
	if _, found := c.Setting(p, "compose:clamp"); !found {
		o.NoClamp = true
	}
	result, err := composite.Draw(canvas, p.Image, method, o)
	if err != nil {
		return nil, err
	}
	metadata.MovePaths(&result.Metadata, p.Width(), p.Height(), r)
	return result, nil
}

// splice puts empty columns and rows into an image.
func splice(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := aligned(c, p)
	if err != nil {
		return nil, err
	}
	// The gravity also moves the position by a part of the new area.
	switch gravity(c, p) {
	case geometry.North, geometry.Center, geometry.South:
		r.X += r.Width / 2
	case geometry.NorthEast, geometry.East, geometry.SouthEast:
		r.X += r.Width
	}
	switch gravity(c, p) {
	case geometry.West:
		r.Y += r.Width / 2 // ImageMagick uses the width here, not the height.
	case geometry.Center, geometry.East:
		r.Y += r.Height / 2
	case geometry.SouthWest, geometry.South, geometry.SouthEast:
		r.Y += r.Height
	}
	return transform.Splice(p.Image, r.Width, r.Height, r.X, r.Y, p.Background)
}

// shave removes an edge from all sides.
func shave(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := onPage(c, p)
	if err != nil {
		return nil, err
	}
	return transform.Shave(p.Image, r.Width, r.Height)
}

// roll moves the pixels. The pixels that move out at one side come in at the opposite side.
func roll(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, flags, err := onPage(c, p)
	if err != nil {
		return nil, err
	}
	if flags.Has(geometry.Percent) {
		r.X = int(float64(r.X) * float64(p.Width()) / 100)
		r.Y = int(float64(r.Y) * float64(p.Height()) / 100)
	}
	rolled, err := transform.Roll(p.Image, r.X, r.Y)
	if err != nil {
		return nil, err
	}
	// The mask at its position before the operation protects the pixels. The new image then has the moved mask.
	result, err := rolled.SetMasks(nil, nil).Protect(p.Image, p.Selection)
	if err != nil {
		return nil, err
	}
	return result.SetMasks(rolled.ReadMask, rolled.WriteMask), nil
}

// fuzz returns the permitted distance between two colors from the option -fuzz.
func fuzz(c *command.Call, p *command.Picture) float64 {
	text, _ := c.Setting(p, "fuzz")
	return command.ParseFuzz(text)
}

// trimEdges has the names of the sides for the setting "trim:edges".
var trimEdges = map[string]transform.Edges{
	"north": transform.North, "east": transform.East, "south": transform.South, "west": transform.West,
}

// trim removes the edges with the color of the corners.
func trim(c *command.Call, p *command.Picture) (*raster.Image, error) {
	return transform.Trim(p.Image, trimOptions(c, p))
}

// trimOptions returns the settings to find the edges of an image.
func trimOptions(c *command.Call, p *command.Picture) transform.TrimOptions {
	o := transform.TrimOptions{Fuzz: fuzz(c, p), Gravity: gravity(c, p)}
	if text, found := c.Setting(p, "trim:minSize"); found {
		var r geometry.Rect
		geometry.Absolute(text, &r)
		o.MinWidth, o.MinHeight = r.Width, r.Height
	}
	if text, found := c.Setting(p, "trim:edges"); found {
		for name := range strings.SplitSeq(text, ",") {
			o.Edges |= trimEdges[strings.ToLower(strings.TrimSpace(name))]
		}
		if o.Edges == 0 { // No side can become smaller.
			o.MinWidth, o.MinHeight = p.Width(), p.Height()
		}
	}
	if percent := numeric(c, p, "trim:percent-background"); percent != nil {
		o.Background = &transform.TrimBackground{Percent: *percent}
		for _, name := range []string{"background", "trim:background-color"} {
			if color := colorOf(c, p, name); color != nil {
				o.Background.Color = color
			}
		}
	}
	return o
}

// colorOf returns a setting as a color in the space [raster.SRGB], or nil if the setting is not a color.
//
// Parameters:
//   - p: the image that can have its own setting.
//   - name: the name of the setting.
func colorOf(c *command.Call, p *command.Picture, name string) *raster.Color {
	text, _ := c.Setting(p, name)
	spec, err := colors.Parse(text)
	if text == "" || err != nil {
		return nil
	}
	color := colors.ConvertColor(spec.Color, spec.Space, raster.SRGB, conversion(c))
	return &color
}

// distortion returns the settings for operations that calculate the position of each pixel.
func distortion(c *command.Call, p *command.Picture) (transform.DistortOptions, error) {
	o := transform.DistortOptions{
		Fit:           c.Plus(),
		Virtual:       named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
		Interpolation: interpolation(c, p),
		Filter:        filter(c, p),
		Matte:         colorOf(c, p, "mattecolor"),
	}
	if text, found := c.Setting(p, "distort:viewport"); found {
		if geometry.IsValid(text) {
			o.Viewport = func(area geometry.Rect) geometry.Rect {
				geometry.Absolute(text, &area)
				return area
			}
		} else {
			c.Warn(fmt.Errorf("invalid setting 'distort:viewport' '%s'", text))
		}
	}
	if v := numeric(c, p, "shepards:power"); v != nil {
		o.Power = *v
	}
	if v := numeric(c, p, "distort:scale"); v != nil {
		if o.Scale = math.Abs(*v); !(o.Scale >= 0.1) {
			return o, fmt.Errorf("invalid argument for -set option:distort:scale '%v'", *v)
		}
	}
	return o, nil
}

// distort changes the shape of an image. The sign "+" makes the result so large that it contains the full image.
func distort(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, known := command.MatchName("distort", c.Args[0])
	method, _ := transform.ParseDistortion(name)
	if !known {
		return nil, fmt.Errorf("unrecognized distort method '%s'", c.Args[0])
	}
	o, err := distortion(c, p)
	if err != nil {
		return nil, err
	}
	if method == transform.DistortResize {
		r, _, err := geometry.Region(c.Args[1], p.Width(), p.Height())
		if err != nil {
			return nil, c.Invalid(c.Args[1])
		}
		o.Fit = true
		return transform.Distort(p.Image, method, []float64{float64(r.Width), float64(r.Height)}, o)
	}
	args, valid := numbers(c.Args[1])
	if !valid {
		return nil, c.Invalid(c.Args[1])
	}
	return transform.Distort(p.Image, method, args, o)
}

// numbers reads a list of numbers with commas or spaces between them. The second result tells if the text is such a list.
func numbers(text string) ([]float64, bool) {
	var list []float64
	for text != "" {
		v, n := number.Parse(text)
		if n == 0 {
			return nil, false
		}
		list = append(list, v)
		text = strings.TrimLeft(text[n:], " \t\r\n\v\f")
		text = strings.TrimLeft(strings.TrimPrefix(text, ","), " \t\r\n\v\f")
	}
	return list, true
}

// rotate turns an image by any angle. With the character > or <, it turns only images that are wider or only images that are
// taller.
func rotate(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	switch {
	case !flags.Has(geometry.HasWidth):
		return nil, c.Invalid(c.Arg())
	case flags.Has(geometry.OnlyLarger) && p.Width() <= p.Height(), flags.Has(geometry.OnlySmaller) && p.Width() >= p.Height():
		return p.Image, nil
	}
	o, err := distortion(c, p)
	if err != nil {
		return nil, err
	}
	return transform.Rotate(p.Image, v.Rho, o)
}

// shear moves the rows and the columns of an image. One angle is for the two directions.
func shear(c *command.Call, p *command.Picture) (*raster.Image, error) {
	v, flags := geometry.Parse(c.Arg())
	if !flags.Has(geometry.HasWidth) {
		return nil, c.Invalid(c.Arg())
	}
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	return transform.Shear(p.Image, v.Rho, v.Sigma)
}
