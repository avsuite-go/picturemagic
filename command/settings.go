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

package command

import (
	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Settings has the values that the setting options change, such as "gravity" and "fuzz". The name of a setting is the name of the
// option without its sign. The option -define also makes settings, such as "png:compression-level".
type Settings struct {
	raster.Properties

	// newPage is the value of the option -page for the images that the program reads. The property "page" is only for the images that
	// are already in the list, and [Session.sync] deletes it after the first use.
	newPage string

	// Fill and Stroke are the tiles that replace the colors with the same names in a drawing, or nil.
	Fill, Stroke *raster.Image
}

// Clone returns a separate copy.
func (s *Settings) Clone() Settings {
	c := *s
	c.Properties = s.Properties.Clone()
	return c
}

// Text returns a setting, or an empty text if the setting is not there.
func (s *Settings) Text(name string) string {
	v, _ := s.Get(name)
	return v
}

// Is tells if a setting has one of the values "true", "on", "yes" or "1".
func (s *Settings) Is(name string) bool { return isTrue(s.Text(name)) }

// Number returns a setting as a number, or the usual value if the setting is not there.
//
// Parameters:
//   - name: the name of the setting.
//   - usual: the usual value.
func (s *Settings) Number(name string, usual float64) float64 {
	if v, found := s.Get(name); found {
		n, _ := number.Parse(v)
		return n
	}
	return usual
}

// Color returns a setting as a color, or the usual color if the setting is not there or not correct.
//
// Parameters:
//   - name: the name of the setting, such as "fill".
//   - usual: the usual color, such as "black".
func (s *Settings) Color(name, usual string) colors.Spec {
	if v, found := s.Get(name); found {
		if c, err := colors.Parse(v); err == nil {
			return c
		}
	}
	c, _ := colors.Parse(usual)
	return c
}

// ParseFuzz reads the permitted distance between colors. The result is from 0 to [raster.Max].
//
// Parameters:
//   - text: a number, or a percentage such as "10%".
func ParseFuzz(text string) float64 { return ParseInterval(text, raster.Max+1) }
