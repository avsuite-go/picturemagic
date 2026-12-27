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

// Changed: ported to Go from MagickCore/identify.c and MagickWand/operation.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/avsuite-go/picturemagic/compare"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

// maxSpaces is the largest number of color spaces for a perceptual hash.
const maxSpaces = 6

// init registers the options that add more numbers to the information of an image.
func init() {
	Register("features", detail("identify:features", func(c *Call) string { return c.Arg() }))
	Register("moments", detail("identify:moments", func(*Call) string { return "true" }))
}

// detail makes the functions for an option that adds more numbers to the information of an image.
//
// Parameters:
//   - setting: the name of the setting.
//   - value: gets the value of the setting.
func detail(setting string, value func(*Call) string) Handler {
	return Handler{Image: func(c *Call, p *Picture) ([]*Picture, error) {
		c.Warn(fmt.Errorf("option has been replaced '%s', use \"-verbose -define %s=\"", c.Option.Name, setting))
		changed := p.With(p.Image)
		if c.Plus() {
			changed.Artifacts.Delete(setting)
		} else {
			changed.Artifacts.Set(setting, value(c))
			changed.Artifacts.Set("verbose", "true")
		}
		return []*Picture{changed}, nil
	}}
}

// HashSpaces returns the color spaces that the user selected for a perceptual hash, or nil for the usual ones.
//
// Parameters:
//   - p: the image that can have its own setting.
func (s *Session) HashSpaces(p *Picture) []raster.Colorspace {
	text, found := s.Setting(p, "phash:colorspaces")
	if !found {
		return nil
	}
	spaces := []raster.Colorspace{}
	for name := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		name, _ = MatchName("colorspace", name)
		space, known := raster.ParseColorspace(name)
		if !known || len(spaces) == maxSpaces {
			break
		}
		spaces = append(spaces, space)
	}
	return spaces
}

// shapes writes the numbers that describe the shapes and the textures in the channels, if the user asks for them.
//
// Parameters:
//   - channels: the channels with their names.
func (r *report) shapes(channels []namedValues) error {
	virtual := Named(r.Session, r.Picture, "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel)
	if _, found := r.Setting(r.Picture, "identify:moments"); found {
		r.moments(channels)
		if err := r.hash(virtual); err != nil {
			return err
		}
	}
	text, found := r.Setting(r.Picture, "identify:features")
	if !found {
		return nil
	}
	distance := 0
	fmt.Sscanf(text, "%d", &distance) // Without a correct number, the distance is 0.
	list, err := statistics.FeaturesOf(r.Image, max(distance, 0), virtual)
	if list == nil || err != nil {
		return err
	}
	r.line(1, "Channel features (horizontal, vertical, left and right diagonals, average)", "")
	for _, c := range channels {
		r.line(2, c.name, "")
		for feature, v := range list[r.Offset(c.Channel.Channel)] {
			r.line(3, statistics.Feature(feature).String(), "")
			fmt.Fprintf(&r.Builder, "        %s, %s, %s, %s, %s\n", r.long(v[0]), r.long(v[1]), r.long(v[2]), r.long(v[3]),
				r.long((v[0]+v[1]+v[2]+v[3])/4))
		}
	}
	return nil
}

// moments writes the moments of the channels and their mean.
//
// Parameters:
//   - channels: the channels with their names.
func (r *report) moments(channels []namedValues) {
	r.line(1, "Channel Hu moments", "")
	list := make([]statistics.Moments, len(r.Channels()))
	var selected []statistics.Moments
	for _, i := range r.Offsets(r.Selection) {
		list[i] = statistics.MomentsOf(r.Image, i)
		selected = append(selected, list[i])
	}
	for _, c := range channels {
		r.shape(c.name, list[r.Offset(c.Channel.Channel)])
	}
	if !r.Space.IsGray() {
		r.line(1, "Image moments", "")
		r.shape("Overall", statistics.MeanMoments(selected))
	}
}

// shape writes the center, the ellipse and the numbers of Hu of one channel. The first number of a line agrees with the depth of the
// image. The number in parentheses is relative to full intensity.
//
// Parameters:
//   - name: the name of the channel.
//   - m: its moments.
func (r *report) shape(name string, m statistics.Moments) {
	scale := float64(raster.DepthMax(r.Depth))
	x, y := m.Center()
	e := m.Ellipse()
	r.line(2, name, "")
	r.line(3, "Centroid", "%s,%s", r.long(x), r.long(y))
	r.line(3, "Ellipse Semi-Major/Minor axis", "%s,%s", r.long(e.Major), r.long(e.Minor))
	r.line(3, "Ellipse angle", "%s", r.long(e.Angle))
	r.line(3, "Ellipse eccentricity", "%s", r.long(e.Eccentricity))
	r.line(3, "Ellipse intensity", "%s (%s)", r.long(scale*e.Intensity), r.long(e.Intensity))
	powers := [...]float64{1, 2, 3, 3, 6, 4, 6, 4}
	for i, v := range m.Hu() {
		r.line(3, fmt.Sprint("I", i+1), "%s (%s)", r.long(v/math.Pow(scale, powers[i])), r.long(v))
	}
}

// hash writes the perceptual hash of the channels.
//
// Parameters:
//   - virtual: the method for the pixels outside of the image.
func (r *report) hash(virtual transform.VirtualPixel) error {
	spaces := r.HashSpaces(r.Picture)
	if spaces == nil {
		spaces = compare.UsualSpaces
	}
	names := make([]string, len(spaces))
	hashes := make([]func(raster.Channel) [7]float64, len(spaces))
	for i, space := range spaces {
		var err error
		names[i] = space.String()
		if hashes[i], err = compare.Hash(compare.Side{Image: r.Image, Channels: r.Selection, Virtual: virtual}, space); err != nil {
			return err
		}
	}
	r.line(1, "Channel perceptual hash", "%s", strings.Join(names, ", "))
	for _, channel := range r.Channels() {
		if channel == raster.Index {
			continue
		}
		r.line(2, fmt.Sprint("Channel ", int(channel)), "")
		values := make([][7]float64, len(hashes))
		for i, hash := range hashes {
			values[i] = hash(channel)
		}
		for j := range 7 {
			texts := make([]string, len(values))
			for i, v := range values {
				texts[i] = r.long(v[j])
			}
			r.line(3, fmt.Sprint("PH", j+1), "%s", strings.Join(texts, ", "))
		}
	}
	return nil
}
