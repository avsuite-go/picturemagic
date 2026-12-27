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

// Changed: ported to Go from coders/tiff.c in ImageMagick 7.1.2-39.

package tiff

import (
	"bytes"
	"fmt"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/psd"
	"github.com/avsuite-go/picturemagic/raster"
)

// layersTitle is the text at the start of the tag 37724.
const layersTitle = "Adobe Photoshop Document Data Block\x00"

// layersMark is the text before the name of a block in the tag 37724.
const layersMark = "8BIM"

// layersProfile is the name of the profile with the contents of the tag 37724.
const layersProfile = "tiff:37724"

// layersKey returns the bytes before the data of a block in the tag 37724.
//
// Parameters:
//   - name: the four letters of the name.
//   - littleEndian: the order of the bytes in the file. It also applies to the letters.
func layersKey(name string, littleEndian bool) []byte {
	mark, key := []byte(layersMark), []byte(name)
	if littleEndian {
		slices.Reverse(mark)
		slices.Reverse(key)
	}
	return append(mark, key...)
}

// readLayers returns the layers of Photoshop. As in the C program, an error in the layers, or layers that are larger than the
// limits, have no effect on the image.
//
// Parameters:
//   - m: the image of the file, with its profiles.
//   - o: the options. The setting "tiff:ignore-layers" prevents the search for layers.
func readLayers(m *raster.Image, o *format.DecodeOptions) []*raster.Image {
	data, _ := m.Profiles.Get(layersProfile)
	if _, ignore := o.Defines.Get("tiff:ignore-layers"); ignore || len(data) == 0 {
		return nil
	}
	first := -1
	for _, name := range []string{"Layr", "Lr16", "Lr32"} {
		key := layersKey(name, m.LittleEndian)
		if i := bytes.Index(data, key); i >= 0 && (first < 0 || i+len(key) < first) {
			first = i + len(key)
		}
	}
	if first < 0 {
		return nil
	}
	base := *m
	base.Profiles = m.Profiles.Clone()
	base.Profiles.Delete(layersProfile) // The layers get the other profiles.
	if m.Depth > 1 && m.Depth < 8 {
		base.Depth = 8 // The layers have no smaller samples.
	}
	layers, err := psd.ReadLayers(data[first:], &base, m.LittleEndian, o)
	if err != nil {
		return nil
	}
	for _, layer := range layers {
		layer.Depth = m.Depth
	}
	return layers
}

// packLayers changes images to one image and the value for the tag 37724. The first image is the full picture, and the other images are
// its layers.
//
// Parameters:
//   - images: the images. They do not change.
//   - littleEndian: the order of the bytes in the file.
//   - o: the options.
func packLayers(images []*raster.Image, littleEndian bool, o *format.EncodeOptions) (*raster.Image, []byte, error) {
	options := *o
	if images[0].Has(raster.Alpha) || !canStoreIndexes(o.Compression) {
		// The file cannot have a palette. Thus the layers also cannot have one.
		options.Defines = o.Defines.Clone()
		options.Defines.Set("type", raster.TrueColor.String())
	}
	if o.Compression == raster.CompressionJPEG {
		// The samples of the file have 8 bits.
		images = slices.Clone(images)
		for i, m := range images {
			small := *m
			small.Depth = min(m.Depth, 8)
			images[i] = &small
		}
	}
	unified, err := psd.Unify(images, &options)
	if err != nil {
		return nil, nil, err
	}
	data, err := psd.WriteLayers(unified[0], unified[1:], littleEndian, &options)
	if err != nil {
		return nil, nil, err
	}
	return unified[0], slices.Concat([]byte(layersTitle), layersKey("Layr", littleEndian), data), nil
}

// canStoreIndexes tells if a compression is applicable to the indexes of a palette.
func canStoreIndexes(c raster.Compression) bool {
	return c != raster.CompressionJPEG && c != raster.CompressionWebP
}

// layeredType returns the type that the file must have, because the layers have the same type.
//
// Parameters:
//   - m: the full picture from [packLayers].
func layeredType(m *raster.Image) raster.Type {
	switch {
	case m.Has(raster.Index):
		return raster.Paletted
	case m.Space == raster.SRGB:
		return raster.TrueColor
	}
	return raster.TypeUnknown
}

// checkLayered makes sure that the file has the same type as the layers. Some compressions and settings change the type.
func (e *encoder) checkLayered() error {
	if e.layers != nil && (e.bits != e.image.Depth || e.format == formatFloat) {
		return fmt.Errorf("layers of Photoshop with this compression or this format of the samples: %w", format.ErrUnsupported)
	}
	return nil
}
