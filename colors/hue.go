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

// Changed: ported to Go from MagickCore/colorspace-private.h and colorspace.c in ImageMagick 7.1.2-39.

package colors

import "math"

// sector puts three components in the order red, green, blue. A color circle has six sectors, and the highest and lowest component
// are different in each of them.
//
// Parameters:
//   - number: the number of the sector. Red is the highest component in sector 0. Other numbers than 0 to 5 select sector 0.
//   - high, middle, low: the components in the order of their values.
func sector(number int, high, middle, low float64) (red, green, blue float64) {
	switch number {
	case 1:
		return middle, high, low
	case 2:
		return low, high, middle
	case 3:
		return low, middle, high
	case 4:
		return middle, low, high
	case 5:
		return high, low, middle
	}
	return high, middle, low
}

// hueToRGB has the conversions from the color spaces with a hue to RGB. All components are from 0 to 1.
var hueToRGB = map[string]func(hue, a, b float64) (red, green, blue float64){
	"hcl": hclToRGB, "hsb": hsbToRGB, "hsl": hslToRGB, "hsv": hsvToRGB, "hwb": hwbToRGB,
}

// hclToRGB converts a color.
//
// Parameters:
//   - hue, chroma, luma: the components from 0 to 1.
func hclToRGB(hue, chroma, luma float64) (red, green, blue float64) {
	h := 6 * (hue - math.Floor(hue))
	x := chroma * (1 - math.Abs(math.Mod(h, 2)-1))
	red, green, blue = sector(int(h), chroma, x, 0)
	m := luma - (float64(0.298839*red) + float64(0.586811*green) + float64(0.114350*blue))
	return red + m, green + m, blue + m
}

// hsbToRGB converts a color.
//
// Parameters:
//   - hue, saturation, brightness: the components from 0 to 1.
func hsbToRGB(hue, saturation, brightness float64) (red, green, blue float64) {
	if math.Abs(saturation) < epsilon {
		return brightness, brightness, brightness
	}
	h := 6 * (hue - math.Floor(hue))
	f := h - math.Floor(h)
	if int(h)%2 == 0 {
		f = 1 - f
	}
	return sector(int(h), brightness, brightness*(1-float64(saturation*f)), brightness*(1-saturation))
}

// hslToRGB converts a color.
//
// Parameters:
//   - hue, saturation, lightness: the components from 0 to 1.
func hslToRGB(hue, saturation, lightness float64) (red, green, blue float64) {
	c := 2 * lightness * saturation
	if lightness > 0.5 {
		c = (2 - float64(2*lightness)) * saturation
	}
	return chromaToRGB(hue, c, lightness-float64(0.5*c))
}

// hsvToRGB converts a color.
//
// Parameters:
//   - hue, saturation, value: the components from 0 to 1.
func hsvToRGB(hue, saturation, value float64) (red, green, blue float64) {
	c := float64(value * saturation)
	return chromaToRGB(hue, c, value-c)
}

// chromaToRGB converts a color.
//
// Parameters:
//   - hue: the hue from 0 to 1.
//   - chroma: the difference between the highest and the lowest component.
//   - low: the lowest component.
func chromaToRGB(hue, chroma, low float64) (red, green, blue float64) {
	h := float64(hue * 360)
	h -= float64(360 * math.Floor(h/360))
	h /= 60
	x := float64(chroma * (1 - math.Abs(h-float64(2*math.Floor(h/2))-1)))
	return sector(int(h), low+chroma, low+x, low)
}

// hwbToRGB converts a color.
//
// Parameters:
//   - hue, whiteness, blackness: the components from 0 to 1. The hue -1 selects a gray color.
func hwbToRGB(hue, whiteness, blackness float64) (red, green, blue float64) {
	v := 1 - blackness
	if math.Abs(hue+1) < epsilon {
		return v, v, v
	}
	i := math.Floor(6 * hue)
	f := float64(6*hue) - i
	if int(i)%2 != 0 {
		f = 1 - f
	}
	return sector(int(i), v, whiteness+float64(f*(v-whiteness)), whiteness)
}
