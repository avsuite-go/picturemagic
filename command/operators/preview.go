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

// Changed: ported to Go from the function PreviewImage of MagickCore/effect.c in ImageMagick 7.1.2-39.

package operators

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the option.
func init() { register("preview", preview) }

// trial is one of the pictures of a preview. The picture in the middle shows no change.
type trial struct {
	*command.Call
	*command.Picture

	tile int     // The position on the page, from 0 to 8.
	step float64 // The number of the trials before this one. It does not include the picture in the middle.
}

// previewTiles is the number of the pictures of a preview.
const previewTiles = 9

// tryOption does an option for a trial. The label is the text of the option without a minus sign.
//
// Parameters:
//   - option: the name of the option with its sign.
//   - pattern, values: its argument.
func (t trial) tryOption(option, pattern string, values ...any) (*raster.Image, string, error) {
	argument := fmt.Sprintf(pattern, values...)
	p, err := t.Operate(t.Picture, option, argument)
	if err != nil {
		return nil, "", err
	}
	return p.Image, strings.TrimPrefix(option, "-") + " " + argument, nil
}

// again does an option without arguments several times. The label has the number.
//
// Parameters:
//   - option: the name of the option with its sign.
func (t trial) again(option string) (*raster.Image, string, error) {
	p := t.Picture
	for range t.tile + 1 {
		var err error
		if p, err = t.Operate(p, option); err != nil {
			return nil, "", err
		}
	}
	return p.Image, fmt.Sprintf("%s (%d)", strings.TrimPrefix(option, "-"), t.tile+1), nil
}

// colors makes a palette whose size becomes larger from trial to trial.
//
// Parameters:
//   - space: the color space, or nil for the usual one.
func (t trial) colors(space *raster.Colorspace) (*raster.Image, string, error) {
	o := reduction(t.Call, t.Picture)
	o.Colors, o.Space = 4<<int(t.step), space
	m, err := colors.Reduce(t.Image, o)
	label := fmt.Sprintf("colors %d", o.Colors)
	if space != nil {
		label = "-colorspace gray -" + label
	}
	return m, label, err
}

// jpeg compresses the image. The label has the quality and the size of the file.
func (t trial) jpeg() (*raster.Image, string, error) {
	quality := int(t.percentage())
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{t.Image}, "JPEG", &format.EncodeOptions{Quality: quality}); err != nil {
		return nil, "", err
	}
	images, err := format.Decode(file.Bytes(), "JPEG", nil)
	if err != nil {
		return nil, "", err
	}
	size, unit := float64(file.Len()), "b"
	for _, larger := range []string{"kb", "mb"} {
		if size >= 1024 {
			size, unit = size/1024, larger
		}
	}
	return images[0], fmt.Sprintf("quality %d\n%s%s ", quality, short(size), unit), nil
}

// percentage returns a value that becomes larger from trial to trial.
func (t trial) percentage() float64 { return 12.5 * (t.step + 1) }

// blur returns the radius and the standard deviation for the operations that use the adjacent pixels.
func (t trial) blur() string { return short(t.step/2) + "x" + short(1+t.step/4) }

// short returns a number with a maximum of six digits.
func short(v float64) string { return number.Format(v, 6) }

// noises has the noise for each position on the page.
var noises = [previewTiles]string{"uniform", "gaussian", "multiplicative", "impulse", "", "laplacian", "Poisson", "random", "random"}

