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

// Changed: ported to Go from CLISettingOptionInfo in MagickWand/operation.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
)

// These are the special values of [setting.check]. Other values are the names of lists for [MatchName].
const (
	anyText = ""
	numbers = "geometry" // The argument is a geometry or a number.
	color   = "color"
	toggle  = "toggle" // The option has no argument. The value is "true" for the sign "-" and "false" for "+".
)

// setting tells how an option changes a setting.
type setting struct {
	check string // The rule for the argument.
	plus  string // The value for the sign "+". An empty text removes the setting.
	store string // The name of the setting, if it is not the name of the option.
}

// pure has the options that only change a setting. The operations read these settings.
var pure = map[string]setting{
	"adjoin": {check: toggle}, "affine": {}, "antialias": {check: toggle}, "attenuate": {check: numbers, plus: "1.0"}, "authenticate": {},
	"background": {check: color}, "bias": {check: numbers, store: "convolve:bias"},
	"black-point-compensation": {check: toggle}, "blue-primary": {check: numbers, plus: "0.0"}, "bordercolor": {check: color},
	"box": {check: color, store: "undercolor"}, "caption": {}, "colorspace": {check: "colorspace"}, "comment": {},
	"compose": {check: "compose"}, "compress": {check: "compress"},
	"debug": {}, "delay": {check: numbers, plus: "0"}, "density": {check: numbers}, "depth": {check: numbers},
	"direction": {check: "direction", plus: "undefined"}, "display": {}, "dispose": {check: "dispose", plus: "undefined"},
	"dissimilarity-threshold": {check: numbers, plus: "0.31830988618379067154"}, "dither": {check: "dither", plus: "none"},
	"encoding": {plus: "undefined"}, "endian": {check: "endian", plus: "undefined"}, "extract": {}, "family": {},
	"features": {check: toggle, store: "identify:features"}, "fill": {}, "filter": {check: "filter", plus: "undefined"},
	"font": {}, "format": {}, "fuzz": {check: numbers, plus: "0"}, "gravity": {check: "gravity", plus: "none"},
	"green-primary": {check: numbers, plus: "0.0"}, "highlight-color": {store: "compare:highlight-color"},
	"illuminant": {store: "color:illuminant"}, "intensity": {check: "pixelintensity", plus: "undefined"},
	"intent": {check: "intent", plus: "undefined"}, "interlace": {check: "interlace", plus: "undefined"},
	"interline-spacing": {check: numbers}, "interpolate": {check: "interpolate", plus: "undefined"},
	"interword-spacing": {check: numbers}, "kerning": {check: numbers}, "label": {}, "log": {},
	"loop": {check: numbers, plus: "0"}, "lowlight-color": {store: "compare:lowlight-color"}, "mattecolor": {check: color},
	"metric": {check: "metric"}, "moments": {check: toggle, store: "identify:moments"}, "monitor": {check: toggle},
	"monochrome": {check: toggle}, "orient": {check: "orientation"}, "pointsize": {check: numbers},
	"precision": {check: numbers}, "quality": {check: numbers}, "quantize": {check: "colorspace"},
	"red-primary": {check: numbers, plus: "0.0"}, "regard-warnings": {check: toggle}, "render": {check: toggle},
	"respect-parentheses": {check: toggle}, "respect-parenthesis": {check: toggle, store: "respect-parentheses"},
	"sampling-factor": {check: numbers}, "scene": {check: numbers}, "seed": {check: numbers}, "size": {},
	"stretch": {check: "stretch", plus: "undefined"}, "stroke": {}, "strokewidth": {check: numbers},
	"style": {check: "style", plus: "undefined"}, "synchronize": {check: toggle}, "taint": {check: toggle}, "texture": {},
	"tile": {}, "tile-offset": {check: numbers, plus: "0"}, "transparent-color": {check: color}, "treedepth": {check: numbers},
	"type": {check: "type"}, "undercolor": {check: color}, "units": {check: "units"}, "verbose": {check: toggle},
	"virtual-pixel": {check: "virtualpixel"}, "view": {}, "weight": {}, "white-point": {check: numbers, plus: "0.0"},
	"word-break": {check: "wordbreak"},
}

