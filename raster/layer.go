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

// Changed: ported to Go from MagickCore/image.h and MagickCore/artifact.c in ImageMagick 7.1.2-39.

package raster

// Layer has the information of an image that is a layer in a file, for example in a file of Photoshop. Other images do not have it.
//
// Copies of an image use the same Layer. Thus do not change it, but replace [Metadata.Layer].
type Layer struct {
	// Compose is the name of the method that puts the image on the images below it, such as "Multiply". The names are those of the
	// option -compose. The name "None" tells that the layer is not visible, and an empty name selects the usual method.
	Compose string
	// Settings has the values that ImageMagick keeps with the image but does not show as properties, such as "psd:layer.opacity".
	Settings Properties
	// Mask is an image with one channel, or nil. The reader already multiplied the alpha channel by it. The position is relative to
	// the full picture. The mask has the color [Metadata.Background] outside of its area. If the mask is not in use, its method is "None".
	Mask *Image
}

// Hidden tells if the layer is not visible. The value nil is a usual image, which is visible.
func (l *Layer) Hidden() bool { return l != nil && l.Compose == "None" }