// previews has the operation for each name of the option. The result has the new image and its label.
var previews = map[string]func(t trial) (*raster.Image, string, error){
	"AddNoise": func(t trial) (*raster.Image, string, error) { return t.tryOption("+noise", "%s", noises[t.tile]) },
	"Blur":     func(t trial) (*raster.Image, string, error) { return t.tryOption("-blur", "%s", t.blur()) },
	"Brightness": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-modulate", "%s", short(2*t.percentage()))
	},
	"Charcoal":   func(t trial) (*raster.Image, string, error) { return t.tryOption("-charcoal", "%s", t.blur()) },
	"Despeckle":  func(t trial) (*raster.Image, string, error) { return t.again("-despeckle") },
	"Dull":       func(t trial) (*raster.Image, string, error) { return t.again("+contrast") },
	"EdgeDetect": func(t trial) (*raster.Image, string, error) { return t.tryOption("-edge", "%s", short(t.step/2)) },
	"Gamma": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-gamma", "%s", short(0.4*(t.step+1)-0.2))
	},
	"Grayscale": func(t trial) (*raster.Image, string, error) { return t.colors(new(raster.GRAY)) },
	"Hue": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-modulate", "100,100,%s", short(2*t.percentage()))
	},
	"Implode": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-implode", "%s", short(0.1*(t.step+1)))
	},
	"JPEG":     trial.jpeg,
	"OilPaint": func(t trial) (*raster.Image, string, error) { return t.tryOption("-paint", "%s", t.blur()) },
	"Quantize": func(t trial) (*raster.Image, string, error) { return t.colors(nil) },
	"Raise": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-raise", "%dx%[1]d%+d%+[2]d", 2*t.tile+2, (t.tile-1)/2)
	},
	"ReduceNoise": func(t trial) (*raster.Image, string, error) {
		p, err := t.Operate(t.Picture, "-statistic", "NonPeak", fmt.Sprintf("%dx%[1]d", int(t.step/2)))
		if err != nil {
			return nil, "", err
		}
		return p.Image, "noise " + short(t.step/2), nil
	},
	"Roll": func(t trial) (*raster.Image, string, error) {
		x, y := (t.tile+1)*t.Width()/previewTiles, (t.tile+1)*t.Height()/previewTiles
		m, _, err := t.tryOption("-roll", "%+d%+d", x, y)
		return m, fmt.Sprintf("roll %+dx%+d", x, y), err
	},
	"Rotate": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-rotate", "%s", short(45*(t.step+1)))
	},
	"Saturation": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-modulate", "100,%s", short(2*t.percentage()))
	},
	"Segment": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-segment", "%sx%[1]s", short(0.4*(t.step+1)))
	},
	"Shade": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-shade", "%sx%[1]s", short(10*(t.step+1)))
	},
	"Sharpen": func(t trial) (*raster.Image, string, error) { return t.tryOption("-sharpen", "%s", t.blur()) },
	"Shear": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-shear", "%sx%[1]s", short(5*(t.step+1)))
	},
	"Solarize": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-solarize", "%s", short(raster.Max*t.percentage()/100))
	},
	"Spiff":  func(t trial) (*raster.Image, string, error) { return t.again("-contrast") },
	"Spread": func(t trial) (*raster.Image, string, error) { return t.tryOption("-spread", "%s", short(t.step/2)) },
	"Swirl":  func(t trial) (*raster.Image, string, error) { return t.tryOption("-swirl", "%s", short(45*t.step)) },
	"Threshold": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-threshold", "%s", short((raster.Max+1)*t.percentage()/100))
	},
	"Wave": func(t trial) (*raster.Image, string, error) {
		return t.tryOption("-wave", "%sx%s", short(2.5*(t.step+1)), short(10*(t.step+1)))
	},
}

// preview shows nine small versions of an image. The argument selects an operation. Each version uses it with a different strength, and
// the version in the middle does not have it.
func preview(c *command.Call, p *command.Picture) (*raster.Image, error) {
	name, _ := command.MatchName("preview", c.Arg())
	change := previews[name]
	if change == nil {
		return nil, fmt.Errorf("unrecognized preview type '%s'", c.Arg())
	}
	o := overviewOptions(c)
	o.Geometry, o.Tile, o.Frame, o.Shadow, o.Background = "204x204+10+10", "3x3", "15x15+3+3", true, raster.White
	size, _, err := geometry.Region(o.Geometry, p.Width(), p.Height())
	if err != nil {
		return nil, err
	}
	small, err := transform.Thumbnail(p.Image, size.Width, size.Height, filter(c, p))
	if err != nil {
		return nil, err
	}
	tiles := make([]*command.Picture, previewTiles)
	step := 0.0
	for i := range tiles {
		tiles[i] = p.With(small.Clone())
		if i == previewTiles/2 {
			label, err := c.Expand(p, directoryLabel)
			if err != nil {
				return nil, err
			}
			tiles[i].Properties.Set("label", label)
			tiles[i].Attributes.Set("mattecolor", "#dfdfdf")
			continue
		}
		m, label, err := change(trial{c, tiles[i], i, step})
		if err != nil {
			return nil, err
		}
		if m, err = composite.SetAlpha(m, composite.AlphaOff, 0); err != nil {
			return nil, err
		}
		tiles[i] = p.With(m.Clone())
		tiles[i].Properties.Set("label", label)
		tiles[i].Scene = 0
		step++
	}
	tiles[previewTiles/2].Scene = 0
	pages, err := overview(c, tiles, o)
	if err != nil {
		return nil, err
	}
	pages[0].Montage = nil
	return pages[0].Image, nil
}
