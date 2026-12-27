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

// Changed: ported to Go from MSLStartElement in coders/msl.c in ImageMagick 7.1.2-39.

package msl

import (
	"fmt"
	"io"
	"maps"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/effects"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// element is the operation of one element.
type element struct {
	attributes map[string]setter // The attributes. The value nil tells that the function run reads all attributes.
	begin      func(c *call)     // Sets the usual values. It can be nil.
	run        func(c *call) error
	free       bool // The element does not need an image.
	raw        bool // The percent escapes have no effect.
}

// table is a list of attributes.
type table map[string]setter

// with returns the table with more attributes.
func (t table) with(more table) table {
	t = maps.Clone(t)
	maps.Copy(t, more)
	return t
}

// These tables are for more than one element.
var (
	none    = table{}
	numbers = table{"geometry": setNumbers}
	radius  = numbers.with(table{"radius": real(rho)})
	blurred = radius.with(table{"sigma": whole(sigma)})
	channel = table{"channel": setChannels}
	sizes   = table{"height": integer(height), "width": integer(width)}
	pages   = sizes.with(table{"geometry": setPage})
	offsets = table{"x": integer(left), "y": integer(top)}
	resized = sizes.with(table{"geometry": setSize})
)

// elements has the operations by the names of their elements. The function init fills it, because an operation can use the table.
var elements map[string]*element

// init fills the table of the elements.
func init() {
	elements = map[string]*element{
		// The structure of a script.
		"comment": {attributes: none},
		"get":     {run: get, raw: true},
		"group": {attributes: none, free: true, run: func(c *call) error {
			c.groups = append(c.groups, len(c.levels))
			return nil
		}},
		"image": {free: true, run: image},
		"label": {attributes: none},
		"msl":   {free: true},
		"print": {attributes: table{"output": setText}, free: true, run: func(c *call) error {
			_, err := io.WriteString(c.Stdout, c.text)
			return err
		}},
		"read":  {free: true, run: read},
		"set":   {run: set},
		"sync":  {attributes: none},
		"write": {run: write},

		// Operations that use the full list of images.
		"append":  {attributes: table{"stack": setFlag}, run: func(c *call) error { return c.all(sign(c.on) + "append") }},
		"flatten": {attributes: none, run: func(c *call) error { return c.all("-flatten") }},
		"map":     {attributes: table{"dither": setFlag, "image": setImage}, run: remap},
		"swap": {
			attributes: table{"indexes": setText},
			begin:      func(c *call) { c.text = "-1,-2" },
			run:        func(c *call) error { return c.all("-swap", c.text) },
		},

		// Operations that change the first image and keep the other images.
		"contrast": {attributes: table{"sharpen": setFlag}, run: func(c *call) error { return c.first(sign(c.on) + "contrast") }},
		"cycle-colormap": {attributes: table{"display": whole(rho)}, run: func(c *call) error {
			return c.first("-cycle", fmt.Sprintf("%.0f", c.numbers.Rho))
		}},
		"equalize": {attributes: none, run: func(c *call) error { return c.first("-equalize") }},
		"gamma": {
			// As in ImageMagick, only the first number has an effect, and it is for all channels.
			attributes: channel.with(table{"blue": real(xi), "gamma": real(rho), "green": real(sigma), "red": real(rho)}),
			run: func(c *call) error {
				c.channels = 0
				return c.first("-gamma", fmt.Sprintf("%g", c.numbers.Rho))
			},
		},
		"level": {
			attributes: table{"black": real(rho), "gamma": real(xi), "white": real(sigma)},
			begin:      func(c *call) { c.numbers = geometry.Values{Sigma: raster.Max, Xi: 1} },
			run: func(c *call) error {
				return c.first("-level", fmt.Sprintf("%.17g,%.17g,%.17g", c.numbers.Rho, c.numbers.Sigma, c.numbers.Xi))
			},
		},
		"modulate": {
			attributes: table{"blackness": real(rho), "brightness": real(rho), "factor": setFactors, "hue": real(xi), "lightness": real(rho),
				"saturation": real(sigma), "whiteness": real(sigma)},
			begin: func(c *call) { c.numbers = geometry.Values{Rho: 100, Sigma: 100, Xi: 100} },
			run: func(c *call) error {
				return c.first("-modulate", fmt.Sprintf("%g,%g,%g", c.numbers.Rho, c.numbers.Sigma, c.numbers.Xi))
			},
		},
		"negate": {attributes: channel.with(table{"gray": setFlag}), run: func(c *call) error { return c.first(sign(!c.on) + "negate") }},
		"normalize": {attributes: channel, run: func(c *call) error {
			c.channels = 0 // As in ImageMagick, the attribute has no effect.
			return c.first("-normalize")
		}},
		"opaque": {
			attributes: channel.with(table{"fill": color("fill"), "fuzz": setFuzz}),
			begin:      func(c *call) { c.settings["fill"] = "none" },
			run:        func(c *call) error { return c.first("-opaque", "none") },
		},
		"profile": {run: profile},
		"quantize": {
			attributes: table{"colors": whole(rho), "colorspace": choice("quantize", "colorspace"), "dither": choice("dither", "dither"),
				"measure": setFlag, "treedepth": setDepth},
			begin: func(c *call) { c.numbers.Rho, c.settings["dither"] = 256, "Riemersma" },
			run:   func(c *call) error { return c.first("-colors", fmt.Sprintf("%.0f", c.numbers.Rho)) },
		},
		"raise": {attributes: pages.with(table{"raise": setFlag}), begin: fullImage, run: func(c *call) error {
			return c.first(sign(c.on)+"raise", fmt.Sprintf("%dx%d", c.area.Width, c.area.Height))
		}},
		"repage": {
			attributes: sizes.with(offsets).with(table{"geometry": func(c *call, text string) error {
				p := c.images[0].Clone()
				p.Page = raster.Page(c.area)
				images, err := c.option([]*command.Picture{p}, "-repage", text)
				if err == nil {
					c.area = geometry.Rect(images[0].Page)
				}
				return err
			}}),
			begin: func(c *call) { c.area = geometry.Rect(c.images[0].Page) },
			run: func(c *call) error {
				p := c.images[0].Clone()
				p.Page = raster.Page(c.area)
				return c.replace(p, false, nil)
			},
		},
		"segment": {
			// The operation always uses the color space sRGB.
			attributes: table{"cluster-threshold": real(rho), "colorspace": choice("segment", "colorspace"), "geometry": setSegment,
				"smoothing-threshold": real(sigma)},
			begin: func(c *call) { c.numbers = geometry.Values{Rho: 1, Sigma: 1.5} },
			run:   func(c *call) error { return c.first("-segment", c.pair()) },
		},
		"signature": {attributes: none, run: func(c *call) error {
			text, err := c.Expand(c.images[0], "%#")
			p := c.images[0].Clone()
			p.Properties.Set("signature", text)
			return c.replace(p, false, err)
		}},
		"solarize": {
			attributes: table{"geometry": setNumbers, "threshold": real(rho)},
			begin:      func(c *call) { c.numbers.Rho = raster.Max / 2.0 },
			run:        func(c *call) error { return c.first("-solarize", fmt.Sprintf("%.17g", c.numbers.Rho)) },
		},
		"strip": {attributes: none, run: func(c *call) error { return c.first("-strip") }},
		"threshold": {attributes: table{"threshold": real(rho)}, run: func(c *call) error {
			if len(c.attributes) == 0 {
				return nil
			}
			return c.first("-threshold", fmt.Sprintf("%.17g", c.numbers.Rho))
		}},
		"transparent": {attributes: table{"color": color("color")}, run: func(c *call) error {
			if c.settings["color"] == "" {
				return nil
			}
			return c.first("-transparent", c.settings["color"])
		}},

		// Operations whose result replaces all images.
		"add-noise": {
			attributes: channel.with(table{"noise": choice("noise", "noise")}),
			begin:      func(c *call) { c.settings["noise"], c.settings["attenuate"] = "Uniform", "1" },
			run:        func(c *call) error { return c.single("+noise", c.settings["noise"]) },
		},
		"autoorient": plain("-auto-orient"),
		"blur":       pair("-blur", blurred.with(channel)),
		"border": {
			attributes: pages.with(table{"compose": choice("compose", "compose"), "fill": color("bordercolor")}),
			begin:      fullImage,
			run:        func(c *call) error { return c.single("-border", fmt.Sprintf("%dx%d", c.area.Width, c.area.Height)) },
		},
		"charcoal": {
			attributes: table{"radius": real(rho), "sigma": whole(sigma)},
			begin:      func(c *call) { c.numbers.Sigma = 1 },
			run:        func(c *call) error { return c.single("-charcoal", c.pair()) },
		},
		"chop": {attributes: pages.with(offsets), begin: fullImage, run: func(c *call) error { return c.cut(transform.Chop) }},
		"colorize": {
			attributes: table{"blend": setText, "fill": color("fill")},
			begin:      func(c *call) { c.text, c.settings["fill"] = "100", "black" },
			run:        func(c *call) error { return c.single("-colorize", c.text) },
		},
		"composite": {run: overlay},
		"crop": {
			attributes: sizes.with(offsets).with(table{"geometry": setAligned}),
			begin:      fullImage,
			run:        func(c *call) error { return c.cut(transform.Crop) },
		},
		"despeckle": plain("-despeckle"),
		"edge":      scalar("-edge", radius),
		"emboss":    pair("-emboss", blurred),
		"enhance":   plain("-enhance"),
		"flip":      plain("-flip"),
		"flop":      plain("-flop"),
		"frame": {
			attributes: table{"compose": choice("compose", "compose"), "fill": color("mattecolor"), "geometry": setPage,
				"height": integer(height), "inner": integer(top), "outer": integer(left), "width": integer(width)},
			run: func(c *call) error {
				return c.single("-frame", fmt.Sprintf("%dx%d%+d%+d", c.area.Width, c.area.Height, c.area.X, c.area.Y))
			},
		},
		"implode":       scalar("-implode", numbers.with(table{"amount": real(rho)})),
		"magnify":       plain("-magnify"),
		"median-filter": statistic("Median"),
		"minify": {attributes: none, run: func(c *call) error {
			m := c.images[0]
			c.area.Width, c.area.Height, c.settings["filter"] = max(m.Width()/2, 1), max(m.Height()/2, 1), "Spline"
			return c.resize("-resize")
		}},
		"oil-paint":    pair("-paint", radius),
		"reduce-noise": statistic("Nonpeak"),
		"resample": {
			attributes: table{"geometry": setResolution, "x-resolution": real(rho), "y-resolution": real(sigma)},
			begin:      func(c *call) { c.numbers = geometry.Values{Rho: usualResolution, Sigma: usualResolution} },
			run:        resample,
		},
		"resize": {
			attributes: resized.with(table{"filter": choice("filter", "filter")}),
			begin:      func(c *call) { c.settings["filter"] = "Undefined" },
			run:        func(c *call) error { return c.resize("-resize") },
		},
		"roll": {attributes: offsets.with(table{"geometry": setPage}), run: func(c *call) error {
			return c.single("-roll", fmt.Sprintf("%+d%+d", c.area.X, c.area.Y))
		}},
		"rotate": scalar("-rotate", numbers.with(table{"degrees": real(rho)})),
		"sample": {attributes: resized, run: func(c *call) error { return c.resize("-sample") }},
		"scale":  {attributes: resized, run: func(c *call) error { return c.resize("-scale") }},
		"shade": {
			attributes: numbers.with(table{"azimuth": real(rho), "elevation": real(sigma), "gray": setFlag}),
			run: func(c *call) error { // The command line does not have an option that keeps the colors.
				m, err := effects.Shade(c.images[0].Image, c.on, effects.Light{Azimuth: c.numbers.Rho, Elevation: c.numbers.Sigma}, effects.Options{})
				if err != nil {
					return err
				}
				return c.replace(c.images[0].With(m), true, nil)
			},
		},
		"shadow": {
			attributes: numbers.with(table{"opacity": whole(rho), "sigma": whole(sigma), "x": real(xi), "y": whole(psi)}),
			run: func(c *call) error {
				return c.single("-shadow", c.pair()+fmt.Sprintf("%+.17g%+.17g", c.numbers.Xi, c.numbers.Psi))
			},
		},
		"sharpen": {
			attributes: table{"radius": real(rho), "sigma": whole(sigma)},
			begin:      func(c *call) { c.numbers.Sigma = 1 },
			run:        func(c *call) error { return c.single("-sharpen", c.pair()) },
		},
		"shave": {attributes: pages, run: func(c *call) error {
			return c.single("-shave", fmt.Sprintf("%dx%d", c.area.Width, c.area.Height))
		}},
		"shear":  pair("-shear", numbers.with(table{"fill": color("background"), "x": real(rho), "y": whole(sigma)})),
		"spread": scalar("-spread", radius),
		"stegano": {attributes: table{"image": setImage}, run: func(c *call) error {
			return c.join(func(m, other *raster.Image) (*raster.Image, error) { return composite.Hide(m, other, 0) })
		}},
		"stereo": {attributes: table{"image": setImage}, run: func(c *call) error {
			return c.join(func(m, other *raster.Image) (*raster.Image, error) { return composite.Anaglyph(m, other, 0, 0, 0) })
		}},
		"swirl": scalar("-swirl", numbers.with(table{"degrees": real(rho)})),
		"trim":  plain("-trim"),
	}
	for _, name := range []string{"annotate", "color-floodfill", "display", "draw", "matte-floodfill", "query-font-metrics"} {
		elements[name] = &element{run: func(*call) error { return fmt.Errorf("the element '%s': %w", name, format.ErrUnsupported) }}
	}
}

// sign returns the first character of an option.
func sign(minus bool) string {
	if minus {
		return "-"
	}
	return "+"
}

// plain returns an element for an option without arguments.
func plain(option string) *element {
	return &element{attributes: none, run: func(c *call) error { return c.single(option) }}
}

// scalar returns an element for an option with one number.
//
// Parameters:
//   - option: the option.
//   - attributes: the attributes. They must set the number Rho.
func scalar(option string, attributes table) *element {
	return &element{attributes: attributes, run: func(c *call) error { return c.single(option, fmt.Sprintf("%.17g", c.numbers.Rho)) }}
}

// pair returns an element for an option with two numbers.
//
// Parameters:
//   - option: the option.
//   - attributes: the attributes. They must set the numbers Rho and Sigma.
func pair(option string, attributes table) *element {
	return &element{attributes: attributes, run: func(c *call) error { return c.single(option, c.pair()) }}
}

// statistic returns an element that replaces each pixel with a statistic of the pixels around it.
//
// Parameters:
//   - name: the name of the statistic.
func statistic(name string) *element {
	return &element{attributes: radius, run: func(c *call) error { return c.single("-statistic", name, c.pair()) }}
}
