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

// Changed: ported to Go from MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"slices"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// errSequence is the error for an option that needs more images.
var errSequence = errors.New("image sequence is required")

// init registers the options that put images on other images.
func init() {
	command.Register("composite", command.Handler{List: compositeImages})
	command.Register("geometry", command.Handler{Image: place})
	command.Register("flatten", command.Handler{List: merge(layers.FirstPage)})
	command.Register("mosaic", command.Handler{List: merge(layers.WidePage)})
	command.Register("append", command.Handler{List: appendImages})
	command.Register("smush", command.Handler{List: smush})
	register("border", border)
	register("frame", frame)
}

// composeMethod returns the method for the name of a setting. The usual method is [composite.Over].
//
// Parameters:
//   - text: the name.
//   - found: the setting is there.
func composeMethod(text string, found bool) composite.Method {
	if !found {
		return composite.Over
	}
	name, _ := command.MatchName("compose", text)
	method, _ := composite.ParseMethod(name)
	return method
}

// composition returns the settings for an image below other images.
//
// Parameters:
//   - p: the image that can have its own settings.
func composition(c *command.Call, p *command.Picture) composite.Options {
	o := composite.Options{
		Channels:      p.Selection,
		Virtual:       named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel),
		Interpolation: interpolation(c, p),
		Filter:        filter(c, p),
	}
	white, _ := c.Setting(p, "compose:illuminant")
	o.Illuminant = illuminant(white)
	o.Args, _ = c.Setting(p, "compose:args")
	if text, found := c.Setting(p, "compose:clamp"); found {
		o.NoClamp = !isTrue(text)
	}
	if text, found := c.Setting(p, "compose:sync"); found {
		o.Separate = !isTrue(text)
	}
	if text, found := c.Setting(p, "compose:colorspace"); found {
		o.Space, _ = raster.ParseColorspace(text)
	}
	if v := numeric(c, p, "compose:white-luminance"); v != nil {
		o.Luminance = *v
	}
	fuzz, _ := c.Setting(p, "fuzz")
	o.Fuzz = command.ParseFuzz(fuzz)
	return o
}

// Overlay puts an image on a canvas, and returns the canvas with the new image. The settings of the canvas change the method.
//
// Parameters:
//   - s: the session.
//   - canvas, source: the images. They do not change.
//   - method: the name of the method, such as "multiply".
//   - x, y: the position of the source on the canvas.
func Overlay(s *command.Session, canvas, source *command.Picture, method string, x, y int) (*command.Picture, error) {
	return draw(&command.Call{Session: s}, canvas, source.Image, composeMethod(method, true), composite.SourceArea, x, y)
}

// draw puts a source on a canvas and returns the canvas with the new image.
//
// Parameters:
//   - canvas, source: the images. They do not change.
//   - method: the method.
//   - area: the pixels of the canvas that change.
//   - x, y: the position of the source.
func draw(c *command.Call, canvas *command.Picture, source *raster.Image, method composite.Method, area composite.Area, x, y int) (*command.Picture, error) {
	o := composition(c, canvas)
	o.X, o.Y, o.Area = x, y, area
	m, err := composite.Apply(canvas.Image, source, method, o)
	if errors.Is(err, geometry.ErrInvalid) { // The settings of the user are not correct. The image does not change.
		c.Warn(err)
		return canvas, nil
	}
	if err != nil {
		return nil, err
	}
	return canvas.With(m), nil
}

// place sets the position for the next option -composite. Without a position, it changes the size of the image.
func place(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
	if c.Plus() {
		p = p.Clone()
		p.Geometry = ""
		return []*command.Picture{p}, nil
	}
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	r, flags, _ := geometry.Region(c.Arg(), p.Width(), p.Height())
	if flags.Has(geometry.HasX | geometry.HasY) {
		p = p.Clone()
		p.Geometry = c.Arg()
		return []*command.Picture{p}, nil
	}
	m, err := transform.Resize(p.Image, r.Width, r.Height, filter(c, p))
	if err != nil {
		return nil, err
	}
	return []*command.Picture{p.With(m)}, nil
}

// position returns the position of a source on a canvas, from the options -geometry and -gravity.
//
// Parameters:
//   - canvas, source: the images. The canvas gives the gravity, and the source has the geometry.
//   - width, height: the size of the canvas.
//   - r: the size of the source.
func position(c *command.Call, canvas, source *command.Picture, width, height int, r geometry.Rect) (x, y int) {
	geometry.Absolute(source.Geometry, &r)
	r = gravity(c, canvas).Place(width, height, r)
	return r.X, r.Y
}