// kinds has the words for the messages about names that are not in a list.
var kinds = map[string]string{"compose": "compose operator", "compress": "compression", "direction": "direction type",
	"dispose": "dispose method", "dither": "dither method", "endian": "endian type", "filter": "image filter",
	"gravity": "gravity type", "pixelintensity": "intensity type", "intent": "intent type", "interlace": "interlace type",
	"interpolate": "interpolate method", "metric": "metric type", "orientation": "image orientation", "stretch": "stretch type",
	"style": "style type", "type": "image type", "units": "units type", "virtualpixel": "virtual pixel method"}

// init registers the settings.
func init() {
	for name, s := range pure {
		if s.store == "" {
			s.store = name
		}
		Register(name, Handler{Set: s.set})
	}
	Register("define", Handler{Set: define})
	Register("page", Handler{Set: page})
	Register("ping", Handler{Set: func(c *Call) error { c.ping = !c.Plus(); return nil }})
	Register("quiet", Handler{Set: func(c *Call) error { c.quiet = !c.Plus(); return nil }})
}

// set changes the setting for an option.
func (s setting) set(c *Call) error {
	switch {
	case s.check == toggle:
		c.Settings.Set(s.store, map[bool]string{true: "false", false: "true"}[c.Plus()])
		return nil
	case c.Plus() && s.plus == "":
		c.Settings.Delete(s.store)
		return nil
	case c.Plus():
		c.Settings.Set(s.store, s.plus)
		return nil
	}
	text := c.Arg()
	switch s.check {
	case anyText:
	case numbers:
		if !geometry.IsValid(text) {
			return c.Invalid(text)
		}
	case color:
		if _, err := colors.Parse(text); err != nil {
			c.Warn(fmt.Errorf("unrecognized color '%s'", text))
		}
	default:
		if _, known := MatchName(s.check, text); !known {
			kind := kinds[s.check]
			if kind == "" {
				kind = s.check
			}
			return fmt.Errorf("unrecognized %s '%s' '%s'", kind, c.Option.Name, text)
		}
	}
	c.Settings.Set(s.store, text)
	return nil
}

// Invalid returns the error for an argument that is not correct.
//
// Parameters:
//   - text: the argument.
func (c *Call) Invalid(text string) error {
	return fmt.Errorf("invalid argument for option '%s' '%s'", c.Option.Name, text)
}

// define adds or removes a setting with a free name, such as "png:compression-level=9".
func define(c *Call) error {
	name, value, _ := strings.Cut(c.Arg(), "=")
	table := &c.Settings.Properties
	if key, found := cutPrefix(name, "registry:"); found {
		name, table = key, &c.registry
	}
	if !c.Plus() {
		table.Set(name, value)
		return nil
	}
	if _, found := table.Get(name); !found && table != &c.registry {
		return fmt.Errorf("no such option '%s' '%s'", c.Option.Name, name)
	}
	table.Delete(name)
	return nil
}

// page sets the size and the position of new images on their page. The parts that are not in the argument keep their values.
func page(c *Call) error {
	if c.Plus() {
		c.Settings.Delete("page")
		c.Settings.newPage = ""
		return nil
	}
	var r geometry.Rect
	geometry.Absolute(c.Settings.Text("page"), &r)
	flags := geometry.Absolute(geometry.Paper(c.Arg()), &r)
	text := fmt.Sprintf("%dx%d", r.Width, r.Height)
	if flags.Has(geometry.HasX | geometry.HasY) {
		text += fmt.Sprintf("%+d%+d", r.X, r.Y)
	}
	c.Settings.Set("page", text)
	c.Settings.newPage = text
	return nil
}
