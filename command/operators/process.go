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

// Changed: ported to Go from MagickCore/module.c in ImageMagick 7.1.2-39.

package operators

import (
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/statistics"
)

// filters has the operations for the option "-process". The names have only small letters. ImageMagick loads such an operation from a
// binary file, but here each operation is a part of the program.
var filters = map[string]func(images []*command.Picture) []*command.Picture{"analyze": analyze}

// init registers the option that uses the operations in filters.
func init() { command.Register("process", command.Handler{List: process}) }

// process does an operation with a name. The argument is the name, or "name=arguments", or "name arguments".
func process(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	name, _, old := strings.Cut(c.Arg(), "=")
	if !old {
		words := strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune(" \t\r\n;&|`", r) })
		if len(words) == 0 {
			return images, nil
		}
		name = strings.ReplaceAll(words[0], "-", "")
	}
	name = strings.Trim(strings.TrimSpace(name), `"'`)
	if err := c.Policy.CheckFilter(name); err != nil {
		return images, err
	}
	filter := filters[strings.ToLower(name)]
	if filter == nil {
		return images, fmt.Errorf("there is no operation '%s' for the option -process", name)
	}
	return filter(images), nil
}

// analyze adds properties with the brightness and the saturation to each image.
func analyze(images []*command.Picture) []*command.Picture {
	result := make([]*command.Picture, len(images))
	for i, p := range images {
		p = p.Clone()
		result[i] = p
		brightness, saturation := statistics.Analyze(p.Image)
		set := func(prefix string, s statistics.Shape) {
			p.Properties.Set(prefix+"mean", number.Format(s.Mean, 6))
			p.Properties.Set(prefix+"standard-deviation", number.Format(s.Deviation, 6))
			p.Properties.Set(prefix+"kurtosis", number.Format(s.Kurtosis, 6))
			p.Properties.Set(prefix+"skewness", number.Format(s.Skewness, 6))
		}
		set("filter:brightness.", brightness)
		set("filter:saturation.", saturation)
	}
	return result
}
