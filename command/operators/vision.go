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

package operators

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/vision"
)

// init registers the options that find shapes in an image.
func init() {
	register("integral", func(_ *command.Call, p *command.Picture) (*raster.Image, error) {
		return vision.Integral(p.Image, p.Selection), nil
	})
	command.Register("deskew", command.Handler{Image: deskew})
	command.Register("connected-components", command.Handler{Image: command.Fresh(connected)})
}

// deskew turns a scanned page. The option "+deskew" uses a limit of 40%.
func deskew(c *command.Call, p *command.Picture) ([]*command.Picture, error) {
	threshold := 0.4 * raster.Max
	if !c.Plus() {
		if !geometry.IsValid(c.Arg()) {
			return nil, c.Invalid(c.Arg())
		}
		threshold = command.ParseInterval(c.Arg(), raster.Max+1)
	}
	d, err := distortion(c, p)
	if err != nil {
		return nil, err
	}
	o := vision.DeskewOptions{Threshold: threshold, Channels: p.Selection, Distort: d, Trim: trimOptions(c, p)}
	if text, found := c.Setting(p, "deskew:auto-crop"); found {
		o.AutoCrop, o.Border = isTrue(text), command.ParseInteger(text)
	}
	m, degrees, err := vision.Deskew(p.Image, o)
	if err != nil {
		return nil, err
	}
	result := p.With(m)
	result.Artifacts.Set("deskew:angle", number.Format(degrees, 17))
	return []*command.Picture{result}, nil
}

// connected finds the areas with the same color. The argument is the number of adjacent pixels of a pixel: 4 or 8.
func connected(c *command.Call, p *command.Picture) (*raster.Image, error) {
	if !geometry.IsValid(c.Arg()) {
		return nil, c.Invalid(c.Arg())
	}
	setting := func(name string) (string, bool) { return c.Setting(p, "connected-components:"+name) }
	yes := func(name string) bool {
		text, _ := setting(name)
		return isTrue(text)
	}
	o := vision.ComponentOptions{Diagonal: command.ParseInteger(c.Arg()) > 4, Fuzz: fuzz(c, p), MeanColor: yes("mean-color")}
	if text, found := setting("background-id"); found {
		id := command.ParseInteger(text)
		o.Background = &id
	}
	// A limit that is not in the text is the same as in the setting before it.
	last := vision.Limits{High: float64(p.Width()*p.Height()) + 1e-12}
	limits := func(name string) *vision.Limits {
		text, found := setting(name + "-threshold")
		if !found {
			return nil
		}
		if low, n := number.Parse(text); n > 0 {
			last.Low = low
			if high, n := number.Parse(strings.TrimLeft(text[n:], " -")); n > 0 {
				last.High = high
			}
		}
		result := last
		return &result
	}
	o.Area = limits("area")
	o.KeepColors, o.RemoveColors = componentColors(c, setting, "keep-colors"), componentColors(c, setting, "remove-colors")
	o.KeepIDs, o.RemoveIDs = componentIDs(setting, "keep-ids", "keep"), componentIDs(setting, "remove-ids", "remove")
	if text, found := setting("keep-top"); found {
		top := command.ParseInteger(text)
		o.KeepTop = &top
	}
	for _, metric := range vision.Metrics() {
		if l := limits(metric.String()); l != nil {
			o.Limits = append(o.Limits, vision.MetricLimits{Metric: metric, Limits: *l})
		}
	}
	m, objects, err := vision.Components(p.Image, o)
	if err != nil || !yes("verbose") {
		return m, err
	}
	key, _ := setting("sort")
	order, _ := setting("sort-order")
	sortObjects(objects, strings.ToLower(key), strings.EqualFold(order, "decreasing"))
	return m, printObjects(c, objects, o.Limits, !yes("exclude-header"), !yes("exclude-ids"))
}

