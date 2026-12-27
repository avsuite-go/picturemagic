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

// Changed: ported to Go from MagickWand/operation.c and MagickCore/list.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
)

// init registers the options that change the list of the images.
func init() {
	Register("(", Handler{Run: openList})
	Register(")", Handler{Run: closeList})
	Register("{", Handler{Run: func(c *Call) error { return c.pushSettings() }})
	Register("}", Handler{Run: func(c *Call) error {
		if !c.popSettings() {
			return fmt.Errorf("unbalanced curly braces '}'")
		}
		return nil
	}})
	Register("clone", Handler{Run: clone})
	Register("delete", Handler{List: remove})
	Register("duplicate", Handler{List: duplicate})
	Register("insert", Handler{List: insert})
	Register("swap", Handler{List: swap})
	Register("reverse", Handler{List: func(_ *Call, images []*Picture) ([]*Picture, error) {
		images = slices.Clone(images)
		slices.Reverse(images)
		return images, nil
	}})
}

// pushSettings keeps the settings until [Session.popSettings].
func (s *Session) pushSettings() error {
	if len(s.settings) >= maxDepth {
		return fmt.Errorf("curly braces nested too deeply '{'")
	}
	s.settings = append(s.settings, s.Settings.Clone())
	return nil
}

// popSettings goes back to the settings before the last [Session.pushSettings]. The result is false if there are no such settings.
func (s *Session) popSettings() bool {
	last := len(s.settings) - 1
	if last < 0 {
		return false
	}
	s.Settings, s.settings = s.settings[last], s.settings[:last]
	return true
}

// openList starts an empty list of images.
func openList(c *Call) error {
	if len(c.lists) >= maxDepth {
		return fmt.Errorf("parenthesis nested too deeply '('")
	}
	c.lists, c.Images = append(c.lists, c.Images), nil
	if c.Settings.Is("respect-parentheses") {
		return c.pushSettings()
	}
	return nil
}

// closeList adds the images to the list outside of the parentheses.
func closeList(c *Call) error {
	last := len(c.lists) - 1
	if last < 0 {
		return fmt.Errorf("unbalanced parenthesis ')'")
	}
	c.Images, c.lists = slices.Concat(c.lists[last], c.Images), c.lists[:last]
	if c.Settings.Is("respect-parentheses") {
		c.popSettings()
	}
	return nil
}

// clone adds copies of images. In parentheses, the images come from the list outside.
func clone(c *Call) error {
	text, images := c.Arg(), c.Images
	if c.Plus() {
		text = "-1"
	}
	if len(c.lists) > 0 {
		images = c.lists[len(c.lists)-1]
	}
	switch {
	case !isScenes(text):
		return c.Invalid(text)
	case len(images) == 0:
		return fmt.Errorf("unable to clone image '%s'", c.Option.Name)
	}
	copies, err := cloneScenes(images, text, c.step(images[0]))
	if err != nil {
		return err
	}
	c.Images = append(slices.Clone(c.Images), copies...)
	return nil
}

// step returns the difference between two images of a range, from the setting "frames:step".
func (s *Session) step(p *Picture) string {
	v, _ := s.Setting(p, "frames:step")
	return v
}

// remove removes images from the list. It ignores positions that are not in the list.
func remove(c *Call, images []*Picture) ([]*Picture, error) {
	text := c.Arg()
	if c.Plus() {
		text = "-1"
	}
	if name, found := cutPrefix(text, "registry:"); found {
		c.registry.Delete(name)
		return images, nil
	}
	if !isScenes(text) {
		return nil, c.Invalid(text)
	}
	// The space for one more position keeps the numbers after the end of the list.
	positions, err := selectScenes(text, len(images), 1)
	if err != nil {
		return images, nil
	}
	gone := map[int]bool{}
	for _, i := range positions {
		gone[i] = true
	}
	var result []*Picture
	for i, p := range images {
		if !gone[i] {
			result = append(result, p)
		}
	}
	return result, nil
}

// duplicate adds one or more copies of images to the end of the list.
func duplicate(c *Call, images []*Picture) ([]*Picture, error) {
	count, scenes := 1, "-1"
	if !c.Plus() {
		number, list, found := strings.Cut(c.Arg(), ",")
		if !geometry.IsValid(number) {
			return nil, c.Invalid(c.Arg())
		}
		if count = ParseInteger(number); found {
			scenes = list
		}
	}
	result := slices.Clone(images)
	for range min(count, math.MaxInt16) {
		copies, err := cloneScenes(images, scenes, c.step(images[0]))
		if err != nil {
			return nil, err
		}
		result = append(result, copies...)
	}
	return result, nil
}

// insert moves the last image to a different position.
func insert(c *Call, images []*Picture) ([]*Picture, error) {
	index := 0
	if !c.Plus() {
		if !geometry.IsValid(c.Arg()) {
			return nil, c.Invalid(c.Arg())
		}
		index = ParseInteger(c.Arg())
	}
	last := len(images) - 1
	if index < 0 {
		index += last
	}
	if index < 0 || index > last {
		return nil, fmt.Errorf("no such image '%s' '%s'", c.Option.Name, c.Arg())
	}
	return slices.Insert(slices.Clone(images[:last]), index, images[last]), nil
}

// swap exchanges two images. The usual images are the last two.
func swap(c *Call, images []*Picture) ([]*Picture, error) {
	first, second := -1, -2
	if !c.Plus() {
		v, flags := geometry.Parse(c.Arg())
		if !flags.Has(geometry.HasWidth) {
			return nil, c.Invalid(c.Arg())
		}
		first, second = int(v.Rho), -1
		if flags.Has(geometry.HasHeight) {
			second = int(v.Sigma)
		}
	}
	n := len(images)
	if first < 0 {
		first += n
	}
	if second < 0 {
		second += n
	}
	if first < 0 || second < 0 || first >= n || second >= n || first == second {
		if c.Plus() {
			return nil, fmt.Errorf("two or more images required '%s'", c.Option.Name)
		}
		return nil, fmt.Errorf("invalid image index '%s' '%s'", c.Option.Name, c.Arg())
	}
	images = slices.Clone(images)
	images[first], images[second] = images[second], images[first]
	return images, nil
}
