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
	"strings"

	"github.com/avsuite-go/picturemagic/cipher"
	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/fourier"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// init registers the options for the Fourier transform, for complex numbers and for encryption.
func init() {
	command.Register("fft", command.Handler{List: forward})
	command.Register("ift", command.Handler{List: inverse})
	command.Register("complex", command.Handler{List: complexNumbers})
	register("encipher", withKey(cipher.Encipher))
	register("decipher", withKey(cipher.Decipher))
}

// fourierOptions returns the settings for a transform. The sign "+" selects images with the real and the imaginary parts.
func fourierOptions(c *command.Call, p *command.Picture) fourier.Options {
	o := fourier.Options{Cartesian: c.Plus()}
	if text, found := c.Setting(p, "fourier:normalize"); found {
		switch strings.ToLower(text) {
		case "forward":
		case "inverse":
			o.Normalize = fourier.NormalizeInverse
		default:
			o.Normalize = fourier.NormalizeNone
		}
	}
	return o
}

// forward replaces the list with the transform of the first image.
func forward(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	p := images[0]
	first, second, err := fourier.Forward(p.Image, fourierOptions(c, p))
	if err != nil {
		return nil, err
	}
	return []*command.Picture{p.With(first), p.With(second)}, nil
}

// inverse replaces the first two images with the image that has this transform.
func inverse(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	if len(images) < 2 {
		return images, errSequence
	}
	m, err := fourier.Inverse(images[0].Image, images[1].Image, fourierOptions(c, images[0]))
	if err != nil {
		return nil, err
	}
	return []*command.Picture{images[0].With(m)}, nil
}

// complexNumbers does a calculation with one or two pairs of images.
func complexNumbers(c *command.Call, images []*command.Picture) ([]*command.Picture, error) {
	operator, err := choice(c, "complex", fourier.ParseOperator)
	if err != nil {
		return nil, err
	}
	if len(images) < 2 {
		return images, errSequence
	}
	list := make([]*raster.Image, len(images))
	for i, p := range images {
		list[i] = p.Image
	}
	noise := 0.0
	if text, found := c.Setting(images[0], "complex:snr"); found {
		noise, _ = number.Parse(text)
	}
	o := fourier.ComplexOptions{Noise: noise, Virtual: named(c, images[0], "virtual-pixel", "virtualpixel", transform.ParseVirtualPixel)}
	first, second, err := fourier.Complex(list, operator, o)
	if err != nil {
		return nil, err
	}
	return []*command.Picture{images[0].With(first), images[1].With(second)}, nil
}

// withKey returns the function for an option with a file that has a key.
//
// Parameters:
//   - operate: the operation. Its parameters are the image and the contents of the file.
func withKey(operate func(*raster.Image, []byte) (*raster.Image, error)) func(*command.Call, *command.Picture) (*raster.Image, error) {
	return func(c *command.Call, p *command.Picture) (*raster.Image, error) {
		key, err := c.ReadData(c.Arg())
		if err != nil {
			return nil, err
		}
		m, err := operate(p.Image, key)
		if err != nil {
			return p.Image, err
		}
		return m, nil
	}
}