// componentColors reads a list of colors with a semicolon between them.
//
// Parameters:
//   - setting: the function returns the text of a setting.
//   - name: the name of the setting.
func componentColors(c *command.Call, setting func(string) (string, bool), name string) []raster.Color {
	text, found := setting(name)
	if !found {
		return nil
	}
	list := []raster.Color{}
	for part := range strings.SplitSeq(text, ";") {
		color, err := colors.Parse(part)
		if err != nil {
			c.Warn(err)
		}
		list = append(list, color.Color)
	}
	return list
}

// componentIDs reads a list of numbers and ranges, such as "1,3-5". The first setting that is there gives the text.
//
// Parameters:
//   - setting: the function returns the text of a setting.
//   - names: the names of the settings.
func componentIDs(setting func(string) (string, bool), names ...string) []vision.IDRange {
	const space = " \t\n\v\f\r"
	for _, name := range names {
		text, found := setting(name)
		if !found {
			continue
		}
		list := []vision.IDRange{}
		for {
			text = strings.TrimLeft(text, space+",")
			first, rest, ok := leadingInteger(text)
			if !ok {
				return list
			}
			last := first
			if text = strings.TrimLeft(rest, space); strings.HasPrefix(text, "-") {
				last, text, _ = leadingInteger(text[1:])
			}
			list = append(list, vision.IDRange{First: first, Last: last})
		}
	}
	return nil
}

// leadingInteger reads the integer at the start of a text. It returns the number and the text after it.
func leadingInteger(text string) (int, string, bool) {
	text = strings.TrimLeft(text, " \t\n\v\f\r")
	end := 0
	for end < len(text) && (text[end] >= '0' && text[end] <= '9' || end == 0 && (text[0] == '-' || text[0] == '+')) {
		end++
	}
	v, err := strconv.Atoi(text[:end])
	return v, text[end:], err == nil
}

// sortObjects changes the sequence of the areas. The usual sequence starts with the largest area.
//
// Parameters:
//   - key: the name of the property that gives the sequence.
//   - reverse: the largest value is the first.
func sortObjects(objects []vision.Object, key string, reverse bool) {
	value := func(o *vision.Object) int {
		switch key {
		case "area":
			return o.Area
		case "width":
			return o.Bounds.Width
		case "height":
			return o.Bounds.Height
		case "x":
			return o.Bounds.X
		case "y":
			return o.Bounds.Y
		}
		return -o.Area // The opposite sequence is not possible for this value.
	}
	usual := !slices.Contains([]string{"area", "width", "height", "x", "y"}, key)
	slices.SortStableFunc(objects, func(a, b vision.Object) int {
		if reverse && !usual {
			a, b = b, a
		}
		return value(&a) - value(&b)
	})
}

// printObjects writes a table of the areas.
//
// Parameters:
//   - objects: the areas.
//   - limits: the properties in the last columns.
//   - header, ids: print the first line and the numbers of the areas.
func printObjects(c *command.Call, objects []vision.Object, limits []vision.MetricLimits, header, ids bool) error {
	var b strings.Builder
	if header {
		b.WriteString("Objects (")
		if ids {
			b.WriteString("id: ")
		}
		b.WriteString("bounding-box centroid area mean-color")
		for _, l := range limits {
			b.WriteString(" " + l.Metric.String())
		}
		b.WriteString("):\n")
	}
	precision := c.Precision()
	for _, o := range objects {
		b.WriteString("  ")
		if ids {
			fmt.Fprintf(&b, "%d: ", o.ID)
		}
		r := o.Bounds
		fmt.Fprintf(&b, "%dx%d%+d%+d %.1f,%.1f %s %s", r.Width, r.Height, r.X, r.Y, o.X, o.Y,
			number.Format(float64(o.Area), precision), o.Color.Function(precision))
		for _, v := range o.Metrics {
			b.WriteString(" " + number.Format(v, precision))
		}
		b.WriteString("\n")
	}
	_, err := c.Stdout.Write([]byte(b.String()))
	return err
}
