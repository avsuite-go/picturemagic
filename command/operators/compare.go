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

// Changed: ported to Go from CLIListOperatorImages in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/compare"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// maxSpaces is the largest number of color spaces for the metric PHASH.
const maxSpaces = 6

// init registers the options that compare images.
func init() {
	command.Register("metric", command.Handler{List: func(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
		if _, known := command.MatchName("metric", c.Arg()); !known {
			return nil, fmt.Errorf("unrecognized metric type '%s' '%s'", c.Option.Name, c.Arg())
		}
		c.Settings.Set("metric", c.Arg())
		return images, nil
	}})
	command.Register("compare", command.Handler{List: compareImages})
	command.Register("subimage", command.Handler{List: subimage})
}

// compareImages shows the differences between the first two images. The result is one image with the property "distortion".
func compareImages(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	if len(images) < 2 {
		return nil, fmt.Errorf("image sequence is required '%s'", c.Option.Name)
	}
	p := images[0]
	first, second := side(c, p), side(c, images[1])
	o := comparison(c, p)
	r, err := compare.Measure(first, second, named(c, nil, "metric", "metric", compare.ParseMetric), o)
	if err != nil {
		return nil, err
	}
	m, err := highlight(c, p, first, second, r, o)
	if err != nil {
		return nil, err
	}
	return []*command.Picture{m}, nil
}

// subimage finds the second image in the first image. The result is an image with the value of each position. Its properties tell the best
// position.
func subimage(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	if len(images) < 2 {
		return nil, fmt.Errorf("no such image '%s'", c.Option.Name)
	}
	p, small := images[0], images[1]
	metric := named(c, nil, "metric", "metric", compare.ParseMetric)
	options := searchOptions(c.Session, p, comparison(c, p))
	// As in ImageMagick, a metric whose high values are good stops after the first row with a value that is not negative.
	options.Threshold = new(float64)
	r, err := compare.Search(side(c, p), side(c, small), metric, options)
	if errors.Is(err, compare.ErrSmall) {
		c.Warn(fmt.Errorf("%w '%s'", err, p.File))
		return images, nil
	} else if err != nil {
		return nil, err
	}
	result := p.With(r.Map)
	result.Properties.Set("subimage:similarity", number.Format(r.Value, c.Precision()))
	result.Properties.Set("subimage:x", fmt.Sprintf("%+d", r.X))
	result.Properties.Set("subimage:y", fmt.Sprintf("%+d", r.Y))
	result.Properties.Set("subimage:offset", fmt.Sprintf("%dx%d%+d%+d", small.Width(), small.Height(), r.X, r.Y))
	return []*command.Picture{result}, nil
}

// searchOptions returns the settings for the search for a small image.
//
// Parameters:
//   - p: the large image. It can have its own settings.
//   - o: the settings of the comparison.
func searchOptions(s *command.Session, p *command.Picture, o compare.Options) compare.SearchOptions {
	settings := compare.SearchOptions{Options: o, Overlap: compare.UsualOverlap}
	if text, found := s.Setting(p, "compare:virtual-pixels"); found {
		settings.InsideOnly = !isTrue(text)
	}
	if text, found := s.Setting(p, "compare:subimage-overlap"); found {
		settings.Overlap, _ = number.Parse(text)
		if strings.Contains(text, "%") {
			settings.Overlap /= 100
		}
		settings.Overlap = min(max(settings.Overlap, 0), 1)
	}
	return settings
}

// highlight returns the image with the differences. Its property "distortion" is the distance.
//
// Parameters:
//   - p: the first image. It can have its own settings.
//   - first, second: the images for the comparison.
//   - r: the distance.
//   - o: the settings.
func highlight(c *command.Call, p *command.Picture, first, second compare.Side, r compare.Result, o compare.Options) (*command.Picture, error) {
	style := compare.Style{
		Different: colorSetting(c, p, "compare:highlight-color", compare.Red),
		Equal:     colorSetting(c, p, "compare:lowlight-color", compare.White),
		Hidden:    colorSetting(c, p, "compare:masklight-color", compare.Gray),
	}
	style.Method, style.Compose = composeMethod(c.Setting(p, "compose")), composition(c, p)
	if _, found := c.Setting(p, "compose:clamp"); !found {
		style.Compose.NoClamp = true
	}
	m, err := compare.Highlight(first, second, style, o)
	if err != nil {
		return nil, err
	}
	m.Properties.Set("distortion", number.Format(r.Overall, c.Precision()))
	return p.With(m), nil
}

// comparison returns the settings for the metrics.
func comparison(c *command.Call, p *command.Picture) compare.Options {
	extend, _ := c.Setting(p, "compare:virtual-pixels")
	normalize, _ := c.Setting(p, "phash:normalize")
	window := compare.UsualWindow
	for name, target := range map[string]*float64{"radius": &window.Radius, "sigma": &window.Sigma, "k1": &window.K1, "k2": &window.K2} {
		if v := numeric(c, p, "compare:ssim-"+name); v != nil {
			*target = *v
		}
	}
	o := compare.Options{Extend: isTrue(extend), Window: &window, Normalize: isTrue(normalize)}
	if text, found := c.Setting(p, "phash:colorspaces"); found {
		o.Spaces = []raster.Colorspace{}
		for name := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
			name, _ = command.MatchName("colorspace", name)
			space, known := raster.ParseColorspace(name)
			if !known || len(o.Spaces) == maxSpaces {
				break
			}
			o.Spaces = append(o.Spaces, space)
		}
	}
	return o
}

// side returns an image with its settings for the package compare.
func side(c *command.Call, p *command.Picture) compare.Side {
	text, _ := c.Setting(p, "fuzz")
	return compare.Side{Image: p.Image, Channels: p.Selection, Fuzz: command.ParseFuzz(text),
		Virtual: named(c, p, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel)}
}

// colorSetting returns the color of a setting.
//
// Parameters:
//   - p: the image that can have its own setting.
//   - name: the name of the setting.
//   - usual: the color if the setting is not there. A color that is not correct gives black.
func colorSetting(c *command.Call, p *command.Picture, name string, usual raster.Color) raster.Color {
	if text, found := c.Setting(p, name); found {
		if spec, err := colors.Parse(text); err == nil {
			return spec.Color
		}
		c.Warn(fmt.Errorf("unrecognized color '%s'", text))
		return raster.Color{Alpha: raster.Max}
	}
	return usual
}