// compositeImages puts the second image on the first image. A third image is a mask, which selects the area that changes, or which has
// more information for some methods. The result does not have the other images.
func compositeImages(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	text, found := c.Settings.Get("compose")
	method := composeMethod(text, found)
	area := areaSetting(c)
	if len(pictures) < 2 {
		return nil, fmt.Errorf("%s: %w", c.Option.Name, errSequence)
	}
	canvas, source := pictures[0], pictures[1]
	source, err := toGeometry(c, source)
	if err != nil {
		return nil, err
	}
	x, y := position(c, canvas, source, canvas.Width(), canvas.Height(), geometry.Rect{Width: source.Width(), Height: source.Height()})
	var result *command.Picture
	if len(pictures) == 2 {
		result, err = draw(c, canvas, source.Image, method, area, x, y)
	} else {
		result, err = masked(c, canvas, source, pictures[2].Image, method, area, x, y)
	}
	if err != nil {
		return nil, err
	}
	return []*command.Picture{result}, nil
}

// areaSetting returns the area that a composition changes.
func areaSetting(c *command.Call) composite.Area {
	area := composite.UsualArea
	if text, found := c.Settings.Get("compose:clip-to-self"); found {
		area = choose(isTrue(text))
	}
	if text, found := c.Settings.Get("compose:outside-overlay"); found {
		area = choose(isFalse(text))
	}
	return area
}

// toGeometry gives an image the size from its option -geometry.
func toGeometry(c *command.Call, p *command.Picture) (*command.Picture, error) {
	if p.Geometry == "" {
		return p, nil
	}
	r, _, _ := geometry.Region(p.Geometry, p.Width(), p.Height())
	if r.Width == p.Width() && r.Height == p.Height() {
		return p, nil
	}
	m, err := transform.Resize(p.Image, r.Width, r.Height, filter(c, p))
	if err != nil {
		return nil, err
	}
	return p.With(m), nil
}

// choose returns the area for a setting that tells if only the pixels below the source change.
func choose(clip bool) composite.Area {
	if clip {
		return composite.SourceArea
	}
	return composite.CanvasArea
}

// masked puts a source on a canvas with a mask.
//
// Parameters:
//   - canvas, source: the images.
//   - mask: the mask. Its brightness or its alpha channel is important.
//   - method, area, x, y: refer to [draw].
func masked(c *command.Call, canvas, source *command.Picture, mask *raster.Image, method composite.Method, area composite.Area, x, y int) (*command.Picture, error) {
	// alone puts an image on a different image that has the same position.
	alone := func(canvas *command.Picture, source *raster.Image, method composite.Method) (*command.Picture, error) {
		return draw(c, canvas, source, method, composite.SourceArea, 0, 0)
	}
	var err error
	last := composite.Over
	switch method {
	case composite.Displace, composite.Distort: // The mask has the vertical positions.
		last = composite.Copy
		if source, err = alone(source, mask, composite.CopyGreen); err != nil {
			return nil, err
		}
		m, err := colored(source.Image)
		if err != nil {
			return nil, err
		}
		source = source.With(m)
	case composite.SaliencyBlend, composite.SeamlessBlend: // The mask selects the pixels of the source.
		if source, err = alone(source, mask, composite.CopyAlpha); err != nil {
			return nil, err
		}
	}
	result, err := draw(c, canvas, source.Image, method, area, x, y)
	if err != nil {
		return nil, err
	}
	switch method {
	case composite.Displace, composite.Distort, composite.SaliencyBlend, composite.SeamlessBlend:
	default: // The mask selects the pixels of the result.
		if result, err = alone(result, mask, composite.CopyAlpha); err != nil {
			return nil, err
		}
		if method == composite.Blend {
			break
		}
		if result, err = draw(c, canvas, result.Image, composite.Over, area, 0, 0); err != nil {
			return nil, err
		}
	}
	return draw(c, canvas, result.Image, last, area, 0, 0)
}

// colored gives the color space SRGB to an image. The samples do not change.
func colored(m *raster.Image) (*raster.Image, error) {
	if m.Space == raster.SRGB {
		return m, nil
	}
	if m.Has(raster.Alpha) {
		return m.Arrange(raster.SRGB, raster.Alpha)
	}
	return m.Arrange(raster.SRGB)
}

// layerList returns the images with their methods and their gravity.
func layerList(c *command.Call, pictures []*command.Picture) []layers.Layer {
	list := make([]layers.Layer, len(pictures))
	for i, p := range pictures {
		list[i] = layers.Layer{Image: p.Image, Method: composeMethod(p.Attributes.Get("compose")), Gravity: gravity(c, p)}
	}
	return list
}

