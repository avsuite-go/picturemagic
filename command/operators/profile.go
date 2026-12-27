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

// Changed: ported to Go from CLISimpleOperatorImage in MagickWand/operation.c in ImageMagick 7.1.2-39.

package operators

import (
	"maps"
	"slices"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/profile"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the option for profiles.
func init() { register("profile", applyProfiles) }

// applyProfiles adds the profiles of a file to an image. A second color profile also changes the samples. The option "+profile" removes
// the profiles with the names in the argument.
func applyProfiles(c *command.Call, p *command.Picture) (*raster.Image, error) {
	if c.Plus() {
		return profile.Remove(p.Image, c.Arg()), nil
	}
	c.IPTC, _ = p.Profiles.Get("iptc")
	files, err := c.Read(c.Arg())
	c.IPTC = nil
	if err != nil || len(files) == 0 {
		return nil, err
	}
	black, _ := c.Setting(p, "black-point-compensation")
	profiles := maps.Collect(files[0].Profiles.All)
	m := p.Image
	for _, name := range slices.Sorted(maps.Keys(profiles)) {
		changed, err := profile.Apply(m, name, profiles[name], profile.Options{BlackPoint: isTrue(black)})
		if changed == nil {
			return nil, err
		}
		c.Warn(err) // Without a correct profile, the C program shows a message and continues with the same image.
		m = changed
	}
	return m, nil
}
