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

// Changed: ported to Go from MagickCore/identify.c, coders/json.c and coders/yaml.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/compare"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options for more information.
func init() {
	Register("moments", Handler{Image: moreInformation("moments", func(*Call) string { return "true" })})
	Register("features", Handler{Image: moreInformation("features", func(c *Call) string { return c.Arg() })})
}

// moreInformation returns the function for an option that adds a part to the information about an image.
//
// Parameters:
//   - name: the name of the part.
//   - value: the function that returns the value of the setting.
func moreInformation(name string, value func(*Call) string) func(*Call, *Picture) ([]*Picture, error) {
	name = "identify:" + name
	return func(c *Call, p *Picture) ([]*Picture, error) {
		c.Warn(fmt.Errorf("option has been replaced '%s', use \"-verbose -define %s=\"", c.Option.Name, name))
		p = p.Clone()
		if c.Plus() {
			p.Artifacts.Delete(name)
		} else {
			p.Artifacts.Set(name, value(c))
			p.Artifacts.Set("verbose", "true") // The long form of the information shows this value.
		}
		return []*Picture{p}, nil
	}
}

// facts gives the information about one image to the types that write it.
type facts struct {
	*Session
	*Picture
	scenes int // The number of images in the list.
}

// value returns the value of a percent escape, such as "colorspace".
func (f *facts) value(name string) string { return properties[name](f.Session, f.Picture) }

// short returns a number with 6 digits.
func short(v float64) string { return number.Format(v, 6) }

// long returns a number with the digits that the user selected.
func (f *facts) long(v float64) string {
	if v != v {
		return "-nan" // The C program prints the sign that the processor gives.
	}
	return number.Format(v, f.Precision())
}

// position returns the position of the image from the option -tile-offset.
func (f *facts) position() geometry.Rect {
	var r geometry.Rect
	geometry.Absolute(attribute(f.Picture, "tile-offset"), &r)
	return r
}

// scale returns the factor for samples that agree with the depth of the image, such as 255 for full intensity.
func (f *facts) scale() float64 {
	if f.Depth <= 0 || f.Depth > 16 {
		return 1
	}
	return 1 / float64(float32(raster.Max)/float32(raster.DepthMax(f.Depth)))
}

// inkText returns the quantity of ink of the darkest pixel.
func (f *facts) inkText() string { return f.long(100*statistics.Ink(f.Image)/raster.Max) + "%" }

// clear returns the color of the first transparent pixel. The second result is false if there is none.
func (f *facts) clear() (colors.Spec, bool) {
	alpha, step := f.Offset(raster.Alpha), len(f.Channels())
	if alpha >= 0 {
		for i := alpha; i < len(f.Pix); i += step {
			if f.Pix[i] == 0 {
				return colors.At(f.Image, i/step%f.Width(), i/step/f.Width()), true
			}
		}
	}
	return colors.Spec{}, false
}

// properties returns the properties of the image, together with its signature.
func (f *facts) properties() raster.Properties {
	p := f.Properties.Clone()
	p.Set("signature", statistics.Signature(f.Image, f.Selection))
	return p
}

// clippingPath returns the first path of Photoshop as an SVG image. The second result is false if there is none.
func (f *facts) clippingPath() (string, bool) {
	return metadata.Property(f.Image, metadata.ClippingPath+firstPath)
}

// firstPath selects the first path of Photoshop.
const firstPath = "#1"

// namedColor is a color with its function in the image.
type namedColor struct {
	name string
	colors.Spec
}

// endian returns the name of the byte order.
func (f *facts) endian() string {
	if f.LittleEndian {
		return "LSB"
	}
	return "Undefined"
}

// colors returns the colors that are settings of the image.
func (f *facts) colors() []namedColor {
	const depth = 16 // The depth of the usual colors.
	own := func(name string, c raster.Color) colors.Spec {
		s := colors.Spec{Color: c, Depth: depth, HasAlpha: c.Alpha != raster.Max}
		if text, _ := f.Setting(f.Picture, name); text != "" {
			if parsed, err := colors.Parse(text); err == nil {
				s.Depth = parsed.Depth
			}
		}
		return s
	}
	setting := func(name, usual string) colors.Spec {
		if text := attribute(f.Picture, name); text != "" {
			if c, err := colors.Parse(text); err == nil {
				return c
			}
		}
		c, _ := colors.Parse(usual)
		c.Depth = depth
		return c
	}
	transparent := raster.Color{Alpha: raster.Max}
	if f.Transparent != nil {
		transparent = *f.Transparent
	}
	return []namedColor{{"Matte", setting("mattecolor", "#BDBDBD")}, {"Background", own("background", f.Background)},
		{"Border", setting("bordercolor", "#DFDFDF")}, {"Transparent", own("transparent-color", transparent)}}
}

// offsets returns the positions of the channels in a pixel, without the channel for the number of a color.
//
// Parameters:
//   - all: the result also has the channels that the user did not select.
func (f *facts) offsets(all bool) []int {
	var list []int
	for i, c := range f.Channels() {
		if c != raster.Index && (all || f.Selection.Has(c)) {
			list = append(list, i)
		}
	}
	return list
}