// merge makes the function for an option that puts all images on one canvas.
//
// Parameters:
//   - bounds: the size of the canvas.
func merge(bounds layers.Bounds) listFunc {
	return func(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
		m, err := layers.Merge(layerList(c, pictures), bounds, composition(c, pictures[0]))
		if err != nil {
			return nil, err
		}
		return []*command.Picture{pictures[0].With(m)}, nil
	}
}

// trimBounds changes the pages of the images to the smallest page.
func trimBounds(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	results := make([]*command.Picture, len(pictures))
	for i, page := range layers.TrimBounds(layerList(c, pictures)) {
		results[i] = pictures[i].Clone()
		results[i].Page = page
	}
	return results, nil
}

// composeLayers puts the images after the image "null:" on the images before it.
func composeLayers(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	// The first image cannot be the separator.
	i := slices.IndexFunc(pictures[1:], func(p *command.Picture) bool { return p.Format == "NULL" }) + 1
	if i == 0 || i == len(pictures)-1 {
		return nil, errors.New("missing Null Image List Separator 'layers Composite'")
	}
	canvases, sources := pictures[:i], pictures[i+1:]
	method := composeMethod(c.Settings.Get("compose"))
	width, height := pageSize(canvases[0].Image)
	r := geometry.Rect{}
	geometry.Absolute(canvases[0].Geometry, &r)
	r.Width, r.Height = pageSize(sources[0].Image)
	r = gravity(c, canvases[0]).Place(width, height, r)

	results, err := layers.Compose(images(canvases), images(sources), r.X, r.Y, func(canvas, source, x, y int) (*raster.Image, error) {
		outside, _ := c.Setting(sources[source], "compose:outside-overlay")
		p, err := draw(c, canvases[canvas], sources[source].Image, method, choose(!isTrue(outside)), x, y)
		if err != nil {
			return nil, err
		}
		return p.Image, nil
	})
	if err != nil {
		return nil, err
	}
	list := make([]*command.Picture, len(results))
	for i, m := range results {
		list[i] = canvases[min(i, len(canvases)-1)].With(m)
	}
	return list, nil
}

// pageSize returns the size of the page, or the size of the image if it has no page.
func pageSize(m *raster.Image) (width, height int) {
	width, height = m.Page.Width, m.Page.Height
	if width == 0 {
		width = m.Width()
	}
	if height == 0 {
		height = m.Height()
	}
	return width, height
}

// border puts an area with one color around an image.
func border(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := onPage(c, p)
	if err != nil {
		return nil, err
	}
	return layers.AddBorder(p.Image, r.Width, r.Height, borderColor(c, p), composeMethod(c.Settings.Get("compose")), composition(c, p))
}

// frame puts a frame with two edges around an image.
func frame(c *command.Call, p *command.Picture) (*raster.Image, error) {
	r, _, err := onPage(c, p)
	if err != nil {
		return nil, err
	}
	f := layers.Frame{Width: r.Width, Height: r.Height, Outer: r.X, Inner: r.Y, Inside: borderColor(c, p), Color: frameColor(c, p)}
	return layers.AddFrame(p.Image, f, composeMethod(c.Settings.Get("compose")), composition(c, p))
}

// borderColor returns the color of a border, which is light gray if the user does not set it.
func borderColor(c *command.Call, p *command.Picture) raster.Color {
	return colorOrGray(c, p, "bordercolor", 0xdfdf)
}

// frameColor returns the color of a frame, which is gray if the user does not set it.
func frameColor(c *command.Call, p *command.Picture) raster.Color {
	return colorOrGray(c, p, "mattecolor", 0xbdbd)
}

// colorOrGray returns the color of a setting. If the setting has no color, the result is gray.
//
// Parameters:
//   - name: the name of the setting.
//   - gray: the brightness of the usual color.
func colorOrGray(c *command.Call, p *command.Picture, name string, gray float32) raster.Color {
	if color := colorOf(c, p, name); color != nil {
		return *color
	}
	return raster.Color{Red: gray, Green: gray, Blue: gray, Alpha: raster.Max}
}

// appendImages puts all images side by side. The option "+append" goes from the left to the right.
func appendImages(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	m, err := layers.Append(layerList(c, pictures), layers.Direction(c.Plus()))
	if err != nil {
		return nil, err
	}
	return []*command.Picture{pictures[0].With(m)}, nil
}

// smush is the same as [appendImages], but the images move together until they touch.
func smush(c *command.Call, pictures []*command.Picture) ([]*command.Picture, error) {
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	o := composition(c, pictures[0])
	m, err := layers.Smush(layerList(c, pictures), layers.Direction(c.Plus()), command.ParseInteger(c.Arg()), o.Virtual, o)
	if err != nil {
		return nil, err
	}
	return []*command.Picture{pictures[0].With(m)}, nil
}
