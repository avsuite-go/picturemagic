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

// Changed: ported to Go from MagickCore/composite.c and composite.h in ImageMagick 7.1.2-39.

package composite

import (
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// Method tells how the pixels of the source and the canvas give the pixels of the result.
//
// In the descriptions, S is the color of the source and D is the color of the canvas, from 0 to 1. The methods without a different
// description put the result of a formula where both images are opaque, and the unchanged images at all other positions.
type Method uint8

// These are the methods.
const (
	Undefined        Method = iota // The same color as Src, but the result is opaque.
	Atop                           // The source, but only where the canvas is.
	Blend                          // The sum of the two images. [Options.Args] has the percentages.
	Blur                           // The canvas with a blur. The source gives its size at each pixel.
	Bumpmap                        // The canvas multiplied by the brightness of the source.
	ChangeMask                     // The canvas, but transparent where the two images are equal.
	Clear                          // Transparent black.
	ColorBurn                      // 1-(1-D)/S
	ColorDodge                     // D/(1-S)
	Colorize                       // The hue and the chroma of the source, with the luma of the canvas.
	Copy                           // The source. Its transparent pixels also replace the canvas.
	CopyAlpha                      // The canvas with the alpha of the source, or with its brightness if it has no alpha.
	CopyBlack                      // One channel of the source. This is also true for the next methods.
	CopyBlue                       //
	CopyCyan                       //
	CopyGreen                      //
	CopyMagenta                    //
	CopyRed                        //
	CopyYellow                     //
	Darken                         // The smaller sample of each channel.
	DarkenIntensity                // The darker pixel.
	Difference                     // |S-D|
	Displace                       // The canvas. The source tells how far each pixel moves.
	Dissolve                       // The source, more transparent. [Options.Args] has the percentages.
	Distort                        // The canvas. The source tells from which position each pixel comes.
	Divide                         // D/S
	DivideDst                      // S/D
	DivideSrc                      // D/S
	Dst                            // The canvas.
	DstAtop                        // The canvas, but only where the source is, on the source.
	DstIn                          // The canvas, but only where the source is.
	DstOut                         // The canvas, but only where the source is not.
	DstOver                        // The canvas on the source.
	Exclusion                      // S+D-2·S·D
	Freeze                         // 1-(1-S)²/D
	HardLight                      // Multiply or Screen. The source selects one of them.
	HardMix                        // Each channel is 0 or 1.
	Hue                            // The hue of the source, with the chroma and the luma of the canvas.
	In                             // The source, but only where the canvas is.
	Intensity                      // The canvas with the brightness of the source as alpha.
	Interpolate                    // The mean of the two images, with a cosine curve.
	Lighten                        // The larger sample of each channel.
	LightenIntensity               // The brighter pixel.
	LinearBurn                     // S+D-1
	LinearDodge                    // S+D
	LinearLight                    // D+2·S-1
	Luminize                       // The luma of the source, with the hue and the chroma of the canvas.
	Mathematics                    // A·S·D+B·S+C·D+E. [Options.Args] has the four factors.
	MinusDst                       // S-D, but with the canvas where the source is transparent.
	MinusSrc                       // D-S, but with the source where the canvas is transparent.
	Modulate                       // The canvas. The brightness of the source changes its luma.
	ModulusAdd                     // S+D, and a result above 1 starts again at 0.
	ModulusSubtract                // S-D, and a result below 0 starts again at 1.
	Multiply                       // S·D
	Negate                         // 1-|1-S-D|
	None                           // The canvas, multiplied by its alpha.
	Out                            // The source, but only where the canvas is not.
	Over                           // The source on the canvas. This is the usual method.
	Overlay                        // Multiply or Screen. The canvas selects one of them.
	PegtopLight                    // A soft version of HardLight.
	PinLight                       // The canvas, limited by the source.
	Plus                           // S+D, also for alpha.
	Reflect                        // S²/(1-D)
	Replace                        // The same as Copy.
	RMSE                           // The distance between the two colors, as a gray value.
	SaliencyBlend                  // The source in the canvas with the stronger edges of both images.
	Saturate                       // The chroma of the source, with the hue and the luma of the canvas.
	Screen                         // S+D-S·D
	SeamlessBlend                  // The source with colors that agree with the canvas at its edges.
	SoftBurn                       // 1-(1-D)/S, with a different result for black and white.
	SoftDodge                      // D/(1-S), with a different result for black and white.
	SoftLight                      // A light with the color of the source on the canvas.
	Src                            // The source.
	SrcAtop                        // The same as Atop.
	SrcIn                          // The same as In.
	SrcOut                         // The same as Out.
	SrcOver                        // The same as Over.
	Stamp                          // S+D-1
	Stereo                         // Red from the source, and green and blue from the canvas.
	Threshold                      // The canvas with more of the difference, where it is large.
	VividLight                     // ColorBurn or ColorDodge. The source selects one of them.
	Xor                            // The two images, but only where the other one is not.
	methodCount
)

// methods has the names that ImageMagick uses.
var methods = [methodCount]string{
	"Undefined", "Atop", "Blend", "Blur", "Bumpmap", "ChangeMask", "Clear", "ColorBurn", "ColorDodge", "Colorize", "Copy", "CopyAlpha",
	"CopyBlack", "CopyBlue", "CopyCyan", "CopyGreen", "CopyMagenta", "CopyRed", "CopyYellow", "Darken", "DarkenIntensity", "Difference",
	"Displace", "Dissolve", "Distort", "Divide", "DivideDst", "DivideSrc", "Dst", "DstAtop", "DstIn", "DstOut", "DstOver", "Exclusion",
	"Freeze", "HardLight", "HardMix", "Hue", "In", "Intensity", "Interpolate", "Lighten", "LightenIntensity", "LinearBurn", "LinearDodge",
	"LinearLight", "Luminize", "Mathematics", "MinusDst", "MinusSrc", "Modulate", "ModulusAdd", "ModulusSubtract", "Multiply", "Negate",
	"None", "Out", "Over", "Overlay", "PegtopLight", "PinLight", "Plus", "Reflect", "Replace", "RMSE", "SaliencyBlend", "Saturate", "Screen",
	"SeamlessBlend", "SoftBurn", "SoftDodge", "SoftLight", "Src", "SrcAtop", "SrcIn", "SrcOut", "SrcOver", "Stamp", "Stereo", "Threshold",
	"VividLight", "Xor",
}

// aliases has other names that ImageMagick accepts.
var aliases = map[string]Method{"add": ModulusAdd, "copyopacity": CopyAlpha, "minus": MinusDst, "subtract": ModulusSubtract}

// String returns the name that ImageMagick uses.
func (m Method) String() string {
	if m >= methodCount {
		return strconv.Itoa(int(m))
	}
	return methods[m]
}

// ParseMethod returns the method with a name. The second result tells if the name is known. The function ignores the case of the
// letters, and the characters "-" and "_".
func ParseMethod(text string) (Method, bool) {
	text = strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(text))
	if m, found := aliases[text]; found {
		return m, true
	}
	i := slices.IndexFunc(methods[:], func(name string) bool { return strings.EqualFold(name, text) })
	return Method(max(i, 0)), i >= 0
}

// ClipsToSource tells if the method usually changes only the pixels of the canvas below the source. The other methods also change
// the pixels around it, because an area without a source is transparent.
func (m Method) ClipsToSource() bool {
	switch m {
	case Clear, Src, In, SrcIn, Out, SrcOut, DstIn, DstAtop, CopyAlpha, ChangeMask:
		return false
	}
	return true
}

// copied has the channels of the methods that copy one channel.
var copied = map[Method]raster.Channel{
	CopyRed: raster.Red, CopyCyan: raster.Red, CopyGreen: raster.Green, CopyMagenta: raster.Green, CopyBlue: raster.Blue,
	CopyYellow: raster.Blue, CopyBlack: raster.Black, Stereo: raster.Red,
}