// shapes calculates the shape of the light in the selected channels. The second result is the shape of all channels together.
func (f *facts) shapes() (func(raster.Channel) statistics.Ellipse, statistics.Ellipse) {
	offsets := f.offsets(false)
	list, all := statistics.Ellipses(f.Image, offsets)
	return func(c raster.Channel) statistics.Ellipse {
		for i, offset := range offsets {
			if f.Channels()[offset] == c {
				return list[i]
			}
		}
		return statistics.Dark()
	}, all
}

// virtual returns the method for the pixels outside of the image.
func (f *facts) virtual() transform.VirtualPixel {
	return Named(f.Session, f.Picture, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel)
}

// featuresOf calculates the features of all channels. The result is nil if the image is too small.
//
// Parameters:
//   - distance: the distance between two neighbors, in pixels.
func (f *facts) featuresOf(distance int) func(raster.Channel) statistics.Features {
	offsets := f.offsets(true)
	list, err := statistics.FeaturesOf(f.Image, offsets, distance, f.virtual())
	f.Warn(err)
	if list == nil {
		return nil
	}
	return func(c raster.Channel) statistics.Features {
		for i, offset := range offsets {
			if f.Channels()[offset] == c {
				return list[i]
			}
		}
		return statistics.Features{}
	}
}

// featureNames has the names of the features in the full information, in their order.
var featureNames = []string{"Angular Second Moment", "Contrast", "Correlation", "Sum of Squares Variance", "Inverse Difference Moment",
	"Sum Average", "Sum Variance", "Sum Entropy", "Entropy", "Difference Variance", "Difference Entropy",
	"Information Measure of Correlation 1", "Information Measure of Correlation 2", "Maximum Correlation Coefficient"}

// featureTexts returns the values of the features in the order of [featureNames]. The last value of each feature is the mean of all
// directions.
func (f *facts) featureTexts(v *statistics.Features) [][]string {
	var result [][]string
	for _, feature := range []statistics.Feature{v.AngularSecondMoment, v.Contrast, v.Correlation, v.SumOfSquares,
		v.InverseDifferenceMoment, v.SumAverage, v.SumVariance, v.SumEntropy, v.Entropy, v.DifferenceVariance, v.DifferenceEntropy,
		v.MeasureOfCorrelation1, v.MeasureOfCorrelation2, v.MaximumCorrelation} {
		var texts []string
		sum := 0.0
		for _, n := range feature {
			texts = append(texts, f.long(n))
			sum += n
		}
		result = append(result, append(texts, f.long(sum/float64(len(feature)))))
	}
	return result
}

// location tells which samples the user wants to find.
type location struct {
	name   string // The text of the user, such as "maximum".
	lowest bool   // The user wants the lowest samples, not the highest.
	limit  int    // The maximum number of the positions. The value 0 selects all.
}

// locate returns the settings to find samples. The second result is false if the user does not want this.
//
// Parameters:
//   - option: the function that returns the value of an option, such as "locate".
func (f *facts) locate(option func(string) (string, bool)) (location, bool) {
	text, found := option("locate")
	if !found {
		return location{}, false
	}
	kind, _ := MatchName("statistic", text)
	limit, _ := option("limit")
	return location{text, kind == "Minimum", toInt(limit)}, true
}

// toInt returns the integer at the start of a text, or 0. A negative number also gives 0.
func toInt(text string) int {
	v, _ := number.Parse(text)
	return int(max(min(v, math.MaxInt32), 0))
}

// identifyOption returns the value of an option such as "identify:locate".
func (f *facts) identifyOption(name string) (string, bool) {
	return f.Setting(f.Picture, "identify:"+name)
}

// maxHashSpaces is the largest number of color spaces for the perceptual hash.
const maxHashSpaces = 6

// HashSpaces reads the names of the color spaces for the perceptual hash, such as "sRGB,HCLp". It stops at the first name that is not
// correct.
func HashSpaces(text string) []raster.Colorspace {
	spaces := []raster.Colorspace{}
	for name := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		name, _ = MatchName("colorspace", name)
		space, known := raster.ParseColorspace(name)
		if !known || len(spaces) == maxHashSpaces {
			break
		}
		spaces = append(spaces, space)
	}
	return spaces
}

// hashNumbers is the number of the values of the perceptual hash for each channel and color space.
const hashNumbers = 7

// hash calculates the perceptual hash. The first result has the names of the color spaces. The second result returns the numbers of a
// channel: one list for each number, with one text for each color space.
func (f *facts) hash() ([]string, func(raster.Channel) [hashNumbers][]string, error) {
	spaces := compare.UsualSpaces()
	if text, found := f.Setting(f.Picture, "phash:colorspaces"); found {
		spaces = HashSpaces(text)
	}
	side := compare.Side{Image: f.Image, Channels: f.Selection, Virtual: f.virtual()}
	var names []string
	var hashes []func(raster.Channel) [hashNumbers]float64
	for _, space := range spaces {
		h, err := compare.Hash(side, space)
		if err != nil {
			return nil, nil, err
		}
		names, hashes = append(names, space.String()), append(hashes, h)
	}
	return names, func(c raster.Channel) (texts [hashNumbers][]string) {
		for _, h := range hashes {
			for i, v := range h(c) {
				texts[i] = append(texts[i], f.long(v))
			}
		}
		return texts
	}, nil
}
