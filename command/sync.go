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

// Changed: ported to Go from SyncImageSettings in MagickCore/image.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// attributes has the settings that belong to an image, but that are not in [raster.Image].
var attributes = []string{"black-point-compensation", "bordercolor", "compose", "filter", "fuzz", "gravity",
	"interpolate", "mattecolor", "tile-offset", "virtual-pixel"}

// sync copies the settings to the images. It occurs before each option, because an option uses the values in the images.
func (s *Session) sync() {
	if len(s.Images) == 0 {
		return
	}
	for _, p := range s.Images {
		s.apply(p)
	}
	s.Settings.Delete("page")
}

// apply copies the settings to one image.
func (s *Session) apply(p *Picture) {
	for name, value := range s.Settings.All {
		set := setters[strings.ToLower(name)]
		if set != nil {
			set(p, value)
		}
	}
	for _, name := range attributes {
		if v, found := s.Settings.Get(name); found {
			p.Attributes.Set(name, v)
		}
	}
	// The resolution is for the new unit, and thus it must not change with the unit.
	if v, found := s.Settings.Get("density"); found {
		setDensity(p, v)
	}
}

// setters has the functions that change a value in an image. The option -set also uses them.
var setters = map[string]func(p *Picture, value string){
	"background": func(p *Picture, value string) { setColor(&p.Background, value) },
	"transparent-color": func(p *Picture, value string) {
		c := raster.Color{}
		if setColor(&c, value) {
			p.Transparent = &c
		}
	},
	"blue-primary": func(p *Picture, value string) {
		setPoint(p, value, func(c *raster.Primaries) *raster.Point { return &c.Blue })
	},
	"green-primary": func(p *Picture, value string) {
		setPoint(p, value, func(c *raster.Primaries) *raster.Point { return &c.Green })
	},
	"red-primary": func(p *Picture, value string) {
		setPoint(p, value, func(c *raster.Primaries) *raster.Point { return &c.Red })
	},
	"white-point": func(p *Picture, value string) {
		setPoint(p, value, func(c *raster.Primaries) *raster.Point { return &c.White })
	},
	"compress": func(p *Picture, value string) { setName(&p.Compression, "compress", value) },
	"density":  setDensity,
	"endian": func(p *Picture, value string) {
		if name, known := MatchName("endian", value); known {
			p.LittleEndian = name == "LSB"
		}
	},
	"intensity": func(p *Picture, value string) {
		name, _ := MatchName("pixelintensity", value)
		if method, known := raster.ParseIntensity(name); known {
			p.Intensity = method
		}
	},
	"intent":    func(p *Picture, value string) { setName(&p.Intent, "intent", value) },
	"interlace": func(p *Picture, value string) { setName(&p.Interlace, "interlace", value) },
	"loop":      func(p *Picture, value string) { p.Animation.Iterations = max(ParseInteger(value), 0) },
	"orient":    func(p *Picture, value string) { setName(&p.Orientation, "orientation", value) },
	"page":      setPage,
	"quality":   func(p *Picture, value string) { p.Quality = max(ParseInteger(value), 0) },
	"scene":     func(p *Picture, value string) { p.Scene = max(ParseInteger(value), 0) },
	"units":     changeUnits,
	"type": func(p *Picture, value string) {
		if t, known := raster.ParseType(value); known {
			p.Type = t
		}
	},
}

// setColor reads a color for an image.
//
// Parameters:
//   - c: the color to change. It does not change if the text is not a color.
//   - value: the text.
func setColor(c *raster.Color, value string) bool {
	spec, err := colors.Parse(value)
	if err == nil {
		*c = colors.ConvertColor(spec.Color, spec.Space, raster.SRGB, colors.Options{})
	}
	return err == nil
}

// setName sets a constant from its name. The constant does not change if the name is not known.
//
// Parameters:
//   - v: the constant to change.
//   - list: the name of the list for [MatchName].
//   - value: the text of the user.
func setName[T interface {
	~uint8
	String() string
}](v *T, list, value string) {
	name, known := MatchName(list, value)
	if !known {
		return
	}
	name = strings.ReplaceAll(name, "-", "")
	for i := T(0); i < math.MaxUint8; i++ {
		if strings.EqualFold(i.String(), name) {
			*v = i
			return
		}
	}
}

// setPoint sets one position of the primary colors.
//
// Parameters:
//   - value: the position, such as "0.64,0.33". If there is only one number, the two coordinates are equal.
//   - part: the function that selects the position.
func setPoint(p *Picture, value string, part func(*raster.Primaries) *raster.Point) {
	primaries := raster.SRGBPrimaries
	if p.Chromaticities != nil {
		primaries = *p.Chromaticities
	}
	point := part(&primaries)
	point.X, point.Y = pair(value, point.X)
	p.Chromaticities = &primaries
}

// pair reads one or two numbers. If there is only one number, the results are equal.
//
// Parameters:
//   - value: the text, such as "72x96".
//   - usual: the result if there is no number.
func pair(value string, usual float64) (x, y float64) {
	v, flags := geometry.Parse(value)
	if flags.Has(geometry.HasWidth) {
		usual = v.Rho
	}
	if flags.Has(geometry.HasHeight) {
		return usual, v.Sigma
	}
	return usual, usual
}

// setDensity sets the resolution of an image.
func setDensity(p *Picture, value string) {
	p.Resolution.X, p.Resolution.Y = pair(value, p.Resolution.X)
}

// setPage sets the size of the page and the position of the image on it. The parts that are not in the text do not change.
func setPage(p *Picture, value string) {
	r := geometry.Rect(p.Page)
	geometry.Absolute(geometry.Paper(value), &r)
	p.Page = raster.Page(r)
}

// pageText returns the size and the position of an image on its page.
func pageText(p *Picture) string {
	return fmt.Sprintf("%dx%d%+d%+d", p.Page.Width, p.Page.Height, p.Page.X, p.Page.Y)
}

// changeUnits sets the unit of the resolution, and changes the resolution to the new unit.
func changeUnits(p *Picture, value string) {
	r := &p.Resolution
	old := r.Unit
	setName(&r.Unit, "units", value)
	switch {
	case r.Unit == raster.UnitUnknown:
		r.Unit = old
	case old == raster.PixelsPerInch && r.Unit == raster.PixelsPerCentimeter:
		r.X, r.Y = r.X/2.54, r.Y/2.54
	case old == raster.PixelsPerCentimeter && r.Unit == raster.PixelsPerInch:
		round := func(v float64) float64 { return math.Floor(float64(100.0*2.54*v)+0.5) / 100 }
		r.X, r.Y = round(r.X), round(r.Y)
	}
}

// setDelay sets the time before the next image. The characters < and > permit only an increase or a decrease.
func setDelay(p *Picture, value string) {
	v, flags := geometry.Parse(value)
	delay, a := max(int(math.Floor(v.Rho+0.5)), 0), &p.Animation
	switch {
	case flags.Has(geometry.OnlyLarger):
		a.Delay = min(a.Delay, delay)
	case flags.Has(geometry.OnlySmaller):
		a.Delay = max(a.Delay, delay)
	default:
		a.Delay = delay
	}
	if flags.Has(geometry.HasHeight) {
		if ticks := int(math.Floor(v.Sigma + 0.5)); ticks > 0 {
			a.Ticks = ticks
		}
	}
}
