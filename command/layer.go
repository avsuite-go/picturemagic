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

// Changed: ported to Go from MagickCore/image.c and MagickCore/artifact.c in ImageMagick 7.1.2-39.

package command

import (
	"github.com/avsuite-go/picturemagic/raster"
)

// adoptLayer gives a picture the compose method and the settings of its layer. The options such as -flatten then use the method, and
// the escapes such as "%[psd:layer.x]" show the settings.
func (p *Picture) adoptLayer() {
	if p.Layer == nil {
		return
	}
	if p.Layer.Compose != "" {
		p.Attributes.Set("compose", p.Layer.Compose)
	}
	for name, value := range p.Layer.Settings.All {
		p.Artifacts.Set(name, value)
	}
}

// withLayer returns the image for a writer. It has the compose method and the settings that the picture has now, because the options can
// change them after the reader made the layer.
//
// Parameters:
//   - settings: the settings of the session. They have an effect if the picture does not have its own value.
func (p *Picture) withLayer(settings *raster.Properties) *raster.Image {
	compose, _ := MatchName("compose", attribute(p, "compose"))
	if compose == "Undefined" {
		compose = ""
	}
	layer := &raster.Layer{Compose: compose, Settings: settings.Clone()}
	for name, value := range p.Artifacts.All {
		layer.Settings.Set(name, value)
	}
	if p.Layer != nil {
		layer.Mask = p.Layer.Mask
	}
	m := *p.Image
	m.Layer = layer
	return &m
}
